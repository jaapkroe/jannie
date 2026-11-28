package klaverjasserver

import (
	"bytes"
	"cmp"
	"compress/flate"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"jannie/games/klaverjas/game"
)

// The cost of a klaverjas match at the table: fake humans play whole
// matches over websockets, with the fake AI, at full speed (go test -run
// '^$' -bench . ./games/klaverjas/klaverjasserver), and TestPerfWire lists
// what one connection receives (-args -perf.wire).

var perfWire = flag.Bool("perf.wire", false, "TestPerfWire: list what one connection receives in a match")

// fakeHuman plays one seat over a websocket with random legal decisions.
type fakeHuman struct {
	conn *websocket.Conn
	rng  *rand.Rand
	seen func(t, ev string, b []byte) // every message, if set
	code string                       // the room, once joined

	acted, readied, lesson int
}

// fakeState is what a fake human needs of a state to play.
type fakeState struct {
	Phase  string      `json:"phase"`
	You    int         `json:"you"`
	Turn   int         `json:"turn"`
	HandNo int         `json:"handNo"`
	Forced bool        `json:"forced"`
	Turned *game.Suit  `json:"turned"`
	Bid    int         `json:"bid"`
	Bidder int         `json:"bidder"`
	Hand   []game.Card `json:"hand"`
	Legal  []game.Card `json:"legal"`
	NextAt int64       `json:"nextAt"`
	Lesson *struct {
		N int `json:"n"`
	} `json:"lesson"`
	Review *struct {
		Pending bool `json:"pending"`
	} `json:"review"`
}

type fakeMsg struct {
	T    string `json:"t"`
	Code string `json:"code"`
	Seq  int    `json:"seq"`
	Ev   *struct {
		Type string `json:"type"`
	} `json:"ev"`
	S *fakeState `json:"s"`
}

var perfIP atomic.Int64

// perfAddr is a fresh client address, so the limits per address never
// stop a benchmark.
func perfAddr() string {
	n := perfIP.Add(1)
	return fmt.Sprintf("10.9.%d.%d", n/250, n%250+1)
}

// dialHuman connects a fake human to url, offering compression mode.
func dialHuman(tb testing.TB, url string, mode websocket.CompressionMode, seed uint64) *fakeHuman {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader:      http.Header{"X-Real-Ip": {perfAddr()}},
		CompressionMode: mode,
	})
	if err != nil {
		tb.Fatalf("dial: %v", err)
	}
	conn.SetReadLimit(1 << 20)
	tb.Cleanup(func() { conn.CloseNow() })
	return &fakeHuman{conn: conn, rng: rand.New(rand.NewPCG(seed, 7))}
}

func (h *fakeHuman) send(tb testing.TB, m map[string]any) {
	if err := h.conn.Write(context.Background(), websocket.MessageText, mustJSON(m)); err != nil {
		tb.Errorf("write: %v", err)
	}
}

// read returns the next message, nil once the connection is gone.
func (h *fakeHuman) read(tb testing.TB) (*fakeMsg, []byte) {
	_, b, err := h.conn.Read(context.Background())
	if err != nil {
		return nil, nil
	}
	var m fakeMsg
	if err := json.Unmarshal(b, &m); err != nil {
		tb.Errorf("bad message %s", b)
		return nil, nil
	}
	if h.seen != nil {
		ev := ""
		if m.Ev != nil {
			ev = m.Ev.Type
		}
		h.seen(m.T, ev, b)
	}
	return &m, b
}

// play answers the state of m; it reports whether the match is over with
// the review in.
func (h *fakeHuman) play(tb testing.TB, m *fakeMsg) bool {
	if m.T == "joined" {
		h.code = m.Code
	}
	if m.T != "update" {
		return false
	}
	st := m.S
	if st.Lesson != nil && st.Lesson.N != h.lesson {
		h.lesson = st.Lesson.N
		h.send(tb, map[string]any{"t": "tipRead", "n": h.lesson})
	}
	switch {
	case st.Phase == phaseGameOver:
		return st.Review == nil || !st.Review.Pending
	case st.Turn == st.You && h.acted < m.Seq && inHand(st.Phase):
		h.acted = m.Seq
		h.send(tb, h.decision(st))
	case st.Phase == phaseHandEnd && h.readied < st.HandNo:
		h.readied = st.HandNo
		h.send(tb, map[string]any{"t": "ready"})
	case st.Phase == phasePlay && st.NextAt != 0 && st.Turn == -1: // the last trick waits for its tip
		h.send(tb, map[string]any{"t": "tipRead"})
	}
	return false
}

