package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"jannie/platform/words"
)

func TestHealth(t *testing.T) {
	t.Parallel()
	_, ts := newTestServer(t, func(s *Server) { s.cfg.Version = "abc123" })
	c := dial(t, ts)
	c.create("Piet", nil, false, false)
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var h map[string]any
	if err := json.Unmarshal(body, &h); err != nil {
		t.Fatalf("health %s: %v", body, err)
	}
	if h["ok"] != true || h["version"] != "abc123" || h["rooms"] != 1.0 || h["players"] != 1.0 || h["playing"] != 0.0 || len(h) != 5 {
		t.Errorf("health %s", body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("content type %q", ct)
	}
	resp, err = http.Post(ts.URL+"/api/health", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST health: %d", resp.StatusCode)
	}
}

// TestHealthPlaying: /api/health counts the matches in progress with a
// person at the table, the games a restart would end (make playing): not a
// lobby, not a finished match, not a match its only person left.
func TestHealthPlaying(t *testing.T) {
	t.Parallel()
	s, ts := newTestServer(t)
	playing := func() float64 {
		t.Helper()
		resp, err := http.Get(ts.URL + "/api/health")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var h map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
			t.Fatal(err)
		}
		n, _ := h["playing"].(float64)
		return n
	}
	h := dial(t, ts)
	h.create("Host", map[string]any{"hands": 4}, false, false)
	g := dial(t, ts)
	g.create("Gast", nil, false, false)
	if n := playing(); n != 0 {
		t.Errorf("two lobbies: playing %v", n)
	}
	h.send(map[string]any{"t": "start"})
	h.waitEvent("deal")
	waitFor(t, "one match in progress", func() bool { return playing() == 1 })
	gameOverNow(t, s, h.code)
	h.waitEvent("gameOver")
	waitFor(t, "the match over", func() bool { return playing() == 0 })
	h.send(map[string]any{"t": "rematch"})
	h.waitEvent("deal")
	waitFor(t, "the rematch in progress", func() bool { return playing() == 1 })
	h.send(map[string]any{"t": "leave"})
	waitFor(t, "the only person gone from the match", func() bool { return playing() == 0 })
}

// TestPongVersion: a pong names the server's version, so that a page sees
// when another server has taken over (docs/frontend.md#connection).
func TestPongVersion(t *testing.T) {
	t.Parallel()
	s := New(Config{Game: testGame{greets: &atomic.Int64{}}, Version: "abc123", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		s.Shutdown(ctx)
		ts.Close()
	})
	c := dial(t, ts)
	c.send(map[string]any{"t": "ping"})
	if m := c.waitType("pong"); string(m.raw) != `{"t":"pong","v":"abc123"}` {
		t.Errorf("pong %s", m.raw)
	}
}

func TestCleanName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"  Piet  ":                    "Piet",
		"":                            "Speler",
		" \t\n ":                      "Speler",
		"Jan\u0000\u001b[31m Klaas":   "Jan[31m Klaas",
		"Opa Dirk (AI)":               "Opa Dirk",
		"(ai)":                        "Speler",
		"Een heel erg lange naam die": "Een heel erg lange n",
		"Ali‮ba":                      "Aliba",
		"👩‍🏫 Ans":                     "👩‍🏫 Ans",
		"a  \t b":                     "a b",
		"\xff\xfeMarie":               "Marie",

		// No fake "(AI)": not recreated by the cut to 20, not hidden by
		// invisible or look-alike characters, nowhere in the name.
		"Opa Dirk Jansen (AI)X":        "Opa Dirk Jansen X",
		"Opa Dirk (AI)\u200b":          "Opa Dirk",
		"Opa Dirk (AI)\u00ad":          "Opa Dirk",
		"Opa Dirk （ＡＩ）":                "Opa Dirk",
		"Opa Dirk (\u0410\u0406)":      "Opa Dirk", // Cyrillic А and І
		"Opa Dirk (A\u200dI)":          "Opa Dirk",
		"Opa Dirk ( a . i )":           "Opa Dirk",
		"Opa Dirk (Al)":                "Opa Dirk",
		"Opa (AI) Dirk":                "Opa Dirk",
		"((AI)AI)":                     "Speler",
		"Piet\u3164(AI)":               "Piet",
		"Ali (Alice)":                  "Ali (Alice)",
		"AI Bram":                      "AI Bram",
		"Opa Dirk\U000E0041\U000E0049": "Opa Dirk",

		// Invisible names become Speler.
		"\u200b\u200b":             "Speler",
		"\u200d":                   "Speler",
		"\ufeff":                   "Speler",
		"\u3164":                   "Speler",
		"\u2800":                   "Speler",
		"\U000E0041":               "Speler",
		"\u0301\u0301":             "Speler",
		"\u115f\u1160 \uffa0":      "Speler",
		"\u2065\ufff0\ufdd0\uffff": "Speler",

		// Marks: at most three on a letter; real text keeps them.
		"H" + strings.Repeat("\u0301", 199): "H\u0301\u0301\u0301",
		"Zoe\u0308":                         "Zoe\u0308",
		"Nguyê\u0303n":                      "Nguyê\u0303n",

		// Joiners stay between visible characters only.
		"🏳️‍🌈 Kim":         "🏳️‍🌈 Kim",
		"👨‍👩‍👧 Fam":        "👨‍👩‍👧 Fam",
		"1️⃣ Eva":          "1️⃣ Eva",
		"Ans\u200d":        "Ans",
		"\u200dAns":        "Ans",
		"An\u200d\u200ds":  "An\u200ds",
		"An\u200d s":       "An s",
		"می\u200cخواهم":    "می\u200cخواهم",
		"Kees\u202e\u2066": "Kees",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
	// The cut to 20 characters keeps whole characters and no joiner at the end.
	long := strings.Repeat("a", 19) + "👩‍🏫"
	if got := cleanName(long); got != strings.Repeat("a", 19)+"👩" {
		t.Errorf("cleanName(%q) = %q", long, got)
	}
}

