package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"jannie/platform/cards"
)

// testGame is the game of the table's own tests, the least a game needs:
// every hand each seat gets one card and lays it in turn; the highest
// takes a point; after the option hands (1–24, default 2) the most points
// win. Its bots chat as klaverjas's fake bots did (testChat), and a test
// ends its match at once with gameOverNow.
type testGame struct {
	greets *atomic.Int64 // greetings said, over the server's rooms
	count  *countGame    // nil, or every bot decision counted (newCountGame)
}

var fakePersonas = []Persona{
	{ID: "dirk", Name: "Opa Dirk", Emoji: "👴", Color: "#8a5a2b", Bio: "Dirk.", Chattiness: 0.5, Speed: 1},
	{ID: "truus", Name: "Tante Truus", Emoji: "👵", Color: "#c2477a", Bio: "Truus.", Chattiness: 1, Speed: 1},
	{ID: "sjaak", Name: "Sjaak", Emoji: "🎲", Color: "#e07b24", Bio: "Sjaak.", Chattiness: 0.5, Speed: 0.8},
	{ID: "fatima", Name: "Fatima", Emoji: "🧠", Color: "#5b6ee1", Bio: "Fatima.", Chattiness: 0.2, Speed: 0.9},
	{ID: "kees", Name: "Kees de Visser", Emoji: "🎣", Color: "#2a8c9c", Bio: "Kees.", Chattiness: 0.5, Speed: 1},
	{ID: "bram", Name: "Bram", Emoji: "🛹", Color: "#9b59b6", Bio: "Bram.", Chattiness: 0.7, Speed: 0.6},
}

func (testGame) Name() string                        { return "test" }
func (testGame) Seats() (int, int, int)              { return 2, 4, 4 }
func (testGame) Personas() []Persona                 { return slices.Clone(fakePersonas) }
func (testGame) NewOptions() GameOptions             { return &testOpts{Hands: 2} }
func (testGame) NewBrain(string, string, uint64) any { return nil }
func (g testGame) New(t *Table) Play                 { return &testPlay{t: t, count: g.count} }

// fakeGreetings are said in turn; fakeRoem is a pool of four.
var (
	fakeGreetings = []string{"Hallo allemaal!", "Hallo, daar gaan we!", "Hallo en veel plezier!"}
	fakeRoem      = []string{"%d roem. Niet slecht.", "Roem! Wat zei ik nou?", "Oei, die roem had ik zelf wel gewild.", "Mooi zo."}
)

// Chat greets in turn, says one of four lines about roem, and answers a
// line that starts with "hoi".
func (g testGame) Chat(id string, ev ChatEvent, rng *rand.Rand) string {
	switch ev.Kind {
	case "greet":
		return fakeGreetings[(g.greets.Add(1)-1)%int64(len(fakeGreetings))]
	case "roem":
		line := fakeRoem[rng.IntN(len(fakeRoem))]
		if strings.Contains(line, "%d") {
			line = fmt.Sprintf(line, ev.Points)
		}
		return line
	case "reply":
		if strings.HasPrefix(strings.ToLower(ev.Text), "hoi") {
			return "Hoi!"
		}
	}
	return ""
}

type testOpts struct{ Hands int }

func (o *testOpts) Set(fields map[string]json.RawMessage, lenient bool) error {
	v, ok := fields["hands"]
	if !ok {
		return nil
	}
	var n int
	if json.Unmarshal(v, &n) != nil || n < 1 || n > 24 {
		if lenient {
			return nil
		}
		return errors.New("Kies 1 tot en met 24 potjes.")
	}
	o.Hands = n
	return nil
}

// testWire is the testGame's options on the wire.
type testWire struct {
	Players int    `json:"players"`
	AI      string `json:"ai"`
	Tempo   string `json:"tempo"`
	Seed    int    `json:"seed"`
	Hands   int    `json:"hands"`
}

func (o *testOpts) Wire(t TableOpts) any { return testWire{t.Players, t.AI, t.Tempo, t.Seed, o.Hands} }

const testShow Step = 1 // the hand's cards lie open

type testPlay struct {
	t      *Table
	count  *countGame
	hand   int
	cards  []cards.Card // this hand's card per seat
	laid   []cards.Played
	turn   cards.Seat
	points []int
}

// state is the testGame's state as the tests read it: the shared part
// (with its options typed) and the client's card.
type state struct {
	Shared
	Opts   testWire     `json:"opts"`
	Hand   []cards.Card `json:"hand"`
	Points []int        `json:"points"`
}

func (p *testPlay) Start() {
	p.points = make([]int, p.t.Players())
	p.deal()
}

