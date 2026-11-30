package bot

import (
	"bufio"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"jannie/games/klaverjas/game"
)

var identityOut = flag.String("identity.out", "", "TestIdentity: write the record of decisions to this file")

// TestIdentity records, for many seeded deals at tables of two, three and
// four in both trump modes and both rule sets, the decision of every level
// at every turn, the hints, grades and explanations, and the raw search
// statistics, to the file named by -identity.out. A change that must not
// alter any decision (a speed-up) leaves the file byte for byte the same.
// Run it before the change and after it, and compare (/src is the
// repository inside scripts/go). What the review makes of a grade (its
// kind, a fout's rule-based option, the reason and Line) and the figures
// of the hand (Outcome.Hand) close their lines after " | ", so a change of
// texts or kinds alone can be compared with that part and the quoted
// texts left out:
//
//	scripts/go test -run '^TestIdentity$' ./games/klaverjas/bot -args -identity.out=/src/id-before.txt
//	scripts/go test -run '^TestIdentity$' ./games/klaverjas/bot -args -identity.out=/src/id-after.txt
//	cmp id-before.txt id-after.txt
//	texts() { sed -E 's/ \| .*//; s/"([^"\\]|\\.)*"//g' "$1"; }; cmp <(texts id-before.txt) <(texts id-after.txt)
//
// Skipped without the flag; it takes about half a minute.
func TestIdentity(t *testing.T) {
	if *identityOut == "" {
		t.Skip("needs -identity.out")
	}
	f, err := os.Create(*identityOut)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	defer w.Flush()
	saveA, saveG := adviseSearch, gradeSearch
	defer func() { adviseSearch, gradeSearch = saveA, saveG }()
	fallbacks.Store(0)

	small := searchConfig{playWorlds: 40, trumpWorlds: 32}
	for i := range 192 {
		cfg := small
		if i < 8 {
			cfg = defaultSearch // a few at the production size
		}
		adviseSearch = searchConfig{playWorlds: cfg.playWorlds, trumpWorlds: cfg.trumpWorlds, points: true}
		gradeSearch = adviseSearch
		gradeSearch.workers = 1
		identityFour(w, i, cfg)
	}
	for i := range 96 {
		cfg := small
		if i < 4 {
			cfg = defaultSearch
		}
		identitySmall(w, 3, i, cfg)
		identitySmall(w, 2, i, cfg)
	}
	fmt.Fprintf(w, "fallbacks %d\n", fallbacks.Load())
}

// identityPlayers returns a player per seat and level, with seeds from i.
func identityPlayers(i int, cfg searchConfig) [4][3]*player {
	var ps [4][3]*player
	for s := range ps {
		for l := range ps[s] {
			ps[s][l] = newPlayer(roster[(i+s+l)%len(roster)], Level(l), uint64(i*16+s*4+l), cfg)
		}
	}
	return ps
}

func fmtChoice(c Choice) string {
	switch {
	case c.Card != nil:
		return "c" + c.Card.String()
	case c.Suit != nil:
		return "s" + c.Suit.String()
	case c.Play != nil:
		return fmt.Sprint("p", *c.Play)
	}
	return "-"
}

// fmtOutcome is o without the hand, which goes after " | " (fmtHands).
func fmtOutcome(o Outcome) string {
	return fmt.Sprintf("{%v %v %v %v}", o.Us, o.Them, o.NatUs, o.NatThem)
}

// fmtHands is the hands of outcomes os.
func fmtHands(os ...Outcome) string {
	h := make([]float64, len(os))
	for i, o := range os {
		h[i] = o.Hand
	}
	return fmt.Sprint(h)
}

// optionOutcome is the outcome of option x among the options of g; zero
// without it.
func optionOutcome(g Grade, x Choice) Outcome {
	for _, o := range g.Options {
		if fmtChoice(o.Choice) == fmtChoice(x) {
			return o.Outcome
		}
	}
	return Outcome{}
}

