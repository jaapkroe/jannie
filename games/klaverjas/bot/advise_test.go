package bot

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"jannie/games/klaverjas/game"
)

func TestPairSE(t *testing.T) {
	// Per-world values 10 20 30 40 and 8 18 28 44: differences 2 2 2 -4,
	// mean 0.5, sample variance 9, so the standard error is 1.5.
	a, b := []int64{10, 20, 30, 40}, []int64{8, 18, 28, 44}
	res := []playResult{{card: card("AS")}, {card: card("8S")}}
	for w := range a {
		res[0].total += a[w]
		res[1].total += b[w]
		d := a[w] - b[w]
		res[0].diffSq[1] += d * d
		res[1].diffSq[0] += d * d
	}
	res[0].n, res[1].n = 4, 4
	if se := pairSE(res, 0, 1); math.Abs(se-1.5) > 1e-9 {
		t.Errorf("pairSE = %v, want 1.5", se)
	}
	if se := pairSE(res, 1, 0); math.Abs(se-1.5) > 1e-9 {
		t.Errorf("pairSE is not symmetric: %v", se)
	}
	if se := pairSE(res, 0, 0); se != 0 {
		t.Errorf("pairSE of a card with itself = %v", se)
	}
}

// TestSearchPairStats: searchPlay's squared differences are symmetric and
// consistent with the totals (Σd² ≥ (Σd)²/n), and they, the parts and the
// playouts' events (one per world) do not depend on the number of
// goroutines.
func TestSearchPairStats(t *testing.T) {
	_, v := benchViews()
	tab := tableFromView(&v)
	var runs [2][]playResult
	for k, workers := range []int{1, 4} {
		runs[k] = searchPlay(&v, &tab, searchConfig{playWorlds: 64, workers: workers, points: true}, 99, 0.5)
	}
	res := runs[0]
	if len(res) < 3 {
		t.Fatalf("want a view with at least 3 legal cards, got %d", len(res))
	}
	for i := range res {
		if !reflect.DeepEqual(res[i], runs[1][i]) {
			t.Errorf("result %d differs with 4 workers: %+v vs %+v", i, res[i], runs[1][i])
		}
		if len(res[i].ev) != res[i].n {
			t.Errorf("result %d: %d events for %d worlds", i, len(res[i].ev), res[i].n)
		}
		if res[i].diffSq[i] != 0 {
			t.Errorf("diffSq[%d][%d] = %d", i, i, res[i].diffSq[i])
		}
		for j := range res {
			if res[i].diffSq[j] != res[j].diffSq[i] {
				t.Errorf("diffSq not symmetric at %d,%d", i, j)
			}
			d := float64(res[i].total - res[j].total)
			if float64(res[i].diffSq[j])*float64(res[i].n) < d*d-1e-6 {
				t.Errorf("diffSq[%d][%d] = %d below (Σd)²/n = %.1f", i, j, res[i].diffSq[j], d*d/float64(res[i].n))
			}
		}
	}
}

func TestBestResultTies(t *testing.T) {
	res := []playResult{{card: card("9H"), total: 100}, {card: card("7H"), total: 100}, {card: card("8H"), total: 100}, {card: card("AS"), total: 90}}
	if got := res[bestResult(res, card("AS"), game.Spades)].card; got != card("7H") {
		t.Errorf("equal totals went to %v, want the cheapest card ♥7", got)
	}
	if got := res[bestResult(res, card("8H"), game.Spades)].card; got != card("8H") {
		t.Errorf("equal totals went to %v, want the preferred card ♥8", got)
	}
	// Trump is dearer than a side card of the same rank.
	res = []playResult{{card: card("7S"), total: 50}, {card: card("7H"), total: 50}}
	if got := res[bestResult(res, card("AD"), game.Spades)].card; got != card("7H") {
		t.Errorf("equal totals went to %v, want the side card ♥7 before trump", got)
	}
	res[0].total++
	if got := res[bestResult(res, card("7H"), game.Spades)].card; got != card("7S") {
		t.Errorf("a higher total lost to the tie-break: %v", got)
	}
}

// fakeResults returns search results for v.Legal with the given mean per
// card (others 0), every pair with standard error se.
func fakeResults(v *game.View, means map[string]float64, se float64) []playResult {
	const n = 400
	res := make([]playResult, len(v.Legal))
	for i, c := range v.Legal {
		res[i] = playResult{card: c, n: n, total: int64(math.Round(means[c.String()] * n))}
	}
	for i := range res {
		for j := range res {
			if i == j {
				continue
			}
			d := float64(res[i].total-res[j].total) / n
			res[i].diffSq[j] = int64(math.Round(n * (se*se*(n-1) + d*d)))
		}
	}
	return res
}

