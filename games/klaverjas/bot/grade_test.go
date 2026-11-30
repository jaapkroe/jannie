package bot

import (
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"jannie/games/klaverjas/game"
)

// TestGradeAgreesWithAdvise grades every option of every decision in a few
// deals: the hint's option loses nothing, another option loses at most the
// stake and names the hint's option and text, a choice listed has a kind
// that fits what it lost or gained and a reason (a choice not listed has
// neither, nor a Line), a fout is a choice that lost, with a rule's option
// and its text, every grade carries the value of every option it was
// graded by, and a lone legal card gets no grade.
func TestGradeAgreesWithAdvise(t *testing.T) {
	deals := 6
	if testing.Short() {
		deals = 2
	}
	rng := rand.New(rand.NewPCG(61, 62))
	lost, faults, graded := 0, 0, 0
	for i := range deals {
		d := game.NewDeal(game.Seat(rng.IntN(4)), game.Shuffle(rng), game.TrumpMode(i%2), game.Rules(i/2%2), game.Suit(rng.IntN(4)))
		for d.Phase() != game.PhaseDone {
			s := d.Turn()
			v := d.View(s)
			a := Advise(v)
			var options []Choice
			switch d.Phase() {
			case game.PhaseBid:
				options = []Choice{{Play: ptr(true)}, {Play: ptr(false)}}
			case game.PhaseTrump:
				for su := game.Suit(0); su < game.NumSuits; su++ {
					if !(v.Forced && su == v.Turned) {
						options = append(options, Choice{Suit: ptr(su)})
					}
				}
			case game.PhasePlay:
				for _, c := range v.Legal {
					options = append(options, Choice{Card: ptr(c)})
				}
			}
			for _, c := range options {
				g := GradeChoice(v, c)
				if d.Phase() == game.PhasePlay && len(v.Legal) == 1 {
					if !reflect.DeepEqual(g, Grade{}) {
						t.Fatalf("a lone legal card got a grade: %+v", g)
					}
					continue
				}
				graded++
				advised := c.Card != nil && *c.Card == *a.Card || c.Suit != nil && *c.Suit == *a.Suit || c.Play != nil && *c.Play == *a.Play
				switch {
				case g.Stake < 0 || g.Lost < 0 || g.Gain < 0 || g.Lost > g.Stake+1e-9:
					t.Fatalf("grade %+v of %+v out of range", g, c)
				case advised && g.Lost > 0:
					t.Fatalf("the hint's option %+v loses %.1f", c, g.Lost)
				case g.Lost > 0 && g.Text != a.Text:
					t.Fatalf("grade text %q, hint %q", g.Text, a.Text)
				case g.Lost > 0 && !(g.Better.Card != nil && *g.Better.Card == *a.Card || g.Better.Suit != nil && *g.Better.Suit == *a.Suit ||
					g.Better.Play != nil && *g.Better.Play == *a.Play):
					t.Fatalf("grade names %+v as better, the hint %+v", g.Better, a)
				case g.Gain > 0 && (g.Lost > 0 || !advised || g.Text == ""):
					t.Fatalf("strong grade %+v for %+v (hint %+v)", g, c, a)
				case (c.Play == nil || !*c.Play) && g.Nat != 0, g.Nat < 0 || g.Nat > 1:
					t.Fatalf("nat chance %v for %+v", g.Nat, c)
				case (g.Gain > 0) != (g.Obvious != Choice{}):
					t.Fatalf("strong grade %+v names the obvious option %+v", g, g.Obvious)
				case g.Kind == KindFault && (g.Lost == 0 || g.Fault.Rule == Choice{} || g.Fault.Text == ""),
					g.Kind != KindFault && g.Fault != Fault{}:
					t.Fatalf("fout %s of %s", fmtGrade(g), fmtChoice(c))
				case g.Kind == KindImprove && g.Lost < shownGain, g.Kind == KindStrong && g.Gain == 0, g.Lost == 0 && g.Gain == 0 && g.Kind != KindNone,
					g.Lost >= shownGain && g.Kind == KindNone,
					(g.Kind == KindNone) != (g.Why == ""), g.Kind == KindNone && g.Line != Line{}:
					t.Fatalf("kind of %s of %s", fmtGrade(g), fmtChoice(c))
				case !outcomesAdd(g):
					t.Fatalf("grade %+v: the outcomes do not add up to its points", g)
				case !optionsAgree(g, c, options):
					t.Fatalf("grade %s of %s: the options are not the figures it was graded by", fmtGrade(g), fmtChoice(c))
				}
				if g.Lost > 0 {
					lost++
				}
				if g.Kind == KindFault {
					faults++
				}
			}
			last := options[len(options)-1]
			if a, b := GradeChoice(v, last), GradeChoice(v, last); !sameGrade(a, b) {
				t.Fatalf("grade not deterministic: %+v then %+v", a, b)
			}
			var err error
			switch d.Phase() {
			case game.PhaseBid:
				err = d.Bid(s, *a.Play)
			case game.PhaseTrump:
				err = d.ChooseTrump(s, *a.Suit)
			case game.PhasePlay:
				err = d.Play(s, *a.Card)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("%d of %d graded options lose points, %d of them fouten", lost, graded, faults)
	if lost == 0 || faults == 0 {
		t.Error("no option ever loses points, or none is a fout")
	}
	d := game.NewDeal(0, game.Shuffle(rng), game.Utrechts, game.Amsterdams, 0)
	if g := GradeChoice(d.View(3), Choice{Suit: ptr(game.Hearts)}); !reflect.DeepEqual(g, Grade{}) {
		t.Errorf("a grade when it is not your turn: %+v", g)
	}
	if n := fallbacks.Load(); n != 0 {
		t.Errorf("the search failed %d times", n)
	}
}

// outcomesAdd reports whether the outcomes of a grade explain its points:
// the score difference of the better option minus that of the worse one,
// both nat chances within [0, 1]; and no outcomes without points.
func outcomesAdd(g Grade) bool {
	diff := func(o Outcome) float64 { return o.Us - o.Them }
	ok := func(o Outcome) bool { return o.NatUs >= 0 && o.NatThem >= 0 && o.NatUs+o.NatThem <= 1 }
	switch {
	case g.Lost > 0:
		f := g.Fault
		return math.Abs(diff(g.Other)-diff(g.Played)-g.Lost) < 1e-6 && ok(g.Played) && ok(g.Other) &&
			(g.Kind != KindFault || math.Abs(diff(f.Outcome)-diff(g.Played)-f.Points) < 1e-6 && ok(f.Outcome))
	case g.Gain > 0:
		return math.Abs(diff(g.Played)-diff(g.Other)-g.Gain) < 1e-6 && ok(g.Played) && ok(g.Other)
	}
	return g.Played == Outcome{} && g.Other == Outcome{}
}

// optionsAgree reports whether the options of grade g of choice c, of the
// choices allowed, are the figures it was graded by: every allowed choice
// once, with worlds, the stake between the best and the worst value, and
// the points lost, gained or of a fout the difference of two of them.
func optionsAgree(g Grade, c Choice, allowed []Choice) bool {
	value := func(x Choice) (float64, bool) {
		for _, o := range g.Options {
			if fmtChoice(o.Choice) == fmtChoice(x) {
				return o.Value, true
			}
		}
		return 0, false
	}
	if len(g.Options) != len(allowed) || g.Worlds == 0 {
		return false
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, x := range allowed {
		v, ok := value(x)
		if !ok {
			return false
		}
		lo, hi = min(lo, v), max(hi, v)
	}
	played, _ := value(c)
	better, _ := value(g.Better)
	obvious, _ := value(g.Obvious)
	rule, _ := value(g.Fault.Rule)
	return math.Abs(hi-lo-g.Stake) < 1e-6 && (g.Lost == 0 || math.Abs(better-played-g.Lost) < 1e-6) &&
		(g.Gain == 0 || math.Abs(played-obvious-g.Gain) < 1e-6) && (g.Kind != KindFault || math.Abs(rule-played-g.Fault.Points) < 1e-6)
}

// sameGrade reports whether two grades are the same in every field.
func sameGrade(a, b Grade) bool { return fmtGrade(a) == fmtGrade(b) }

// dealFor deals hand to seat 0 (voorhand, utrechts) and the remaining cards
// at random to the others.
func dealFor(hand string, seed uint64) *game.Deal {
	var hands [4][]game.Card
	hands[0] = game.MustParseCards(hand)
	rest := (allCards &^ setOf(hands[0])).appendCards(nil)
	rng := rand.New(rand.NewPCG(seed, seed+1))
	rng.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	for s := 1; s < 4; s++ {
		hands[s] = rest[(s-1)*8 : s*8]
	}
	return game.NewDeal(3, hands, game.Utrechts, game.Amsterdams, 0)
}

func TestGradeTrump(t *testing.T) {
	v := dealFor("JH 9H AH TH KH AS AD AC", 1).View(0)
	if g := GradeChoice(v, Choice{Suit: ptr(game.Hearts)}); g.Lost != 0 || g.Stake <= 0 {
		t.Errorf("hearts with boer, nel, aas, 10 and heer: %+v", g)
	}
	g := GradeChoice(v, Choice{Suit: ptr(game.Spades)})
	if g.Lost < 50 || g.Better.Suit == nil || *g.Better.Suit != game.Hearts || !strings.HasPrefix(g.Text, "Kies ♥ als troef: ") {
		t.Errorf("spades with only the ace: %+v", g)
	}
	// The review's reason is the hint's, without its opening, and the
	// figures are those of hearts against spades.
	if why := "Je hebt de boer, de nel en de aas, in totaal vijf harten. Daarnaast heb je drie azen. Je haalt het zo naar schatting vrijwel altijd."; g.Why != why ||
		g.Kind == KindNone || g.Line.Hand != int(math.Round(g.Other.Hand-g.Played.Hand)) || g.Line.Hand < 50 {
		t.Errorf("spades with only the ace, the review: %q %+v %v\nwant %q, the hand %.1f", g.Why, g.Line, g.Kind, why, g.Other.Hand-g.Played.Hand)
	}
}

// TestGradeThreeCards: the review compares the card played with the better
// one, also when the rule-based card is a third (here ♥8 played, ♦7
// better, ♥V the rule's); the hint compares the better one with the
// rule's. A deal of the seeded games of TestGradeAgreesWithAdvise, rebuilt
// as dealt; one search, a few milliseconds.
func TestGradeThreeCards(t *testing.T) {
	var hands [4][]game.Card
	for s, h := range [4]string{"QS AH JS AC 8C 7H KD KC", "KS QC 7S QD 9H KH 7C JC", "TD TH 9C 8S TC AS TS 9S", "AD 8D JH 7D 9D QH JD 8H"} {
		hands[s] = game.MustParseCards(h)
	}
	d := game.NewDeal(0, hands, game.Utrechts, game.Amsterdams, game.Clubs)
	if err := d.ChooseTrump(d.Voorhand(), game.Clubs); err != nil {
		t.Fatal(err)
	}
	for _, c := range game.MustParseCards("JC TC") {
		if err := d.Play(d.Turn(), c); err != nil {
			t.Fatal(err)
		}
	}
	v := turnView(d)
	g := GradeChoice(v, Choice{Card: ptr(card("8H"))})
	why := "Jullie maken later in het potje roem in 45% van de gevallen met ♦7, tegen 36% met ♥8. " +
		"Met ♦7 zeg je ook tegen je maat: “speel ruiten, daar heb ik de hoogste van” (opseinen)."
	if g.Kind != KindImprove || g.Better.Card == nil || *g.Better.Card != card("7D") || g.Why != why || g.Line != (Line{Hand: 11}) {
		t.Errorf("♥8: %v %v %q %+v\nwant verbeterpunt ♦7 %q {Hand:11}", g.Kind, g.Better.Card, g.Why, g.Line, why)
	}
	if !strings.Contains(g.Text, "met ♥V") || strings.Contains(g.Text, "♥8") {
		t.Errorf("the hint compares ♦7 with the rule's ♥V: %q", g.Text)
	}
}

// TestKindOf: the kind of a choice from the figures of its pairs, as the
// review shows it, on expected value: a strong move whatever its figures, a
// fout when the rule-based option beats the choice by faultGain and two
// standard errors, a verbeterpunt when the better option beats it by
// shownGain, else not listed. Well under a millisecond.
func TestKindOf(t *testing.T) {
	facts := func(value, se float64) pairFacts { return pairFacts{value: value, valueSE: se} }
	for _, c := range []struct {
		name   string
		lost   bool
		rule   pairFacts
		ruleOK bool
		better float64
		want   Kind
	}{
		{"a strong move", false, pairFacts{}, false, 0, KindStrong},
		{"the rule's option clearly better", true, facts(faultGain, 1), true, faultGain, KindFault},
		{"the rule's option under faultGain", true, facts(faultGain-0.1, 1), true, 12, KindImprove},
		{"the rule's option within two standard errors", true, facts(faultGain+2, 7), true, 12, KindImprove},
		{"no rule's option apart from the choice", true, facts(30, 1), false, 30, KindImprove},
		{"under shownGain: not listed", true, facts(3, 1), true, shownGain - 0.1, KindNone},
	} {
		if got := kindOf(c.lost, c.rule, c.ruleOK, facts(c.better, 1)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestHandLuck(t *testing.T) {
	if l := HandLuck(dealFor("JH 9H AH TH KH AS AD AC", 2).View(0)); l < 60 {
		t.Errorf("five top hearts and three aces: luck %.1f", l)
	}
	if l := HandLuck(dealFor("7H 8H 7S 8S 7D 8D 7C 8C", 3).View(0)); l > -30 {
		t.Errorf("all sevens and eights: luck %.1f", l)
	}
	// Over random hands in every seat, mode and rules, luck averages zero.
	rng := rand.New(rand.NewPCG(63, 64))
	n := 200
	if testing.Short() {
		n = 40
	}
	var sum, sumSq float64
	for i := range n {
		d := game.NewDeal(game.Seat(rng.IntN(4)), game.Shuffle(rng), game.TrumpMode(i%2), game.Rules(i/2%2), game.Suit(rng.IntN(4)))
		l := HandLuck(d.View(game.Seat(rng.IntN(4))))
		sum += l
		sumSq += l * l
	}
	mean := sum / float64(n)
	se := math.Sqrt((sumSq/float64(n) - mean*mean) / float64(n))
	t.Logf("luck over %d random hands: %.1f ± %.1f", n, mean, 2*se)
	if math.Abs(mean) > 3*se+1 {
		t.Errorf("luck of random hands averages %.1f ± %.1f", mean, 2*se)
	}
}

// TestLuckBaseSums checks the fixed baselines of HandLuck (luckBaseSums)
// against the random deals they come from, played with today's rule-based
// policy: a change to the policy that moves them fails here with the new
// numbers. 80,000 playouts, about 0.3 s.
func TestLuckBaseSums(t *testing.T) {
	for _, mode := range []game.TrumpMode{game.Utrechts, game.Gedraaid} {
		for _, rules := range []game.Rules{game.Amsterdams, game.Rotterdams} {
			if got, want := luckBaseSum(mode, rules), luckBaseSums[mode][rules]; got != want {
				t.Errorf("luckBaseSums[%d][%d] is %d, the deals give %d", mode, rules, want, got)
			}
		}
	}
}

// luckBaseSum plays luckBaseDeals random deals of mode and rules with the
// rule-based policy and sums the score difference for the team of voorhand.
func luckBaseSum(mode game.TrumpMode, rules game.Rules) int64 {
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
	return sum
}

var gradeGames = flag.Int("grade.games", 24, "grade levels: 16-hand games per level")

var breakdownDeals = flag.Int("grade.breakdown", 0, "grade breakdown: deals to play (0 skips the test)")

// TestGradeBreakdown shows where the points of large losses come from: a
// player at normaal strength, the others playing the hint, its card
// choices graded, and every loss of 30 points or more split into what the
// two cards bring each team, the hand and the chance of nat. Run with
// -grade.breakdown 60 -v.
func TestGradeBreakdown(t *testing.T) {
	if *breakdownDeals == 0 {
		t.Skip("-grade.breakdown N")
	}
	rng := rand.New(rand.NewPCG(181, 182))
	var lost []float64
	var lines []string
	for i := range *breakdownDeals {
		d := game.NewDeal(game.Seat(rng.IntN(4)), game.Shuffle(rng), game.TrumpMode(i%2), game.Rules(i/2%2), game.Suit(rng.IntN(4)))
		for d.Phase() != game.PhaseDone {
			s := d.Turn()
			v := d.View(s)
			a := Advise(v)
			var err error
			switch d.Phase() {
			case game.PhaseBid:
				err = d.Bid(s, *a.Play)
			case game.PhaseTrump:
				err = d.ChooseTrump(s, *a.Suit)
			case game.PhasePlay:
				c := *a.Card
				if s == 0 && len(v.Legal) > 1 {
					tab := tableFromView(&v)
					m := newMover(&tab, s, setOf(v.Hand), setOf(v.Legal), 0.5)
					c = m.choose()
					g := GradeChoice(v, Choice{Card: &c})
					lost = append(lost, g.Lost)
					if p, o := g.Played, g.Other; g.Lost >= 30 {
						lines = append(lines, fmt.Sprintf("%5.1f: %s (%d) for %s (%d), trump %s, trick %d | us %+5.1f them %+5.1f, in the hand %+5.1f | nat us %3.0f%% → %3.0f%%, them %3.0f%% → %3.0f%%",
							g.Lost, game.CardShortNL(c), game.Points(c, v.Trump), game.CardShortNL(*g.Better.Card), game.Points(*g.Better.Card, v.Trump),
							v.Trump.Symbol(), len(v.Tricks)+1, o.Us-p.Us, o.Them-p.Them, o.Hand-p.Hand, 100*p.NatUs, 100*o.NatUs, 100*p.NatThem, 100*o.NatThem))
					}
				}
				err = d.Play(s, c)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	slices.Sort(lost)
	n := 0
	for _, l := range lost {
		if l > 0 {
			n++
		}
	}
	q := func(p float64) float64 { return lost[int(p*float64(len(lost)-1))] }
	t.Logf("%d graded cards, %d lose points; median %.1f, p90 %.1f, p99 %.1f, max %.1f", len(lost), n, q(.5), q(.9), q(.99), lost[len(lost)-1])
	slices.Sort(lines)
	slices.Reverse(lines)
	for _, l := range lines {
		t.Log(l)
	}
}

// TestGradeLevels plays games with a bot of each level at seat 0 (normaal
// bots elsewhere), grades its decisions as the review does and reports the
// numbers the review shows. The percentage must order the levels, and the
// verdicts of the review (reviewVerdict in games/klaverjas/web/js/rules.js,
// from 95% sterk gespeeld, from 82% goed gespeeld) must fit their averages.
func TestGradeLevels(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	var pcts [3]float64
	for lvl := Makkelijk; lvl <= Sterk; lvl++ {
		var games []float64
		var strong, missed, lucks []float64
		for gi := range *gradeGames {
			rng := rand.New(rand.NewPCG(uint64(lvl)*1000+uint64(gi), 65))
			var players [4]Player
			for s := range players {
				l := Normaal
				if s == 0 {
					l = lvl
				}
				players[s] = newPlayer(roster[(gi+s)%len(roster)], l, rng.Uint64(), defaultSearch)
			}
			var stake, lost, luck float64
			var nStrong, nMissed int
			for hand := range 16 {
				d := game.NewDeal(game.Seat(rng.IntN(4)), game.Shuffle(rng), game.TrumpMode(gi%2), game.Rules(hand%2), game.Suit(rng.IntN(4)))
				luck += HandLuck(d.View(0))
				for d.Phase() != game.PhaseDone {
					s := d.Turn()
					v := d.View(s)
					var c Choice
					var err error
					switch d.Phase() {
					case game.PhaseBid:
						c.Play = ptr(players[s].Bid(v))
						err = d.Bid(s, *c.Play)
					case game.PhaseTrump:
						c.Suit = ptr(players[s].ChooseTrump(v))
						err = d.ChooseTrump(s, *c.Suit)
					case game.PhasePlay:
						c.Card = ptr(players[s].Play(v))
						err = d.Play(s, *c.Card)
					}
					if err != nil {
						t.Fatal(err)
					}
					if s != 0 {
						continue
					}
					g := GradeChoice(v, c)
					stake += g.Stake
					lost += g.Lost
					if g.Lost > 0 {
						nMissed++
					}
					if g.Gain > 0 {
						nStrong++
					}
				}
			}
			games = append(games, 100*(1-lost/stake))
			strong = append(strong, float64(nStrong))
			missed = append(missed, float64(nMissed))
			lucks = append(lucks, luck/16)
		}
		pcts[lvl] = mean(games)
		t.Logf("%-9s %% %s; sterke zetten %s; laten liggen %s; kaarten %s", lvl,
			spread(games), spread(strong), spread(missed), spread(lucks))
	}
	if !(pcts[Sterk] > pcts[Normaal] && pcts[Normaal] > pcts[Makkelijk]) {
		t.Errorf("percentages do not order the levels: %.1f", pcts)
	}
	if !(pcts[Sterk] >= 95 && pcts[Normaal] >= 82 && pcts[Normaal] < 95 && pcts[Makkelijk] < 82) {
		t.Errorf("average percentages %.1f no longer fit the verdicts' bounds 82 and 95", pcts)
	}
}

func mean(xs []float64) float64 {
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

// spread shows the mean, and the minimum, quartiles and maximum.
func spread(xs []float64) string {
	s := slices.Sorted(slices.Values(xs))
	q := func(p float64) float64 { return s[int(p*float64(len(s)-1)+0.5)] }
	return strings.Join([]string{
		"gem " + ftoa(mean(xs)),
		"[" + ftoa(s[0]) + " " + ftoa(q(0.25)) + " " + ftoa(q(0.5)) + " " + ftoa(q(0.75)) + " " + ftoa(s[len(s)-1]) + "]",
	}, " ")
}

func ftoa(x float64) string { return strconv.FormatFloat(x, 'f', 1, 64) }