// fmtGrade is grade g of choice c. The outcomes of the choice and of the
// option it is measured against, and of a fout's rule-based option, come
// from the options, as the grade carried them before it left them there.
func fmtGrade(g Grade, c Choice) string {
	var b strings.Builder
	var played, other Outcome
	switch {
	case g.Lost > 0:
		played, other = optionOutcome(g, c), optionOutcome(g, g.Better)
	case g.Gain > 0:
		played, other = optionOutcome(g, c), optionOutcome(g, g.Obvious)
	}
	fmt.Fprintf(&b, "{%v %v %v %s %s %q %v %s %s}", g.Stake, g.Lost, g.Gain, fmtChoice(g.Better), fmtChoice(g.Obvious), g.Text, g.Nat,
		fmtOutcome(played), fmtOutcome(other))
	hands := []Outcome{played, other}
	if len(g.Options) > 0 {
		fmt.Fprintf(&b, " worlds=%d", g.Worlds)
		for _, o := range g.Options {
			fmt.Fprintf(&b, " [%s %v %v %s]", fmtChoice(o.Choice), o.Value, o.SE, fmtOutcome(o.Outcome))
			hands = append(hands, o.Outcome)
		}
	}
	fmt.Fprintf(&b, " | kind=%q", g.Kind)
	if f := g.Fault; g.Kind == KindFault {
		rule := optionOutcome(g, f.Rule)
		fmt.Fprintf(&b, " fault=%s %v %s", fmtChoice(f.Rule), f.Points, fmtOutcome(rule))
		hands = append(hands, rule)
	}
	fmt.Fprintf(&b, " why=%q fact=%q means=%q more=%q line=%+v hands=%s", g.Why, g.Fact, g.Means, g.More, g.Line, fmtHands(hands...))
	return b.String()
}

func fmtAdvice(a Advice) string {
	return fmt.Sprintf("%s %q", fmtChoice(Choice{a.Card, a.Suit, a.Play}), a.Text)
}

func fmtExplain(e Explanation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "n=%s rule=%q st=%s hint=%s %q worlds=%d", fmtChoice(e.Normaal), e.Rule, fmtChoice(e.Sterk), fmtChoice(e.Hint), e.HintText, e.Worlds)
	var hands []Outcome
	for _, o := range e.Options {
		fmt.Fprintf(&b, " [%s %v %v %s %v]", fmtChoice(o.Choice), o.Value, o.SE, fmtOutcome(o.Outcome), o.Parts)
		hands = append(hands, o.Outcome)
	}
	fmt.Fprintf(&b, " | hands=%s", fmtHands(hands...))
	return b.String()
}

// fmtOut is o as %v printed it before outcome had its hand.
func fmtOut(o outcome) string { return fmt.Sprintf("{%d %d %d %d}", o.us, o.them, o.natUs, o.natThem) }

// fmtResults is res without the hand sums, and those (for after " | ").
func fmtResults(res []playResult) (string, string) {
	var b strings.Builder
	hands := make([]int64, len(res))
	for i, r := range res {
		fmt.Fprintf(&b, " %v:%d/%d %s %v %v", r.card, r.total, r.n, fmtOut(r.out), r.diffSq, r.parts)
		hands[i] = r.out.hand
	}
	return b.String(), fmt.Sprint(hands)
}

// fmtStats is the option stats st as %+v printed them before outcome had
// its hand and optionStats handSq, and those (for after " | ").
func fmtStats(st ...optionStats) (string, string) {
	var b, h strings.Builder
	for i, o := range st {
		if i > 0 {
			b.WriteByte(' ')
			h.WriteByte(' ')
		}
		fmt.Fprintf(&b, "{total:%d n:%d made:%d out:{us:%d them:%d natUs:%d natThem:%d} diffSq:%v}", o.total, o.n, o.made,
			o.out.us, o.out.them, o.out.natUs, o.out.natThem, o.diffSq)
		fmt.Fprintf(&h, "%d %v", o.out.hand, o.handSq)
	}
	return b.String(), h.String()
}