// run plays until the match is over and the review is in, then reports on
// done; it keeps reading until the connection goes.
func (h *fakeHuman) run(tb testing.TB, done chan<- struct{}) {
	over := false
	for {
		m, _ := h.read(tb)
		if m == nil {
			if !over {
				close(done)
			}
			return
		}
		if !over && h.play(tb, m) {
			over = true
			close(done)
		}
	}
}

func inHand(phase string) bool {
	switch phase {
	case phaseAuction, phaseDiscard, phaseTrump, phaseBid, phasePlay:
		return true
	}
	return false
}

// decision is a random legal decision on the turn of st.
func (h *fakeHuman) decision(st *fakeState) map[string]any {
	switch st.Phase {
	case phaseTrump:
		su := game.Suit(h.rng.IntN(4))
		for st.Forced && st.Turned != nil && su == *st.Turned {
			su = game.Suit(h.rng.IntN(4))
		}
		return map[string]any{"t": "trump", "suit": su.String()}
	case phaseBid:
		return map[string]any{"t": "bid", "play": h.rng.IntN(3) == 0}
	case phaseAuction:
		bid := 0
		if h.rng.IntN(3) == 0 {
			bid = game.MinBid
			if st.Bidder >= 0 {
				bid = st.Bid + game.BidStep
			}
		}
		return map[string]any{"t": "auction", "bid": bid}
	case phaseDiscard:
		hand := slices.Clone(st.Hand)
		h.rng.Shuffle(len(hand), func(i, j int) { hand[i], hand[j] = hand[j], hand[i] })
		return map[string]any{"t": "discard", "cards": []string{hand[0].String(), hand[1].String()}}
	}
	return map[string]any{"t": "play", "card": st.Legal[h.rng.IntN(len(st.Legal))].String()}
}

type perfScenario struct {
	name     string
	humans   int
	opts     map[string]any
	training bool
}

var perfScenarios = []perfScenario{
	{"solo", 1, nil, false},
	{"solo_gedraaid", 1, map[string]any{"trumpMode": "gedraaid"}, false},
	{"4_humans", 4, nil, false},
	{"training_lesson", 1, map[string]any{"lesson": "basis"}, true},
	{"3_players", 1, map[string]any{"players": 3}, false},
	{"2_players", 1, map[string]any{"players": 2}, false},
}

// perfServer is a server without pauses or think time behind httptest,
// counting the bytes it writes, and its websocket URL.
func perfServer(tb testing.TB, scale float64) (*tserver, string, *countingListener) {
	g := New(&fakeAI{}).(*klaverjasGame)
	s := &tserver{Server: newPerfServer(g), g: g}
	g.made = func(p *play) { s.plays.Store(p.t.Code(), p) }
	s.TestMode(scale)
	ts := httptest.NewUnstartedServer(s.Handler())
	l := &countingListener{Listener: ts.Listener}
	ts.Listener = l
	ts.Start()
	tb.Cleanup(func() {
		s.Shutdown(context.Background())
		ts.Close()
	})
	return s, "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws", l
}

// playRoom plays one match of sc (the first human creates the room, the
// others join; bots on the other seats) until the match is over and every
// review is in. The first human's messages go to seen. Unless keep, the
// humans then leave. It returns the room's code.
func playRoom(tb testing.TB, url string, sc perfScenario, mode websocket.CompressionMode, seen func(t, ev string, b []byte), keep bool) string {
	hs := make([]*fakeHuman, sc.humans)
	for k := range hs {
		hs[k] = dialHuman(tb, url, mode, uint64(k))
	}
	hs[0].seen = seen
	hs[0].send(tb, map[string]any{"t": "create", "name": "Mens0", "opts": sc.opts, "training": sc.training, "start": sc.humans == 1})
	for hs[0].code == "" {
		m, _ := hs[0].read(tb)
		if m == nil {
			tb.Fatal("no room")
		}
		hs[0].play(tb, m)
	}
	for k, h := range hs[1:] {
		h.send(tb, map[string]any{"t": "join", "code": hs[0].code, "name": fmt.Sprintf("Mens%d", k+1)})
		for {
			m, _ := h.read(tb)
			if m == nil || m.T == "update" {
				break
			}
		}
	}
	if sc.humans > 1 {
		hs[0].send(tb, map[string]any{"t": "start"})
	}
	dones := make([]chan struct{}, len(hs))
	for k, h := range hs {
		dones[k] = make(chan struct{})
		go h.run(tb, dones[k])
	}
	timeout := time.After(time.Minute)
	for _, d := range dones {
		select {
		case <-d:
		case <-timeout:
			tb.Fatalf("%s: the match did not finish", sc.name)
		}
	}
	if !keep {
		for _, h := range hs {
			h.send(tb, map[string]any{"t": "leave"})
			h.conn.Close(websocket.StatusNormalClosure, "")
		}
	}
	return hs[0].code
}

