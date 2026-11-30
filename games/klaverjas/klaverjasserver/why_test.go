package klaverjasserver

import (
	"context"
	"encoding/json"
	"errors"
	"jannie/platform/server"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"jannie/games/klaverjas/game"
)

// TestParseAct: every kind of decision reads back from its token.
func TestParseAct(t *testing.T) {
	t.Parallel()
	card := func(s string) game.Card { return game.MustParseCards(s)[0] }
	for _, tc := range []struct {
		seat game.Seat
		a    action
	}{
		{2, action{kind: actPlay, card: card("AS")}},
		{3, action{kind: actPlay, card: card("TH")}}, // a 10, not a trump choice
		{1, action{kind: actBid, play: true}},
		{3, action{kind: actBid}},
		{0, action{kind: actTrump, suit: game.Hearts}},
		{1, action{kind: actAuction, bid: 90}},
		{2, action{kind: actAuction}},
		{0, action{kind: actDiscard, cards: [2]game.Card{card("JS"), card("7H")}}},
	} {
		tok := actToken(tc.seat, tc.a)
		seat, a, err := parseAct(tok)
		if err != nil || seat != tc.seat || a != tc.a {
			t.Errorf("%q: seat %v, %+v, %v; want seat %v, %+v", tok, seat, a, err, tc.seat, tc.a)
		}
	}
	for _, bad := range []string{"", "0", "4AS", "0tX", "0b2", "0dAS", "0ZZ", "0a9x"} {
		if _, _, err := parseAct(bad); err == nil {
			t.Errorf("%q reads as a decision", bad)
		}
	}
}