// identityFour plays deal i at a table of four.
func identityFour(w *bufio.Writer, i int, cfg searchConfig) {
	rng := rand.New(rand.NewPCG(uint64(i), 77))
	mode, rules := game.TrumpMode(i%2), game.Rules(i/2%2)
	var sig *game.Signals
	switch i / 4 % 3 {
	case 1:
		sig = &game.Signals{Aas: true, KleintjeBoer: true, HoogLaag: true, BoerOverBoer: true}
	case 2:
		sig = &game.Signals{}
	}
	d := game.NewDeal(game.Seat(rng.IntN(4)), game.Shuffle(rng), mode, rules, game.Suit(rng.IntN(4)))
	ps := identityPlayers(i, cfg)
	fmt.Fprintf(w, "four %d mode=%v rules=%v sig=%v dealer=%d\n", i, mode, rules, sig, d.Dealer())
	view := func(s game.Seat) game.View {
		v := d.View(s)
		v.Signals = sig
		return v
	}
	if i%8 == 0 {
		for s := range game.Seat(4) {
			fmt.Fprintf(w, " luck %d %v\n", s, HandLuck(view(s)))
		}
	}
	for step := 0; d.Phase() != game.PhaseDone; step++ {
		s := d.Turn()
		v := view(s)
		lv := (i + int(s)) % 3
		fmt.Fprintf(w, " %d seat=%d phase=%s", step, s, v.Phase)
		var c Choice
		hands := ""
		switch v.Phase {
		case game.PhaseBid:
			var bids [3]bool
			for l := range bids {
				bids[l] = ps[s][l].Bid(v)
			}
			fmt.Fprintf(w, " bids=%v", bids)
			yes, no := searchBid(&v, cfg, uint64(i)<<8|uint64(step), 0.3)
			var st string
			st, hands = fmtStats(yes, no)
			fmt.Fprintf(w, " search=%s", st)
			c.Play = &bids[lv]
		case game.PhaseTrump:
			var suits [3]game.Suit
			for l := range suits {
				suits[l] = ps[s][l].ChooseTrump(v)
			}
			fmt.Fprintf(w, " trumps=%v", suits)
			stats := searchTrump(&v, cfg, uint64(i)<<8|uint64(step), 0.8)
			st, h := fmtStats(stats[:]...)
			fmt.Fprintf(w, " search=[%s]", st)
			c.Suit, hands = &suits[lv], h
		case game.PhasePlay:
			var cards [3]game.Card
			for l := range cards {
				cards[l] = ps[s][l].Play(v)
			}
			fmt.Fprintf(w, " legal=%v cards=%v", v.Legal, cards)
			if len(v.Legal) > 1 {
				tab := tableFromView(&v)
				var res string
				res, hands = fmtResults(searchPlay(&v, &tab, cfg, uint64(i)<<8|uint64(step), 0.9))
				fmt.Fprintf(w, " search=%s", res)
			}
			if ch, ok := SignalChance(v, cards[2]); ok {
				fmt.Fprintf(w, " chance=%+v", ch)
			}
			c.Card = &cards[lv]
		}
		if hands != "" {
			fmt.Fprintf(w, " | hands=%s", hands)
		}
		fmt.Fprintf(w, "\n  advise %s\n  grade %s\n  explain %s\n", fmtAdvice(Advise(v)), fmtGrade(GradeChoice(v, c), c), fmtExplain(Explain(v)))
		var err error
		switch v.Phase {
		case game.PhaseBid:
			err = d.Bid(s, *c.Play)
		case game.PhaseTrump:
			err = d.ChooseTrump(s, *c.Suit)
		case game.PhasePlay:
			err = d.Play(s, *c.Card)
			if d.Current().Complete() {
				tv := view(s)
				fmt.Fprintf(w, "  trick %+v %q\n", TrickSignals(tv), ExplainTrick(tv.Tricks[len(tv.Tricks)-1], tv.Trump, [4]string{"a", "b", "c", "d"}))
			}
		}
		if err != nil {
			panic(err)
		}
	}
	fmt.Fprintf(w, " result %+v\n", d.Result())
}

