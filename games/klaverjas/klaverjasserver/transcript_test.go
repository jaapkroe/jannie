package klaverjasserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"jannie/games/klaverjas/game"
	"jannie/games/klaverjas/klaverjasserver"
	"jannie/platform/server"
	"jannie/platform/server/servertest"
)

// The transcript of klaverjas at the table: seeded matches, one person
// with bots at each, every message that person's connection receives, the
// events the bots were asked to chat about and the game log, with what
// varies by run (codes, tokens, clocks, durations) normalised. Two runs of
// the same code write the same file, so a change that must keep what a
// client receives byte for byte (moving klaverjas onto the Game API)
// writes it before and after and compares:
//
//	scripts/go test -run '^TestTranscript$' ./games/klaverjas/klaverjasserver -args -transcript.out=/src/tr-before.txt
//
// What makes it repeat: the room's own generator is seeded (TestSeed) and
// the deals come from the seed option; the fake bots are seeded by the
// room and never say a line (their chat events are listed instead, so the
// time between lines never decides whether one is said); one person plays
// at each table, so nothing waits on a race between people; the person
// acts only on their turn with no lesson on screen, reads every lesson
// step, and asks for the review only once its grades are all in; it is
// gone from the table only where nothing moves without it (on its own
// turn), and returns by name only once the seat may be taken back. The
// grades come in the background, so the review is cut from the updates
// at game over (and the resync that brings it complete is dropped) and
// written once at the end. Tables of more people (the countdown, the
// question about an absent player, leaving) are left to make e2e and the
// browser checks.
var transcriptOut = flag.String("transcript.out", "", "write the transcript of the seeded klaverjas matches to this file")

// trScene is one seeded match: the create message's options and training,
// the time scale (roem melden needs room for its window), whether the
// person also asks the reasoning, chats and opens a second window
// (extras), whether the match starts from the lobby, is played again and
// goes back to the lobby, with the person back by name on another device
// in between (lobby), and whether someone else tries to join (refuse).
type trScene struct {
	name     string
	opts     map[string]any
	training bool
	scale    float64
	extras   bool
	lobby    bool
	refuse   bool
}

var trScenes = []trScene{
	{name: "vier", opts: map[string]any{"players": 4, "hands": 4, "trumpMode": "utrechts", "rules": "amsterdams", "ai": "normaal", "tempo": "normaal", "seed": 4242}, extras: true},
	{name: "gedraaid-iedereen", opts: map[string]any{"players": 4, "hands": 4, "trumpMode": "gedraaid", "rules": "rotterdams", "roem": "iedereen", "ai": "sterk", "tempo": "snel", "seed": 77}, scale: 0.05},
	{name: "eigen-roem", opts: map[string]any{"players": 4, "hands": 4, "roem": "eigen", "tempo": "snel", "seed": 99, "signals": map[string]any{"aas": false}}, scale: 0.05},
	{name: "drie", opts: map[string]any{"players": 3, "hands": 4, "tempo": "normaal", "seed": 333}},
	{name: "twee", opts: map[string]any{"players": 2, "hands": 4, "trumpMode": "gedraaid", "tempo": "normaal", "seed": 222}},
	{name: "les-basis", opts: map[string]any{"lesson": "basis", "tips": true, "open": true, "tempo": "rustig", "seed": 5}, training: true, extras: true, refuse: true},
	{name: "les-roem", opts: map[string]any{"lesson": "roem", "tips": true, "tempo": "rustig", "seed": 6}, training: true},
	{name: "les-seinen", opts: map[string]any{"lesson": "seinen", "tips": false, "ai": "makkelijk", "tempo": "rustig", "seed": 7}, training: true},
	{name: "vrij", opts: map[string]any{"lesson": "", "tips": true, "ai": "makkelijk", "hands": 4, "seed": 8}, training: true},
	{name: "lobby", opts: map[string]any{"players": 4, "hands": 5, "rules": "rotterdams", "tempo": "snel", "seed": 11}, lobby: true},
}

