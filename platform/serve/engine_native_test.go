//go:build !js

package serve

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"jannie/platform/server"
)

// stubGame is just enough of a game for a server whose connections only
// ping.
type stubGame struct{ server.Game }

type stubOptions struct{}

func (stubGame) Name() string                                  { return "stub" }
func (stubGame) Seats() (int, int, int)                        { return 1, 1, 1 }
func (stubGame) Personas() []server.Persona                    { return nil }
func (stubGame) NewOptions() server.GameOptions                { return stubOptions{} }
func (stubOptions) Set(map[string]json.RawMessage, bool) error { return nil }
func (stubOptions) Wire(server.TableOpts) any                  { return nil }

// TestRunEngine: over a pipe, as the Android shell speaks to a native
// engine, two connections open, each pings and gets the server's pong, a
// close from the page is answered with close and later sends to it are
// ignored; a line that is no message ends the engine with an error, the
// end of the input ends it cleanly. Under 100 ms.
func TestRunEngine(t *testing.T) {
	t.Parallel()
	start := func() (io.WriteCloser, *bufio.Scanner, chan error) {
		srv := server.New(server.Config{Game: stubGame{}, Version: "v1", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		done := make(chan error, 1)
		go func() {
			done <- RunEngine(srv, inR, outW)
			outW.Close()
		}()
		return inW, bufio.NewScanner(outR), done
	}
	send := func(w io.Writer, line string) {
		t.Helper()
		if _, err := io.WriteString(w, line+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	type msg struct {
		Op   string `json:"op"`
		ID   int64  `json:"id"`
		Data any    `json:"data"`
	}
	next := func(out *bufio.Scanner) msg {
		t.Helper()
		if !out.Scan() {
			t.Fatalf("no message: %v", out.Err())
		}
		var m msg
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatalf("not a message: %s", out.Bytes())
		}
		return m
	}
	ended := func(done chan error) error {
		t.Helper()
		select {
		case err := <-done:
			return err
		case <-time.After(5 * time.Second):
			t.Fatal("the engine did not end")
			return nil
		}
	}

	in, out, done := start()
	send(in, `{"op":"open","id":1}`)
	if m := next(out); m != (msg{"open", 1, true}) {
		t.Fatalf("open 1: %+v", m)
	}
	send(in, `{"op":"open","id":2}`)
	if m := next(out); m != (msg{"open", 2, true}) {
		t.Fatalf("open 2: %+v", m)
	}
	for _, id := range []string{"2", "1"} {
		send(in, `{"op":"send","id":`+id+`,"data":"{\"t\":\"ping\"}"}`)
		m := next(out)
		if m.Op != "msg" || m.Data != `{"t":"pong","v":"v1"}` {
			t.Fatalf("ping on %s: %+v", id, m)
		}
	}
	send(in, `{"op":"close","id":1}`)
	if m := next(out); m != (msg{Op: "close", ID: 1}) {
		t.Fatalf("close 1: %+v", m)
	}
	send(in, `{"op":"send","id":1,"data":"{\"t\":\"ping\"}"}`)
	send(in, `{"op":"send","id":2,"data":"{\"t\":\"ping\"}"}`)
	if m := next(out); m.Op != "msg" || m.ID != 2 {
		t.Fatalf("after the close of 1, the ping on 2: %+v", m)
	}
	in.Close()
	if err := ended(done); err != nil {
		t.Fatalf("at the end of the input: %v", err)
	}

	in, _, done = start()
	send(in, `not a message`)
	if err := ended(done); err == nil {
		t.Fatal("a line that is no message did not end the engine with an error")
	}
}
