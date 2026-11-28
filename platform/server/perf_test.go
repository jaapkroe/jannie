package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The table's own cost (go test -run '^$' -bench . ./platform/server):
// fake humans, connections without a socket, play whole matches of the
// test game in process. A game's own cost is in its package
// (klaverjas: games/klaverjas/klaverjasserver).

var benchIP atomic.Int64

// benchHuman reads what the room queues for its connection and answers
// through Server.dispatch, as readLoop does: its card on its turn, ready
// at the summary. It stops at game over.
func benchHuman(s *Server, c *client, done chan<- struct{}) {
	defer close(done)
	acted, readied := 0, 0
	for {
		var b []byte
		select {
		case b = <-c.out:
		case <-c.quit:
			return
		}
		var m struct {
			T   string `json:"t"`
			Seq int    `json:"seq"`
			S   *state `json:"s"`
		}
		if json.Unmarshal(b, &m) != nil || m.T != "update" {
			continue
		}
		st := m.S
		switch {
		case st.Phase == phaseGameOver:
			return
		case st.Turn == st.You && len(st.Hand) == 1 && acted < m.Seq:
			acted = m.Seq
			s.dispatch(c, &inMsg{T: "play", raw: json.RawMessage(`{"t":"play"}`)})
		case st.Phase == phaseHandEnd && readied < m.Seq:
			readied = m.Seq
			s.dispatch(c, &inMsg{T: "ready"})
		}
	}
}

// BenchmarkGame plays whole matches of 16 hands of the test game: alone
// with three bots, and four people.
func BenchmarkGame(b *testing.B) {
	for _, humans := range []int{1, 4} {
		b.Run(fmt.Sprintf("%d_humans", humans), func(b *testing.B) {
			s := New(Config{Game: testGame{greets: &atomic.Int64{}}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
			s.scale = 0
			b.Cleanup(func() { s.Shutdown(context.Background()) })
			b.ReportAllocs()
			for b.Loop() {
				cs := make([]*client, humans)
				dones := make([]chan struct{}, humans)
				for k := range cs {
					n := benchIP.Add(1)
					cs[k] = newClient(s, nil, fmt.Sprintf("10.9.%d.%d", n/250, n%250+1), "bench")
					dones[k] = make(chan struct{})
					go benchHuman(s, cs[k], dones[k])
				}
				s.dispatch(cs[0], &inMsg{T: "create", Name: "Mens0", Opts: json.RawMessage(`{"hands":16}`), Start: humans == 1})
				r := cs[0].getRoom()
				for k, c := range cs[1:] {
					s.dispatch(c, &inMsg{T: "join", Code: r.code, Name: fmt.Sprintf("Mens%d", k+1)})
				}
				if humans > 1 {
					call(r, func() {}) // every join is in
					s.dispatch(cs[0], &inMsg{T: "start"})
				}
				timeout := time.After(time.Minute)
				for _, d := range dones {
					select {
					case <-d:
					case <-timeout:
						b.Fatal("the match did not finish")
					}
				}
				for _, c := range cs {
					s.dispatch(c, &inMsg{T: "leave"})
					c.close(websocket.StatusNormalClosure, "")
				}
				r.post(func() { r.close("afgelopen") })
			}
		})
	}
}