// TestTranscript plays every scene (about 4 s in all, side by side) and,
// with -transcript.out, writes the transcript. Skipped under -short unless
// the file is asked for.
func TestTranscript(t *testing.T) {
	if testing.Short() && *transcriptOut == "" {
		t.Skip("4 s")
	}
	out := make([]string, len(trScenes))
	t.Run("scenes", func(t *testing.T) {
		for k, sc := range trScenes {
			t.Run(sc.name, func(t *testing.T) {
				t.Parallel()
				out[k] = playScene(t, k, sc)
			})
		}
	})
	if *transcriptOut != "" && !t.Failed() {
		if err := os.WriteFile(*transcriptOut, []byte(strings.Join(out, "")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// trState is the part of the state the person's decisions need.
type trState struct {
	Phase     string
	You, Turn int
	HandNo    int
	Hands     int
	Forced    bool
	Turned    *string
	Bid       int
	Bidder    int
	Hand      []string
	Legal     []string
	TricksWon [2]int
	CallRoem  bool
	Hint      *struct {
		Card, Suit *string
		Play       *bool
	}
	Lesson *struct{ N int }
	Review *struct{ Pending bool }
}

// playScene plays sc, scene k, to the end and returns its part of the
// transcript.
func playScene(t *testing.T, k int, sc trScene) string {
	logDir := t.TempDir()
	ai := newScriptAI()
	srv := servertest.Start(t, klaverjasserver.New(ai), func(c *server.Config) { c.GameLog = logDir })
	if sc.scale > 0 {
		srv.TestMode(sc.scale)
	}
	srv.TestSeed(uint64(1000*k + 17))
	rng := rand.New(rand.NewPCG(uint64(k), 3))

	var lines []string
	lastSeq := map[string]int{}
	record := func(label string, m *servertest.Msg) {
		if m.T == "update" {
			if m.Seq == lastSeq[label] && bytes.Contains(m.S, []byte(`"phase":"gameOver"`)) {
				return // the resync that brings the review complete
			}
			lastSeq[label] = m.Seq
		}
		lines = append(lines, label+" "+normalise(m))
	}

	c := srv.Dial()
	label := "c1"
	c.Send(map[string]any{"t": "create", "name": "Ans", "opts": sc.opts, "training": sc.training, "start": !sc.lobby})
	var s trState
	var lastS json.RawMessage
	var code, token string
	wantErr := 0 // errors the scene asks for
	read := func() *servertest.Msg {
		m := c.Next(20 * time.Second)
		record(label, m)
		switch m.T {
		case "joined":
			code, token = m.Code, m.Token
		case "update":
			s, lastS = trState{}, m.S
			if err := json.Unmarshal(m.S, &s); err != nil {
				t.Fatalf("state: %v", err)
			}
		case "error":
			if wantErr--; wantErr < 0 {
				t.Errorf("%s: error %s: %s", sc.name, m.Code, m.ErrMsg())
			}
		}
		return m
	}
	// ask sends v and reads until the answer of type typ.
	ask := func(v any, typ string) {
		c.Send(v)
		for read().T != typ {
		}
	}
	for read().T != "update" {
	}
	if sc.refuse {
		// Someone else with the code: the table turns them away.
		o := srv.Dial()
		o.Send(map[string]any{"t": "join", "code": code, "name": "Bob"})
		lines = append(lines, "c3 "+normalise(o.WaitType("error")))
	}
	if sc.lobby {
		// The lobby: an option refused, one taken, a bot placed and taken
		// away, a move to another seat, then the start.
		wantErr++
		ask(map[string]any{"t": "opts", "opts": map[string]any{"hands": 5}}, "error")
		ask(map[string]any{"t": "opts", "opts": map[string]any{"hands": 4, "trumpMode": "gedraaid"}}, "update")
		ask(map[string]any{"t": "bot", "seat": 2, "id": "truus"}, "update")
		ask(map[string]any{"t": "unbot", "seat": 2}, "update")
		ask(map[string]any{"t": "sit", "seat": 1}, "update")
		c.Send(map[string]any{"t": "start"})
	}

	decisions, ready, readLesson, called, overs := 0, 0, 0, map[int]bool{}, 0
	for {
		m := read()
		switch {
		case m.T == "tip" && s.Lesson == nil:
			c.Send(map[string]any{"t": "tipRead"}) // the last trick of a hand in training goes at once
		case m.T != "update":
		case s.Phase == "gameOver":
			// Grades still out come with a resync; then the review is
			// complete.
			for s.Review != nil && s.Review.Pending {
				read()
			}
			if overs++; sc.lobby && overs == 1 {
				c.Send(map[string]any{"t": "rematch"})
				ready, called = 0, map[int]bool{}
				continue
			}
			review := ""
			if s.Review != nil {
				var full struct{ Review json.RawMessage }
				json.Unmarshal(lastS, &full)
				review = normaliseBytes(full.Review)
			}
			if s.Review != nil {
				for h := 1; h <= s.Hands; h++ {
					ask(map[string]any{"t": "handReview", "hand": h}, "handReview")
				}
				if sc.extras {
					ask(map[string]any{"t": "why", "hand": 1, "trick": 2}, "why")
				}
				ask(map[string]any{"t": "feedback", "hand": 1, "trick": 2, "text": "Mooi spel"}, "saved")
				ask(map[string]any{"t": "feedback", "text": "Zonder hand"}, "saved")
			}
			if sc.lobby {
				ask(map[string]any{"t": "lobby"}, "update")
			}
			srv.Shutdown(context.Background())
			return sceneText(sc.name, review, lines, ai.chatLines(), readLog(t, logDir))
		case s.Lesson != nil:
			if s.Lesson.N != readLesson {
				readLesson = s.Lesson.N
				c.Send(map[string]any{"t": "tipRead", "n": s.Lesson.N})
			}
		case s.Phase == "handEnd":
			if s.HandNo != ready {
				ready = s.HandNo
				c.Send(map[string]any{"t": "ready"})
			}
		case s.CallRoem && !called[s.HandNo*100+s.TricksWon[0]+s.TricksWon[1]]:
			called[s.HandNo*100+s.TricksWon[0]+s.TricksWon[1]] = true
			c.Send(map[string]any{"t": "roem"})
		case s.Turn == s.You && s.Turn >= 0:
			decisions++
			trick := 0
			if s.Phase == "play" {
				trick = s.TricksWon[0] + s.TricksWon[1] + 1
			}
			if sc.extras && decisions%5 == 2 {
				ask(map[string]any{"t": "why", "hand": s.HandNo, "trick": trick}, "why")
			}
			if sc.extras && decisions == 3 {
				c.Send(map[string]any{"t": "chat", "text": "hoi allemaal"})
				for read().T != "chat" {
				}
			}
			if sc.extras && decisions == 12 {
				// A second window takes the seat over: the first gets an
				// error, the second its state and the hand it watched.
				ask(map[string]any{"t": "handReview", "hand": 1}, "handReview")
				old := c
				c = srv.Dial()
				label = "c2"
				c.Send(map[string]any{"t": "join", "code": code, "name": "Ans", "token": token})
				for read().T != "update" {
				}
				for {
					m := old.Next(5 * time.Second)
					lines = append(lines, "c1 "+normalise(m))
					if m.T == "error" {
						break
					}
				}
				old.Close()
			}
			if sc.lobby && decisions == 10 {
				// Gone on their own turn, so nothing moves, and back by
				// name once the seat may be taken back (3 min, scaled).
				c.Close()
				time.Sleep(time.Duration(float64(6*time.Minute) * servertest.Scale))
				c = srv.Dial()
				label = "c2"
				c.Send(map[string]any{"t": "join", "code": code, "name": "Ans"})
				for read().T != "update" {
				}
			}
			c.Send(decide(s, rng))
		}
	}
}

// decide is the person's decision on their turn: the hint half of the
// time when there is one, else a random legal one.
func decide(s trState, rng *rand.Rand) map[string]any {
	if h := s.Hint; h != nil && rng.IntN(2) == 0 {
		switch {
		case h.Card != nil:
			return map[string]any{"t": "play", "card": *h.Card}
		case h.Suit != nil:
			return map[string]any{"t": "trump", "suit": *h.Suit}
		case h.Play != nil:
			return map[string]any{"t": "bid", "play": *h.Play}
		}
	}
	switch s.Phase {
	case "trump":
		for {
			su := game.Suit(rng.IntN(4)).String()
			if !(s.Forced && s.Turned != nil && su == *s.Turned) {
				return map[string]any{"t": "trump", "suit": su}
			}
		}
	case "bid":
		return map[string]any{"t": "bid", "play": rng.IntN(3) == 0}
	case "auction":
		bid := 0
		if rng.IntN(3) == 0 {
			bid = game.MinBid
			if s.Bidder >= 0 {
				bid = s.Bid + game.BidStep
			}
			if bid > game.MaxBid {
				bid = 0
			}
		}
		return map[string]any{"t": "auction", "bid": bid}
	case "discard":
		h := slices.Clone(s.Hand)
		rng.Shuffle(len(h), func(i, j int) { h[i], h[j] = h[j], h[i] })
		return map[string]any{"t": "discard", "cards": h[:2]}
	}
	return map[string]any{"t": "play", "card": s.Legal[rng.IntN(len(s.Legal))]}
}

// sceneText is a scene's part of the transcript.
func sceneText(name, review string, lines, chat, log []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "== %s\n", name)
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
	b.WriteString("-- review\n" + review + "\n-- chat events\n")
	for _, l := range chat {
		b.WriteString(l + "\n")
	}
	b.WriteString("-- game log\n")
	for _, l := range log {
		b.WriteString(l + "\n")
	}
	return b.String()
}

// readLog is the game log of a stopped server, normalised, one record a
// line in the order written.
func readLog(t *testing.T, dir string) []string {
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	sort.Strings(files)
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
			out = append(out, normaliseBytes(l))
		}
	}
	return out
}

// The values that vary by run: room codes, seat tokens and match ids,
// clocks and durations, addresses.
var trVarying = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`"code":"[A-Z]{4}"`), `"code":"ROOM"`},
	{regexp.MustCompile(`"room":"[A-Z]{4}"`), `"room":"ROOM"`},
	{regexp.MustCompile(`"token":"[0-9a-f]{32}"`), `"token":"TOKEN"`},
	{regexp.MustCompile(`"(id|match)":"[0-9a-f]{12}"`), `"$1":"MATCH"`},
	{regexp.MustCompile(`"nextAt":[1-9][0-9]*`), `"nextAt":1`},
	{regexp.MustCompile(`"ts":[0-9]+`), `"ts":0`},
	{regexp.MustCompile(`"at":"[^"]*"`), `"at":"AT"`},
	{regexp.MustCompile(`"ip":"[^"]*"`), `"ip":"IP"`},
	{regexp.MustCompile(`"(median|total|ms)":[0-9]+([,}])`), `"$1":0$2`},
	{regexp.MustCompile(`"slowest":\{"hand":[0-9]+,"trick":[0-9]+`), `"slowest":{"hand":0,"trick":0`},
}