// updateMsg is an update as the table sends it.
type updateMsg struct {
	T   string `json:"t"`
	Seq int    `json:"seq"`
	Ev  any    `json:"ev"`
	S   any    `json:"s"`
}

// BenchmarkGame plays whole matches of 16 hands, a lesson of lessonLength,
// over websockets: a klaverjas match at the table, the fake humans'
// decoding included.
func BenchmarkGame(b *testing.B) {
	for _, sc := range perfScenarios {
		b.Run(sc.name, func(b *testing.B) {
			_, url, _ := perfServer(b, 0)
			b.ReportAllocs()
			for b.Loop() {
				playRoom(b, url, sc, websocket.CompressionDisabled, nil, false)
			}
		})
	}
}

// BenchmarkMarshalState encodes again, per op, every update one
// connection got in a solo match, its state as klaverjas's own state type
// (they decode and encode byte for byte the same, checked once; the event
// as raw JSON): what the table does per seat and event.
func BenchmarkMarshalState(b *testing.B) {
	var msgs []updateMsg
	size, differ := 0, 0
	_, url, _ := perfServer(b, 0)
	playRoom(b, url, perfScenarios[0], websocket.CompressionDisabled, func(t, _ string, raw []byte) {
		if t != "update" {
			return
		}
		var m struct {
			Seq int             `json:"seq"`
			Ev  json.RawMessage `json:"ev"`
			S   *wire           `json:"s"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			panic(err)
		}
		u := updateMsg{T: t, Seq: m.Seq, S: m.S.state()}
		if string(m.Ev) != "null" {
			u.Ev = m.Ev
		}
		if !bytes.Equal(mustJSON(u), raw) {
			differ++
		}
		msgs = append(msgs, u)
		size += len(raw)
	}, false)
	if differ > 0 {
		b.Fatalf("%d of %d updates encode differently once decoded", differ, len(msgs))
	}
	b.SetBytes(int64(size))
	b.ReportAllocs()
	for b.Loop() {
		for _, m := range msgs {
			mustJSON(m)
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(msgs)), "ns/update")
}

// state is w as klaverjas's own state, the table's parts in its fields of
// type any as Table.Shared fills them.
func (w *wire) state() *state {
	s := &state{Code: w.Code, Phase: w.Phase, Opts: w.Opts, Training: w.Training, You: w.You, Host: w.Host,
		Players: w.Players, HandNo: w.HandNo, Hands: w.Hands, Dealer: w.Dealer, Voorhand: w.Voorhand, Turned: w.Turned,
		Bids: w.Bids, Forced: w.Forced, Bid: w.Bid, Bidder: w.Bidder, Soloist: w.Soloist, Talon: w.Talon,
		Discards: w.Discards, Piles: w.Piles, OpenRoem: w.OpenRoem, Trump: w.Trump, TrumpBy: w.TrumpBy,
		PlayingTeam: w.PlayingTeam, Turn: w.Turn, Takeover: w.Takeover, Hand: w.Hand, Legal: w.Legal, Rule: w.Rule,
		CallRoem: w.CallRoem, Trick: w.Trick, LastTrick: w.LastTrick, TricksWon: w.TricksWon, HandPoints: w.HandPoints,
		HandRoem: w.HandRoem, Scores: w.Scores, Total: w.Total, PrevHand: w.PrevHand, NextAt: w.NextAt, Hint: w.Hint,
		Lesson: w.Lesson, TrumpsLeft: w.TrumpsLeft, Hands4: w.Hands4, Winner: w.Winner, Review: w.Review}
	if len(w.Roster) > 0 {
		s.Roster = w.Roster
	}
	return s
}

// BenchmarkStateGameOver builds and encodes the state at game over after
// 24 hands, as every update then does (a vote, a call switched on): the
// review with its replay, every graded decision in it.
func BenchmarkStateGameOver(b *testing.B) {
	for _, sc := range []perfScenario{
		{"solo", 1, map[string]any{"hands": 24}, false},
		{"training", 1, map[string]any{"hands": 24, "open": true, "tips": false}, true},
	} {
		b.Run(sc.name, func(b *testing.B) {
			s, url, _ := perfServer(b, 0)
			code := playRoom(b, url, sc, websocket.CompressionDisabled, nil, true)
			size := 0
			b.ReportAllocs()
			for b.Loop() {
				s.run(b, code, func(r *play) { size = len(mustJSON(updateMsg{T: "update", S: r.stateFor(0)})) })
			}
			b.ReportMetric(float64(size), "B/update")
		})
	}
}

// wireStats counts what one connection receives, per kind of message (an
// update by its event): messages, bytes, and bytes as permessage-deflate
// sends them (each message alone, from 512 bytes on, as negotiated);
// and per key of the state its bytes summed over the updates.
type wireStats struct {
	kinds map[string]*kindStats
	keys  map[string]int
	total kindStats
}

type kindStats struct{ n, raw, deflated int }

// frame is the size of a websocket frame with a payload of n bytes, from
// the server (not masked).
func frame(n int) int {
	switch {
	case n < 126:
		return n + 2
	case n < 1<<16:
		return n + 4
	}
	return n + 10
}

func (w *wireStats) add(t, ev string, b []byte) {
	if t == "update" {
		t = "update/" + cmp.Or(ev, "null")
		var m struct {
			S map[string]json.RawMessage `json:"s"`
		}
		json.Unmarshal(b, &m)
		for k, v := range m.S {
			w.keys[k] += len(k) + len(v) + 4 // "k":v,
		}
	}
	d := len(b)
	if d >= 512 {
		var buf bytes.Buffer
		fw, _ := flate.NewWriter(&buf, flate.BestSpeed) // as coder/websocket
		fw.Write(b)
		fw.Flush()
		d = buf.Len() - 4 // without the empty block's tail
	}
	k := w.kinds[t]
	if k == nil {
		k = &kindStats{}
		w.kinds[t] = k
	}
	for _, s := range []*kindStats{k, &w.total} {
		s.n++
		s.raw += frame(len(b))
		s.deflated += frame(d)
	}
}

func (w *wireStats) report(tb testing.TB, title string) {
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s: %d messages, %d B, %d B deflated\n", title, w.total.n, w.total.raw, w.total.deflated)
	kinds := slices.Collect(maps.Keys(w.kinds))
	slices.SortFunc(kinds, func(a, b string) int { return w.kinds[b].raw - w.kinds[a].raw })
	fmt.Fprintf(&b, "%-20s %5s %9s %7s %9s\n", "kind", "n", "B", "B/msg", "deflated")
	for _, k := range kinds {
		s := w.kinds[k]
		fmt.Fprintf(&b, "%-20s %5d %9d %7d %9d\n", k, s.n, s.raw, s.raw/s.n, s.deflated)
	}
	keys := slices.Collect(maps.Keys(w.keys))
	slices.SortFunc(keys, func(a, b string) int { return w.keys[b] - w.keys[a] })
	fmt.Fprintf(&b, "state keys, B over all updates:")
	for _, k := range keys {
		fmt.Fprintf(&b, " %s %d", k, w.keys[k])
	}
	tb.Log(b.String())
}

// TestPerfWire lists what one connection receives over a match of 16
// hands (a lesson: lessonLength), per kind of message and per key of the
// state.
func TestPerfWire(t *testing.T) {
	t.Parallel()
	if !*perfWire {
		t.Skip("-args -perf.wire lists the messages of a match")
	}
	for _, sc := range perfScenarios {
		_, url, _ := perfServer(t, 0.002) // the counting fake human keeps up
		w := &wireStats{kinds: map[string]*kindStats{}, keys: map[string]int{}}
		playRoom(t, url, sc, websocket.CompressionDisabled, w.add, false)
		w.report(t, sc.name)
	}
}

// BenchmarkWSGame plays a solo match of 16 hands per op over a real
// websocket, the client offering permessage-deflate (as browsers do) or
// not: the write path, and the bytes the server put on the wire.
func BenchmarkWSGame(b *testing.B) {
	for _, c := range []struct {
		name string
		mode websocket.CompressionMode
	}{{"deflate", websocket.CompressionNoContextTakeover}, {"off", websocket.CompressionDisabled}} {
		b.Run(c.name, func(b *testing.B) {
			_, url, l := perfServer(b, 0.0005)
			matches, msgs, plain := 0, 0, 0
			b.ReportAllocs()
			for b.Loop() {
				n, size := 0, 0
				playRoom(b, url, perfScenarios[0], c.mode, func(_, _ string, raw []byte) { n, size = n+1, size+len(raw) }, false)
				matches, msgs, plain = matches+1, msgs+n, plain+size
			}
			b.ReportMetric(float64(l.out.Load())/float64(matches), "wireB/match")
			b.ReportMetric(float64(plain)/float64(matches), "jsonB/match")
			b.ReportMetric(float64(msgs)/float64(matches), "msgs/match")
		})
	}
}

// countingListener counts the bytes the server writes on all its
// connections: frames and compression included.
type countingListener struct {
	net.Listener
	out atomic.Int64
}

func (l *countingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &countingConn{Conn: c, out: &l.out}, nil
}

type countingConn struct {
	net.Conn
	out *atomic.Int64
}

func (c *countingConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.out.Add(int64(n))
	return n, err
}
