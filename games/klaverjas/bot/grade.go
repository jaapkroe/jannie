package bot

import (
	"math/rand/v2"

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
	// A fout (Kind KindFault): the rule-based option and what it brought.
	Fault Fault
	// How the review shows the choice; with a kind, the reason it gives,
	// about the pair of options the kind is judged on, and the figures
	// under it.
	Kind Kind
	Why  string
	Line Line
	// Every option as the search found it, for the replay's analysis: as
	// Explain's options without a card's parts and reason. Worlds is the
	// number of sampled deals per option.
	Options []Option
	Worlds  int
}

// Fault is the rule-based option of a choice that is a fout
// (games/klaverjas/README.md#spelanalyse-on-the-server): the option the
// policy plays (the card of the hint's rule, bestTrumpNormal, the bid
// threshold), the points of expected value it brings over the choice, its
// hint by that rule, and what it led to.
type Fault struct {
	Rule   Choice
	Points float64
	Text   string
	Outcome
}

// Outcome is what an option leads to, averaged over the sampled deals: the
// final score of the player's team and of the opponents, the chance that
// the one or the other plays and goes nat, and the points and roem of the
// hand, the team's minus the opponents', before nat and pit.
type Outcome struct {
	Us, Them       float64
	NatUs, NatThem float64
	Hand           float64
}

// Kind is how the review shows a graded choice
// (games/klaverjas/README.md#spelanalyse-on-the-server): as a fout, a
// verbeterpunt or a strong move, or not at all.
type Kind string

const (
	KindNone    Kind = ""
	KindFault   Kind = "fout"
	KindImprove Kind = "verbeterpunt"
	KindStrong  Kind = "sterk"
)

// Line is what the review shows under the reason of a choice, about the
// same pair of options: the points and roem the stronger brings more in
// the hand, rounded, and the chance in percent that our team (Nat), or the
// opponents, play and go nat, with the weaker option and with the
// stronger. Each is zero when the reason does not name it: the points
// when the difference is not clear, a chance when it does not move by
// natNamed in the stronger option's favour.
type Line struct {
	Hand         int
	Nat, NatThem [2]int
}

// strongGain is how many points a choice must gain over the rule-based one
// to count as a strong move: the obvious card is no achievement.
const strongGain = 10

// faultGain is how many points the rule-based option must bring over a
// choice that lost points for the choice to be a fout: the rule alone would
// have done clearly better.
const faultGain = 10

// shownGain is how many points a choice that lost points must have left
// for the review to list it as a verbeterpunt.
const shownGain = 10

// kindOf is the kind of a choice that lost points (lost: Lost > 0) or
// gained them (Gain > 0), from the figures of its pairs: rule, the
// rule-based option against the choice (ruleOK false without one, or when
// it is the choice), and pair, the option the reason compares with it (the
// better one, or for a strong move the choice against the obvious one).
// The rule of the kinds is here alone, on expected value (the owner, 30
// November 2026): a fout when the rule-based option beats the choice by
// faultGain and two paired standard errors, a verbeterpunt when the better
// option beats it by shownGain, every strong move listed; a choice that
// left less is not listed. Lost, Gain and the percentage do not depend on
// it.
func kindOf(lost bool, rule pairFacts, ruleOK bool, pair pairFacts) Kind {
	switch {
	case !lost:
		return KindStrong
	case ruleOK && rule.value >= max(faultGain, 2*rule.valueSE):
		return KindFault
	case pair.value >= shownGain:
		return KindImprove
	}
	return KindNone
}

// gradeSearch is the search of Advise on one goroutine: the results do not
// depend on the number of workers (see chunks), and the server bounds the
// cores that grading takes by the number of grades it runs at once.
var gradeSearch = func() searchConfig { c := adviseSearch; c.workers = 1; return c }()