// identitySmall plays deal i at a table of n (two or three).
func identitySmall(w *bufio.Writer, n, i int, cfg searchConfig) {
	rng := rand.New(rand.NewPCG(uint64(i), uint64(n)))
	mode, rules := game.TrumpMode(i%2), game.Rules(i/2%2)
	hands, talon := game.ShuffleFor(n, rng)
	d := game.NewDealFor(n, game.Seat(rng.IntN(n)), hands, talon, mode, rules, game.Suit(rng.IntN(4)))
	ps := identityPlayers(i, cfg)
	fmt.Fprintf(w, "small%d %d mode=%v rules=%v dealer=%d\n", n, i, mode, rules, d.Dealer())
	for step := 0; d.Phase() != game.PhaseDone; step++ {
		s := d.Turn()
		v := d.View(s)
		v.HandNo = 1
		lv := (i + int(s)) % 3
		fmt.Fprintf(w, " %d seat=%d phase=%s", step, s, v.Phase)
		var err error
		switch v.Phase {
		case game.PhaseAuction:
			var bids [3]int
			for l := range bids {
				bids[l] = ps[s][l].Auction(v)
			}
			fmt.Fprintf(w, " auction=%v", bids)
			for l := range bids {
				var made, total int
				for _, x := range ps[s][l].est.deals {
					made, total = made+x.made, total+x.total
				}
				fmt.Fprintf(w, " est%d=%d/%d/%d", l, len(ps[s][l].est.deals), made, total)
			}
			err = d.Auction(s, bids[lv])
		case game.PhaseDiscard:
			var ds [3][2]game.Card
			for l := range ds {
				ds[l] = ps[s][l].Discard(v)
			}
			fmt.Fprintf(w, " discards=%v", ds)
			err = d.Discard(s, ds[lv][:])
		case game.PhaseBid:
			var bids [3]bool
			for l := range bids {
				bids[l] = ps[s][l].Bid(v)
			}
			fmt.Fprintf(w, " bids=%v", bids)
			if n == 2 {
				stats := twoSearch(&v, cfg, uint64(i)<<8|uint64(step), 0.7, func(game.Suit) bool { return true })
				st, _ := fmtStats(stats[:]...)
				fmt.Fprintf(w, " search=[%s]", st)
			}
			err = d.Bid(s, bids[lv])
		case game.PhaseTrump:
			var suits [3]game.Suit
			for l := range suits {
				suits[l] = ps[s][l].ChooseTrump(v)
			}
			fmt.Fprintf(w, " trumps=%v", suits)
			if n == 2 {
				stats := twoSearch(&v, cfg, uint64(i)<<8|uint64(step), 0.7, func(game.Suit) bool { return true })
				st, _ := fmtStats(stats[:]...)
				fmt.Fprintf(w, " search=[%s]", st)
			} else {
				stats := soloSearch(&v, cfg, uint64(i)<<8|uint64(step), func(game.Suit) bool { return true })
				st, _ := fmtStats(stats[:]...)
				fmt.Fprintf(w, " search=[%s]", st)
			}
			err = d.ChooseTrump(s, suits[lv])
		case game.PhasePlay:
			var cards [3]game.Card
			for l := range cards {
				cards[l] = ps[s][l].Play(v)
			}
			fmt.Fprintf(w, " legal=%v cards=%v", v.Legal, cards)
			if len(v.Legal) > 1 {
				res, _ := fmtResults(smallSearchPlay(&v, cfg, uint64(i)<<8|uint64(step), 0.2))
				fmt.Fprintf(w, " search=%s", res)
			}
			err = d.Play(s, cards[lv])
		}
		fmt.Fprintln(w)
		if err != nil {
			panic(err)
		}
	}
	fmt.Fprintf(w, " result %+v\n", d.Result())
}