func (p *testPlay) deal() {
	n := p.t.Players()
	p.hand++
	p.t.SetHand(p.hand)
	deck := cards.NewDeck()
	p.t.Deals().Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
	p.cards, p.laid = deck[:n], nil
	p.turn = cards.Seat((p.hand - 1) % n)
	p.t.SetPhase("play")
	p.t.OpenTurn()
	p.t.Emit(evLobby{Type: "deal"})
}

func (p *testPlay) Turn() cards.Seat {
	if p.cards == nil || len(p.laid) == len(p.cards) {
		return cards.NoSeat
	}
	return p.turn
}

func (p *testPlay) has(i cards.Seat) bool {
	return p.cards != nil && !slices.ContainsFunc(p.laid, func(c cards.Played) bool { return c.Seat == i })
}

func (p *testPlay) HandLen(i cards.Seat) int {
	if p.has(i) {
		return 1
	}
	return 0
}

func (p *testPlay) State(i cards.Seat) any {
	sh := p.t.Shared(i)
	s := state{Shared: sh, Opts: sh.Opts.(testWire), Hand: []cards.Card{}, Points: p.points}
	if p.t.InHand() && p.has(i) {
		s.Hand = []cards.Card{p.cards[i]}
	}
	return s
}

func (p *testPlay) Move(i cards.Seat, m Msg) error {
	switch {
	case m.T != "play":
		return ErrUnknownMsg
	case !p.has(i):
		return errors.New("Dat kan nu niet.")
	}
	return p.Apply(i, p.cards[i])
}

func (p *testPlay) Decision(i cards.Seat, brain any) (func() any, any) {
	c, hand, count := p.cards[i], p.hand, p.count
	return func() any {
		if count != nil {
			count.note(hand, i)
		}
		return c
	}, c
}

func (p *testPlay) Apply(i cards.Seat, a any) error {
	c, _ := a.(cards.Card)
	switch {
	case !p.t.InHand() || p.cards == nil:
		return errors.New("Dat kan nu niet.")
	case p.t.Pending() != 0:
		return ErrPaused
	case i != p.Turn():
		return NotYourTurn(errors.New("Je bent niet aan de beurt."))
	}
	p.laid = append(p.laid, cards.Played{Seat: i, Card: c})
	if len(p.laid) < len(p.cards) {
		p.turn = (p.turn + 1) % cards.Seat(len(p.cards))
		p.t.OpenTurn()
		p.t.Emit(evSeat{Type: "play", Seat: i})
		return nil
	}
	p.t.Trick()
	p.t.Pause(testShow, p.t.Pace().Trick)
	p.t.Emit(evSeat{Type: "play", Seat: i})
	return nil
}

func (p *testPlay) Single() bool { return true }

func (p *testPlay) Resume(s Step) {
	w := p.laid[0]
	for _, c := range p.laid[1:] {
		if c.Card.Rank > w.Card.Rank || c.Card.Rank == w.Card.Rank && c.Card.Suit > w.Card.Suit {
			w = c
		}
	}
	p.points[w.Seat]++
	p.t.SummaryTogether(evSeat{Type: "handEnd", Seat: w.Seat}, p.t.Pace().Summary)
}

func (p *testPlay) Next() {
	if p.hand < p.t.Options().(*testOpts).Hands {
		p.deal()
		return
	}
	p.over()
}

// over ends the match now.
func (p *testPlay) over() {
	best := 0
	for k, n := range p.points {
		if n > p.points[best] {
			best = k
		}
	}
	p.t.GameOver(p.points, best)
}

func (p *testPlay) Variant() string { return "test" }

// gameOverNow ends the match of room code at once.
func gameOverNow(t *testing.T, s *Server, code string) {
	t.Helper()
	r := roomOf(t, s, code)
	call(r, func() {
		r.pending = stepNone
		r.x.p.(*testPlay).over()
		r.drive()
	})
}

// call runs f on the room goroutine and waits for it.
func call(r *room, f func()) {
	done := make(chan struct{})
	if r.post(func() { defer close(done); f() }) {
		<-done
	}
}

// countGame counts every bot decision of a testGame per turn; with a
// gate, every decision waits until the gate is closed.
type countGame struct {
	gate  chan struct{}
	mu    sync.Mutex
	turns map[string]int
}

func newCountGame(gated bool) *countGame {
	c := &countGame{turns: make(map[string]int)}
	if gated {
		c.gate = make(chan struct{})
	}
	return c
}

// game is a testGame whose bot decisions c counts.
func (c *countGame) game() testGame { return testGame{greets: &atomic.Int64{}, count: c} }

func (c *countGame) note(hand int, i cards.Seat) {
	c.mu.Lock()
	c.turns[fmt.Sprintf("hand %d seat %d", hand, i)]++
	c.mu.Unlock()
	if c.gate != nil {
		<-c.gate
	}
}

// decisions is the number of decisions made, and the turns decided more
// than once.
func (c *countGame) decisions() (n int, twice []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, m := range c.turns {
		n += m
		if m > 1 {
			twice = append(twice, fmt.Sprintf("%s ×%d", k, m))
		}
	}
	return n, twice
}

