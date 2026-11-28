package klaverjasserver

import (
	"encoding/json"
	"fmt"
	"jannie/platform/server"
	"slices"
	"strings"
	"testing"
	"time"

	"jannie/games/klaverjas/game"
)

// botSeats lists the seats holding bots.
func botSeats(s *wire) []int {
	var out []int
	for i, p := range s.Players {
		if p != nil && p.Bot {
			out = append(out, i)
		}
	}
	return out
}

func TestCreateDefaults(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t)
	c := dial(t, ts)
	c.create("  Piet\u0007  ", nil, false, false)
	s := c.s
	if s.Phase != phaseLobby || s.You != c.seat || s.Host != c.seat || s.HandNo != 0 || s.Training {
		t.Fatalf("state: phase %s you %d host %d hand %d, joined at seat %d", s.Phase, s.You, s.Host, s.HandNo, c.seat)
	}
	want := defaultRoomOpts().flat(server.TableOpts{Players: 4, AI: "normaal", Tempo: "normaal"}) // tips are training's
	if s.Opts != want {
		t.Errorf("opts %+v, want defaults", s.Opts)
	}
	if len(s.Roster) != len(fakePersonas) || s.Roster[0].ID != "dirk" || s.Roster[0].Bio == "" {
		t.Errorf("roster %+v", s.Roster)
	}
	if p := s.Players[c.seat]; p == nil || p.Name != "Piet" || p.Bot || !p.Connected {
		t.Errorf("creator %+v", p)
	}
	for i := range 4 {
		if i != c.seat && s.Players[i] != nil {
			t.Errorf("seat %d not empty: %+v", i, s.Players[i])
		}
	}
	if len(c.code) != 4 || strings.Trim(c.code, "ABCDEFGHJKLMNPQRSTUVWXYZ") != "" || len(c.token) != 32 {
		t.Errorf("code %q token %q", c.code, c.token)
	}
}

// TestRandomSeats: a room that waits in its lobby seats its creator at a
// random seat and each joiner at a random empty one, until the table is
// full; a room that starts at once and a training table keep their creator
// at seat 0, and so does a room made with a seed, whose cards go with the
// seats. 60 rooms of four: the creator, and the first joiner, get every
// seat at least once (a seat is missed once in four million runs).
func TestRandomSeats(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t)
	var created, joined [4]int
	for range 60 {
		h := dial(t, ts)
		h.create("Host", nil, false, false)
		if h.s.You != h.seat || h.s.Host != h.seat {
			t.Fatalf("joined at seat %d: you %d, host %d", h.seat, h.s.You, h.s.Host)
		}
		created[h.seat]++
		taken := map[int]bool{h.seat: true}
		for k := range 3 {
			g := dial(t, ts)
			g.join(h.code, fmt.Sprint("Gast ", k), "")
			if taken[g.seat] || g.s.Players[g.seat] == nil || g.s.Players[g.seat].Name != fmt.Sprint("Gast ", k) {
				t.Fatalf("guest %d at seat %d, taken %v: %+v", k, g.seat, taken, g.s.Players[g.seat])
			}
			if k == 0 {
				joined[g.seat]++
			}
			taken[g.seat] = true
			g.conn.CloseNow()
		}
		h.conn.CloseNow()
	}
	for i := range 4 {
		if created[i] == 0 || joined[i] == 0 {
			t.Errorf("seat %d: %d creators and %d first joiners in 60 rooms", i, created[i], joined[i])
		}
	}
	for _, training := range []bool{false, true} {
		for range 10 {
			c := dial(t, ts)
			c.create("Solo", nil, training, true)
			if c.seat != 0 || c.s.You != 0 {
				t.Fatalf("training %v, started at once: seat %d, you %d", training, c.seat, c.s.You)
			}
			c.conn.CloseNow()
		}
	}
	c := dial(t, ts)
	c.create("Leerling", nil, true, false)
	if c.seat != 0 {
		t.Errorf("a training table that does not start: seat %d", c.seat)
	}
	for range 10 {
		c := dial(t, ts)
		c.create("Host", map[string]any{"seed": 123}, false, false)
		if c.seat != 0 || c.s.You != 0 {
			t.Fatalf("a lobby made with a seed: seat %d, you %d", c.seat, c.s.You)
		}
		c.conn.CloseNow()
	}
}