// normaliseBytes replaces what varies by run in a message or record.
func normaliseBytes(b []byte) string {
	s := string(b)
	for _, v := range trVarying {
		s = v.re.ReplaceAllString(s, v.with)
	}
	return s
}

// normalise is a message as the transcript writes it; an update at game
// over without its review, which the grades in the background complete
// at their own pace.
func normalise(m *servertest.Msg) string {
	raw := m.Raw
	if m.T == "update" && bytes.Contains(m.S, []byte(`"phase":"gameOver"`)) {
		raw = cutKey(raw, "review")
	}
	return normaliseBytes(raw)
}

// cutKey replaces the value of every key k in the JSON text b by "CUT",
// keeping the order and bytes of the rest.
func cutKey(b []byte, k string) []byte {
	key := []byte(`"` + k + `":`)
	var out []byte
	for {
		at := bytes.Index(b, key)
		if at < 0 {
			return append(out, b...)
		}
		out = append(out, b[:at+len(key)]...)
		out = append(out, `"CUT"`...)
		dec := json.NewDecoder(bytes.NewReader(b[at+len(key):]))
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return append(out, b[at+len(key):]...)
		}
		b = b[at+len(key)+int(dec.InputOffset()):]
	}
}

// scriptAI is a fake klaverjas AI that repeats: brains seeded by the
// room, hints and grades that follow from the view, and bots that never
// say a line but list every event they were asked about.
type scriptAI struct {
	mu   sync.Mutex
	chat []string
}