// TestWhyAlone plays a match alone with three bots, started at once as
// Snel spelen does. The player asks the reasoning for their own card in
// trick 1 and for their decision now; a seat in the question is ignored,
// so a bot's decision cannot be asked about. They comment on their own
// card; the game log has the comment, about the player's own seat. Open
// cards stay a thing of training. A match of 4 hands with the fake AI;
// about 1 s.
func TestWhyAlone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srv, ts, ai := newTestServer(t, gameLog(dir))
	c := dial(t, ts)
	c.create("Solo", map[string]any{"hands": 4, "seed": 4242, "open": true, "trumpMode": "gedraaid"}, false, true)
	s := c.waitState("the deal", func(s *wire) bool { return s.Phase != phaseLobby })
	if s.Training || len(s.Players) != 4 || s.Opts.Open || s.Hands4 != nil || s.Opts.Seed != 4242 {
		t.Fatalf("training %v, %d players, opts %+v, hands4 %v", s.Training, len(s.Players), s.Opts, s.Hands4)
	}

	// On: until the player's turn to play, after their own card in trick 1.
	drive(t, func() bool { return c.s.Phase == phasePlay && c.myTurn() && len(c.s.Hand) < 8 }, c)
	s = c.s
	var first game.Card
	srv.run(t, c.code, func(r *play) {
		for _, tok := range strings.Fields(r.acts) {
			if seat, a, _ := parseAct(tok); seat == game.Seat(s.You) && a.kind == actPlay {
				first = a.card
				break
			}
		}
	})

	why := func(args map[string]any) whyMsg {
		t.Helper()
		args["t"], args["hand"] = "why", s.HandNo
		c.send(args)
		m := c.until(5*time.Second, "why", func(m *msg) bool { return m.T == "why" || m.T == "error" })
		if m.T == "error" {
			t.Fatalf("why %v: %s", args, m.errMsg())
		}
		var w whyMsg
		if err := json.Unmarshal(m.raw, &w); err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := why(map[string]any{"trick": 1})
	if w.Played == nil || w.Played.Card == nil || *w.Played.Card != first || int(w.Seat) != s.You || w.Trick != 1 || w.Hint.Card == nil || w.Worlds != 1 {
		t.Errorf("why %v, the player's card in trick 1: %+v", first, w)
	}
	now := 9 - len(s.Hand)
	w = why(map[string]any{"trick": now, "seat": (s.You + 1) % 4})
	if w.Played != nil || int(w.Seat) != s.You || w.Trick != now || len(w.Options) != len(s.Legal) || w.Rule == "" ||
		w.SterkWhy != "waarom sterk" || w.HintWhy != "waarom de tip" {
		t.Errorf("why now (trick %d, legal %v), asked with another seat: %+v", now, s.Legal, w)
	}
	for _, o := range w.Options {
		if (o.Value == 10) != (o.Why == "") {
			t.Errorf("why now: option %+v, the reason under the best", o)
		}
	}
	if n := ai.reasoned.Load(); n != 2 {
		t.Errorf("%d explanations, want 2", n)
	}
	c.send(map[string]any{"t": "why", "hand": s.HandNo, "trick": 8})
	c.waitError(errInvalid)
	c.send(map[string]any{"t": "feedback", "text": "Waarom niet hoger?", "hand": s.HandNo, "trick": 1, "seat": (s.You + 1) % 4})
	c.waitType("saved")

	playGame(t, rand.New(rand.NewPCG(31, 32)), 4, c)
	srv.Shutdown(context.Background()) // the game log written out
	files, _ := filepath.Glob(filepath.Join(dir, "games-*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("game log files %v", files)
	}
	recs := readGameLog(t, files[0])
	kinds := map[string]int{}
	for _, r := range recs {
		kinds[r["t"].(string)]++
		if r["t"] == "feedback" {
			var f logFeedback
			remarshal(t, r, &f)
			if f.Seat != s.You || f.By == nil || *f.By != s.You || f.Hand != 1 || f.Trick != 1 {
				t.Errorf("feedback record %+v", f)
			}
		}
	}
	if kinds["match"] != 1 || kinds["feedback"] != 1 {
		t.Errorf("records %v", kinds)
	}
}

// TestWhyRefused: with another person at the table, and at a table of
// three alone with bots, the reasoning is refused; a comment is kept, as
// one about the game (the log keeps no decision of it: TestGameLog), and
// in the lobby it is refused. The engine is never asked. Two short
// matches with the fake AI; under 0.1 s.
func TestWhyRefused(t *testing.T) {
	t.Parallel()
	_, ts, ai := newTestServer(t)
	a := dial(t, ts)
	a.create("Anna", map[string]any{"hands": 4}, false, false)
	a.send(map[string]any{"t": "feedback", "text": "Nog niet begonnen"})
	if e := a.waitError(errInvalid).errMsg(); e != "Een opmerking geef je tijdens of na het spel." {
		t.Errorf("feedback in the lobby: %q", e)
	}
	b := dial(t, ts)
	b.join(a.code, "Bert", "")
	a.send(map[string]any{"t": "start"})
	drive(t, func() bool { return a.s != nil && a.s.Phase == phasePlay && a.s.Turn >= 0 }, a, b)
	refused := func(c *tclient, what string) {
		t.Helper()
		c.send(map[string]any{"t": "why", "hand": c.s.HandNo, "trick": 0})
		c.waitError(errInvalid)
		c.send(map[string]any{"t": "feedback", "text": "Waarom?", "hand": c.s.HandNo, "trick": 0})
		c.waitType("saved")
		if n := ai.reasoned.Load(); n != 0 {
			t.Errorf("%s: %d explanations", what, n)
		}
	}
	refused(a, "with another person")

	c := dial(t, ts)
	c.create("Solo", map[string]any{"hands": 4, "players": 3}, false, true)
	drive(t, func() bool { return c.s.Phase == phasePlay }, c)
	refused(c, "a table of three")
}

// TestWhyAwaited: before the first card, trick 0 is the seat's last
// decision, but on its turn the one awaited now: in gedraaid, voorhand who
// passed and must now choose trump once everyone passed.
func TestWhyAwaited(t *testing.T) {
	t.Parallel()
	s, ts, _ := newTestServer(t)
	r := heldPlay(t, s, ts, nil, false)
	r.opts.TrumpMode = game.Gedraaid
	r.handNo = 1
	r.dealt = dealtCards{dealer: 3, hands: game.Shuffle(rand.New(rand.NewPCG(3, 4))), turned: game.Hearts}
	r.deal = r.dealOf(r.dealt)
	r.setPhase(string(r.deal.Phase()))
	act := func(tok string) {
		t.Helper()
		seat, a, err := parseAct(tok)
		if err == nil {
			err = applyAct(r.deal, seat, a)
		}
		if err != nil {
			t.Fatalf("%s: %v", tok, err)
		}
		r.acts = strings.TrimSpace(r.acts + " " + tok)
		r.setPhase(string(r.deal.Phase()))
	}
	ask := func(want choiceJSON, awaited bool) {
		t.Helper()
		_, done, ok := r.decision(1, 0, 0)
		switch {
		case !ok:
			t.Errorf("after %q: no decision", r.acts)
		case awaited != (done == nil):
			t.Errorf("after %q: done %+v, want awaited %v", r.acts, done, awaited)
		case done != nil && string(mustJSON(choiceOf(*done))) != string(mustJSON(want)):
			t.Errorf("after %q: %s, want %s", r.acts, mustJSON(choiceOf(*done)), mustJSON(want))
		}
	}
	no, clubs := false, game.Clubs
	ask(choiceJSON{}, true) // voorhand's bid
	act("0b0")
	ask(choiceJSON{Play: &no}, false) // the pass, while the others bid
	act("1b0")
	act("2b0")
	act("3b0")
	ask(choiceJSON{}, true) // everyone passed: trump, awaited
	act("0tC")
	ask(choiceJSON{Suit: &clubs}, false)
}

// gateAI is the fake AI whose explanations wait for the gate; it counts
// the most that ran at once.
type gateAI struct {
	fakeAI
	gate          chan struct{}
	mu            sync.Mutex
	running, most int
}

func (a *gateAI) Explain(v game.View) Explanation {
	a.mu.Lock()
	a.running++
	a.most = max(a.most, a.running)
	a.mu.Unlock()
	<-a.gate
	a.mu.Lock()
	a.running--
	a.mu.Unlock()
	return a.fakeAI.Explain(v)
}

// TestWhyOneAtATime: why runs one search at a time over all rooms, as each
// takes every core, and a room that asks again meanwhile gets limiet.
func TestWhyOneAtATime(t *testing.T) {
	t.Parallel()
	ai := &gateAI{gate: make(chan struct{})}
	s, ts := newTestServerWith(t, ai)
	hand, trick := 1, 0
	ask := func(r *play) error { return r.cmdWhy(0, &inMsg{Hand: &hand, Trick: &trick}) }
	var rooms []*play
	for range 2 {
		r := heldPlay(t, s, ts, nil, false)
		r.phase = phaseGameOver
		r.opts.TrumpMode = game.Gedraaid
		r.handDealt = []dealtCards{{dealer: 0, hands: game.Shuffle(rand.New(rand.NewPCG(3, 4))), turned: game.Hearts}}
		r.handActs = []string{"1b0 2b0 3b0 0b1"}
		if err := ask(r); err != nil { // why the player played
			t.Fatal(err)
		}
		rooms = append(rooms, r)
	}
	running := func() int {
		ai.mu.Lock()
		defer ai.mu.Unlock()
		return ai.running
	}
	waitFor(t, "a search", func() bool { return running() > 0 })
	time.Sleep(20 * time.Millisecond) // time for a second one to start, were it let in
	if err := ask(rooms[0]); !errors.Is(err, server.ErrLimited) {
		t.Errorf("a second why in the room: %v", err)
	}
	close(ai.gate)
	waitFor(t, "both explanations", func() bool { return ai.reasoned.Load() == 2 })
	ai.mu.Lock()
	defer ai.mu.Unlock()
	if ai.most != 1 {
		t.Errorf("%d searches at once", ai.most)
	}
}

// TestWhyInTraining: in training the player asks the reasoning of their
// own decision and comments on it while the match runs, as alone with bots
// anywhere.
func TestWhyInTraining(t *testing.T) {
	t.Parallel()
	_, ts, ai := newTestServer(t)
	c := dial(t, ts)
	c.create("Leerling", map[string]any{"hands": 4}, true, true)
	drive(t, func() bool { return c.s.Phase == phasePlay && c.myTurn() && len(c.s.Legal) > 1 }, c)
	trick := 9 - len(c.s.Hand)
	c.send(map[string]any{"t": "why", "hand": c.s.HandNo, "trick": trick})
	m := c.until(5*time.Second, "why", func(m *msg) bool { return m.T == "why" || m.T == "error" })
	var w whyMsg
	if err := json.Unmarshal(m.raw, &w); err != nil || m.T != "why" || w.Trick != trick || w.Played != nil || len(w.Options) != len(c.s.Legal) {
		t.Fatalf("why in training: %s", m.raw)
	}
	if n := ai.reasoned.Load(); n != 1 {
		t.Errorf("%d explanations, want 1", n)
	}
	c.send(map[string]any{"t": "feedback", "text": "Waarom deze?", "hand": c.s.HandNo, "trick": trick})
	c.waitType("saved")
}

// TestMatchViewSignals: the reasoning reads the signals the table plays
// with by now: in the lesson on signals none before Juf Jannie introduced
// them, in the other lessons none at all.
func TestMatchViewSignals(t *testing.T) {
	t.Parallel()
	s, ts, _ := newTestServer(t)
	r := heldPlay(t, s, ts, nil, false)
	r.training, r.opts.Lesson = true, planSeinen
	d := game.NewDeal(0, game.Shuffle(rand.New(rand.NewPCG(1, 2))), game.Utrechts, game.Amsterdams, 0)
	if v := r.matchView(d, 0, 1); *v.Signals != (game.Signals{}) {
		t.Errorf("before the lesson on signals: %+v", *v.Signals)
	}
	r.taught = map[string]int{lessonSignals: 1}
	if v := r.matchView(d, 0, 1); *v.Signals != r.opts.Signals || *v.Signals == (game.Signals{}) {
		t.Errorf("after it: %+v, want %+v", *v.Signals, r.opts.Signals)
	}
	r.opts.Lesson, r.taught = planRoem, nil
	if v := r.matchView(d, 0, 1); *v.Signals != (game.Signals{}) {
		t.Errorf("in the lesson on roem: %+v", *v.Signals)
	}
}

// TestWhyAwaitedInLesson: in a lesson the reasoning of the decision awaited
// is answered, also in its last hand and with tips off, as the reasoning
// sheet asks it then.
func TestWhyAwaitedInLesson(t *testing.T) {
	t.Parallel()
	for _, tips := range []bool{true, false} {
		s, ts, ai := newTestServer(t)
		r := lessonRoomOn(t, s, ts)
		r.opts.Tips, r.opts.Hands, r.handNo = tips, lessonLength, lessonLength
		r.setPhase(phasePlay)
		r.dealt = dealtCards{dealer: 3, hands: game.Shuffle(rand.New(rand.NewPCG(3, 4))), turned: game.Hearts}
		r.deal = r.dealOf(r.dealt)
		r.deal.ChooseTrump(0, game.Hearts)
		r.acts = actToken(0, action{kind: actTrump, suit: game.Hearts})
		hand, trick := lessonLength, 1
		if err := r.cmdWhy(0, &inMsg{Hand: &hand, Trick: &trick}); err != nil {
			t.Errorf("tips %v: why awaited: %v", tips, err)
		}
		waitFor(t, "the reasoning", func() bool { return ai.reasoned.Load() == 1 })
	}
}