// TestPlayersSetsTheTable: the number of players is the number of seats;
// they stay empty in the lobby until someone sits there or the host puts a
// bot there, and bots fill the rest at the start.
func TestPlayersSetsTheTable(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t)
	for _, players := range []int{2, 3, 4} {
		c := dial(t, ts)
		c.create("Host", map[string]any{"players": players}, false, false)
		if len(c.s.Players) != players || len(c.s.Bids) != players || len(botSeats(c.s)) != 0 || c.s.Opts.Players != players {
			t.Errorf("%d players: seats %+v, opts %+v", players, c.s.Players, c.s.Opts)
		}
		c.send(map[string]any{"t": "start"})
		s := c.waitEvent("deal").state
		if got := botSeats(s); len(got) != players-1 || len(s.Total) != game.Scorers(players) {
			t.Errorf("%d players: bots at %v after the start, total %v", players, got, s.Total)
		}
		ids := map[string]bool{}
		for _, i := range botSeats(s) {
			ids[s.Players[i].BotID] = true
		}
		if len(ids) != players-1 {
			t.Errorf("%d players: bots not distinct", players)
		}
	}
	// Training is always four, whatever the options say.
	c := dial(t, ts)
	c.create("Leerling", map[string]any{"players": 2}, true, false)
	if len(c.s.Players) != 4 || c.s.Opts.Players != 4 {
		t.Errorf("training at a table of %d", len(c.s.Players))
	}
}

func TestOptsChangesPlayers(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t)
	h := dial(t, ts)
	h.create("Host", nil, false, false)
	h.sit(0)
	g := dial(t, ts)
	g.join(h.code, "Gast", "")
	h.waitEvent("join")
	// The guest moves to seat 3, the host puts a bot at 2: going to three
	// seats takes seat 3 away, so the guest moves to the first free seat
	// and the bot stays.
	g.sit(3)
	h.send(map[string]any{"t": "bot", "seat": 2, "id": "dirk"})
	h.waitState("bot at 2", func(s *wire) bool { return s.Players[2] != nil })
	h.send(map[string]any{"t": "opts", "opts": map[string]any{"players": 3, "hands": 8, "trumpMode": "gedraaid"}})
	s := h.waitState("three seats", func(s *wire) bool { return s.Opts.Players == 3 })
	if len(s.Players) != 3 || s.Players[1] == nil || s.Players[1].Name != "Gast" || !slices.Equal(botSeats(s), []int{2}) {
		t.Errorf("three seats: %+v %+v %+v", s.Players[0], s.Players[1], s.Players[2])
	}
	if s.Opts.Hands != 8 || s.Opts.TrumpMode != game.Gedraaid {
		t.Errorf("opts %+v", s.Opts)
	}
	if gs := g.waitState("guest moved", func(s *wire) bool { return s.You == 1 }); len(gs.Players) != 3 {
		t.Errorf("guest sees %d seats", len(gs.Players))
	}
	h.send(map[string]any{"t": "bot", "seat": 3, "id": ""})
	h.waitError(errInvalid) // no such seat any more
	// Two seats: the bot makes way, nobody else has to.
	h.send(map[string]any{"t": "opts", "opts": map[string]any{"players": 2}})
	s = h.waitState("two seats", func(s *wire) bool { return s.Opts.Players == 2 })
	if len(s.Players) != 2 || len(botSeats(s)) != 0 || s.Players[1].Name != "Gast" {
		t.Errorf("two seats: %+v %+v", s.Players[0], s.Players[1])
	}
	// A third person makes two seats too few.
	h.send(map[string]any{"t": "opts", "opts": map[string]any{"players": 3}})
	h.waitState("three seats", func(s *wire) bool { return s.Opts.Players == 3 })
	x := dial(t, ts)
	x.join(h.code, "Derde", "")
	h.send(map[string]any{"t": "opts", "opts": map[string]any{"players": 2}})
	if e := h.waitError(errInvalid); e.errMsg() != "Er zitten al 3 mensen aan tafel." {
		t.Errorf("msg %q", e.errMsg())
	}
	// Agreements on signals: the defaults, then an object of which the
	// agreements left out keep their default.
	if s.Opts.Signals != game.DefaultSignals {
		t.Errorf("signals %+v, want the defaults", s.Opts.Signals)
	}
	h.send(map[string]any{"t": "opts", "opts": map[string]any{"signals": map[string]any{"boerOverBoer": true, "hoogLaag": false}}})
	s = h.waitState("signals", func(s *wire) bool { return s.Opts.Signals.BoerOverBoer })
	if want := (game.Signals{Aas: true, KleintjeBoer: true, BoerOverBoer: true}); s.Opts.Signals != want {
		t.Errorf("signals %+v, want %+v", s.Opts.Signals, want)
	}
	for _, bad := range []map[string]any{{"hands": 5}, {"ai": "goddelijk"}, {"tempo": 3}, {"rules": "haags"}, {"players": 1}, {"players": 5}, {"signals": "ja"}, {"signals": map[string]any{"aas": 1}}} {
		h.send(map[string]any{"t": "opts", "opts": bad})
		h.waitError(errInvalid)
	}
	g.send(map[string]any{"t": "opts", "opts": map[string]any{"hands": 4}})
	g.waitError(errNotHost)
}