func newScriptAI() *scriptAI { return &scriptAI{} }

var scriptPersonas = []server.Persona{
	{ID: "dirk", Name: "Opa Dirk", Emoji: "👴", Color: "#8a5a2b", Bio: "Dirk.", Chattiness: 0.5, Speed: 1},
	{ID: "truus", Name: "Tante Truus", Emoji: "👵", Color: "#c2477a", Bio: "Truus.", Chattiness: 1, Speed: 1},
	{ID: "sjaak", Name: "Sjaak", Emoji: "🎲", Color: "#e07b24", Bio: "Sjaak.", Chattiness: 0.5, Speed: 0.8},
	{ID: "fatima", Name: "Fatima", Emoji: "🧠", Color: "#5b6ee1", Bio: "Fatima.", Chattiness: 0.2, Speed: 0.9},
	{ID: "jannie", Name: "Juf Jannie", Emoji: "👩‍🏫", Color: "#3f9b5a", Bio: "Jannie.", Chattiness: 0.5, Speed: 1.2},
	{ID: "bram", Name: "Bram", Emoji: "🛹", Color: "#9b59b6", Bio: "Bram.", Chattiness: 0.7, Speed: 0.6},
}

func (*scriptAI) Personas() []server.Persona { return slices.Clone(scriptPersonas) }

