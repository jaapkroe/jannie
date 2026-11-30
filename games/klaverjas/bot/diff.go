package bot

import (
	"math"

	"jannie/games/klaverjas/game"
)

// What two cards do differently (games/klaverjas/README.md#package-bot).
// The value of a card says how much it brings, the parts in which tricks;
// neither says what happens. The search plays every card in the same
// deals, so per deal it keeps what a player can check at the table
// (playEvent): which of their own cards their team wins, who takes the
// card's own trick and who the last trick, and the roem of each team in
// the card's own trick and in the later ones. pairEvents compares two
// cards on these and gives every difference that is clear and large
// enough to be a reason, marked when it is about the later tricks alone
// and when its sentence is about the opponents; bestEvent picks the one
// that brings the most points. Clear and large enough is at least diffMin
// points on average and a quarter of what the one card brings more in
// points and roem (before nat and pit, which can turn a few points into a
// whole hand), and at least two standard errors of the paired difference. A
// difference has two sentences: a key without numbers, "Met ♦V halen
// jullie vaker deze slag.", and how often, a sentence of its own, "Jullie
// halen deze slag in 68% van de gevallen met ♦V, tegen 56% met ♣H.", the
// key's card first; a card of the two compared, played now with the one
// and kept with the other, in its own words ("Houd je ♦V, dan halen jullie
// vaker de laatste slag."). So a difference counts only when its shares,
// as written, go the same way by at least shareMin: "24% tegen 23%" is no
// reason, though more roem at a time may be.

// diffMin is the least a difference in the playouts must bring on average
// for pairEvents to give it, and shareMin the least, in percentage points,
// that its shares must differ by as written.
const (
	diffMin  = 2.0
	shareMin = 5
)

// pairStat is the mean of f with the playouts ea less f with eb, the same
// deals, and its standard error.
func pairStat(ea, eb []playEvent, f func(e playEvent) float64) (mean, se float64) {
	n := len(ea)
	if n == 0 || len(eb) != n {
		return 0, 0
	}
	var s, s2 float64
	for k := range n {
		d := f(ea[k]) - f(eb[k])
		s += d
		s2 += d * d
	}
	mean = s / float64(n)
	if n > 1 {
		se = math.Sqrt(max(s2/float64(n)-mean*mean, 0) / float64(n-1))
	}
	return mean, se
}

// share is the share of the playouts ev where f holds.
func share(ev []playEvent, f func(e playEvent) bool) float64 {
	k := 0
	for _, e := range ev {
		if f(e) {
			k++
		}
	}
	return float64(k) / float64(max(len(ev), 1))
}

// event is a difference the playouts of two cards show (see pairEvents):
// what it brings, what it is about (kind, theirs and card), and its two
// sentences: key, without numbers, and say, how often.
type event struct {
	gain     float64
	kind     eventKind
	theirs   bool      // roem: the opponents'
	card     game.Card // evLost: the player's card
	key, say string
}

// The kinds of events.
type eventKind uint8

const (
	evLost      eventKind = iota // a card of the player goes to the opponents
	evTrick                      // who takes the card's own trick
	evLast                       // who takes the last trick
	evRoemNow                    // roem in the card's own trick
	evRoemLater                  // roem in the later tricks
)

// bestEvent is the event of evs that brings the most; ok false without
// one.
func bestEvent(evs []event) (best event, ok bool) {
	for _, e := range evs {
		if !ok || e.gain > best.gain {
			best, ok = e, true
		}
	}
	return best, ok
}

