package bot

import (
	"math/rand/v2"
	"sync"

	"jannie/games/klaverjas/game"
)

// Choice is a decision of a player: exactly one of Card, Suit or Play is
// set.
type Choice struct {
	Card *game.Card
	Suit *game.Suit
	Play *bool
}

// Grade is the analysis of one decision for the game-end review, at sterk
// strength and from what the player knew when deciding. It runs the search
// of Advise on the same view, so it agrees with the training hint. Points
// are expected score differences between the teams, as in the hints: the
// player's team's score minus the opponents' at the end of the hand,
// averaged over the sampled deals, nat and pit included.
type Grade struct {
	Stake   float64 // points between the best and the worst option; 0 when there was no choice
	Lost    float64 // points the choice gave up against Better; 0 within the noise of the search
	Gain    float64 // a strong choice: points it gained over Obvious; else 0
	Better  Choice  // the advised option, when Lost > 0
	Obvious Choice  // the rule-based option, when Gain > 0
	Text    string  // the hint for Better (Lost > 0) or for the choice (Gain > 0)
	Nat     float64 // a bid to play: the chance of going nat
	// What the choice and the option it is measured against (Better or
	// Obvious) led to, when Lost or Gain is set: Lost is Other's score
	// difference minus Played's, Gain the other way round.
	Played, Other Outcome
	// A fout, when Fault.Points > 0: the choice lost points and the
	// rule-based option was clearly better than it as well.
	Fault Fault
	// Every option as the search found it, for the replay's analysis: as
	// Explain's options without a card's parts and reason. Worlds is the
	// number of sampled deals per option.
	Options []Option
	Worlds  int
}

// Fault is the rule-based option of a choice that is a fout
// (games/klaverjas/README.md#spelanalyse-on-the-server): the option the policy plays (the
// card of the hint's rule, bestTrumpNormal, the bid threshold), the points
// it brings over the choice, at least faultGain and two paired standard
// errors, its hint by that rule, and what it led to.
type Fault struct {
	Rule   Choice
	Points float64
	Text   string
	Outcome
}

// Outcome is what an option leads to, averaged over the sampled deals: the
// final score of the player's team and of the opponents, and the chance
// that the one or the other plays and goes nat.
type Outcome struct {
	Us, Them       float64
	NatUs, NatThem float64
}

// strongGain is how many points a choice must gain over the rule-based one
// to count as a strong move: the obvious card is no achievement.
const strongGain = 10

// faultGain is how many points the rule-based option must bring over a
// choice that lost points for the choice to be a fout: the rule alone would
// have done clearly better.
const faultGain = 10

// gradeSearch is the search of Advise on one goroutine: the results do not
// depend on the number of workers (see chunks), and the server bounds the
// cores that grading takes by the number of grades it runs at once.
var gradeSearch = func() searchConfig { c := adviseSearch; c.workers = 1; return c }()

// GradeChoice grades choice c of the player of v, whose turn it must be.
// A choice loses points when the hint's option is better by more than the
// hint's tolerance (teachTolerance, or two paired standard errors). It is
// strong when it is the hint's option, the rule-based policy would have
// chosen otherwise, and it gains at least strongGain over that. A choice
// that loses points is a fout when the rule-based option beats it too, by
// faultGain and two paired standard errors. Without a choice (one legal
// card), or should the search fail, the grade is zero.
func GradeChoice(v game.View, c Choice) (g Grade) {
	if v.Turn.Valid() && v.Turn != v.Seat {
		return Grade{}
	}
	defer func() {
		if r := recover(); r != nil {
			fallbacks.Add(1)
			g = Grade{}
		}
	}()
	seed := viewSeed(&v)
	switch {
	case v.Phase == game.PhasePlay && c.Card != nil:
		return gradePlay(&v, *c.Card, seed)
	case v.Phase == game.PhaseTrump && c.Suit != nil:
		return gradeTrump(&v, *c.Suit, seed)
	case v.Phase == game.PhaseBid && c.Play != nil:
		return gradeBid(&v, *c.Play, seed)
	}
	return Grade{}
}

