package bot

import (
	"math/rand/v2"
	"slices"
	"strings"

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
	// A fout (Kind KindFault): the rule-based option.
	Fault Fault
	// How the review shows the choice; with a kind, the reason it gives,
	// about the pair of options the kind is judged on, in layers: Why, one
	// key sentence without numbers ("" without one); Fact, the facts of the
	// position the list shows with it (a rule's second sentence); More, the
	// other details, each a short fact; and the figures under them. A
	// listed choice has Fact, or a rule's or hint's Why.
	Kind Kind
	Why  string
	Fact string
	More []string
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
// threshold) and the points of expected value it brings over the choice.
type Fault struct {
	Rule   Choice
	Points float64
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

// The kinds (see kindOf).
const (
	KindNone    Kind = ""             // not listed: neither lost nor gained, or nothing to show
	KindFault   Kind = "fout"         // lost, and a simple rule of thumb did clearly better
	KindImprove Kind = "verbeterpunt" // lost, against the better option
	KindStrong  Kind = "sterk"        // the better option, where the obvious one did clearly worse
)

// Line is what the review shows under the reason of a choice, about the
// same pair of options: by how many points and roem the stronger makes the
// difference with the opponents better for the player's team in the hand
// (both sides count: a trick of 20 that changes sides moves it by 40),
// rounded, 0 when that is
// under handClear or two paired standard errors; for a card with Split
// also the part of it in the card's own trick, rounded (the later tricks
// have Hand − Trick, so that the two add up as written).
type Line struct {
	Hand, Trick int
	Split       bool
}

// strongGain is how many points a choice must gain over the rule-based one
// to count as a strong move: the obvious card is no achievement.
const strongGain = 10

// faultGain is how many points the rule-based option must bring over a
// choice that lost points for the choice to be a fout: the rule alone would
// have done clearly better.
const faultGain = 10

// listedHand is how many points of the hand the pair of a choice must
// differ by, clearly, for the review to list it on those points.
const listedHand = 5

// kindOf is the kind of a choice that lost points (lost: Lost > 0) or
// gained them (Gain > 0), from the figures of its pairs: rule, the
// rule-based option against the choice (ruleOK false without one, or when
// it is the choice), and pair, the option the reason compares with it (the
// better one, or for a strong move the choice against the obvious one).
// The rule of the kinds is here alone (the owner, 30 November 2026): on
// expected value, a fout when the rule-based option beats the choice by
// faultGain and two paired standard errors, else a verbeterpunt; a strong
// move as GradeChoice finds it. The review lists it only with a reason it
// can show on its own pair (shows; a fout's: the rule's option against the
// choice). A fout without one is a verbeterpunt when the better option's
// pair has one. Lost, Gain and the percentage do not depend on it.
func kindOf(lost bool, rule pairFacts, ruleOK bool, pair pairFacts) Kind {
	switch {
	case !lost && pair.shows(true):
		return KindStrong
	case !lost:
		return KindNone
	case ruleOK && rule.value >= max(faultGain, 2*rule.valueSE) && rule.shows(false):
		return KindFault
	case pair.shows(true):
		return KindImprove
	}
	return KindNone
}

// shows reports whether the review can show a reason on the pair f:
// listedHand points of the hand, clearly; a chance of nat named in the
// stronger option's favour; or, for a reason of the search (search), the
// playing team nat either way with the roem that differs, where that is
// the reason (pairReason: no clear difference in the hand, no chance of
// nat named).
func (f pairFacts) shows(search bool) bool {
	us, them := f.natIsNamed()
	favUs, favThem := us && f.natUs[1] < f.natUs[0], them && f.natThem[1] > f.natThem[0]
	return f.hand >= listedHand && f.handIsClear() || favUs || favThem || search && f.either.key != "" && !f.handIsClear() && !us && !them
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
// strong move that of the choice against the rule-based option (pairReason;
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
		var rule pairFacts
		if p >= 0 && p != i {
			rule = cardFacts(res, p, i)
		}
		better := cardFacts(res, a, i)
		if k := kindOf(true, rule, p >= 0 && p != i, better); k == KindFault {
			g.Fault = Fault{Rule: Choice{Card: &pref}, Points: rule.value}
			g.list(k, func() reason {
				why := textReason(m.ruleWhy(pref, r), "met "+game.CardShortNL(pref), "met "+game.CardShortNL(c), rule)
				switch r {
				case ruleSmear:
					// What each card adds, and the roem a card still out may
					// add after the rule's: the trick's part of the line.
					why.more = appendSome(why.more, m.playedAdds(c), m.roemNowFact(pref, c))
				case ruleSecure, ruleLastWin, ruleSafeWin:
					// The trick changes hands: where its points go, in the
					// worth's place among the details, or after it when the
					// worth is the fact the list keeps.
					if takes(res[p]) >= swapTakes && takes(res[i]) <= 1-swapTakes {
						worth, swap := strings.TrimSpace(m.trickWorth(pref)), m.trickSwap(pref, c)
						if at := slices.Index(why.more, worth); at >= 0 {
							why.more[at] = swap
						} else if why.fact == worth {
							why.more = append([]string{swap}, why.more...)
						}
					}
				}
				return why
			}, rule)
		} else {
			g.list(k, func() reason { return m.pairReason(res, a, i, better, i) }, better)
		}
		return g
	}
	if c == adv && c != pref && p >= 0 {
		if gain := res[i].mean() - res[p].mean(); gain >= max(strongGain, 2*pairSE(res, i, p)) {
			g.Gain, g.Text = gain, text
			g.Obvious.Card = &pref
			f := cardFacts(res, i, p)
			g.list(kindOf(false, pairFacts{}, false, f), func() reason { return m.pairReason(res, i, p, f, i) }, f)
		}
	}
	return g
}

// list gives g kind k and, when the review lists it, the reason why makes
// in its layers and the figures of the pair f. A reason of the search
// without a fact of the position is not listed, a key alone included (the
// owner, 30 November 2026); a rule's or hint's reason is.
func (g *Grade) list(k Kind, why func() reason, f pairFacts) {
	if k == KindNone {
		return
	}
	r := why()
	if r.fact == "" && !r.rule {
		g.Fault = Fault{}
		return
	}
	g.Kind, g.Why, g.Fact, g.More, g.Line = k, r.key, r.fact, r.more, f.line()
}

// swapTakes is the share of the deals in which the rule's card must take
// its trick, and the card played lose it, for a fout's reason to say that
// the trick's points change sides.
const swapTakes = 0.9

// takes is the share of r's playouts in which the player's team takes the
// trick of r's card.
func takes(r playResult) float64 {
	return share(r.ev, func(e playEvent) bool { return e.ours.has(r.card) })
}

// textReason is a reason given as text (a rule's, a trump or bid hint's)
// in its layers: its first sentence the key, its second the fact; the
// rest, and the chances of nat of the pair f that are named (natReason, b
// and w its two options as a detail names them: "met ♦V", "met ♣ als
// troef", "als je speelt"), the details.
func textReason(text, b, w string, f pairFacts) reason {
	ss := sentences(capital(text))
	r := reason{key: ss[0], rule: true}
	if len(ss) > 1 {
		r.fact, r.more = ss[1], ss[2:]
	}
	r.more = append(r.more, natReason(b, w, f).all...)
	return r
}

// sentences splits text into its sentences, each ending in ". " or at the
// end.
func sentences(text string) []string {
	var out []string
	for {
		k := strings.Index(text, ". ")
		if k < 0 {
			return append(out, text)
		}
		out, text = append(out, text[:k+1]), text[k+2:]
	}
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
		rule, better := optionFacts(st[normal], st[s], int(s)), optionFacts(st[best], st[s], int(s))
		played := "met " + s.Symbol() + " als troef"
		if k := kindOf(true, rule, normal != s, better); k == KindFault {
			g.Fault = Fault{Rule: Choice{Suit: &normal}, Points: rule.value}
			g.list(k, func() reason {
				return textReason(trumpWhy(v, normal, st[normal]), "met "+normal.Symbol()+" als troef", played, rule)
			}, rule)
		} else {
			g.list(k, func() reason {
				return textReason(trumpWhy(v, best, st[best]), "met "+best.Symbol()+" als troef", played, better)
			}, better)
		}
		return g
	}
	if s == best && normal != s {
		if gain := st[s].mean() - st[normal].mean(); gain >= max(strongGain, 2*st[s].pairSE(st[normal], int(normal))) {
			g.Gain, g.Text = gain, trumpText(v, s, st[s])
			g.Obvious.Suit = &normal
			f := optionFacts(st[s], st[normal], int(normal))
			g.list(kindOf(false, pairFacts{}, false, f), func() reason {
				return textReason(trumpWhy(v, s, st[s]), "met "+s.Symbol()+" als troef", "met "+normal.Symbol()+" als troef", f)
			}, f)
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
	cs, os := "als je speelt", "als je past"
	if !play {
		chosen, other, c, o, cs, os = no, yes, 1, 0, os, cs
	}
	switch {
	case play != best && gap >= max(teachTolerance, noise):
		g.Lost, g.Text = gap, bidText(v, best, yes)
		g.Better.Play = &best
		// Of two options, the rule's is the better one when it is not the choice.
		f := optionFacts(other, chosen, c)
		k := kindOf(true, f, normal == best, f)
		if k == KindFault {
			g.Fault = Fault{Rule: g.Better, Points: gap}
		}
		g.list(k, func() reason { return textReason(bidWhy(v, best, yes), os, cs, f) }, f)
	case play == best && normal != play && gap >= max(strongGain, noise):
		g.Gain, g.Text = gap, bidText(v, play, yes)
		g.Obvious.Play = &normal
		f := optionFacts(chosen, other, o)
		g.list(kindOf(false, pairFacts{}, false, f), func() reason { return textReason(bidWhy(v, play, yes), cs, os, f) }, f)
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
