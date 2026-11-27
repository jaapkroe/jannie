package server

import (
	"encoding/json"
	"math/bits"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"jannie/games/klaverjas/game"
)

// TestRoemMelden plays one seeded hand of four with option eigen, every
// seat a person without a connection, through room.act: the call opens at
// every complete trick for the side that took it and closes at the next
// card; a call without roem is refused and leaves it open; roem nobody
// called is not written (state, tricks, result, score sheet) and is in the
// review of that side's people; the trick lies tempo rustig's pause. Under
// 10 ms.
func TestRoemMelden(t *testing.T) {
	t.Parallel()
	s, _, _ := newTestServer(t)
	r := newRoom(s, "TEST")
	defer r.stop()
	for i := range 4 {
		r.seats[i] = newHuman("Speler")
	}
	r.opts.Roem, r.opts.Tempo, r.opts.Hands = roemEigen, "snel", 1
	r.total = make([]int, 2)
	r.startReviews()
	r.handNo = 1
	r.dealt = dealtCards{dealer: 3, hands: game.Shuffle(rand.New(rand.NewPCG(34, 1)))}
	r.deal = r.dealOf(r.dealt)
	r.phase = string(r.deal.Phase())
	if r.trickPause() != pacings["rustig"].trick {
		t.Errorf("trick pause %v with roem melden at tempo snel", r.trickPause())
	}
	next := func(i game.Seat, a action) {
		t.Helper()
		if err := r.act(i, a); err != nil {
			t.Fatalf("seat %d: %v", i, err)
		}
	}
	next(0, action{kind: actTrump, suit: r.deal.Hand(0)[0].Suit})
	r.runPending()
	var called, lost, refused int
	var want [2]int // roem written per team
	for r.phase == phasePlay {
		i := r.deal.Turn()
		next(i, action{kind: actPlay, card: r.deal.Legal()[0]})
		if r.pending != stepCollect {
			for k := range game.Seat(4) {
				if r.stateFor(k).CallRoem {
					t.Fatalf("seat %d may call during a trick", k)
				}
			}
			continue
		}
		tr := *r.lastTrick
		roem, team := tr.RoemTotal(), tr.Winner.Team()
		for k := range game.Seat(4) {
			st := r.stateFor(k)
			if st.CallRoem != (k.Team() == team) {
				t.Errorf("trick %d: seat %d may call %v, the trick went to team %d", r.deal.TrickCount(), k, st.CallRoem, team)
			}
			if len(st.LastTrick.Roem) != 0 || len(st.Trick.Roem) != 0 || st.HandRoem != want {
				t.Errorf("trick %d: roem shown before a call: %+v, %+v, %v", r.deal.TrickCount(), st.LastTrick.Roem, st.Trick.Roem, st.HandRoem)
			}
		}
		if err := r.callRoem(tr.Winner.Next()); err == nil || err.Error() != "Dat kan nu niet." {
			t.Errorf("the other team's call: %v", err)
		}
		switch {
		case roem == 0:
			if err := r.callRoem(tr.Winner); err == nil || err.Error() != "In deze slag ligt geen roem." {
				t.Errorf("a call without roem: %v", err)
			}
			refused++
			if !r.stateFor(tr.Winner).CallRoem {
				t.Error("a refused call closed the call")
			}
		case called <= lost:
			if err := r.callRoem(tr.Winner.Partner()); err != nil {
				t.Fatalf("call: %v", err)
			}
			called++
			want[team] += roem
			if st := r.stateFor(0); st.CallRoem || !slices.Equal(st.LastTrick.Roem, tr.Roem) || st.HandRoem != want {
				t.Errorf("after the call: %v, %+v, %v", st.CallRoem, st.LastTrick.Roem, st.HandRoem)
			}
			if err := r.callRoem(tr.Winner); err != nil {
				t.Errorf("a second call: %v", err)
			}
		default:
			lost++
		}
		r.runPending()
	}
	if called == 0 || lost == 0 || refused == 0 {
		t.Fatalf("the seed gives %d called, %d lost, %d without roem: pick another", called, lost, refused)
	}
	row := r.scores[0]
	pit := 0
	if row.Pit {
		pit = game.PitBonus
	}
	if row.Roem[0]+row.Roem[1] != want[0]+want[1]+pit {
		t.Errorf("score row roem %v, written %v", row.Roem, want)
	}
	var shown int
	for _, tr := range r.prev.Tricks {
		shown += tr.RoemTotal()
	}
	if shown != want[0]+want[1] {
		t.Errorf("the hand's tricks show %d roem, written %d", shown, want[0]+want[1])
	}
	auto := r.deal.Result()
	if lostRoem := auto.Roem[0] + auto.Roem[1] - row.Roem[0] - row.Roem[1]; lostRoem <= 0 {
		t.Errorf("no roem lost: automatic %v, written %v", auto.Roem, row.Roem)
	}
	var uncalled int
	for i := range 4 {
		uncalled += r.seats[i].review.uncalled
	}
	if uncalled == 0 {
		t.Error("no review has roem not called")
	}
}