func TestLobbyCommands(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t)
	h := dial(t, ts)
	h.create("Host", nil, false, false)
	h.sit(0)
	g := dial(t, ts)
	g.join(h.code, "Gast", "")
	g.sit(1)
	h.waitEvent("join")

	for _, m := range []map[string]any{
		{"t": "bot", "seat": 2, "id": ""}, {"t": "unbot", "seat": 2}, {"t": "start"},
	} {
		g.send(m)
		g.waitError(errNotHost)
	}
	h.send(map[string]any{"t": "bot", "seat": 1, "id": "dirk"})
	h.waitError(errInvalid) // a human sits there
	h.send(map[string]any{"t": "bot", "seat": 2, "id": "nobody"})
	h.waitError(errInvalid)
	h.send(map[string]any{"t": "bot", "seat": 2, "id": "dirk"})
	s := h.waitState("dirk at 2", func(s *wire) bool { return s.Players[2] != nil })
	if p := s.Players[2]; p.BotID != "dirk" || p.Name != "Opa Dirk (AI)" || p.Emoji != "👴" || p.Color == "" || !p.Bot {
		t.Errorf("bot %+v", p)
	}
	h.send(map[string]any{"t": "bot", "seat": 3, "id": "dirk"})
	if e := h.waitError(errInvalid); e.errMsg() != "Opa Dirk (AI) zit al aan tafel." {
		t.Errorf("msg %q", e.errMsg())
	}
	h.send(map[string]any{"t": "bot", "seat": 2, "id": ""}) // replace with someone else
	s = h.waitState("replaced", func(s *wire) bool { return s.Players[2] != nil && s.Players[2].BotID != "dirk" })
	h.send(map[string]any{"t": "unbot", "seat": 1})
	h.waitError(errInvalid)
	h.send(map[string]any{"t": "unbot", "seat": 2})
	h.waitState("seat 2 empty", func(s *wire) bool { return s.Players[2] == nil })

	// Humans may move to an empty seat; the host role moves along.
	g.send(map[string]any{"t": "sit", "seat": 2})
	s = g.waitState("guest at 2", func(s *wire) bool { return s.You == 2 })
	if s.Players[1] != nil || s.Players[2].Name != "Gast" {
		t.Errorf("after sit: %+v %+v", s.Players[1], s.Players[2])
	}
	g.send(map[string]any{"t": "sit", "seat": 0})
	g.waitError(errInvalid)
	h.send(map[string]any{"t": "sit", "seat": 3})
	s = h.waitState("host at 3", func(s *wire) bool { return s.You == 3 })
	if s.Host != 3 {
		t.Errorf("host %d after the host moved to 3", s.Host)
	}

	// Start fills both empty seats with distinct bots.
	h.send(map[string]any{"t": "start"})
	s = h.waitEvent("deal").state
	if got := botSeats(s); !slices.Equal(got, []int{0, 1}) || s.Players[0].BotID == s.Players[1].BotID {
		t.Errorf("after start: bots at %v", got)
	}
	h.send(map[string]any{"t": "sit", "seat": 0})
	h.waitError(errStarted)
}