// TestFoldAI: every character the "(AI)" check read as an A or an I
// before it shared words's fold still reads so, and accented letters and
// the letters of the mathematical and enclosed alphabets now do too.
// Under a millisecond.
func TestFoldAI(t *testing.T) {
	t.Parallel()
	for want, rs := range map[rune]string{
		'A': "Aa\uFF21\uFF41\u0391\u0410\u0430\u1D00\u1D2C\u2090",
		'I': "Iil|\uFF29\uFF49\uFF4C\uFF5C\u0399\u03B9\u0406\u0456\u04C0\u04CF\u01C0\u0131\u026A\u2160\u2170\u1D35\u2071\u2223",
	} {
		for _, r := range rs {
			if got := foldAI(r); got != want {
				t.Errorf("foldAI(%q) = %q, want %q", r, got, want)
			}
		}
	}
	for _, r := range "LＬʟ1!4" {
		if got := foldAI(r); got != 'x' {
			t.Errorf("foldAI(%q) = %q, want 'x'", r, got)
		}
	}
	for in, want := range map[string]string{
		"Opa Dirk (ÁÍ)":  "Opa Dirk",
		"Opa Dirk (Äl)":  "Opa Dirk",
		"Opa Dirk (𝐀𝐈)":  "Opa Dirk",
		"Opa Dirk (ⓐⓘ)":  "Opa Dirk",
		"Opa Dirk (AL)":  "Opa Dirk (AL)",
		"Opa Dirk (Ali)": "Opa Dirk (Ali)",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanChat(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"  hallo\n\tdaar  ":                 "hallo daar",
		"\u200b\u200b\u200b":                "",
		"\u3164":                            "",
		"\u2800 \u2800":                     "",
		"\u0301\u0301":                      "",
		"hoi 👋\u200d":                       "hoi 👋",
		"gg\U000E0067\U000E0062":            "gg",
		"(AI) mag in de chat":               "(AI) mag in de chat",
		"H" + strings.Repeat("\u0300", 199): "H\u0300\u0300\u0300",
	} {
		if got := cleanChat(in); got != want {
			t.Errorf("cleanChat(%q) = %q, want %q", in, got, want)
		}
	}
	if got := cleanChat(strings.Repeat("ab ", 100)); utf8.RuneCountInString(got) != 200 || strings.HasSuffix(got, " ") {
		t.Errorf("long line: %d characters %q", utf8.RuneCountInString(got), got[len(got)-4:])
	}
}

// TestBotChatNoRepeats: a bot does not say one of its latest lines for an
// event again (numbers aside), and stays silent rather than repeat itself.
func TestBotChatNoRepeats(t *testing.T) {
	t.Parallel()
	s, _ := newTestServer(t, func(s *Server) { s.scale = 1 })
	r := newRoom(s, "ECHO")
	t.Cleanup(r.stop) // lines are posted to a room loop that does not run
	r.seats[1] = r.newBot(fakePersonas[1])
	var said []string
	for k := range 300 {
		st := &r.seats[1]
		st.lastChat = time.Now().Add(-time.Minute)
		r.trickNo++
		if r.botSay(1, ChatEvent{Kind: "roem", Mine: true, Points: 20 + 30*(k%2)}, 0) {
			lines := st.said["roem"]
			said = append(said, lines[len(lines)-1])
		}
	}
	if len(said) < 250 {
		t.Errorf("the bot spoke %d times out of 300 with lines left to say", len(said))
	}
	for k := range said {
		for back := 1; back <= botChatMemory && back <= k; back++ {
			if said[k] == said[k-back] {
				t.Fatalf("line %d %q repeats line %d", k, said[k], k-back)
			}
		}
	}
	if !slices.Contains(said, "# roem. Niet slecht.") {
		t.Errorf("numbers not folded: %q", said[:8])
	}
	// A new persona on the seat starts afresh.
	r.seats[1] = r.newBot(fakePersonas[2])
	if r.seats[1].said != nil {
		t.Errorf("new bot remembers %v", r.seats[1].said)
	}
	// With only lines said lately to choose from (the fake has one answer
	// to "hoi"), the bot keeps quiet.
	hoi := ChatEvent{Kind: "reply", Text: "hoi"}
	if !r.botSay(1, hoi, 0) {
		t.Fatal("no answer to hoi")
	}
	r.seats[1].lastChat = time.Now().Add(-time.Minute)
	r.trickNo++
	if r.botSay(1, hoi, 0) {
		t.Error("the bot repeated itself instead of keeping quiet")
	}
}

// TestHostStaysWhileNobodyConnected: when the host's grace is up while
// nobody else is connected, the role stays. Here Anna (host) dropped
// first, Bert 20 s later; at Anna's 30 s Bert does not get it, so Anna,
// back first, can start.
func TestHostStaysWhileNobodyConnected(t *testing.T) {
	t.Parallel()
	s, _ := newTestServer(t, func(s *Server) { s.scale = 1 })
	r := newRoom(s, "HOST")
	a, b := newClient(s, nil, "10.0.0.1", ""), newClient(s, nil, "10.0.0.2", "")
	r.seats[0], r.seats[1] = r.newHuman("Anna", ""), r.newHuman("Bert", "")
	r.setClient(0, a)
	r.setClient(1, b)
	r.host = 0
	r.setClient(0, nil)
	r.setClient(1, nil)
	r.seats[0].leftAt = time.Now().Add(-31 * time.Second)
	r.seats[1].leftAt = time.Now().Add(-11 * time.Second)
	r.checkHost() // Anna's grace timer
	if r.host != 0 {
		t.Errorf("with nobody connected the role went to %s", r.seats[r.host].name)
	}
	r.setClient(0, a)
	r.checkHost()
	if !r.lobbyHost(a, 0) {
		t.Errorf("Anna, back first, is no host")
	}
}

func TestBotChatLimits(t *testing.T) {
	t.Parallel()
	s, _ := newTestServer(t, func(s *Server) { s.scale = 1 })
	r := newRoom(s, "CHAT")
	r.seats[1] = r.newBot(fakePersonas[1])
	if !r.botSay(1, ChatEvent{Kind: "greet"}, 0) {
		t.Fatal("bot did not greet")
	}
	if r.botSay(1, ChatEvent{Kind: "greet"}, 0) {
		t.Error("second line in the same trick")
	}
	r.trickNo++
	if r.botSay(1, ChatEvent{Kind: "greet"}, 0) {
		t.Error("second line within 8 s")
	}
	r.seats[1].lastChat = time.Now().Add(-9 * time.Second)
	if !r.botSay(1, ChatEvent{Kind: "greet"}, 0) {
		t.Error("no line after 9 s in a new trick")
	}
	r.trickNo++
	r.seats[1].lastChat = time.Now().Add(-9 * time.Second)
	if r.botSay(1, ChatEvent{Kind: "trump"}, 0) {
		t.Error("the fake AI has nothing to say about trump")
	}
	// A quiet bot (Chattiness 0.2) waits 40 s.
	r.seats[3] = r.newBot(fakePersonas[3])
	r.seats[3].lastChat = time.Now().Add(-20 * time.Second)
	if r.botSay(3, ChatEvent{Kind: "greet"}, 0) {
		t.Error("quiet bot spoke after 20 s")
	}
	if r.botSay(0, ChatEvent{Kind: "greet"}, 0) {
		t.Error("an empty seat spoke")
	}
}

// TestSeatsNL: the number of seats of a full table in Dutch words.
func TestSeatsNL(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{1: "1", 2: "twee", 4: "vier", 5: "vijf", 6: "zes", 8: "acht", 9: "9"} {
		if got := seatsNL(n); got != want {
			t.Errorf("seatsNL(%d) = %q, want %q", n, got, want)
		}
	}
}

// TestNameRefused: a name with a word of platform/words's list gets naam,
// "Kies een andere naam.", at create, where no room is made, and at join,
// a full table's included: it reaches no chat line and no refused notice,
// and counts as no failed join. A seat token brings its player back
// whatever name comes with it. About 0.1 s.
func TestNameRefused(t *testing.T) {
	t.Parallel()
	s, ts := newTestServer(t, func(s *Server) { s.joinFailMax = 2 })
	c := dial(t, ts)
	c.send(map[string]any{"t": "create", "name": "Kees K4NKER", "opts": map[string]any{"players": 2}})
	if m := c.waitError(errName); m.errMsg() != msgName {
		t.Errorf("create refused with %q", m.errMsg())
	}
	s.mu.Lock()
	rooms := len(s.rooms)
	s.mu.Unlock()
	if rooms != 0 {
		t.Errorf("%d rooms after a refused create", rooms)
	}

	h := dial(t, ts)
	h.create("Host", map[string]any{"players": 2}, false, false)
	const ip = "192.0.2.41"
	x := dialIP(t, ts, ip)
	for _, name := range []string{"k.u.t", "Dikke Lul", "tering"} { // more than joinFailMax
		x.send(map[string]any{"t": "join", "code": h.code, "name": name})
		x.waitError(errName)
	}
	g := dialIP(t, ts, ip) // not blocked
	g.join(h.code, "Gast", "")
	h.waitChat("Gast schuift aan.")
	x.send(map[string]any{"t": "join", "code": h.code, "name": "fuck"})
	x.waitError(errName) // not vol
	s.mu.Lock()
	fails := s.joins[ip]
	s.mu.Unlock()
	if fails != nil {
		t.Errorf("%d failed joins counted", len(fails.fails))
	}
	// The first notice of the full table is the next joiner's.
	y := dial(t, ts)
	y.send(map[string]any{"t": "join", "code": h.code, "name": "Yara"})
	y.waitError(errFull)
	if m := h.waitType("refused"); m.Name != "Yara" {
		t.Errorf("refused notice for %q", m.Name)
	}
	h.waitChat("Yara wilde aanschuiven, maar de tafel is vol.")

	g.conn.CloseNow()
	g2 := dialIP(t, ts, ip)
	g2.join(h.code, "kut", g.token)
	if g2.seat != g.seat || g2.s.Players[g.seat].Name != "Gast" {
		t.Errorf("back at seat %d as %q, want %d as Gast", g2.seat, g2.s.Players[g2.seat].Name, g.seat)
	}
	for _, m := range h.chats {
		if words.Offensive(m.Text) {
			t.Errorf("chat line %q", m.Text)
		}
	}
}

// TestRefusedJoin: a join turned away from a full lobby tells the joiner
// what to ask for, and the host (a system line for the table, a refused
// message for the host only), at most once per refusedGap per room. Back
// in the lobby with every seat taken, nobody is invited to join.
func TestRefusedJoin(t *testing.T) {
	t.Parallel()
	s, ts := newTestServer(t, func(s *Server) { s.scale = 0.01 })
	h := dial(t, ts)
	h.create("Host", map[string]any{"players": 2, "hands": 4}, false, false)
	g := dial(t, ts)
	g.join(h.code, "Gast", "")
	h.waitEvent("join")
	r := roomOf(t, s, h.code)

	y := dial(t, ts)
	y.send(map[string]any{"t": "join", "code": h.code, "name": "Yara"})
	if m := y.waitError(errFull); !strings.Contains(m.errMsg(), "bij Spelers een plaats bij te zetten") {
		t.Errorf("refusal text %q", m.errMsg())
	}
	if m := h.waitType("refused"); m.Name != "Yara" {
		t.Errorf("refused notice for %q", m.Name)
	}
	line := "Yara wilde aanschuiven, maar de tafel is vol."
	g.until(5*time.Second, "refusal line", func(m *msg) bool {
		return m.T == "chat" && slices.ContainsFunc(g.chats, func(c chatMsg) bool { return c.Sys && c.Text == line })
	})
	if !slices.ContainsFunc(h.chats, func(c chatMsg) bool { return c.Sys && c.Text == line }) {
		t.Errorf("host has no refusal line: %+v", h.chats)
	}

	// Within the gap: refused again, but nobody is told.
	call(r, func() { r.refusedAt = time.Now() })
	y.send(map[string]any{"t": "join", "code": h.code, "name": "Zeno"})
	y.waitError(errFull)
	call(r, func() {}) // the join is handled: a notice would be queued before the pong
	h.send(map[string]any{"t": "ping"})
	h.until(5*time.Second, "pong", func(m *msg) bool {
		if m.T == "refused" {
			t.Errorf("second notice within the gap: %q", m.Name)
		}
		return m.T == "pong"
	})

	// A free seat taken by a bot: the host can remove it.
	h.send(map[string]any{"t": "opts", "opts": map[string]any{"players": 3}})
	h.waitState("three seats, seat 2 free", func(s *state) bool { return s.Opts.Players == 3 && s.Players[2] == nil })
	h.send(map[string]any{"t": "bot", "seat": 2, "id": ""})
	h.waitState("bot at 2", func(s *state) bool { return s.Players[2] != nil && s.Players[2].Bot })
	call(r, func() { r.refusedAt = time.Time{} })
	y.send(map[string]any{"t": "join", "code": h.code, "name": "Yara"})
	if m := y.waitError(errFull); !strings.Contains(m.errMsg(), "AI-speler weg te halen") {
		t.Errorf("refusal text with every seat taken: %q", m.errMsg())
	}
	h.waitType("refused")

	// Game over and back to the lobby with both seats taken: no invitation.
	h.send(map[string]any{"t": "opts", "opts": map[string]any{"players": 2}})
	h.waitState("two seats", func(s *state) bool { return s.Opts.Players == 2 })
	h.send(map[string]any{"t": "start"})
	h.waitEvent("deal")
	gameOverNow(t, s, h.code)
	h.waitEvent("gameOver")
	h.send(map[string]any{"t": "lobby"})
	h.waitState("lobby", func(s *state) bool { return s.Phase == phaseLobby }) // the line comes first
	if !slices.ContainsFunc(h.chats, func(c chatMsg) bool { return c.Sys && c.Text == "Host zet de tafel opnieuw klaar." }) {
		t.Errorf("lobby line with a full table: %+v", h.chats)
	}
}

// TestBotDecidesOncePerTurn: however often drive runs, a bot decides each
// turn once (a strong bot's search costs real CPU time).
func TestBotDecidesOncePerTurn(t *testing.T) {
	t.Parallel()
	ai := newCountGame(true)
	s, _ := newTestServerGame(t, ai.game())
	r := newRoom(s, "ONCE")
	r.alwaysOn = true
	r.x.opts.(*testOpts).Hands = 4
	s.mu.Lock()
	s.rooms[r.code] = r
	s.mu.Unlock()
	go r.loop()
	t.Cleanup(func() { call(r, func() { r.close("test") }) })
	call(r, func() {
		r.fillSeats()
		r.startMatch()
	})
	// The first decision is under way (the gate holds it); driving again
	// and again must start no second one. (Those would queue on the brain's
	// lock and show up as turns decided twice below.)
	waitFor(t, "first decision", func() bool { n, _ := ai.decisions(); return n == 1 })
	for range 50 {
		call(r, r.drive)
	}
	close(ai.gate)

	// The bots play the match while something drives the room all the time.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
				r.post(r.drive)
			}
		}
	}()
	deadline := time.Now().Add(60 * time.Second)
	for {
		var phase string
		call(r, func() { phase = r.phase })
		if phase == phaseGameOver {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the match did not finish (phase %s)", phase)
		}
		time.Sleep(5 * time.Millisecond)
	}
	n, twice := ai.decisions()
	if len(twice) > 0 {
		t.Errorf("turns decided more than once: %v", twice)
	}
	if n < 4*3 {
		t.Errorf("%d decisions in 4 hands", n)
	}
}

// TestRematchByNewHost: a non-host's rematch hands the role over first when
// the host has been gone longer than the grace period.
func TestRematchByNewHost(t *testing.T) {
	t.Parallel()
	s, ts := newTestServer(t, func(s *Server) { s.scale = 0.01 })
	h := dial(t, ts)
	h.create("Host", map[string]any{"hands": 4}, false, false)
	g := dial(t, ts)
	g.join(h.code, "Gast", "")
	h.send(map[string]any{"t": "start"})
	h.waitEvent("deal")
	r := roomOf(t, s, h.code)
	h.conn.CloseNow()
	g.waitEvent("away")
	call(r, func() {
		// The grace period is over, but nothing checked the host since.
		r.seats[h.seat].leftAt = time.Now().Add(-time.Hour)
		r.pending = stepNone
		r.x.p.(*testPlay).over()
		r.drive()
	})
	g.waitEvent("gameOver")
	g.send(map[string]any{"t": "rematch"})
	s2 := g.waitState("rematch", func(s *state) bool { return s.Phase != phaseGameOver })
	if s2.Host != g.seat {
		t.Errorf("host %d after the rematch by %d", s2.Host, g.seat)
	}
}