// TestRoemBots: four AI players with option iedereen call all roem, each
// their own side's: every hand of a seeded match of four hands scores the
// roem the engine counts. About 0.5 s.
func TestRoemBots(t *testing.T) {
	t.Parallel()
	s, _, _ := newTestServer(t, quick)
	r := newRoom(s, "TEST")
	r.alwaysOn = true
	r.opts.Hands, r.opts.Seed, r.opts.Roem = 4, 34, roemIedereen
	go r.loop()
	defer call(r, func() { r.close("test") })
	call(r, func() {
		r.fillSeats()
		r.startMatch()
	})
	deadline := time.Now().Add(30 * time.Second)
	for over := false; !over; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the bots did not finish")
		}
		call(r, func() { over = r.phase == phaseGameOver })
	}
	call(r, func() {
		var roem, calls int
		for k, dc := range r.handDealt {
			d := r.dealOf(dc)
			for _, tok := range strings.Fields(r.handActs[k]) {
				seat, a, _ := parseAct(tok)
				applyAct(d, seat, a)
			}
			if all, row := d.Result().Roem, r.scores[k].Roem; all != row {
				t.Errorf("hand %d: roem %v written, %v in its tricks", k+1, row, all)
			}
			roem += d.Result().Roem[0] + d.Result().Roem[1]
			calls += bits.OnesCount16(r.handCalled[k])
		}
		if roem == 0 || calls == 0 {
			t.Errorf("the seed gives %d roem in %d calls: pick another", roem, calls)
		}
	})
}

// TestRoemOption: option roem takes its three values and refuses others;
// automatisch is left out of the options on the wire; a training table
// writes roem automatically; an option left out, as in an old log line, is
// automatisch.
func TestRoemOption(t *testing.T) {
	t.Parallel()
	for v, want := range map[string]string{"automatisch": roemAuto, "iedereen": roemIedereen, "eigen": roemEigen} {
		if p, err := parseOpts(json.RawMessage(`{"roem":"`+v+`"}`), false); err != nil || *p.Roem != want {
			t.Errorf("%s: %v", v, err)
		}
	}
	if b := string(mustJSON(defaultOptions())); strings.Contains(b, "roem") {
		t.Errorf("automatisch on the wire: %s", b)
	}
	if _, err := parseOpts(json.RawMessage(`{"roem":"ja"}`), false); err == nil || err.Error() != "Onbekende keuze voor roem." {
		t.Errorf("roem ja: %v", err)
	}
	s, _, _ := newTestServer(t)
	r := newRoom(s, "TEST")
	defer r.stop()
	r.createKlaverjas(&inMsg{Training: true, Opts: json.RawMessage(`{"roem":"eigen"}`)})
	if r.opts.Roem != roemAuto {
		t.Errorf("training with roem %q", r.opts.Roem)
	}
	var old Options
	if json.Unmarshal([]byte(`{"players":4,"hands":16}`), &old) != nil || old.meldRoem() {
		t.Errorf("an old log line's options call roem: %+v", old)
	}
}