// TestAddParts: the pit bonus is its own part, whoever makes it, and a hand
// that goes nat counts whole under nat: the points and the roem no longer
// count apart. The parts sum to the value less what was scored before.
func TestAddParts(t *testing.T) {
	start := [2][2]int{{41, 8}, {20, 0}}
	for _, c := range []struct {
		name         string
		points, roem [2]int
		r            game.HandResult
		v            int
		want         [numParts]int64
	}{
		{"made", [2]int{100, 62}, [2]int{20, 0}, game.HandResult{PitTeam: -1}, 58,
			[numParts]int64{partPointsNow: -8, partPointsLater: 13, partRoemNow: 20, partRoemLater: -20}},
		{"they go nat", [2]int{110, 52}, [2]int{20, 20}, game.HandResult{Nat: true, PitTeam: -1}, 202,
			[numParts]int64{partNat: 149}},
		{"we go nat", [2]int{52, 110}, [2]int{20, 20}, game.HandResult{Nat: true, PitTeam: -1}, -202,
			[numParts]int64{partNat: -255}},
		{"our pit", [2]int{162, 0}, [2]int{20, 0}, game.HandResult{Pit: true, PitTeam: 0}, 282,
			[numParts]int64{partPointsNow: -8, partPointsLater: 137, partRoemNow: 20, partRoemLater: -20, partPit: 100}},
		{"their pit and we go nat", [2]int{0, 162}, [2]int{0, 20}, game.HandResult{Nat: true, Pit: true, PitTeam: 1}, -282,
			[numParts]int64{partNat: -235, partPit: -100}},
	} {
		var p [numParts]int64
		mid := [2][2]int{{start[0][0], start[0][1] + 8}, {start[1][0] + 20, 0}}
		addParts(&p, start, mid, [2][2]int{c.points, c.roem}, &c.r, c.v, 0)
		if p != c.want {
			t.Errorf("%s: parts %v, want %v", c.name, p, c.want)
		}
	}
}

// TestTeachPick: the hint is the rule-based card with the reason of its
// rule, unless the search rates another card higher by teachTolerance and
// two standard errors: then that card, with what it does better (pairWhy).
// Never a false kleintje boer.
func TestTeachPick(t *testing.T) {
	// Partner led ♠V and an opponent trumped: ♠A or ♠8 into a lost trick.
	d := build(t, 1, [4]string{"", "QS", "TC AH KH QH JH TH 9H 8H", "8S AS 7D 8D 9D TD JD QD"}, game.Clubs, game.Amsterdams, "QS TC")
	v := turnView(d)
	v.Legal = legalCards(v)
	tab := tableFromView(&v)
	m := newMover(&tab, v.Seat, setOf(v.Hand), setOf(v.Legal), 0.5)
	pref, r := m.decide()
	duck := "Speel ♠8: je kunt de slag niet winnen, dus geef zo weinig mogelijk weg. ♠8 is niets waard."
	cases := []struct {
		name     string
		gap, se  float64
		want     string
		wantText string
	}{
		{"noise: the rule's card", 3, 0.5, "8S", duck},
		{"within two standard errors", 9, 6, "8S", duck},
		{"a clear gain: the search's card, and where it gains", 9, 1, "AS",
			"Speel ♠A: met ♠A lopen de latere slagen beter voor jullie dan met ♠8."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := fakeResults(&v, map[string]float64{"AS": 20 + c.gap, "8S": 20}, c.se)
			withEvents(res, map[string][]playEvent{"AS": events(400, 0, playEvent{}, playEvent{raw: int16(c.gap)})})
			got, text := teachPick(&m, res, pref, r)
			if got != card(c.want) || text != c.wantText {
				t.Errorf("got %v %q\nwant %v %q", got, text, c.want, c.wantText)
			}
		})
	}

	// The maker's first lead without the trump boer: ♣7 would read as
	// kleintje boer. The search rates it best, but the hint does not lie.
	d = build(t, 0, [4]string{"7C KS QS 8S 9D 8D AH TH", "", "", ""}, game.Diamonds, game.Amsterdams, "")
	v = turnView(d)
	v.Legal = legalCards(v)
	tab = tableFromView(&v)
	m = newMover(&tab, v.Seat, setOf(v.Hand), setOf(v.Legal), 0.5)
	pref, r = m.decide()
	if pref != card("TH") || !m.fakeSignal(card("7C")) {
		t.Fatalf("setup: pref %v, ♣7 fake %v", pref, m.fakeSignal(card("7C")))
	}
	res := fakeResults(&v, map[string]float64{"7C": 36, "KS": 30, "TH": 22}, 0.5)
	withEvents(res, map[string][]playEvent{"KS": events(400, 0, playEvent{}, playEvent{ours: bit(card("KS")), now: 8, raw: 8}),
		"TH": events(400, 0, playEvent{}, playEvent{ours: bit(card("TH"))})})
	got, text := teachPick(&m, res, pref, r)
	if want := "Speel ♠H: met ♠H halen jullie in deze slag meer punten dan met ♥10."; got != card("KS") || text != want {
		t.Errorf("got %v %q\nwant ♠H %q", got, text, want)
	}
}

