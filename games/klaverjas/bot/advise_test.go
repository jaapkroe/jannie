package bot

import (
	"math"
	"reflect"
	"slices"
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
// two standard errors: then that card, with what it does better (searchWhy).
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
			"Speel ♠A: met ♠A wordt het verschil in dit potje 9 punten beter voor jullie dan met ♠8 (zonder nat), allemaal in de latere slagen."},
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
	if want := "Speel ♠H: met ♠H wordt het verschil in dit potje 8 punten beter voor jullie dan met ♥10 (zonder nat), allemaal in deze slag."; got != card("KS") || text != want {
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

// TestPairReason: the reason of a card against another in its layers, as
// the review gives it (the key, the fact the list shows with it, what a key
// on nat means, the other details, and its Line) and a hint (the key with
// the fact, else the first detail). The key is what the playouts do
// differently, also when the hand shows no clear difference, with the
// fact of the position that explains it; how often is a detail, with a
// chance of nat after it that moves by natNamed percentage points either
// way as the two are written (9 is not named, 10 is, also from a
// difference of 9.25), in its own sentence. Nat in the card's favour is
// the key when it is the only fact, its chance the fact, or when its part
// of the value is at least natLeads times what the event brings, the event
// and its fact then the fact; when one team goes nat either way, the key
// is what then comes to the other team. Without a fact there is no key,
// and a hint says how much better the difference with the opponents gets
// and in which tricks, or that nat and pit count. 400 fake playouts per
// card, well under a millisecond.
func TestPairReason(t *testing.T) {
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
	lastKey, lastSaid, lastFact := "Houd je ♠10, dan halen jullie vaker de laatste slag.",
		"Jullie halen de laatste slag in 60% van de gevallen als je ♠10 houdt, tegen 20% als je hem nu speelt.", "Na ♠A is ♠10 de hoogste schoppen die er nog is."
	ourChance, ourMeans := "Jullie gaan nat in 20% van de gevallen met ♠A, tegen 30% met ♠10.", "Gaan jullie nat, dan krijgen de tegenstanders alle punten en roem."
	ourNat := ourChance + " " + ourMeans
	ourNatUp := "Jullie gaan nat in 30% van de gevallen met ♠A, tegen 20% met ♠10. " + ourMeans
	theirChance, theirMeans := "De tegenstanders gaan nat in 45% van de gevallen met ♠A, tegen 34% met ♠10.", "Gaan zij nat, dan krijgen jullie alle punten en roem van het potje."
	pitNat := "Met ♠A halen jullie meer dan met ♠10 als je de kans op nat en pit meerekent."
	for _, c := range []struct {
		name     string
		a, b     []playEvent // ♠A, ♠10
		us, them [2]int      // nat in 400 deals with ♠A and with ♠10
		key      string
		layers   []string // the fact, what a key on nat means, the other details, each left out when empty
		tip      string   // the hint's reason, when not the key and the first layer
		line     Line
	}{
		{"the hand, what differs and the position's fact", last(240, 10), last(80, 0), [2]int{}, [2]int{},
			lastKey, []string{lastFact, lastSaid}, "", Line{Hand: 10, Split: true}},
		{"the hand and our nat after it", last(240, 10), last(80, 0), [2]int{80, 120}, [2]int{},
			lastKey, []string{lastFact, lastSaid, ourNat}, "", Line{Hand: 10, Split: true}},
		{"nat by 9 points: not named", last(240, 10), last(80, 0), [2]int{84, 120}, [2]int{},
			lastKey, []string{lastFact, lastSaid}, "", Line{Hand: 10, Split: true}},
		{"nat by 9.25 points, written 30% and 20%: named", last(240, 10), last(80, 0), [2]int{81, 118}, [2]int{},
			lastKey, []string{lastFact, lastSaid, ourNat}, "", Line{Hand: 10, Split: true}},
		{"the event leads, nat's part under twice what it brings (6 against 8)", last(240, 4), last(80, 0), [2]int{80, 120}, [2]int{},
			lastKey, []string{lastFact, lastSaid, ourNat}, "", Line{Hand: 4, Split: true}},
		{"nat leads, its part twice what the event brings or more (10 against 2): the event and its fact the fact", last(120, 0), last(80, 0),
			[2]int{80, 120}, [2]int{}, "Met ♠A gaan jullie minder vaak nat.",
			[]string{lastKey + " " + lastFact, ourNat, "Jullie halen de laatste slag in 30% van de gevallen als je ♠10 houdt, tegen 20% als je hem nu speelt."},
			"", Line{}},
		{"their roem, their nat up after it", theirRoem(88, 10), theirRoem(260, 0), [2]int{}, [2]int{180, 136},
			"Met ♠10 maken de tegenstanders later vaker roem.",
			[]string{"De tegenstanders maken later roem in 65% van de gevallen met ♠10, tegen 22% met ♠A.", theirChance + " " + theirMeans}, "", Line{Hand: 10, Split: true}},
		{"our nat up, named against", last(240, 10), last(80, 0), [2]int{120, 80}, [2]int{},
			lastKey, []string{lastFact, lastSaid, ourNatUp}, "", Line{Hand: 10, Split: true}},
		{"an event without a clear difference in the hand, nat after it", last(240, 0), last(80, 0), [2]int{80, 120}, [2]int{},
			lastKey, []string{lastFact, lastSaid, ourNat}, "", Line{}},
		{"nat alone: no fact, its chance a detail", nil, nil, [2]int{80, 120}, [2]int{}, "Met ♠A gaan jullie minder vaak nat.", []string{ourNat},
			"Met ♠A gaan jullie minder vaak nat. " + ourNat, Line{}},
		{"nat alone, they play", nil, nil, [2]int{}, [2]int{180, 136}, "Met ♠A gaan de tegenstanders vaker nat.", []string{theirChance + " " + theirMeans},
			"Met ♠A gaan de tegenstanders vaker nat. " + theirChance + " " + theirMeans, Line{}},
		{"nothing clear but our nat up", nil, nil, [2]int{120, 80}, [2]int{}, "", []string{ourNatUp}, pitNat, Line{}},
		{"they go nat either way", events(n, n, playEvent{roem: -20, raw: -40}, playEvent{}), nil, [2]int{}, [2]int{400, 400},
			"De tegenstanders gaan toch nat, dus alle punten en roem zijn voor jullie.",
			[]string{"Met ♠A valt er in deze slag vaker roem.", "De tegenstanders gaan nat in 100% van de gevallen, met ♠A en met ♠10.",
				"Er valt in deze slag roem in 100% van de gevallen met ♠A, tegen 0% met ♠10."}, "", Line{}},
		{"they go nat either way, nothing that differs", nil, nil, [2]int{}, [2]int{400, 384},
			"De tegenstanders gaan toch nat, dus alle punten en roem zijn voor jullie.", []string{"De tegenstanders gaan nat in 100% van de gevallen met ♠A, tegen 96% met ♠10."},
			"", Line{}},
		{"no clear difference in the hand, but in the playouts", last(240, 0), last(80, 0), [2]int{}, [2]int{},
			lastKey, []string{lastFact, lastSaid}, "", Line{}},
		{"the hand alone, in the later tricks", events(n, n, playEvent{raw: 10}, playEvent{}), nil, [2]int{}, [2]int{},
			"", nil, "Met ♠A wordt het verschil in dit potje 10 punten beter voor jullie dan met ♠10 (zonder nat), allemaal in de latere slagen.", Line{Hand: 10, Split: true}},
		{"the hand alone, in this trick and later", events(n, n, playEvent{now: -4, raw: 10}, playEvent{}), nil, [2]int{}, [2]int{},
			"", nil, "Met ♠A wordt het verschil in dit potje 10 punten beter voor jullie dan met ♠10 (zonder nat). In deze slag 4 punten slechter, in de latere slagen 14 beter.",
			Line{Hand: 10, Trick: -4, Split: true}},
		{"nothing clear", nil, nil, [2]int{}, [2]int{}, "", nil, pitNat, Line{}},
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
		tip := c.tip
		if tip == "" {
			tip = c.key + " " + c.layers[0]
		}
		if got := m.searchWhy(res, i, j); got != lower(tip) {
			t.Errorf("%s, the hint: got %q\nwant %q", c.name, got, lower(tip))
		}
		f := cardFacts(res, i, j)
		r := m.pairReason(res, i, j, f, -1)
		if layers := appendSome(nil, append([]string{r.fact}, r.more...)...); r.key != c.key || !slices.Equal(layers, c.layers) || f.line() != c.line {
			t.Errorf("%s, the review: got %q %q %+v\nwant %q %q %+v", c.name, r.key, layers, f.line(), c.key, c.layers, c.line)
		}
	}
}

// TestPositionFacts: the facts of the position a reason adds to what the
// playouts show, each a fact the player can check at the table and one
// that decides: who had the trick before the card (the mover last, so
// nobody can change it; none when the two do not differ in the trick),
// with the card that did not need to go on the partner's trick; that the
// card goes over the opponents' card on the table and the other does not;
// which cards still out make roem in this trick with the card, or which
// runs with a lead, and the player's own card that keeps the other card
// from one; no card still out of a suit nothing of which has been played;
// for the last trick no "hoogste" of a side ace, but that all trumps are
// out; a run the weaker option keeps as a fact about that choice; the
// cards' own facts, a side ace kept with no trump out, the highest trump
// kept (after a higher one played) and a lead of the last card of its
// suit, each only beside what it explains; and a trick whose points change
// sides. Built positions, well under a millisecond.
func TestPositionFacts(t *testing.T) {
	mover := func(voorhand game.Seat, spec [4]string, plays string) *mover {
		v := turnView(build(t, voorhand, spec, game.Hearts, game.Amsterdams, plays))
		v.Legal = legalCards(v)
		tab := tableFromView(&v)
		m := newMover(&tab, v.Seat, setOf(v.Hand), setOf(v.Legal), 0.5)
		return &m
	}
	// An opponent led ♦7 and the partner (seat 2) played ♦A; the mover
	// plays last.
	m := mover(1, [4]string{"TD 9D 7S 8S 9S TS JS QS", "7D", "AD", "8D"}, "7D AD 8D")
	if got := m.trickState(card("9D"), card("TD"), pairFacts{now: -10}); got != "Je maat had de slag al. Toch is ♦10 houden hier beter dan spekken." {
		t.Errorf("the partner's trick, ♦10 would have added points: %q", got)
	}
	if got := m.trickState(card("TD"), card("9D"), pairFacts{now: 10}); got != "Je maat had de slag al." {
		t.Errorf("the partner's trick: %q", got)
	}
	if got := m.trickState(card("9D"), card("TD"), pairFacts{now: 0.4}); got != "" {
		t.Errorf("no difference in the trick: %q", got)
	}
	// An opponent (seat 1) led ♦A.
	m = mover(1, [4]string{"TD 9D 7S 8S 9S TS JS QS", "AD", "7D", "8D"}, "AD 7D 8D")
	if got := m.trickState(card("9D"), card("TD"), pairFacts{now: -10}); got != "De tegenstanders hadden de slag al met ♦A." {
		t.Errorf("the opponents' trick: %q", got)
	}
	// An opponent led ♦B: ♦10 goes over it, ♦9 does not.
	m = mover(1, [4]string{"TD 9D 7S 8S 9S TS JS QS", "JD", "7D", "8D"}, "JD 7D 8D")
	if got := m.positionFact(event{kind: evTrick}, card("TD"), card("9D"), byNobody); got != "♦10 gaat over ♦B op tafel heen, ♦9 niet." {
		t.Errorf("over the card on the table: %q", got)
	}
	// Taking that trick instead of losing it: where its points go, as each
	// card makes them.
	if got := m.trickSwap(card("TD"), card("9D")); got != "Met ♦10 gaat deze slag met 12 punten naar jullie. Met ♦9 gaat hij met 2 punten naar de tegenstanders." {
		t.Errorf("the trick's points change sides: %q", got)
	}
	// With two players still to come, who add their cards: "minstens".
	m = mover(3, [4]string{"TD 9D 7S 8S 9S TS JS QS", "7D", "8D", "JD"}, "JD")
	if got := m.trickSwap(card("TD"), card("9D")); got != "Met ♦10 gaat deze slag met minstens 12 punten naar jullie. Met ♦9 gaat hij met minstens 2 punten naar de tegenstanders." {
		t.Errorf("players still to come: %q", got)
	}
	// Not leading, the last card of a suit says nothing about who takes
	// this trick.
	mt := mover(1, [4]string{"TD 9D KC 8S 9S TS JS QS", "JD", "7D", "8D"}, "JD 7D 8D")
	mt.hand, mt.unk = setOf(game.MustParseCards("TD KC")), setOf(game.MustParseCards("7S 8S 7H 8H"))
	if got := mt.decisiveFact(&event{kind: evTrick}, card("TD"), card("KC"), byPlayer); got != "♦10 gaat over ♦B op tafel heen, ♣H niet." {
		t.Errorf("the last club, not led: %q", got)
	}
	// An opponent (seat 3) led ♣9; ♣10 makes a run with ♣B or ♣8 still
	// out, ♠7 not. That the player has ♠8 and ♠9 says nothing: a spade on
	// a club trick draws no run.
	m = mover(3, [4]string{"TC 7S 8S 9S TS JS QS KS", "", "", "9C"}, "9C")
	if got := m.positionFact(event{kind: evRoemNow}, card("TC"), card("7S"), byNobody); got != "Valt ♣B of ♣8 nog in deze slag, dan maakt die met ♣10 erbij driekaart." {
		t.Errorf("roem with a card still out: %q", got)
	}
	// The mover leads: ♦8 makes a run with ♦7 and ♦9 or ♦9 and ♦10 still
	// out, ♣7 not.
	m = mover(0, [4]string{"8D 7C 7S 8S 9S TS JS QS", "", "", ""}, "")
	if got := m.positionFact(event{kind: evRoemNow}, card("8D"), card("7C"), byNobody); got != "Met ♦8 erbij kan in deze slag nog driekaart vallen, met ♦7 ♦8 ♦9 of ♦8 ♦9 ♦10." {
		t.Errorf("a run with a lead: %q", got)
	}
	// The opponents' roem later in a run with ♦8, which the weaker option
	// keeps: a fact about that choice, the player's or the rule's, and
	// with nobody's choice what that option does.
	for _, c := range []struct {
		worse chooser
		want  string
	}{
		{byPlayer, "♦9 en ♦7 zijn nog niet gespeeld. Je hield ♦8. Daarmee kan later ♦7 ♦8 ♦9 in één slag vallen."},
		{byRule, "♦9 en ♦7 zijn nog niet gespeeld. Met ♣7 had je ♦8 gehouden. Daarmee kan later ♦7 ♦8 ♦9 in één slag vallen."},
		{byNobody, "♦9 en ♦7 zijn nog niet gespeeld. Met ♣7 houd je ♦8. Daarmee kan later ♦7 ♦8 ♦9 in één slag vallen."},
	} {
		if got := m.positionFact(event{kind: evRoemLater, theirs: true}, card("8D"), card("7C"), c.worse); got != c.want {
			t.Errorf("their roem later, the weaker option chosen by %d: %q", c.worse, got)
		}
	}
	// A lead of ♦7 or ♦10 with ♦8 and ♦9 still out: both make a run with
	// those two, so that is no reason for the one.
	if got := mover(0, [4]string{"7D TD 7S 8S 9S TS JS QS", "", "", ""}, "").positionFact(event{kind: evRoemNow}, card("7D"), card("TD"), byNobody); got != "" {
		t.Errorf("a run the other card makes too: %q", got)
	}
	// Nothing of spades played yet: that ♠A is still out says nothing.
	if got := m.positionFact(event{kind: evLost, card: card("TS")}, card("7C"), card("8D"), byNobody); got != "" {
		t.Errorf("a card still out of a suit not played: %q", got)
	}
	// The last trick with every trump out: a side ace is always the
	// highest, the trumps decide; a 10 after its ace is played.
	m.hand, m.unk = setOf(game.MustParseCards("AS TS 8S")), setOf(game.MustParseCards("7S 9S 7D 8D 9D TD 7C 8C"))
	if got := m.positionFact(event{kind: evLast}, card("8S"), card("AS"), byNobody); got != "Alle troeven zijn al gespeeld." {
		t.Errorf("the last trick, a side ace: %q", got)
	}
	if got := m.positionFact(event{kind: evLast}, card("AS"), card("TS"), byNobody); got != "Na ♠A is ♠10 de hoogste schoppen die er nog is. Alle troeven zijn al gespeeld." {
		t.Errorf("the last trick, the 10 after the ace: %q", got)
	}
	// Who takes this trick, a lead of ♣H with no other club out: anyone
	// may trump it.
	ml := mover(0, [4]string{"KC QD 7S 8S 9S TS JS QS", "", "", ""}, "")
	ml.hand, ml.unk = setOf(game.MustParseCards("KC QD 7S")), setOf(game.MustParseCards("7D 9D 7H 8H JH"))
	if got := ml.decisiveFact(&event{kind: evTrick}, card("QD"), card("KC"), byPlayer); got != "♣H is de laatste klaveren die er nog is." {
		t.Errorf("the last card of its suit: %q", got)
	}
	// The cards' own facts beside any event, or beside nat: the side ace
	// kept with no trump out, and the highest trump still out kept.
	if got := m.decisiveFact(nil, card("8S"), card("AS"), byNobody); got != "♠A blijft de hoogste schoppen, en niemand anders heeft nog troef." {
		t.Errorf("a side ace kept with no trump out: %q", got)
	}
	if got := m.decisiveFact(&event{kind: evRoemLater, theirs: true}, card("8S"), card("AS"), byNobody); got != "" {
		t.Errorf("no trump out, beside an event it does not explain: %q", got)
	}
	m.hand, m.unk = setOf(game.MustParseCards("9H AS")), setOf(game.MustParseCards("7S 8S 7D"))
	if got := m.decisiveFact(nil, card("AS"), card("9H"), byNobody); got != "♥9 is de hoogste troef die er nog is." {
		t.Errorf("the highest trump kept: %q", got)
	}
	m.hand = setOf(game.MustParseCards("JH 9H"))
	if got := m.decisiveFact(nil, card("JH"), card("9H"), byNobody); got != "Na ♥B is ♥9 de hoogste troef die er nog is." {
		t.Errorf("the highest trump kept after the one played: %q", got)
	}
	// A higher card of the suit in the player's own hand: the 10 is not
	// the highest, or only after the ace played.
	m.hand, m.unk = setOf(game.MustParseCards("AC TC 7S")), setOf(game.MustParseCards("7C 8C 7D"))
	if got := m.decisiveFact(nil, card("7S"), card("TC"), byNobody); got != "" {
		t.Errorf("the ace of the suit still in hand: %q", got)
	}
	if got := m.decisiveFact(nil, card("AC"), card("TC"), byNobody); got != "Na ♣A is ♣10 de hoogste klaveren, en niemand anders heeft nog troef." {
		t.Errorf("the 10 after the ace played: %q", got)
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
	want := "Speel ♥10: de tegenstanders gaan toch nat, dus alle punten en roem zijn voor jullie. Met ♥10 valt er in deze slag vaker roem."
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
		if got := addedRoemNames(game.MustParseCards(c.before), []game.Card{card(c.c)}, game.Spades); got != c.want {
			t.Errorf("%s + %s: got %q, want %q", c.before, c.c, got, c.want)
		}
	}
}
