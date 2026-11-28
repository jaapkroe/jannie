package klaverjasserver

import (
	"encoding/json"
	"jannie/platform/server"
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
// a complete trick with roem, for the side that took it, with its window
// (roemWindow, nextAt) and closes when the trick is collected; a trick
// without roem lies the tempo's pause and has no call; a call lets the
// trick go soon, but not before the tempo's pause; roem nobody called is
// not written (state, tricks, result, score sheet) and is in the review of
// that side's people. Under 10 ms.
func TestRoemMelden(t *testing.T) {
	t.Parallel()
	s, ts, _ := newTestServer(t)
	r := heldPlay(t, s, ts, map[string]any{"roem": "eigen", "tempo": "snel", "hands": 4}, false, 0, 1, 2, 3)
	r.opts.Hands = 1
	r.total = make([]int, 2)
	r.startReviews()
	r.handNo = 1
	r.dealt = dealtCards{dealer: 3, hands: game.Shuffle(rand.New(rand.NewPCG(34, 1)))}
	r.deal = r.dealOf(r.dealt)
	r.setPhase(string(r.deal.Phase()))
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
		if r.t.Pending() != stepCollect {
			for k := range game.Seat(4) {
				if r.stateFor(k).CallRoem {
					t.Fatalf("seat %d may call during a trick", k)
				}
			}
			continue
		}
		tr := *r.lastTrick
		roem, team := tr.RoemTotal(), tr.Winner.Team()
		lies := r.t.PauseEnds().Sub(time.Now())
		if want := r.t.Paced(r.trickPause(tr)); lies > want || lies < want-time.Second {
			t.Errorf("trick %d (roem %d) lies %v, want %v", r.deal.TrickCount(), roem, lies, want)
		}
		for k := range game.Seat(4) {
			st := r.stateFor(k)
			if st.CallRoem != (roem > 0 && k.Team() == team) || (st.NextAt != 0) != (roem > 0) {
				t.Errorf("trick %d (roem %d): seat %d may call %v, nextAt %d; the trick went to team %d", r.deal.TrickCount(), roem, k, st.CallRoem, st.NextAt, team)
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
			if err := r.callRoem(tr.Winner); err == nil || err.Error() != "Dat kan nu niet." {
				t.Errorf("a call without roem: %v", err)
			}
			refused++
		case called <= lost:
			window := r.t.PauseEnds()
			if err := r.callRoem(tr.Winner.Partner()); err != nil {
				t.Fatalf("call: %v", err)
			}
			called++
			want[team] += roem
			done := window.Add(-r.t.Paced(roemLead + roemWindow))
			if end := r.t.PauseEnds(); end.After(window) || end.Before(done.Add(r.t.Paced(r.t.Pace().Trick))) {
				t.Errorf("after the call the trick goes at %v, completed at %v, window until %v", end, done, window)
			}
			if st := r.stateFor(0); st.CallRoem || st.NextAt != 0 || !slices.Equal(st.LastTrick.Roem, tr.Roem) || st.HandRoem != want {
				t.Errorf("after the call: %v, %d, %+v, %v", st.CallRoem, st.NextAt, st.LastTrick.Roem, st.HandRoem)
			}
			if err := r.callRoem(tr.Winner); err != nil {
				t.Errorf("a second call: %v", err)
			}
		default:
			lost++
		}
		r.runPending()
		if st := r.stateFor(tr.Winner); st.CallRoem {
			t.Errorf("trick %d: the call stays open after the collect", r.deal.TrickCount())
		}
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
		uncalled += r.reviews[i].uncalled
	}
	if uncalled == 0 {
		t.Error("no review has roem not called")
	}
}

// TestRoemBots: AI players with option iedereen call the roem of their
// own side, and the person (seat 0, who plays at random) calls theirs the
// moment the button shows: every hand of a seeded match of four hands
// scores the roem the engine counts. At scale 0.01 the call has 34 ms, the
// client's answer about a millisecond. About 1.5 s.
func TestRoemBots(t *testing.T) {
	t.Parallel()
	s, ts, _ := newTestServer(t, scaled(0.01))
	h := dial(t, ts)
	h.create("Piet", map[string]any{"hands": 4, "seed": 34, "roem": "iedereen"}, false, true)
	called := map[int]bool{}
	for h.phase() != phaseGameOver {
		h.next(30 * time.Second)
		switch st := h.s; {
		case st == nil:
		case st.CallRoem && !called[st.HandNo*100+st.TricksWon[0]+st.TricksWon[1]]:
			called[st.HandNo*100+st.TricksWon[0]+st.TricksWon[1]] = true
			h.send(map[string]any{"t": "roem"})
		case st.Phase == phaseHandEnd:
			h.send(map[string]any{"t": "ready"})
		case h.myTurn():
			h.actRandom(rand.New(rand.NewPCG(1, 1)))
		}
	}
	s.run(t, h.code, func(r *play) {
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
		o := defaultRoomOpts()
		if err := o.Set(map[string]json.RawMessage{"roem": json.RawMessage(`"` + v + `"`)}, false); err != nil || o.Roem != want {
			t.Errorf("%s: %v", v, err)
		}
	}
	if b, _ := json.Marshal(defaultRoomOpts().flat(server.TableOpts{Players: 4})); strings.Contains(string(b), "roem") {
		t.Errorf("automatisch on the wire: %s", b)
	}
	if err := defaultRoomOpts().Set(map[string]json.RawMessage{"roem": json.RawMessage(`"ja"`)}, false); err == nil || err.Error() != "Onbekende keuze voor roem." {
		t.Errorf("roem ja: %v", err)
	}
	o := defaultRoomOpts()
	(&klaverjasGame{}).Open(server.Msg{T: "create", Raw: json.RawMessage(`{"training":true,"opts":{"roem":"eigen"}}`)}, o)
	if o.Roem != roemAuto {
		t.Errorf("training with roem %q", o.Roem)
	}
	var old Options
	if json.Unmarshal([]byte(`{"players":4,"hands":16}`), &old) != nil || old.meldRoem() {
		t.Errorf("an old log line's options call roem: %+v", old)
	}
}

// TestRoemBotCaller: an AI player calls a trick's roem only for a side
// without a person playing, a person away with a substitute counting as a
// bot and a seat its player left as nobody, the winner first; a side with
// a person calls its own. Under 1 ms.
func TestRoemBotCaller(t *testing.T) {
	t.Parallel()
	side := func(i game.Seat) int { return i.Team() }
	for _, tc := range []struct {
		winner, want game.Seat
		away, left   bool
	}{{2, game.NoSeat, false, false}, {0, game.NoSeat, false, false}, {1, 1, false, false}, {3, 3, false, false},
		{2, 2, true, false}, {0, 0, true, false}, {2, 2, false, true}, {0, 2, false, true}} {
		// Seat 0 is a person, here or away, or a seat its player left;
		// the others are bots.
		who := func(i game.Seat) (human, bot bool) {
			if i != 0 {
				return false, true
			}
			return !tc.left, tc.away
		}
		if got := callerOf(tc.winner, 4, side, who); got != tc.want {
			t.Errorf("trick of seat %d, person away %v, left %v: caller %d, want %d", tc.winner, tc.away, tc.left, got, tc.want)
		}
	}
}