func gradePlay(v *game.View, c game.Card, seed uint64) Grade {
	legal := legalCards(*v)
	if len(legal) < 2 {
		return Grade{}
	}
	v.Legal = legal
	tab := tableFromView(v)
	m := newMover(&tab, v.Seat, setOf(v.Hand), setOf(legal), 0.5)
	pref, r := m.decide()
	res := searchPlay(v, &tab, gradeSearch, seed, 0.5)
	adv, text := teachPick(&m, res, pref, r)
	i, a := resultIndex(res, c), resultIndex(res, adv)
	if i < 0 || a < 0 {
		return Grade{}
	}
	lo, hi := res[0].mean(), res[0].mean()
	for _, r := range res[1:] {
		lo, hi = min(lo, r.mean()), max(hi, r.mean())
	}
	opts, _ := playOptions(res)
	g := Grade{Stake: hi - lo, Options: opts, Worlds: res[0].n}
	p := resultIndex(res, pref)
	if gap := res[a].mean() - res[i].mean(); gap >= max(teachTolerance, 2*pairSE(res, a, i)) {
		g.Lost, g.Text = gap, text
		g.Better.Card = &adv
		g.Played, g.Other = res[i].outcome(), res[a].outcome()
		if p >= 0 {
			if f := res[p].mean() - res[i].mean(); f >= max(faultGain, 2*pairSE(res, p, i)) {
				g.Fault = Fault{Rule: Choice{Card: &pref}, Points: f, Text: hintText(pref, m.ruleWhy(pref, r)), Outcome: res[p].outcome()}
			}
		}
		return g
	}
	if c == adv && c != pref && p >= 0 {
		if gain := res[i].mean() - res[p].mean(); gain >= max(strongGain, 2*pairSE(res, i, p)) {
			g.Gain, g.Text = gain, text
			g.Obvious.Card = &pref
			g.Played, g.Other = res[i].outcome(), res[p].outcome()
		}
	}
	return g
}

func gradeTrump(v *game.View, s game.Suit, seed uint64) Grade {
	if s >= game.NumSuits || (v.Forced && s == v.Turned) {
		return Grade{}
	}
	st := searchTrump(v, gradeSearch, seed, 0.5)
	best := bestSuit(st, v.Forced, v.Turned)
	lo, hi := st[best].mean(), st[best].mean()
	for o := game.Suit(0); o < game.NumSuits; o++ {
		if !(v.Forced && o == v.Turned) {
			lo, hi = min(lo, st[o].mean()), max(hi, st[o].mean())
		}
	}
	g := Grade{Stake: hi - lo, Options: trumpOptions(v, st, best), Worlds: st[best].n}
	normal := bestTrumpNormal(setOf(v.Hand), v.Forced, v.Turned)
	if gap := st[best].mean() - st[s].mean(); gap >= max(teachTolerance, 2*st[best].pairSE(st[s], int(s))) {
		g.Lost, g.Text = gap, trumpText(v, best, st[best])
		g.Better.Suit = &best
		g.Played, g.Other = st[s].outcome(), st[best].outcome()
		if f := st[normal].mean() - st[s].mean(); f >= max(faultGain, 2*st[normal].pairSE(st[s], int(s))) {
			g.Fault = Fault{Rule: Choice{Suit: &normal}, Points: f, Text: trumpText(v, normal, st[normal]), Outcome: st[normal].outcome()}
		}
		return g
	}
	if s == best && normal != s {
		if gain := st[s].mean() - st[normal].mean(); gain >= max(strongGain, 2*st[s].pairSE(st[normal], int(normal))) {
			g.Gain, g.Text = gain, trumpText(v, s, st[s])
			g.Obvious.Suit = &normal
			g.Played, g.Other = st[s].outcome(), st[normal].outcome()
		}
	}
	return g
}