// withEvents gives the cards of fake results the playouts evs, and the
// others as many empty ones.
func withEvents(res []playResult, evs map[string][]playEvent) {
	for i := range res {
		if ev, ok := evs[res[i].card.String()]; ok {
			res[i].ev = ev
		} else {
			res[i].ev = make([]playEvent, res[i].n)
		}
	}
}

// TestPairWhy: the reason of a card against another, as a hint gives it
// and as the review does with its Line. The difference in the hand comes
// first, with what the playouts do differently, then a chance of nat that
// moves by natNamed percentage points either way as the two are written
// (9 is not named, 10 is, also from a difference of 9.25); nat alone when
// the hand shows no clear difference and nat moves in the card's favour;
// what comes to the other team when one goes nat either way; a trick given
// up only with what comes back in the later tricks; without a fact, the
// later tricks, or this trick as the team its points go to. 400 fake
// playouts per card, well under a millisecond.
func TestPairWhy(t *testing.T) {
	d := build(t, 0, [4]string{"AS TS 8S 7D 9D 7C 8C 9C", "", "", ""}, game.Hearts, game.Amsterdams, "")
	v := turnView(d)
	v.Legal = legalCards(v)
	tab := tableFromView(&v)
	m := newMover(&tab, v.Seat, setOf(v.Hand), setOf(v.Legal), 0.5)
	const n = 400
	last := func(k int, raw int16) []playEvent {
		return events(n, k, playEvent{last: true, raw: raw}, playEvent{raw: raw})
	}
	theirRoem := func(k int, raw int16) []playEvent {
		return events(n, k, playEvent{roemThem: 20, raw: raw}, playEvent{raw: raw})
	}
	lastSaid := "Jullie halen de laatste slag in 60% van de gevallen met ♠A, tegen 20% met ♠10."
	for _, c := range []struct {
		name        string
		a, b        []playEvent // ♠A, ♠10
		us, them    [2]int      // nat in 400 deals with ♠A and with ♠10
		tip, review string
		line        Line
	}{
		{"the hand and what differs", last(240, 10), last(80, 0), [2]int{}, [2]int{},
			lastSaid, lastSaid, Line{Hand: 10}},
		{"the hand and nat", last(240, 10), last(80, 0), [2]int{80, 120}, [2]int{},
			lastSaid + " Jullie gaan zo ook minder vaak nat (20% tegen 30%).", lastSaid + " Jullie gaan zo ook minder vaak nat.",
			Line{Hand: 10, Nat: [2]int{30, 20}}},
		{"nat by 9 points: not named", last(240, 10), last(80, 0), [2]int{84, 120}, [2]int{},
			lastSaid, lastSaid, Line{Hand: 10}},
		{"nat by 9.25 points, written 30% and 20%: named", last(240, 10), last(80, 0), [2]int{81, 118}, [2]int{},
			lastSaid + " Jullie gaan zo ook minder vaak nat (20% tegen 30%).", lastSaid + " Jullie gaan zo ook minder vaak nat.",
			Line{Hand: 10, Nat: [2]int{30, 20}}},
		{"their nat after their roem", theirRoem(88, 10), theirRoem(260, 0), [2]int{}, [2]int{180, 136},
			"De tegenstanders maken later in het potje roem in 22% van de gevallen met ♠A, tegen 65% met ♠10. Zij gaan zo ook vaker nat (45% tegen 34%).",
			"De tegenstanders maken later in het potje roem in 22% van de gevallen met ♠A, tegen 65% met ♠10. Zij gaan zo ook vaker nat.",
			Line{Hand: 10, NatThem: [2]int{34, 45}}},
		{"their nat after another fact", last(240, 10), last(80, 0), [2]int{}, [2]int{180, 136},
			lastSaid + " De tegenstanders gaan zo ook vaker nat (45% tegen 34%).", lastSaid + " De tegenstanders gaan zo ook vaker nat.",
			Line{Hand: 10, NatThem: [2]int{34, 45}}},
		{"nat alone", last(240, 0), last(80, 0), [2]int{80, 120}, [2]int{},
			"Met ♠A gaan jullie minder vaak nat (20% tegen 30%).", "Met ♠A gaan jullie minder vaak nat.", Line{Nat: [2]int{30, 20}}},
		{"nat alone, they play", nil, nil, [2]int{}, [2]int{180, 136},
			"Met ♠A gaan de tegenstanders vaker nat (45% tegen 34%).", "Met ♠A gaan de tegenstanders vaker nat.", Line{NatThem: [2]int{34, 45}}},
		{"they go nat either way", events(n, n, playEvent{roem: -20, raw: -40}, playEvent{}), nil, [2]int{}, [2]int{400, 400},
			"De tegenstanders gaan toch nat (100%). Dan krijgen jullie alle punten en roem, ook die van hen. Met ♠A valt er in deze slag roem in 100% van de gevallen, tegen 0% met ♠10.",
			"De tegenstanders gaan toch nat (100%). Dan krijgen jullie alle punten en roem, ook die van hen. Met ♠A valt er in deze slag roem in 100% van de gevallen, tegen 0% met ♠10.",
			Line{}},
		{"less in this trick, more later", events(n, 240, playEvent{last: true, now: -10, raw: 10}, playEvent{now: -10, raw: 10}), last(80, 0),
			[2]int{}, [2]int{},
			"In deze slag brengt ♠A minder op, maar dat haal je later terug. " + lastSaid, "In deze slag brengt ♠A minder op, maar dat haal je later terug. " + lastSaid,
			Line{Hand: 10}},
		{"the trick given away", events(n, 240, playEvent{last: true, raw: 10}, playEvent{raw: 10}),
			events(n, 80, playEvent{ours: bit(card("TS")), now: 20, last: true}, playEvent{ours: bit(card("TS")), now: 20}), [2]int{}, [2]int{},
			"Met ♠A geef je deze slag vaker weg, maar dat haal je later terug. " + lastSaid, "Met ♠A geef je deze slag vaker weg, maar dat haal je later terug. " + lastSaid,
			Line{Hand: 10}},
		{"less in this trick, nothing clear later", events(n, n, playEvent{now: -10, raw: 10}, playEvent{}), nil, [2]int{}, [2]int{},
			"Met ♠A lopen de latere slagen beter voor jullie dan met ♠10.", "Met ♠A lopen de latere slagen beter voor jullie dan met ♠10.", Line{Hand: 10}},
		{"more of this trick for us", events(n, n, playEvent{ours: bit(card("AS")), now: 10, raw: 10}, playEvent{}),
			events(n, n, playEvent{ours: bit(card("TS"))}, playEvent{}), [2]int{}, [2]int{},
			"Met ♠A halen jullie in deze slag meer punten dan met ♠10.", "Met ♠A halen jullie in deze slag meer punten dan met ♠10.", Line{Hand: 10}},
		{"less of this trick for the opponents", events(n, n, playEvent{now: -2, raw: 10}, playEvent{}),
			events(n, n, playEvent{now: -12}, playEvent{}), [2]int{}, [2]int{},
			"Met ♠A gaan er in deze slag minder punten naar de tegenstanders dan met ♠10.",
			"Met ♠A gaan er in deze slag minder punten naar de tegenstanders dan met ♠10.", Line{Hand: 10}},
		{"our nat up, named too", last(240, 10), last(80, 0), [2]int{120, 80}, [2]int{},
			lastSaid + " Jullie gaan zo wel vaker nat (30% tegen 20%).", lastSaid + " Jullie gaan zo wel vaker nat.",
			Line{Hand: 10, Nat: [2]int{20, 30}}},
		{"their nat down after their roem", theirRoem(88, 10), theirRoem(260, 0), [2]int{}, [2]int{136, 180},
			"De tegenstanders maken later in het potje roem in 22% van de gevallen met ♠A, tegen 65% met ♠10. Zij gaan zo wel minder vaak nat (34% tegen 45%).",
			"De tegenstanders maken later in het potje roem in 22% van de gevallen met ♠A, tegen 65% met ♠10. Zij gaan zo wel minder vaak nat.",
			Line{Hand: 10, NatThem: [2]int{45, 34}}},
		{"nothing clear but our nat up", nil, nil, [2]int{120, 80}, [2]int{},
			"Met ♠A halen jullie meer dan met ♠10 als je de kans op nat en pit meerekent. Jullie gaan zo wel vaker nat (30% tegen 20%).",
			"Met ♠A halen jullie meer dan met ♠10 als je de kans op nat en pit meerekent. Jullie gaan zo wel vaker nat.", Line{Nat: [2]int{20, 30}}},
		{"no clear difference in the hand, but in the playouts", last(240, 0), last(80, 0), [2]int{}, [2]int{}, lastSaid, lastSaid, Line{}},
		{"nothing clear", nil, nil, [2]int{}, [2]int{},
			"Met ♠A halen jullie meer dan met ♠10 als je de kans op nat en pit meerekent.",
			"Met ♠A halen jullie meer dan met ♠10 als je de kans op nat en pit meerekent.", Line{}},
	} {
		res := fakeResults(&v, map[string]float64{"AS": 40, "TS": 30}, 1)
		evs := map[string][]playEvent{}
		if c.a != nil {
			evs["AS"] = c.a
		}
		if c.b != nil {
			evs["TS"] = c.b
		}
		withEvents(res, evs)
		i, j := resultIndex(res, card("AS")), resultIndex(res, card("TS"))
		res[i].out.natUs, res[j].out.natUs = c.us[0], c.us[1]
		res[i].out.natThem, res[j].out.natThem = c.them[0], c.them[1]
		if got := m.searchWhy(res, i, j); got != lower(c.tip) {
			t.Errorf("%s, the hint: got %q\nwant %q", c.name, got, lower(c.tip))
		}
		f := cardFacts(res, i, j)
		if got, line := m.reviewWhy(res, i, j, f), f.line(); got != c.review || line != c.line {
			t.Errorf("%s, the review: got %q %+v\nwant %q %+v", c.name, got, line, c.review, c.line)
		}
	}
}

