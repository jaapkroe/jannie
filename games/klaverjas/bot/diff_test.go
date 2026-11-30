package bot

import (
	"testing"

	"jannie/games/klaverjas/game"
)

// events returns n playouts: the first k with ev, the rest with rest.
func events(n, k int, ev, rest playEvent) []playEvent {
	out := make([]playEvent, n)
	for i := range out {
		out[i] = rest
		if i < k {
			out[i] = ev
		}
	}
	return out
}

// TestPairEvents: the difference named is the one that brings the most, in
// the terms of a player's cards (one of the two compared in a sentence of
// its own), who takes this trick or the last one, or
// the roem of each team in this trick and later; only when it is at least
// diffMin and a quarter of what the card brings more in points and roem,
// clear of the noise of the sampled deals, and its shares as written differ
// by shareMin. The key and then how often, the key's card first. 100
// playouts per case, well under a millisecond.
func TestPairEvents(t *testing.T) {
	tc, nc, ec, as := card("TC"), card("9C"), card("8C"), card("AS")
	hand := bit(tc) | bit(nc) | bit(as)
	none := playEvent{}
	cases := []struct {
		name   string
		a, b   game.Card
		ea, eb []playEvent
		want   string
	}{
		{"the card kept is lost later", tc, nc,
			events(100, 50, playEvent{ours: bit(tc)}, none), events(100, 0, none, none),
			"Je ♣10 gaat vaker naar de tegenstanders als je hem houdt. Je ♣10 gaat naar de tegenstanders in 100% van de gevallen als je hem houdt, tegen 50% als je hem nu speelt."},
		{"the card played with the other, kept", nc, tc,
			events(100, 100, playEvent{ours: bit(tc)}, none), events(100, 50, playEvent{ours: bit(tc)}, none),
			"Je ♣10 gaat vaker naar de tegenstanders als je hem nu speelt. Je ♣10 gaat naar de tegenstanders in 50% van de gevallen als je hem nu speelt, tegen 0% als je hem houdt."},
		{"another card of the player", nc, tc,
			events(100, 80, playEvent{ours: bit(as)}, none), events(100, 20, playEvent{ours: bit(as)}, none),
			"Met ♣10 gaat je ♠A vaker naar de tegenstanders. Je ♠A gaat naar de tegenstanders in 80% van de gevallen met ♣10, tegen 20% met ♣9."},
		{"this trick", nc, ec,
			events(100, 70, playEvent{ours: bit(nc), now: 20}, none), events(100, 40, playEvent{ours: bit(ec), now: 20}, none),
			"Met ♣9 halen jullie vaker deze slag. Jullie halen deze slag in 70% van de gevallen met ♣9, tegen 40% met ♣8."},
		{"this trick, as often but more points in it", nc, ec,
			events(100, 100, playEvent{ours: bit(nc), now: 30}, none), events(100, 100, playEvent{ours: bit(ec), now: 20}, none), ""},
		{"a share by under shareMin", as, tc,
			events(100, 24, playEvent{roem: 50}, playEvent{}), events(100, 23, playEvent{roem: 20}, none), ""},
		{"the last trick", tc, nc,
			events(100, 60, playEvent{last: true}, none), events(100, 20, playEvent{last: true}, none),
			"Houd je ♣9, dan halen jullie vaker de laatste slag. Jullie halen de laatste slag in 60% van de gevallen als je ♣9 houdt, tegen 20% als je hem nu speelt."},
		{"their roem", as, tc,
			events(100, 5, playEvent{roem: -20}, none), events(100, 30, playEvent{roem: -20}, none),
			"Met ♣10 maken de tegenstanders vaker roem in deze slag. De tegenstanders maken roem in deze slag in 30% van de gevallen met ♣10, tegen 5% met ♠A."},
		{"our roem", as, tc,
			events(100, 25, playEvent{roem: 20}, none), events(100, 5, playEvent{roem: 20}, none),
			"Met ♠A maken jullie vaker roem in deze slag. Jullie maken roem in deze slag in 25% van de gevallen met ♠A, tegen 5% met ♣10."},
		{"their roem later", as, tc,
			events(100, 22, playEvent{roemThem: 20}, none), events(100, 65, playEvent{roemThem: 20}, none),
			"Met ♣10 maken de tegenstanders later vaker roem. De tegenstanders maken later roem in 65% van de gevallen met ♣10, tegen 22% met ♠A."},
		{"our roem later", as, tc,
			events(100, 36, playEvent{roemUs: 20}, none), events(100, 8, playEvent{roemUs: 20}, none),
			"Met ♠A maken jullie later vaker roem. Jullie maken later roem in 36% van de gevallen met ♠A, tegen 8% met ♣10."},
		{"the largest of two", tc, nc,
			events(100, 50, playEvent{ours: bit(tc), last: true}, none), events(100, 40, playEvent{last: true}, none),
			"Je ♣10 gaat vaker naar de tegenstanders als je hem houdt. Je ♣10 gaat naar de tegenstanders in 100% van de gevallen als je hem houdt, tegen 50% als je hem nu speelt."},
		{"under diffMin", tc, nc,
			events(100, 5, playEvent{last: true}, none), events(100, 0, none, none), ""},
		{"under a quarter of the points and roem", tc, nc,
			events(100, 50, playEvent{last: true, raw: 200}, none), events(100, 0, none, none), ""},
		{"a quarter of the points and roem, though nat makes the gap larger", tc, nc,
			events(100, 50, playEvent{last: true, raw: 40}, none), events(100, 0, none, none),
			"Houd je ♣9, dan halen jullie vaker de laatste slag. Jullie halen de laatste slag in 50% van de gevallen als je ♣9 houdt, tegen 0% als je hem nu speelt."},
		{"their roem, more of it but not more often", as, tc,
			events(100, 30, playEvent{roem: -20}, none), events(100, 30, playEvent{roem: -100}, none), ""},
		{"the card that gains, while the other loses", tc, as,
			events(100, 50, playEvent{ours: bit(tc)}, playEvent{ours: bit(tc) | bit(as)}), events(100, 0, none, playEvent{ours: bit(as)}), ""},
		{"one deal", tc, nc,
			events(1, 1, playEvent{last: true}, none), events(1, 0, none, none), ""},
		{"noise in a few deals", tc, nc,
			events(4, 1, playEvent{last: true}, none), events(4, 0, none, none), ""},
	}
	for _, c := range cases {
		got := ""
		if e, ok := bestEvent(pairEvents(c.a, c.b, c.ea, c.eb, hand, game.Diamonds)); ok {
			got = e.key + " " + e.say
		}
		if got != c.want {
			t.Errorf("%s: got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// TestEventsGame: two decisions of a game alone with bots (2 November
// 2026, seed 255714528), rebuilt as dealt, where the comment asked what
// the numbers meant. In hand 1 the last trick is the opponents' (the last trump is
// theirs), so ♣10 is lost when kept; in hand 10 ♥10 led into the boer
// gives 10-boer-vrouw roem.
func TestEventsGame(t *testing.T) {
	v := dealt(t, 2, game.Diamonds, [4]string{"8D AH 9H 7D 9C QS TC TD", "QD AC 7C KS QC 8C TH KH", "9S QH TS KC JS 7S 8H AS", "9D KD AD JH JC JD 8S 7H"},
		game.Diamonds, "JD 8D QD 7S 9D 7D TH 8H AD TD KH 9S 8S QS KS AS QH 7H AH 7C 9H 8C KC JH JC")
	want := "♣10 brengt gemiddeld 12,6 punten meer dan ♣9, met de kans op nat meegerekend. " +
		"Je ♣10 gaat vaker naar de tegenstanders als je hem houdt. ♣A is nog niet gespeeld. " +
		"Je ♣10 gaat naar de tegenstanders in 100% van de gevallen als je hem houdt, tegen 51% als je hem nu speelt."
	if got := optionWhy(t, Explain(v), "9C"); got != want {
		t.Errorf("hand 1, ♣9: got %q\nwant %q", got, want)
	}

	v = dealt(t, 3, game.Hearts, [4]string{"QD 9H AH KC 9S TC TH 8S", "JD 8H AD KH 7S 8C 7D QS", "QC 7H TS KD 8D TD 9C JS", "AS 7C KS AC 9D JH QH JC"},
		game.Hearts, "")
	// ♥A brings more mostly through nat, by 3 percentage points: no
	// clear difference in the hand, nat not named, so the roem is the reason.
	key, fact := "met ♥10 maken de tegenstanders vaker roem in deze slag.", "Met ♥10 erbij kan in deze slag nog driekaart vallen, met ♥10 ♥B ♥V."
	why := key + " " + fact
	e := Explain(v)
	if a := Advise(v); a.Card == nil || *a.Card != card("AH") || a.Text != "Speel ♥A: "+why {
		t.Errorf("hand 10, the hint: got %v %q\nwant ♥A %q", a.Card, a.Text, "Speel ♥A: "+why)
	}
	want = "♥A brengt gemiddeld 8,4 punten meer dan ♥10, met de kans op nat meegerekend. " + capital(key) + " " + fact +
		" De tegenstanders maken roem in deze slag in 30% van de gevallen met ♥10, tegen 5% met ♥A."
	if got := optionWhy(t, e, "TH"); got != want {
		t.Errorf("hand 10, ♥10: got %q\nwant %q", got, want)
	}
	if got := optionWhy(t, e, "AH"); got != "" {
		t.Errorf("hand 10, ♥A is the best, but has a reason: %q", got)
	}
	// The best is clearly better than ♦V, but not by two standard errors:
	// the note on noise is about that, before what differs.
	want = "♥A brengt gemiddeld 5,2 punten meer dan ♦V, met de kans op nat meegerekend. " +
		"Dat verschil is kleiner dan twee keer de standaardfout en kan toeval zijn. " +
		"Met ♦V gaat je ♥10 vaker naar de tegenstanders. Je ♥10 gaat naar de tegenstanders in 38% van de gevallen met ♦V, tegen 0% met ♥A."
	if got := optionWhy(t, e, "QD"); got != want {
		t.Errorf("hand 10, ♦V: got %q\nwant %q", got, want)
	}
}

// optionWhy is the reason of card c's row in explanation e.
func optionWhy(t *testing.T, e Explanation, c string) string {
	t.Helper()
	for _, o := range e.Options {
		if o.Card != nil && *o.Card == card(c) {
			return o.Why
		}
	}
	t.Fatalf("no option %s in %+v", c, e.Options)
	return ""
}

// dealt is the view of the player on turn in a deal of four as dealt by
// dealer with turned suit turned (Utrechts, Amsterdams), voorhand choosing
// trump, after plays.
func dealt(t *testing.T, dealer game.Seat, turned game.Suit, hands [4]string, trump game.Suit, plays string) game.View {
	t.Helper()
	var cards [4][]game.Card
	for s, h := range hands {
		cards[s] = game.MustParseCards(h)
	}
	d := game.NewDealFor(4, dealer, cards, nil, game.Utrechts, game.Amsterdams, turned)
	if err := d.ChooseTrump(d.Voorhand(), trump); err != nil {
		t.Fatal(err)
	}
	for _, c := range game.MustParseCards(plays) {
		if err := d.Play(d.Turn(), c); err != nil {
			t.Fatal(err)
		}
	}
	return turnView(d)
}