func (*scriptAI) NewBrain(id, level string, seed uint64) klaverjasserver.Brain {
	return &scriptBrain{rand.New(rand.NewPCG(seed, 11))}
}

// adviceFor is the hint for v: the suit with most cards in the hand that
// may be chosen, play on with the turned boer, and a legal card picked by
// the hand and trick.
func adviceFor(v game.View) klaverjasserver.Advice {
	switch v.Phase {
	case game.PhaseTrump:
		var n [game.NumSuits]int
		for _, c := range v.Hand {
			n[c.Suit]++
		}
		best := game.Suit(game.NumSuits)
		for s := game.Suit(0); s < game.NumSuits; s++ {
			if !(v.Forced && v.Players != 3 && s == v.Turned) && (best == game.NumSuits || n[s] > n[best]) {
				best = s
			}
		}
		return klaverjasserver.Advice{Suit: &best, Text: "Kies " + best.Symbol() + " als troef: je langste kleur."}
	case game.PhaseBid:
		p := slices.Contains(v.Hand, game.Card{Rank: game.Jack, Suit: v.Turned})
		if p {
			return klaverjasserver.Advice{Play: &p, Text: "Spelen: je hebt de boer."}
		}
		return klaverjasserver.Advice{Play: &p, Text: "Passen: geen boer."}
	case game.PhasePlay:
		c := v.Legal[(v.HandNo+len(v.Hand))%len(v.Legal)]
		return klaverjasserver.Advice{Card: &c, Text: "Speel " + game.CardShortNL(c) + ": zo valt het uit."}
	}
	return klaverjasserver.Advice{}
}

func (*scriptAI) Advise(v game.View) klaverjasserver.Advice { return adviceFor(v) }

// Grade: another choice than the hint loses 10 of 20 (a trump suit is a
// fout), the hint's card on a lead gains 12 over the last legal card.
func (*scriptAI) Grade(v game.View, c klaverjasserver.Choice) klaverjasserver.Grade {
	adv := adviceFor(v)
	better := klaverjasserver.Choice{Card: adv.Card, Suit: adv.Suit, Play: adv.Play}
	g := klaverjasserver.Grade{Stake: 20, Options: scriptOptions(v, adv, false), Worlds: 3}
	switch {
	case c.Card != nil && adv.Card != nil && *c.Card != *adv.Card,
		c.Suit != nil && adv.Suit != nil && *c.Suit != *adv.Suit,
		c.Play != nil && adv.Play != nil && *c.Play != *adv.Play:
		g.Lost, g.Better = 10, better
		g.Kind, g.Why, g.Fact, g.More = "verbeterpunt", "Zo valt het beter uit.", "Die kaart is de hoogste.", []string{"Dat gebeurt vaker."}
		g.Line = klaverjasserver.Line{Hand: 6, Trick: -2, Split: true}
		if c.Suit != nil {
			g.Fault = klaverjasserver.Fault{Rule: better, Points: 10}
			g.Kind, g.Why, g.Fact, g.More, g.Line = "fout", "Zo kiest de vuistregel.", "", nil, klaverjasserver.Line{Hand: 6}
		}
	case c.Card != nil && len(v.Current.Cards) == 0:
		g.Gain = 12
		g.Obvious.Card = &v.Legal[len(v.Legal)-1]
		g.Kind, g.Why, g.More, g.Line = "sterk", "Zo valt het beter uit.", []string{"Dat gebeurt vaker."}, klaverjasserver.Line{Hand: 12, Trick: 12, Split: true}
	}
	if c.Play != nil && *c.Play {
		g.Nat = 0.5
	}
	return g
}

func (*scriptAI) HandLuck(v game.View) float64 { return float64(len(v.Hand)%3) - 1 }

func (*scriptAI) Explain(v game.View) klaverjasserver.Explanation {
	adv := adviceFor(v)
	c := klaverjasserver.Choice{Card: adv.Card, Suit: adv.Suit, Play: adv.Play}
	e := klaverjasserver.Explanation{Normaal: c, Sterk: c, Hint: c, HintText: adv.Text, Worlds: 5}
	if v.Phase == game.PhasePlay {
		e.SterkWhy, e.HintWhy, e.Rule = "waarom sterk", "waarom de tip", adv.Text
	}
	e.Options = scriptOptions(v, adv, true)
	return e
}