// TestNatEitherWay: the opponents go nat whatever the player does, so the
// 20 roem that ♥10 adds to their trick comes back with everything else.
// The gain is in nat: both teams have a trick, so there is no pit left.
func TestNatEitherWay(t *testing.T) {
	d := build(t, 1, [4]string{
		"8H JD TH 9H 7D AC QS JC",
		"TS TD TC JH 8C 7H 9D 9C",
		"7S AS KC 8S AD KD KS AH",
		"QH 9S 7C QC QD JS 8D KH",
	}, game.Hearts, game.Amsterdams, "8C KC 7C JC AD 8D 7D 9D AS 9S QS TS KS JS JD 7H JH AH QH")
	v := turnView(d)
	a := Advise(v)
	want := "Speel ♥10: de tegenstanders gaan toch nat (100%). Dan krijgen jullie alle punten en roem, ook die van hen. " +
		"Met ♥10 valt er in deze slag roem in 100% van de gevallen, tegen 0% met ♥8."
	if a.Card == nil || *a.Card != card("TH") || a.Text != want {
		t.Errorf("got %v %q\nwant ♥10 %q", a.Card, a.Text, want)
	}
	// The sheet shows that all of it is in nat.
	for _, o := range Explain(v).Options {
		if want := o.Value - 53; o.Parts[partNat] != want {
			t.Errorf("%v: nat part %v, want %v", *o.Card, o.Parts[partNat], want)
		}
	}
}