// TestRoemBotCaller: an AI player calls a trick's roem only for a side
// that a bot plays all of, a person away with a substitute counting as a
// bot, the winner first; a side with a person calls its own. Under 1 ms.
func TestRoemBotCaller(t *testing.T) {
	t.Parallel()
	s, _, _ := newTestServer(t)
	r := newRoom(s, "TEST")
	defer r.stop()
	r.seats[0] = newHuman("Piet")
	for i := 1; i < 4; i++ {
		r.seats[i] = r.newBot(fakePersonas[i])
	}
	r.dealt = dealtCards{dealer: 3, hands: game.Shuffle(rand.New(rand.NewPCG(34, 1)))}
	r.deal = r.dealOf(r.dealt)
	for _, tc := range []struct {
		winner, want game.Seat
		away         bool
	}{{2, game.NoSeat, false}, {0, game.NoSeat, false}, {1, 1, false}, {3, 3, false}, {2, 2, true}, {0, 0, true}} {
		r.seats[0].away = tc.away
		r.lastTrick = &game.Trick{Winner: tc.winner}
		if got := r.botCaller(); got != tc.want {
			t.Errorf("trick of seat %d, person away %v: caller %d, want %d", tc.winner, tc.away, got, tc.want)
		}
	}
}

// TestRoemWhy: alone with bots and option eigen, the reasoning of the
// person's card in the last trick is refused while its roem may still be
// called, whether it holds roem or not, and answered after the next card.
// A seeded match of 4 hands with the fake AI; about 0.3 s.
func TestRoemWhy(t *testing.T) {
	t.Parallel()
	_, ts, _ := newTestServer(t)
	c := dial(t, ts)
	c.create("Solo", map[string]any{"hands": 4, "seed": 4242, "roem": "eigen"}, false, true)
	// Our own trick, so our lead: the call stays open until our card.
	lead := func() bool {
		s := c.s
		return s != nil && s.Phase == phasePlay && c.myTurn() && len(s.Trick.Cards) == 0 && s.TricksWon[0]+s.TricksWon[1] > 0
	}
	rng := rand.New(rand.NewPCG(5, 5))
	deadline := time.Now().Add(20 * time.Second)
	for acted, readied := 0, 0; !lead(); {
		if time.Now().After(deadline) {
			t.Fatalf("never our lead after our trick; phase %s", c.phase())
		}
		if c.poll() == nil {
			time.Sleep(time.Millisecond)
			continue
		}
		switch {
		case lead():
		case c.myTurn() && acted < c.seq:
			acted = c.seq
			c.actRandom(rng)
		case c.s.Phase == phaseHandEnd && readied < c.s.HandNo:
			readied = c.s.HandNo
			c.send(map[string]any{"t": "ready"})
		}
	}
	s := c.s
	done := s.TricksWon[0] + s.TricksWon[1]
	if !s.CallRoem {
		t.Fatalf("our lead after trick %d without the call open", done)
	}
	c.send(map[string]any{"t": "why", "hand": s.HandNo, "trick": done})
	if m := c.waitError(errInvalid); m.errMsg() != "Vraag dit na de volgende kaart." {
		t.Errorf("why about the open trick: %q", m.errMsg())
	}
	c.send(map[string]any{"t": "play", "card": s.Legal[0]})
	c.waitState("the next card", func(s *state) bool { return len(s.Trick.Cards) > 0 })
	c.send(map[string]any{"t": "why", "hand": s.HandNo, "trick": done})
	if m := c.until(5*time.Second, "why", func(m *msg) bool { return m.T == "why" || m.T == "error" }); m.T != "why" {
		t.Errorf("why after the next card: %s", m.errMsg())
	}
}