// pairEvents is what playing a instead of b does clearly differently: ea
// and eb are their playouts in the same deals, hand the player's cards and
// trump the trump suit. A key sentence names the card that makes the
// difference: a for what it does better, b for what it does worse.
func pairEvents(a, b game.Card, ea, eb []playEvent, hand cardSet, trump game.Suit) []event {
	if len(ea) < 2 || len(eb) != len(ea) {
		return nil
	}
	raw, _ := pairStat(ea, eb, func(e playEvent) float64 { return float64(e.raw) })
	least := max(diffMin, raw/4)
	// gain is what f brings with a more than with b, and whether it is clear.
	gain := func(f func(e playEvent) float64) (float64, bool) {
		g, se := pairStat(ea, eb, f)
		return g, g >= least && g >= 2*se
	}
	as, bs := game.CardShortNL(a), game.CardShortNL(b)
	// often says how often what happens happens: in share s1 with what x1
	// says ("met ♦7"), in s2 with x2.
	often := func(what string, s1 float64, x1 string, s2 float64, x2 string) string {
		return what + " in " + percent(s1) + " van de gevallen " + x1 + ", tegen " + percent(s2) + " " + x2 + "."
	}
	ma, mb := "met "+as, "met "+bs
	now, kept := "als je hem nu speelt", "als je hem houdt"
	// more reports whether share sa is above sb by shareMin, as written.
	more := func(sa, sb float64) bool { return wholePercent(sa)-wholePercent(sb) >= shareMin }
	// won is what card c of the player brings: its points, for whichever
	// team wins its trick.
	won := func(c game.Card) func(e playEvent) float64 {
		p := float64(game.Points(c, trump))
		return func(e playEvent) float64 {
			if e.ours.has(c) {
				return p
			}
			return -p
		}
	}

	var evs []event
	add := func(g float64, ok bool, e event) {
		if ok {
			e.gain = g
			evs = append(evs, e)
		}
	}
	// cardLost adds card c of the player going to the opponents less often
	// with a, a gain of g: one of the two compared, played now with one and
	// kept with the other, has sentences of its own.
	cardLost := func(c game.Card, g float64, ok bool) {
		lost := func(e playEvent) bool { return !e.ours.has(c) }
		la, lb := share(ea, lost), share(eb, lost)
		cs := game.CardShortNL(c)
		goes := "Je " + cs + " gaat naar de tegenstanders"
		e := event{kind: evLost, card: c, key: "Met " + bs + " gaat je " + cs + " vaker naar de tegenstanders.", say: often(goes, lb, mb, la, ma)}
		switch c {
		case a:
			e.key, e.say = "Je "+cs+" gaat vaker naar de tegenstanders "+kept+".", often(goes, lb, kept, la, now)
		case b:
			e.key, e.say = "Je "+cs+" gaat vaker naar de tegenstanders "+now+".", often(goes, lb, now, la, kept)
		}
		add(g, ok && more(lb, la), e)
	}
	// The player's other cards, each on its own.
	for x := hand &^ bit(a) &^ bit(b); x != 0; x &= x - 1 {
		c := game.CardFromIndex(trailing(x))
		g, ok := gain(won(c))
		cardLost(c, g, ok)
	}
	// The two cards compared go together: one is played now and the other
	// later, so what one gains the other may lose. The sentence names the
	// one that gains, so that one must gain clearly and the other not lose
	// more than diffMin.
	wa, wb := won(a), won(b)
	if g, ok := gain(func(e playEvent) float64 { return wa(e) + wb(e) }); ok {
		ga, oka := gain(wa)
		gb, okb := gain(wb)
		c, okc, other := a, oka, gb
		if gb > ga {
			c, okc, other = b, okb, ga
		}
		cardLost(c, g, okc && other >= -diffMin)
	}
	// Who takes this trick: the points and roem in it.
	takes := func(c game.Card) func(e playEvent) bool { return func(e playEvent) bool { return e.ours.has(c) } }
	ta, tb := share(ea, takes(a)), share(eb, takes(b))
	g, ok := gain(func(e playEvent) float64 { return float64(e.now) })
	add(g, ok && more(ta, tb), event{kind: evTrick, key: "Met " + as + " halen jullie vaker deze slag.", say: often("Jullie halen deze slag", ta, ma, tb, mb)})
	last := func(e playEvent) bool { return e.last }
	la, lb := share(ea, last), share(eb, last)
	g, ok = gain(func(e playEvent) float64 {
		if e.last {
			return game.LastTrickBonus
		}
		return -game.LastTrickBonus
	})
	// The last trick is about the card kept: b, kept when a is played now.
	add(g, ok && more(la, lb), event{kind: evLast, key: "Houd je " + bs + ", dan halen jullie vaker de laatste slag.",
		say: often("Jullie halen de laatste slag", la, "als je "+bs+" houdt", lb, now)})
	// Roem, the opponents' and ours apart, in this trick and later: f is
	// ours, or minus theirs (theirs). Less of theirs is a gain, so its
	// sentence holds when its shares go down, and its key names b.
	roem := func(kind eventKind, theirs bool, f func(e playEvent) float64) {
		has := func(e playEvent) bool { return f(e) != 0 }
		sa, sb := share(ea, has), share(eb, has)
		g, ok := gain(f)
		who, card, s1, s2, x1, x2 := "jullie", as, sa, sb, ma, mb
		if theirs {
			who, card, s1, s2, x1, x2 = "de tegenstanders", bs, sb, sa, mb, ma
		}
		e := event{kind: kind, theirs: theirs, key: "Met " + card + " maken " + who + " vaker roem in deze slag.",
			say: often(capital(who)+" maken roem in deze slag", s1, x1, s2, x2)}
		if kind == evRoemLater {
			e.key, e.say = "Met "+card+" maken "+who+" later vaker roem.", often(capital(who)+" maken later roem", s1, x1, s2, x2)
		}
		add(g, ok && (theirs && more(sb, sa) || !theirs && more(sa, sb)), e)
	}
	roem(evRoemNow, true, func(e playEvent) float64 { return float64(min(e.roem, 0)) })
	roem(evRoemNow, false, func(e playEvent) float64 { return float64(max(e.roem, 0)) })
	roem(evRoemLater, true, func(e playEvent) float64 { return -float64(e.roemThem) })
	roem(evRoemLater, false, func(e playEvent) float64 { return float64(e.roemUs) })
	return evs
}