// TestEquivalentPick: between cards that win and lose alike, the hint and
// sterk keep the rule-based card unless the search tells them apart: with
// ♠A and ♠10 the 10 goes first.
func TestEquivalentPick(t *testing.T) {
	d := build(t, 0, [4]string{"AS TS 8S 7D 9D 7C 8C 9C", "", "", ""}, game.Hearts, game.Amsterdams, "")
	v := turnView(d)
	v.Legal = legalCards(v)
	tab := tableFromView(&v)
	m := newMover(&tab, v.Seat, setOf(v.Hand), setOf(v.Legal), 0.5)
	pref := m.choose()
	if pref != card("TS") || !m.equivalent(card("AS"), card("TS")) || m.equivalent(card("TS"), card("8S")) {
		t.Fatalf("setup: pref %v, ♠A ♠10 equivalent %v, ♠10 ♠8 %v", pref, m.equivalent(card("AS"), card("TS")), m.equivalent(card("TS"), card("8S")))
	}
	for _, c := range []struct {
		name    string
		ace, se float64
		want    string
	}{
		{"within the tolerance", 34, 1, "TS"},
		{"within two standard errors", 38, 5, "TS"},
		{"a clear gain", 38, 1, "AS"},
	} {
		res := fakeResults(&v, map[string]float64{"AS": c.ace, "TS": 30}, c.se)
		if got, _ := teachPick(&m, res, pref, ruleCash); got != card(c.want) {
			t.Errorf("%s: hint %v, want %v", c.name, got, c.want)
		}
		if got := res[sterkPick(&m, res, pref)].card; got != card(c.want) {
			t.Errorf("%s: sterk %v, want %v", c.name, got, c.want)
		}
	}
}