func TestJoinErrors(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t)
	h := dial(t, ts)
	h.create("Host", map[string]any{"players": 2}, false, false)

	x := dial(t, ts)
	x.send(map[string]any{"t": "join", "code": "ZZZZ", "name": "X"})
	x.waitError(errUnknown)
	x.send(map[string]any{"t": "join", "code": "A1", "name": "X"})
	x.waitError(errUnknown)
	x.send(map[string]any{"t": "chat", "text": "hallo"})
	x.waitError(errUnknown)

	g := dial(t, ts)
	g.join(strings.ToLower(h.code), "Gast", "") // codes are case-insensitive
	if g.seat != 1-h.seat {
		t.Errorf("guest at seat %d, want the free seat %d", g.seat, 1-h.seat)
	}
	y := dial(t, ts)
	y.send(map[string]any{"t": "join", "code": h.code, "name": "Y"})
	if e := y.waitError(errFull); !strings.Contains(e.errMsg(), "beide plaatsen zijn bezet") {
		t.Errorf("refusal %q", e.errMsg())
	}

	h.send(map[string]any{"t": "start"})
	h.waitEvent("deal")
	y.send(map[string]any{"t": "join", "code": h.code, "name": "Y"})
	y.waitError(errStarted)
	y.send(map[string]any{"t": "join", "code": h.code, "name": "Y", "token": "verkeerd"})
	y.waitError(errStarted)
}

func TestLeaveAndTakeOver(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t)
	h := dial(t, ts)
	h.create("Host", map[string]any{"hands": 4}, false, false)
	g := dial(t, ts)
	g.join(h.code, "Gast", "")
	h.send(map[string]any{"t": "start"})
	h.waitEvent("deal")

	// The host leaves mid-game: the seat waits with the name, nobody plays
	// it, and the guest becomes host.
	h.send(map[string]any{"t": "leave"})
	m := g.until(5*time.Second, "leave", func(m *msg) bool { return m.T == "update" && m.evType() == "leave" })
	s := m.state
	if p := s.Players[h.seat]; p == nil || p.Bot || !p.Left || p.Connected || p.Name != "Host" {
		t.Fatalf("the host's seat after leave: %+v", p)
	}
	if s.Host != g.seat {
		t.Errorf("host %d, want the guest's seat %d", s.Host, g.seat)
	}
	if !slices.ContainsFunc(g.chats, func(c chatMsg) bool { return c.Sys && c.Text == "Host is vertrokken." }) {
		t.Errorf("no leave line in %+v", g.chats)
	}
	// The old token no longer works, but a newcomer takes over the seat.
	n := dial(t, ts)
	n.join(h.code, "Nieuw", h.token)
	if n.seat != h.seat {
		t.Fatalf("newcomer at seat %d, want the seat %d the host left", n.seat, h.seat)
	}
	if p := n.s.Players[h.seat]; p.Bot || p.Left || p.Name != "Nieuw" {
		t.Errorf("the seat after takeover: %+v", p)
	}
	g.waitEvent("join")
	if !slices.ContainsFunc(g.chats, func(c chatMsg) bool { return c.Sys && c.Text == "Nieuw neemt de plaats van Host over." }) {
		t.Errorf("no takeover line in %+v", g.chats)
	}
	x := dial(t, ts)
	x.send(map[string]any{"t": "join", "code": h.code, "name": "X"})
	x.waitError(errStarted)
}

func TestHostHandover(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t, scaled(0.01))
	h := dial(t, ts)
	h.create("Host", nil, false, false)
	g := dial(t, ts)
	g.join(h.code, "Gast", "")
	h.waitEvent("join")

	// A disconnected host hands over after the grace period (30 s scaled).
	h.conn.CloseNow()
	s := g.waitState("host handover", func(s *wire) bool { return s.Host == g.seat })
	if s.Players[h.seat] == nil || s.Players[h.seat].Connected {
		t.Errorf("old host: %+v", s.Players[h.seat])
	}
	if !slices.ContainsFunc(g.chats, func(c chatMsg) bool { return c.Sys && c.Text == "Gast is nu de host." }) {
		t.Errorf("no host line in %+v", g.chats)
	}
	// The new host leaves the lobby: nobody connected remains but the old
	// host's seat, who becomes host again.
	g.send(map[string]any{"t": "leave"})
	h2 := dial(t, ts)
	h2.join(h.code, "Host", h.token)
	if h2.seat != h.seat {
		t.Errorf("back at seat %d, want %d", h2.seat, h.seat)
	}
	// The leave and the join come over two connections, in either order.
	h2.waitState("host again, the guest gone", func(s *wire) bool { return s.Host == h.seat && s.Players[g.seat] == nil })
	// The last human leaving the lobby removes the room.
	h2.send(map[string]any{"t": "leave"})
	x := dial(t, ts)
	deadline := time.Now().Add(2 * time.Second)
	for {
		x.send(map[string]any{"t": "join", "code": h.code, "name": "X"})
		m := x.until(2*time.Second, "answer", func(m *msg) bool { return m.T == "error" || m.T == "joined" })
		if m.T == "error" && m.Code == errUnknown {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("room still there: %s %s", m.T, m.errMsg())
		}
		x.send(map[string]any{"t": "leave"})
	}
}

