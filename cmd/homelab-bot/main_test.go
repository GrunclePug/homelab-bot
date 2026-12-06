package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var discard = slog.New(slog.DiscardHandler)

type fakeBot struct {
	drained atomic.Bool
}

func (b *fakeBot) Drain(ctx context.Context) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("drain without a deadline")
	}
	b.drained.Store(true)
	return nil
}

// brokenListener fails on its first Accept, like a listener whose socket
// went away.
type brokenListener struct{ net.Listener }

func (l brokenListener) Accept() (net.Conn, error) {
	return nil, errors.New("socket gone")
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

func TestServeStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ln := listen(t)
	bot := &fakeBot{}
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, &http.Server{Handler: http.NotFoundHandler()}, ln, bot, discard, time.Second, time.Second)
	}()
	cancel()
	if err := <-done; err != nil {
		t.Errorf("serve = %v, want nil", err)
	}
	if !bot.drained.Load() {
		t.Error("bot not drained")
	}
}

func TestServeListenerFails(t *testing.T) {
	bot := &fakeBot{}
	err := serve(context.Background(), &http.Server{Handler: http.NotFoundHandler()},
		brokenListener{listen(t)}, bot, discard, time.Second, time.Second)
	if err == nil || !strings.Contains(err.Error(), "socket gone") {
		t.Errorf("serve = %v, want the listener's error", err)
	}
	if !bot.drained.Load() {
		t.Error("bot not drained after the listener failed")
	}
}

func TestServeShutdownTimesOut(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
	})}
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	bot := &fakeBot{}
	done := make(chan error, 1)
	go func() { done <- serve(ctx, srv, ln, bot, discard, 50*time.Millisecond, time.Second) }()

	// A request the handler never finishes keeps Shutdown waiting.
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err == nil {
			resp.Body.Close()
		}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("request never reached the handler")
	}
	cancel()

	err := <-done
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("serve = %v, want the shutdown timeout", err)
	}
	if !bot.drained.Load() {
		t.Error("bot not drained after the shutdown timed out")
	}
}