// TestSterkReason: when sterk's card is not the one the search values most,
// the reasoning sheet says why: a false signal it does not give for so
// little, or the rule-based card kept as close enough; and the hint that
// keeps the rule-based card says why too.
func TestSterkReason(t *testing.T) {
	// Partner's ♦A has the trick; the mover cannot follow. ♣7 would say
	// "I have the highest club" (opseinen), without the ace and the 10.
	d := build(t, 1, [4]string{"KS QS 7C 8C 9C JC 8H 7H", "7D", "AD", "8D"}, game.Hearts, game.Amsterdams, "7D AD 8D")
	v := turnView(d)
	v.Legal = legalCards(v)
	tab := tableFromView(&v)
	m := newMover(&tab, v.Seat, setOf(v.Hand), setOf(v.Legal), 0.5)
	if !m.falseLow(card("7C")) || m.lieGain(card("KS")) != 0 {
		t.Fatalf("setup: ♣7 false low %v, ♠H lie gain %v", m.falseLow(card("7C")), m.lieGain(card("KS")))
	}
	res := fakeResults(&v, map[string]float64{"7C": 40, "KS": 30}, 1)
	i, why := sterkChoose(&m, res, card("KS"))
	if res[i].card != card("KS") {
		t.Fatalf("sterk %v, want ♠H", res[i].card)
	}
	want := "♣7 is volgens de berekening 10,0 punten beter dan ♠H, maar je maat zou ♣7 lezen als “speel klaveren, daar heb ik de hoogste van” (opseinen), " +
		"en die heb je niet. Een vals sein speelt Sterk pas als het minstens 20 punten meer oplevert."
	if got := m.sterkReason(res, i, why); got != want {
		t.Errorf("false signal:\n got %q\nwant %q", got, want)
	}
	res = fakeResults(&v, map[string]float64{"7C": 55, "KS": 30}, 1)
	if i, why := sterkChoose(&m, res, card("KS")); res[i].card != card("7C") || m.sterkReason(res, i, why) != "" {
		t.Errorf("a clear gain: sterk %v, reason %q", res[i].card, m.sterkReason(res, i, why))
	}
	// Just short of the gain: the difference is rounded down.
	res = fakeResults(&v, map[string]float64{"7C": 49.96, "KS": 30}, 1)
	if i, why := sterkChoose(&m, res, card("KS")); !strings.HasPrefix(m.sterkReason(res, i, why), "♣7 is volgens de berekening 19,9 punten beter") {
		t.Errorf("just short: %q", m.sterkReason(res, i, why))
	}

	// Every side card a false signal: Normaal's ♣7 is valued above the best
	// honest card ♥V (a trump), which took the place of ♣8, so sterk plays ♣7.
	d = build(t, 1, [4]string{"7C 8C JH 9H AH TH KH QH", "7D", "AD", "8D"}, game.Hearts, game.Amsterdams, "7D AD 8D")
	v = turnView(d)
	v.Legal = legalCards(v)
	tab = tableFromView(&v)
	m = newMover(&tab, v.Seat, setOf(v.Hand), setOf(v.Legal), 0.5)
	if pref := m.choose(); pref != card("7C") || !m.falseLow(card("8C")) {
		t.Fatalf("setup: Normaal %v, ♣8 false low %v", pref, m.falseLow(card("8C")))
	}
	res = fakeResults(&v, map[string]float64{"8C": 40.5, "7C": 40, "QH": 39}, 1)
	i, why = sterkChoose(&m, res, card("7C"))
	want = "♣8 is volgens de berekening 1,5 punten beter dan ♥V, maar je maat zou ♣8 lezen als “speel klaveren, daar heb ik de hoogste van” (opseinen), " +
		"en die heb je niet. Een vals sein speelt Sterk pas als het minstens 20 punten meer oplevert. ♣7, de kaart van Normaal, is ook een vals sein, maar de berekening zet die hoger dan ♥V: die speelt Sterk."
	if got := m.sterkReason(res, i, why); res[i].card != card("7C") || got != want {
		t.Errorf("Normaal above the honest card: sterk %v\n got %q\nwant %q", res[i].card, got, want)
	}

	// ♠A and ♠10 win and lose alike: sterk keeps the rule's ♠10 within the
	// hints' tolerance.
	d = build(t, 0, [4]string{"AS TS 8S 7D 9D 7C 8C 9C", "", "", ""}, game.Hearts, game.Amsterdams, "")
	v = turnView(d)
	v.Legal = legalCards(v)
	tab = tableFromView(&v)
	m = newMover(&tab, v.Seat, setOf(v.Hand), setOf(v.Legal), 0.5)
	res = fakeResults(&v, map[string]float64{"AS": 34, "TS": 30}, 1)
	i, why = sterkChoose(&m, res, card("TS"))
	want = "♠10 en ♠A winnen en verliezen even vaak, en ♠A is volgens de berekening 4,0 punten beter, minder dan 5 punten: dan speelt Sterk de kaart van Normaal."
	if got := m.sterkReason(res, i, why); res[i].card != card("TS") || got != want {
		t.Errorf("alike: sterk %v\n got %q\nwant %q", res[i].card, got, want)
	}
	res = fakeResults(&v, map[string]float64{"AS": 30.5, "8S": 30}, 1)
	i, why = sterkChoose(&m, res, card("8S"))
	want = "♠A is volgens de berekening minder dan 1 punt beter: dan speelt Sterk de kaart van Normaal."
	if got := m.sterkReason(res, i, why); res[i].card != card("8S") || got != want {
		t.Errorf("noise: sterk %v\n got %q\nwant %q", res[i].card, got, want)
	}

	// Sterk plays ♠A, 3 points over the rule's ♠8: the hint keeps ♠8.
	res = fakeResults(&v, map[string]float64{"AS": 33, "8S": 30}, 1)
	si, j := sterkPick(&m, res, card("8S")), resultIndex(res, card("8S"))
	if hint, _ := teachPick(&m, res, card("8S"), ruleCash); res[si].card != card("AS") || hint != card("8S") {
		t.Fatalf("sterk %v, hint %v", res[si].card, hint)
	}
	want = "De kaart van Sterk is volgens de berekening 3,0 punten beter dan de kaart van Normaal, minder dan 5 punten: dan blijft de tip bij die kaart."
	if got := hintKeptReason(res, si, j); got != want {
		t.Errorf("hint kept:\n got %q\nwant %q", got, want)
	}
	res = fakeResults(&v, map[string]float64{"AS": 40, "8S": 30}, 8)
	if got := hintKeptReason(res, resultIndex(res, card("AS")), resultIndex(res, card("8S"))); !strings.Contains(got, "minder dan twee keer de standaardfout van dat verschil (16,0 punten)") {
		t.Errorf("hint kept within two standard errors: %q", got)
	}
}

// TestAddedRoemNames: the names add up to the roem a card adds, also when
// it turns roem already in the trick into more.
func TestAddedRoemNames(t *testing.T) {
	cases := []struct{ before, c, want string }{
		{"8H 9H", "TH", "driekaart"},
		{"QS 8D", "KS", "stuk"},
		{"TS JS QS", "KS", "vierkaart en stuk in plaats van driekaart"},
		{"TH JH QH", "9H", "vierkaart in plaats van driekaart"},
	}
	for _, c := range cases {
		if got := addedRoemNames(game.MustParseCards(c.before), card(c.c), game.Spades); got != c.want {
			t.Errorf("%s + %s: got %q, want %q", c.before, c.c, got, c.want)
		}
	}
}
