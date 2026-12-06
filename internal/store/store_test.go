package store

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
)

var discard = slog.New(slog.DiscardHandler)

func TestPosts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sub", "bot.db")
	s, err := Open(ctx, path, discard)
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := s.Post(ctx, 1); err != nil || ok {
		t.Fatalf("empty store: ok %v, err %v", ok, err)
	}
	when := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	if err := s.SavePost(ctx, Post{IssueID: 1, ChannelID: "10", MessageID: "20", CreatedAt: when}); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePost(ctx, Post{IssueID: 1, ChannelID: "10", MessageID: "21", CreatedAt: when}); err != nil {
		t.Fatal(err)
	}
	p, ok, err := s.Post(ctx, 1)
	if err != nil || !ok {
		t.Fatalf("ok %v, err %v", ok, err)
	}
	if p.MessageID != "21" || p.ChannelID != "10" || !p.CreatedAt.Equal(when) {
		t.Errorf("post = %+v", p)
	}
	if err := s.Ping(ctx); err != nil {
		t.Error(err)
	}
	s.Close()

	// Reopening keeps the data and doesn't rerun migrations.
	s, err = Open(ctx, path, discard)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	if err := s.read.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 6 {
		t.Errorf("user_version = %d, %v", version, err)
	}
	if _, ok, _ := s.Post(ctx, 1); !ok {
		t.Error("post lost after reopen")
	}
}

// TestPools checks that writes go through one connection and that the
// reading pool can't write.
func TestPools(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "bot.db"), discard)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if n := s.write.Stats().MaxOpenConnections; n != 1 {
		t.Errorf("write pool max open = %d, want 1", n)
	}
	if n := s.read.Stats().MaxOpenConnections; n != 4 {
		t.Errorf("read pool max open = %d, want 4", n)
	}
	if _, err := s.read.ExecContext(ctx, "DELETE FROM issue_post"); err == nil {
		t.Error("read pool accepted a write")
	}
	// A write is visible to the readers straight away.
	if err := s.SavePost(ctx, Post{IssueID: 2, ChannelID: "10", MessageID: "20"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Post(ctx, 2); err != nil || !ok {
		t.Errorf("post after save: ok %v, err %v", ok, err)
	}
}