// newTestServer returns a server of testGame at a very fast pace behind
// httptest. Every test builds its own and starts with t.Parallel(): the
// package's tests share no state and mostly wait, so they run together.
func newTestServer(t *testing.T, tweak ...func(*Server)) (*Server, *httptest.Server) {
	t.Helper()
	return newTestServerGame(t, testGame{greets: &atomic.Int64{}}, tweak...)
}

// newTestServerGame is newTestServer with game g.
func newTestServerGame(t *testing.T, g testGame, tweak ...func(*Server)) (*Server, *httptest.Server) {
	t.Helper()
	s := New(Config{Game: g, Fast: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	s.scale = 0.005
	s.msgRate = 1000 // the test clients act at 200 times the normal pace
	s.joinRate, s.joinBurst = 1000, 1000
	for _, f := range tweak {
		f(s)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		s.Shutdown(ctx)
		ts.Close()
	})
	return s, ts
}

// roomOf returns the registered room with code.
func roomOf(t *testing.T, s *Server, code string) *room {
	t.Helper()
	s.mu.Lock()
	r := s.rooms[code]
	s.mu.Unlock()
	if r == nil {
		t.Fatalf("no room %s", code)
	}
	return r
}

// msg is any server message as the tests see it.
type msg struct {
	T     string          `json:"t"`
	Code  string          `json:"code"`
	For   string          `json:"for"`
	Seat  int             `json:"seat"`
	Token string          `json:"token"`
	Seq   int             `json:"seq"`
	Ev    json.RawMessage `json:"ev"`
	S     json.RawMessage `json:"s"`
	Msg   json.RawMessage `json:"msg"`
	Msgs  []chatMsg       `json:"msgs"`
	Text  string          `json:"text"`
	Name  string          `json:"name"`

	ev    map[string]any
	state *state
	raw   []byte // the whole message
}

func (m *msg) evType() string {
	if m.ev == nil {
		return ""
	}
	s, _ := m.ev["type"].(string)
	return s
}

func (m *msg) errMsg() string {
	var s string
	json.Unmarshal(m.Msg, &s)
	return s
}

// tclient is a test websocket client that remembers the latest state.
type tclient struct {
	t    *testing.T
	conn *websocket.Conn
	in   chan *msg
	errc chan error

	s      *state // latest state
	resync bool   // joined: the next update may show what this connection missed
	seq    int
	code   string
	seat   int
	token  string
	tips   int
	chats  []chatMsg
	events []string
	keep   bool   // keep every message read in kept
	kept   []*msg // in the order read
}

var ipCounter atomic.Int64

// dial connects with a fresh client address.
func dial(t *testing.T, ts *httptest.Server) *tclient {
	t.Helper()
	n := ipCounter.Add(1)
	return dialIP(t, ts, fmt.Sprintf("10.0.%d.%d", n/250, n%250+1))
}

func dialIP(t *testing.T, ts *httptest.Server, ip string) *tclient {
	t.Helper()
	c, err := dialErr(ts, ip)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	c.t = t
	t.Cleanup(func() { c.conn.CloseNow() })
	return c
}

func dialErr(ts *httptest.Server, ip string) (*tclient, error) {
	return dialQuery(ts, ip, "")
}

// dialQuery is dialErr with a query on the address: "?app=7" as an app's page.
func dialQuery(ts *httptest.Server, ip, query string) (*tclient, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws"+query, &websocket.DialOptions{
		HTTPHeader: http.Header{"X-Real-Ip": {ip}, "User-Agent": {"server-test/1.0"}},
	})
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(1 << 20)
	c := &tclient{conn: conn, in: make(chan *msg, 1024), errc: make(chan error, 1), seat: -1}
	go func() {
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				c.errc <- err
				close(c.in)
				return
			}
			m := &msg{raw: data}
			if err := json.Unmarshal(data, m); err != nil {
				c.errc <- fmt.Errorf("bad message %s: %w", data, err)
				close(c.in)
				return
			}
			if len(m.Ev) > 0 && string(m.Ev) != "null" {
				json.Unmarshal(m.Ev, &m.ev)
			}
			if len(m.S) > 0 {
				m.state = &state{}
				if err := json.Unmarshal(m.S, m.state); err != nil {
					c.errc <- fmt.Errorf("bad state %s: %w", m.S, err)
					close(c.in)
					return
				}
			}
			c.in <- m
		}
	}()
	return c, nil
}

func (c *tclient) send(v any) {
	c.t.Helper()
	b, _ := json.Marshal(v)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.conn.Write(ctx, websocket.MessageText, b); err != nil {
		c.t.Fatalf("send %s: %v", b, err)
	}
}