// TestHostAfterLeave: the host leaves the lobby while the two others are
// disconnected, so the role goes to Bert, gone a moment. Carl is back
// first: he gets it when Bert's grace is up, with no host command of his
// own (the client shows him none).
func TestHostAfterLeave(t *testing.T) {
	t.Parallel()
	s, ts, _ := newTestServer(t, scaled(0.02)) // grace 600 ms
	a := dial(t, ts)
	a.create("Anna", nil, false, false)
	a.sit(0) // the role goes to the next human by seat: Bert
	b := dial(t, ts)
	b.join(a.code, "Bert", "")
	b.sit(1)
	c := dial(t, ts)
	c.join(a.code, "Carl", "")
	c.sit(2)
	b.conn.CloseNow()
	a.waitSeat("away", b.seat)
	c.conn.CloseNow()
	a.waitSeat("away", c.seat)
	a.send(map[string]any{"t": "leave"})
	var host int
	waitFor(t, "Anna gone", func() bool {
		empty := false
		s.run(t, a.code, func(p *play) {
			sh := p.t.Shared(0)
			empty, host = sh.Players[a.seat] == nil, sh.Host
		})
		return empty
	})
	if host != b.seat {
		t.Fatalf("host %d after Anna left, want Bert's seat %d", host, b.seat)
	}
	c2 := dial(t, ts)
	c2.join(a.code, "Carl", c.token)
	c2.waitState("Carl host", func(s *wire) bool { return s.Host == s.You })
}

func TestChat(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t)
	h := dial(t, ts)
	h.create("Host", nil, false, false)
	g := dial(t, ts)
	g.join(h.code, "Gast", "")

	long := strings.Repeat("é", 250)
	h.send(map[string]any{"t": "chat", "text": "  hallo\n\tdaar‮  "})
	h.send(map[string]any{"t": "chat", "text": "   "}) // ignored
	h.send(map[string]any{"t": "chat", "text": long})
	got := []string{}
	for len(got) < 2 {
		m := g.waitType("chat")
		var cm chatMsg
		json.Unmarshal(m.Msg, &cm)
		if cm.Sys {
			continue
		}
		if cm.Seat != h.seat || cm.Name != "Host" || cm.Bot || cm.TS == 0 {
			t.Errorf("chat %+v", cm)
		}
		got = append(got, cm.Text)
	}
	if got[0] != "hallo daar" || got[1] != strings.Repeat("é", 200) {
		t.Errorf("chat texts %q", got)
	}
	// Burst of 5, then 1 per second: two lines are used, so a quick run of
	// eight more hits the limit.
	for range 8 {
		h.send(map[string]any{"t": "chat", "text": "spam"})
	}
	h.waitError(errLimit)

	// A newcomer gets the log, at most 50 lines.
	n := dial(t, ts)
	n.send(map[string]any{"t": "join", "code": h.code, "name": "Nieuw"})
	n.waitType("joined")
	log := n.waitType("chatlog")
	if len(log.Msgs) == 0 || len(log.Msgs) > 50 {
		t.Errorf("chatlog has %d lines", len(log.Msgs))
	}
}

func TestBotsGreetAndReply(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t)
	c := dial(t, ts)
	c.create("Piet", map[string]any{}, false, true)
	m := c.until(5*time.Second, "bot greeting", func(m *msg) bool {
		if m.T != "chat" {
			return false
		}
		var cm chatMsg
		json.Unmarshal(m.Msg, &cm)
		return cm.Bot
	})
	var cm chatMsg
	json.Unmarshal(m.Msg, &cm)
	if !slices.Contains(fakeGreetings, cm.Text) || !strings.HasSuffix(cm.Name, " (AI)") || cm.Seat < 1 || cm.Sys {
		t.Errorf("greeting %+v", cm)
	}
}
