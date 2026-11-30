package server

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"
)

// TestLocalConn: a page in the same process (an app's engine) speaks the
// protocol over Connect as over a websocket: a ping gets the pong, and a
// game with bots created to start at once is joined and dealt. The page's
// Close and the server's shutdown each end a connection with one call of
// closed, the shutdown after its last message; Send after the end does
// nothing, and Connect during a shutdown gives nil. Under a second.
func TestLocalConn(t *testing.T) {
	t.Parallel()
	s, _ := newTestServer(t)
	open := func() (*LocalConn, chan map[string]any, *atomic.Int64) {
		in := make(chan map[string]any, 1024)
		var closes atomic.Int64
		l := s.Connect(func(b []byte) {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Errorf("not JSON: %s", b)
			}
			in <- m
		}, func() { closes.Add(1) })
		if l == nil {
			t.Fatal("Connect gave nil")
		}
		return l, in, &closes
	}
	next := func(in chan map[string]any, want func(map[string]any) bool, what string) map[string]any {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for {
			select {
			case m := <-in:
				if want(m) {
					return m
				}
			case <-deadline:
				t.Fatalf("no %s", what)
			}
		}
	}
	isT := func(typ string) func(map[string]any) bool {
		return func(m map[string]any) bool { return m["t"] == typ }
	}
	waitCloses := func(closes *atomic.Int64, what string) {
		t.Helper()
		for start := time.Now(); closes.Load() == 0; time.Sleep(5 * time.Millisecond) {
			if time.Since(start) > 5*time.Second {
				t.Fatalf("closed not called after %s", what)
			}
		}
		time.Sleep(20 * time.Millisecond)
		if n := closes.Load(); n != 1 {
			t.Fatalf("closed called %d times after %s", n, what)
		}
	}

	l, in, closes := open()
	l.Send([]byte(`{"t":"ping"}`))
	next(in, isT("pong"), "pong")
	l.Send([]byte(`{"t":"create","name":"Ik","start":true}`))
	if m := next(in, isT("joined"), "joined"); m["code"] == "" || m["token"] == "" {
		t.Fatalf("joined without code or token: %v", m)
	}
	next(in, isT("update"), "update after the start")
	l.Close()
	waitCloses(closes, "the page's Close")
	l.Close()
	l.Send([]byte(`{"t":"ping"}`))
	if n := closes.Load(); n != 1 {
		t.Fatalf("closed called %d times after a second Close", n)
	}

	l2, in2, closes2 := open()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s.Shutdown(ctx)
	waitCloses(closes2, "the shutdown")
	if m := next(in2, isT("error"), "error at the shutdown"); m["code"] != errRestarting {
		t.Fatalf("error at the shutdown: %v", m)
	}
	l2.Send([]byte(`{"t":"ping"}`))
	if s.Connect(func([]byte) {}, func() {}) != nil {
		t.Fatal("Connect during a shutdown gave a connection")
	}
}