// scriptOptions values every legal option of v at 0 but the hint's at 10;
// with why a card below it says why.
func scriptOptions(v game.View, adv klaverjasserver.Advice, why bool) []klaverjasserver.Option {
	opt := func(o klaverjasserver.Choice, best bool) klaverjasserver.Option {
		if best {
			return klaverjasserver.Option{Choice: o, Value: 10, Outcome: klaverjasserver.Outcome{Us: 10}, Parts: []float64{6, 2, 2, 0}}
		}
		if o.Card != nil && why {
			return klaverjasserver.Option{Choice: o, SE: 1, Why: "waarom de beste"}
		}
		return klaverjasserver.Option{Choice: o, SE: 1}
	}
	var out []klaverjasserver.Option
	switch v.Phase {
	case game.PhasePlay:
		for k := range v.Legal {
			out = append(out, opt(klaverjasserver.Choice{Card: &v.Legal[k]}, v.Legal[k] == *adv.Card))
		}
	case game.PhaseTrump:
		for s := game.Suit(0); s < game.NumSuits; s++ {
			if !(v.Forced && s == v.Turned) {
				out = append(out, opt(klaverjasserver.Choice{Suit: &s}, s == *adv.Suit))
			}
		}
	case game.PhaseBid:
		yes, no := true, false
		out = []klaverjasserver.Option{opt(klaverjasserver.Choice{Play: &yes}, *adv.Play), opt(klaverjasserver.Choice{Play: &no}, !*adv.Play)}
	}
	return out
}

func (*scriptAI) ExplainTrick(t game.Trick, trump game.Suit, names [4]string) string {
	name := names[t.Winner]
	if r, n := utf8.DecodeRuneInString(name); n > 0 {
		name = string(unicode.ToUpper(r)) + name[n:]
	}
	return fmt.Sprintf("%s wint de slag met %d punten.", name, t.Points)
}

// TrickSignals reads the lead of every trick as kleintje boer, at a table
// that agreed on signals.
func (*scriptAI) TrickSignals(v game.View) []klaverjasserver.Signal {
	if *v.Signals == (game.Signals{}) {
		return nil
	}
	lead := v.Tricks[len(v.Tricks)-1].Cards[0]
	return []klaverjasserver.Signal{{Seat: lead.Seat, Card: lead.Card, Kind: "kleintjeBoer", Means: game.Card{Rank: game.Jack, Suit: v.Trump}}}
}

// SignalChance offers prefer as met de aas seinen on every turn after a
// lead, at a table that agreed on signals.
func (*scriptAI) SignalChance(v game.View, prefer game.Card) (klaverjasserver.Signal, bool) {
	if *v.Signals == (game.Signals{}) || len(v.Current.Cards) == 0 {
		return klaverjasserver.Signal{}, false
	}
	return klaverjasserver.Signal{Seat: v.Seat, Card: prefer, Kind: "aas", Means: game.Card{Rank: game.Ten, Suit: prefer.Suit}}, true
}

// Chat lists the event and says nothing.
func (a *scriptAI) Chat(id string, ev server.ChatEvent, rng *rand.Rand) string {
	a.mu.Lock()
	a.chat = append(a.chat, fmt.Sprintf("%s %+v", id, ev))
	a.mu.Unlock()
	return ""
}

func (a *scriptAI) chatLines() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.chat)
}

// scriptBrain decides at random from the seed the room gave it.
type scriptBrain struct{ rng *rand.Rand }

func (b *scriptBrain) ChooseTrump(v game.View) game.Suit {
	for {
		s := game.Suit(b.rng.IntN(int(game.NumSuits)))
		if !(v.Forced && v.Players != 3 && s == v.Turned) {
			return s
		}
	}
}

func (b *scriptBrain) Bid(v game.View) bool { return b.rng.IntN(3) == 0 }

func (b *scriptBrain) Auction(v game.View) int {
	if bid := v.MinNextBid(); bid <= game.MaxBid && b.rng.IntN(3) == 0 {
		return bid
	}
	return 0
}

func (b *scriptBrain) Discard(v game.View) [2]game.Card {
	k := b.rng.Perm(len(v.Hand))
	return [2]game.Card{v.Hand[k[0]], v.Hand[k[1]]}
}

func (b *scriptBrain) Play(v game.View) game.Card { return v.Legal[b.rng.IntN(len(v.Legal))] }