// next returns the next message, keeping track of state; it fails the test
// after timeout.
func (c *tclient) next(timeout time.Duration) *msg {
	c.t.Helper()
	select {
	case m, ok := <-c.in:
		if !ok {
			c.t.Fatalf("connection closed: %v", <-c.errc)
		}
		c.track(m)
		return m
	case <-time.After(timeout):
		c.t.Fatalf("no message within %v (seat %d, phase %s)", timeout, c.seat, c.phase())
	}
	return nil
}

func (c *tclient) track(m *msg) {
	if c.keep {
		c.kept = append(c.kept, m)
	}
	switch m.T {
	case "joined":
		c.code, c.seat, c.token = m.Code, m.Seat, m.Token
		c.resync = true
	case "update":
		c.resync = false
		if m.ev != nil && m.Seq <= c.seq {
			c.t.Errorf("seq went from %d to %d", c.seq, m.Seq)
		}
		if m.Seq < c.seq {
			c.t.Errorf("resync seq went back from %d to %d", c.seq, m.Seq)
		}
		c.seq = m.Seq
		c.s = m.state
		if e := m.evType(); e != "" {
			c.events = append(c.events, e)
		}
	case "tip":
		c.tips++
	case "chat":
		var cm chatMsg
		json.Unmarshal(m.Msg, &cm)
		c.chats = append(c.chats, cm)
	}
}

func (c *tclient) phase() string {
	if c.s == nil {
		return ""
	}
	return c.s.Phase
}

// until reads messages until pred holds and returns that message.
func (c *tclient) until(timeout time.Duration, what string, pred func(*msg) bool) *msg {
	c.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			c.t.Fatalf("timeout waiting for %s (seat %d, phase %s)", what, c.seat, c.phase())
		}
		select {
		case m, ok := <-c.in:
			if !ok {
				c.t.Fatalf("connection closed while waiting for %s: %v", what, <-c.errc)
			}
			c.track(m)
			if pred(m) {
				return m
			}
		case <-time.After(left):
			c.t.Fatalf("timeout waiting for %s (seat %d, phase %s)", what, c.seat, c.phase())
		}
	}
}

func (c *tclient) waitType(t string) *msg {
	c.t.Helper()
	return c.until(5*time.Second, "message "+t, func(m *msg) bool { return m.T == t })
}

func (c *tclient) waitError(code string) *msg {
	c.t.Helper()
	m := c.until(5*time.Second, "error "+code, func(m *msg) bool { return m.T == "error" })
	if m.Code != code {
		c.t.Fatalf("error code %q (%s), want %q", m.Code, m.errMsg(), code)
	}
	return m
}

func (c *tclient) waitEvent(ev string) *msg {
	c.t.Helper()
	return c.until(5*time.Second, "event "+ev, func(m *msg) bool { return m.T == "update" && m.evType() == ev })
}

// waitChat waits for the system line text, unless it came already.
func (c *tclient) waitChat(text string) {
	c.t.Helper()
	line := func(m chatMsg) bool { return m.Sys && m.Text == text }
	if slices.ContainsFunc(c.chats, line) {
		return
	}
	c.until(5*time.Second, "chat line "+text, func(m *msg) bool { return m.T == "chat" && line(c.chats[len(c.chats)-1]) })
}

func (c *tclient) waitState(what string, pred func(*state) bool) *state {
	c.t.Helper()
	if c.s != nil && pred(c.s) {
		return c.s
	}
	c.until(10*time.Second, what, func(m *msg) bool { return m.T == "update" && pred(m.state) })
	return c.s
}

// create makes a room and waits for the first state.
func (c *tclient) create(name string, opts map[string]any, training, start bool) {
	c.t.Helper()
	c.send(map[string]any{"t": "create", "name": name, "opts": opts, "training": training, "start": start})
	c.waitType("joined")
	c.waitType("chatlog")
	c.waitType("update")
}

// join enters a room and waits for joined, the chat log and a state.
func (c *tclient) join(code, name, token string) {
	c.t.Helper()
	c.send(map[string]any{"t": "join", "code": code, "name": name, "token": token})
	m := c.until(5*time.Second, "joined", func(m *msg) bool { return m.T == "joined" || m.T == "error" })
	if m.T == "error" {
		c.t.Fatalf("join failed: %s %s", m.Code, m.errMsg())
	}
	c.waitType("chatlog")
	c.waitType("update")
}

// sit moves the client to seat k of the lobby, which must be empty, and
// waits until it is there. A room that waits in its lobby seats everyone
// at random (docs/server.md#seats-and-the-lobby), so a test about who sits
// where puts them there.
func (c *tclient) sit(k int) {
	c.t.Helper()
	c.send(map[string]any{"t": "sit", "seat": k})
	c.waitState(fmt.Sprintf("a move to seat %d", k), func(s *state) bool { return s.You == k })
	c.seat = k
}