// GradeChoice grades choice c of the player of v, whose turn it must be.
// A choice loses points when the hint's option is better by more than the
// hint's tolerance (teachTolerance, or two paired standard errors). It is
// strong when it is the hint's option, the rule-based policy would have
// chosen otherwise, and it gains at least strongGain over that. Its kind
// says how the review shows it (kindOf). A fout gives the reason of the
// rule; a verbeterpunt that of the better option against the choice, a
// strong move that of the choice against the rule-based option (pairWhy;
// a trump choice or bid: its hint's reason). Without a choice (one legal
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
		var rule pairFacts
		if p >= 0 && p != i {
			rule = cardFacts(res, p, i)
		}
		switch g.Kind = kindOf(true, rule, p >= 0 && p != i, cardFacts(res, a, i)); g.Kind {
		case KindFault:
			why := m.ruleWhy(pref, r)
			g.Fault = Fault{Rule: Choice{Card: &pref}, Points: rule.value, Text: hintText(pref, why), Outcome: res[p].outcome()}
			g.Why, g.Line = capital(why), rule.line()
		case KindImprove:
			g.Why, g.Line = m.pairWhy(res, a, i, forReview)
		}
		return g
	}
	if c == adv && c != pref && p >= 0 {
		if gain := res[i].mean() - res[p].mean(); gain >= max(strongGain, 2*pairSE(res, i, p)) {
			g.Gain, g.Text = gain, text
			g.Obvious.Card = &pref
			g.Played, g.Other = res[i].outcome(), res[p].outcome()
			if g.Kind = kindOf(false, pairFacts{}, false, cardFacts(res, i, p)); g.Kind != KindNone {
				g.Why, g.Line = m.pairWhy(res, i, p, forReview)
			}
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
		rule, better := optionFacts(st[normal], st[s], int(s)), optionFacts(st[best], st[s], int(s))
		switch g.Kind = kindOf(true, rule, normal != s, better); g.Kind {
		case KindFault:
			g.Fault = Fault{Rule: Choice{Suit: &normal}, Points: rule.value, Text: trumpText(v, normal, st[normal]), Outcome: st[normal].outcome()}
			g.Why, g.Line = capital(trumpWhy(v, normal, st[normal])), rule.line()
		case KindImprove:
			g.Why, g.Line = capital(trumpWhy(v, best, st[best])), better.line()
		}
		return g
	}
	if s == best && normal != s {
		if gain := st[s].mean() - st[normal].mean(); gain >= max(strongGain, 2*st[s].pairSE(st[normal], int(normal))) {
			g.Gain, g.Text = gain, trumpText(v, s, st[s])
			g.Obvious.Suit = &normal
			g.Played, g.Other = st[s].outcome(), st[normal].outcome()
			f := optionFacts(st[s], st[normal], int(normal))
			if g.Kind = kindOf(false, pairFacts{}, false, f); g.Kind != KindNone {
				g.Why, g.Line = capital(trumpWhy(v, s, st[s])), f.line()
			}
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
	c, o := 0, 1 // their indices: 0 spelen, 1 passen
	if !play {
		chosen, other, c, o = no, yes, 1, 0
	}
	switch {
	case play != best && gap >= max(teachTolerance, noise):
		g.Lost, g.Text = gap, bidText(v, best, yes)
		g.Better.Play = &best
		g.Played, g.Other = chosen.outcome(), other.outcome()
		// Of two options, the rule's is the better one when it is not the choice.
		f := optionFacts(other, chosen, c)
		switch g.Kind = kindOf(true, f, normal == best, f); g.Kind {
		case KindFault:
			g.Fault = Fault{Rule: g.Better, Points: gap, Text: g.Text, Outcome: g.Other}
			fallthrough
		case KindImprove:
			g.Why, g.Line = capital(bidWhy(v, best, yes)), f.line()
		}
	case play == best && normal != play && gap >= max(strongGain, noise):
		g.Gain, g.Text = gap, bidText(v, play, yes)
		g.Obvious.Play = &normal
		g.Played, g.Other = chosen.outcome(), other.outcome()
		f := optionFacts(chosen, other, o)
		if g.Kind = kindOf(false, pairFacts{}, false, f); g.Kind != KindNone {
			g.Why, g.Line = capital(bidWhy(v, play, yes)), f.line()
		}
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

// luckBaseSums holds, by trump mode and rules, the score difference for the
// team of voorhand summed over luckBaseDeals random deals (luckBaseSum):
// what an average hand is worth in that team (and, negated, in the other).
// They are fixed numbers because working them out takes 80 ms on the
// server, and about a second in an app's engine on a phone, at the first
// deal (TestLuckBaseSums keeps them in step with the policy).
var luckBaseSums = [2][2]int64{
	game.Utrechts: {game.Amsterdams: 344962, game.Rotterdams: 172930},
	game.Gedraaid: {game.Amsterdams: -66666, game.Rotterdams: -129462},
}

func luckBase(mode game.TrumpMode, rules game.Rules) float64 {
	return float64(luckBaseSums[mode&1][rules&1]) / luckBaseDeals
}