func gradeBid(v *game.View, play bool, seed uint64) Grade {
	yes, no := searchBid(v, gradeSearch, seed, 0.5)
	best := yes.mean() > no.mean()
	gap := yes.mean() - no.mean()
	if !best {
		gap = -gap
	}
	g := Grade{Stake: gap, Options: bidOptions(yes, no), Worlds: yes.n}
	if play {
		g.Nat = 1 - yes.madeRate()
	}
	noise := 2 * yes.pairSE(no, 1)
	normal := trumpValue(setOf(v.Hand), v.Turned) >= bidThreshold(0.5)
	chosen, other := yes, no
	if !play {
		chosen, other = no, yes
	}
	switch {
	case play != best && gap >= max(teachTolerance, noise):
		g.Lost, g.Text = gap, bidText(v, best, yes)
		g.Better.Play = &best
		g.Played, g.Other = chosen.outcome(), other.outcome()
		// Of two options, the rule's is the better one when it is not the choice.
		if normal == best && gap >= max(faultGain, noise) {
			g.Fault = Fault{Rule: g.Better, Points: gap, Text: g.Text, Outcome: g.Other}
		}
	case play == best && normal != play && gap >= max(strongGain, noise):
		g.Gain, g.Text = gap, bidText(v, play, yes)
		g.Obvious.Play = &normal
		g.Played, g.Other = chosen.outcome(), other.outcome()
	}
	return g
}

// luckWorlds is the number of sampled deals behind HandLuck, and
// luckBaseDeals the number of random deals behind its baseline.
const (
	luckWorlds    = 320
	luckBaseDeals = 20000
)

// HandLuck returns how many points the cards dealt to the player of v are
// worth to their team, compared with an average hand in the same seat: the
// mean score difference when the hand is played from the deal by the
// rule-based policy (bids and trump choice included) over sampled deals of
// the other cards, minus the same over random deals. v is the view at the
// deal, before any decision; the player's own choices are graded apart.
func HandLuck(v game.View) (luck float64) {
	defer func() {
		if r := recover(); r != nil {
			fallbacks.Add(1)
			luck = 0
		}
	}()
	rng := rand.New(rand.NewPCG(viewSeed(&v), 0x6c75636b))
	team := v.Seat.Team()
	var sum int64
	worlds := dealWorlds(&v, rng, luckWorlds)
	for _, w := range worlds {
		d := startDeal(&v, &w)
		sum += int64(playFromDeal(&d, &w, team))
	}
	base := luckBase(v.Mode, v.Rules)
	if team != v.Voorhand.Team() {
		base = -base
	}
	return float64(sum)/float64(len(worlds)) - base
}

// playFromDeal plays deal d with hands w from its bids or trump choice to
// the end with the rule-based policy and returns the score difference for
// team. It plays at a table with the default agreements on signals, as the
// baseline of HandLuck does: what a hand is worth does not depend on them.
func playFromDeal(d *game.Deal, w *[4]cardSet, team int) int {
	for d.Phase() == game.PhaseBid {
		s := d.Turn()
		_ = d.Bid(s, trumpValue(w[s], d.Turned()) >= bidThreshold(0.5))
	}
	if d.Phase() == game.PhaseTrump {
		s := d.Turn()
		_ = d.ChooseTrump(s, bestTrumpNormal(w[s], d.Forced(), d.Turned()))
	}
	trump, _ := d.Trump()
	s := sim{d: *d, t: newTable(d.Voorhand(), trump, d.TrumpBy(), d.Rules(), game.DefaultSignals)}
	ag := [4]float64{0.5, 0.5, 0.5, 0.5}
	s.run(&ag)
	r := s.d.Result()
	return r.Score[team] - r.Score[1-team]
}

// luckBases holds, per trump mode and rules, the mean score difference for
// the team of voorhand over random deals: what an average hand is worth in
// that team (and, negated, in the other).
var luckBases [2][2]struct {
	once sync.Once
	v    float64
}

func luckBase(mode game.TrumpMode, rules game.Rules) float64 {
	b := &luckBases[mode&1][rules&1]
	b.once.Do(func() {
		rng := rand.New(rand.NewPCG(uint64(mode)*2+uint64(rules)+1, 0x62617365))
		var sum int64
		for range luckBaseDeals {
			hands := game.Shuffle(rng)
			turned := game.Suit(rng.IntN(game.NumSuits))
			var w [4]cardSet
			for s := range w {
				w[s] = setOf(hands[s])
			}
			d := game.NewDeal(game.Seat(3), hands, mode, rules, turned) // voorhand is seat 0
			sum += int64(playFromDeal(d, &w, 0))
		}
		b.v = float64(sum) / luckBaseDeals
	})
	return b.v
}
