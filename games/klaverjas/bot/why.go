package bot

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"jannie/games/klaverjas/game"
)

// The reasons of play hints and of the review
// (games/klaverjas/README.md#package-bot). A hint gives the reason of what
// chose its card: the rule of the rule-based policy (ruleWhy), or, for a
// card the search rates clearly higher, what it does better than the rule's
// card (searchWhy). A reason of the search is about a pair of cards of one
// search (pairReason), and each reader names the pair its decision was
// made on: the hint the sterk card against the rule's, the review a
// verbeterpunt's better card against the card played and a strong move's
// card played against the rule's, the reasoning sheet the best card
// against each other one. It has layers: a key sentence without numbers,
// what happens differently at the table (pairEvents), or the chance of nat
// when that carries the most; the one fact of the position that the
// player can check and that decides (positionFact, trickState); and the
// details: how often, each chance of nat that moves by natNamed percentage
// points either way, as the chance itself with what nat means, and what
// the card signals (pairSignal). The review's list shows the key and the
// fact, its replay all of it with the figures under them (Line); a hint
// gives the key with the fact. A rule's reason is also the reason of
// a fout in the review, under the card played, so it names its card, and
// says what tells it apart from another legal card that would do the same:
// a higher card that wins too stays in hand (otherWinners,
// higherTrumpsKept), another card would add roem (roemRisk). What a card
// signals at the table is added as a note that names it (signalNote).
// Sentences are short, not chained with a colon or a semicolon (but before
// the words of a signal), and say "van de gevallen", not "verdelingen".

// ruleWhy is the reason of rule r for card c, the text after "Speel ♠V: ".
func (m *mover) ruleWhy(c game.Card, r rule) string {
	t := m.t
	cs := game.CardShortNL(c)
	switch r {
	case ruleOnly:
		if m.hand.count() == 1 {
			return "dat is je laatste kaart."
		}
		return onlyCardReason(t, m.hand, m.seat, c) + "."
	case ruleAskedTrump:
		return "je maat vroeg met een kleintje om troef (kleintje boer), dus speel troef naar je maat toe."
	case ruleKleintjeBoer:
		return "met een kleintje laat je je maat weten dat jij de troefboer hebt (kleintje boer). Neemt je maat de slag, dan speelt die troef terug."
	case rulePullTrump:
		return highestTrump(c, "jullie spelen, dus haal de troeven van de tegenstanders eruit.")
	case rulePullLow:
		return "jullie spelen, dus haal de troeven van de tegenstanders eruit." + m.higherTrumpsKept(c)
	case ruleDefendTrump:
		return highestTrump(c, "als tegenpartij kom je meestal niet met troef uit, "+
			"maar zo pak je de slag en haal je troeven weg bij de spelende partij.")
	case ruleCash:
		return m.cashWhy(c)
	case ruleLead:
		return m.leadWhy(c) + m.signalNote(c)
	case ruleTrumpNotFake:
		return "met een kleintje van een bijkleur zou je kleintje boer seinen (“ik heb de troefboer”), maar die heb je niet. Met troef gebeurt dat niet."
	case ruleOnlyTrumps:
		return "je hebt alleen nog troef."
	case ruleSmear:
		return m.partnerHas() + ", dus spek hem. " + m.smearWhy(c) + m.signalNote(c)
	case ruleThrow:
		text := m.partnerHas()
		if why := m.keptWhy(m.richest(), c, false); why != "" {
			text += ", maar " + why
		}
		return text + ". " + m.discardWhy(c, false) + m.signalNote(c)
	case ruleSecure:
		return "je maat heeft de slag nog niet zeker. Met " + cs + " neem je hem over" + m.unbeaten(c) + "." + m.trickWorth(c) +
			m.otherWinners(c, true, true) + m.roemNote(c)
	case ruleThrowUnsure:
		return "je maat heeft de slag nog niet zeker, dus geef er geen punten bij. " + m.discardWhy(c, false) + m.roemRisk(c) + m.signalNote(c)
	case ruleLastWin:
		return "je speelt als laatste, dus met " + cs + " is de slag van jou." + m.trickWorth(c) + m.otherWinners(c, false, true) + m.roemNote(c)
	case ruleSafeWin:
		if c.Suit == t.trump && t.led() != t.trump {
			return "je kunt niet bekennen. Met " + cs + " troef je in, en niemand na je kan nog overtroeven." + m.trickWorth(c) +
				m.otherWinners(c, true, false) + m.roemNote(c)
		}
		return "met " + cs + " pak je de slag" + m.unbeaten(c) + "." + m.trickWorth(c) + m.otherWinners(c, true, false) + m.roemNote(c)
	case ruleCheapRuff:
		return "je kunt niet bekennen en de slag is weinig waard, dus troef met je laagste troef die wint." + m.higherTrumpsKept(c) + m.roemNote(c)
	case ruleForcedWin:
		if c.Suit == t.trump && t.led() != t.trump {
			return "je kunt niet bekennen en moet troeven. Met je laagste troef die wint neem je de slag voorlopig." + m.roemNote(c)
		}
		return "elke kaart die je mag spelen gaat er voorlopig overheen, en " + cs + " kost het minst." + m.roemNote(c)
	}
	// ruleDuck
	head := "je kunt de slag niet winnen"
	if _, ok := m.bestWinner(false, false); ok {
		head = "je kunt de slag niet zeker winnen, want na jou kan er nog iemand overheen"
	}
	return head + ", dus geef zo weinig mogelijk weg. " + m.discardWhy(c, true) + m.signalNote(c)
}

// cashWhy is the reason for cashing c, a side card that no outstanding card
// beats: with its ace in hand the 10 goes first.
func (m *mover) cashWhy(c game.Card) string {
	suit := game.SuitNameNL(c.Suit)
	if ace := aceOf(c.Suit); c.Rank == game.Ten && m.hand.has(ace) {
		as := game.CardShortNL(ace)
		text := "je hebt " + as + " zelf, dus de 10 wint net zo goed."
		if n, _, _ := m.openRuns(c); n > 0 && m.noRuns(ace) {
			text += " Met de 10 kan er nog roem in de slag komen, met de aas niet."
		}
		return text + " Daarna is je " + as + " de hoogste " + suit + "."
	}
	cs, out := game.CardShortNL(c), m.unk.inSuit(c.Suit)
	high := cs + " is de hoogste " + suit + " die er nog is."
	if c.Rank == game.Ace { // always the highest: what is still out of the suit decides
		switch n := out.count(); n {
		case 0:
			high = "niemand anders heeft nog " + suit + "."
		case 1:
			high = game.CardShortNL(game.CardFromIndex(trailing(out))) + " is de enige " + suit + " die nog buiten is."
		default:
			high = "er zijn nog " + strconv.Itoa(n) + " " + suit + " buiten."
		}
	}
	switch {
	case !m.oppsMayTrump():
		return high + " De tegenstanders hebben geen troef meer, dus dat is een zekere slag."
	case out.count() < 2: // fewer than two cards of the suit out: an opponent has none
		return high + " Hoe later je " + cs + " speelt, hoe meer spelers kunnen troeven."
	}
	return high + " Haal de slag binnen voordat iemand kan troeven."
}

// highestTrump is rest, a rule's reason for leading c, the highest trump
// still out, after saying so unless it always is (the boer): "♥9 is de
// hoogste troef die er nog is. Jullie spelen, …".
func highestTrump(c game.Card, rest string) string {
	if c.Rank == game.Jack {
		return rest
	}
	return game.CardShortNL(c) + " is de hoogste troef die er nog is. " + capital(rest)
}

// leadWhy is the reason of leadCost for c, the cheapest sensible lead: the
// bonus that c got, or that it is cheap.
func (m *mover) leadWhy(c game.Card) string {
	s := c.Suit
	suit := game.SuitNameNL(s)
	if plain, _ := m.cheapestLead(false); plain != c {
		// The roem term decided: the lead without it gives the opponents
		// roem, or c brings roem for us.
		if m.leadRoem(plain) < 0 {
			return "met " + game.CardShortNL(plain) + " kunnen de tegenstanders in deze slag roem maken, want " + m.runCards(plain) + "."
		}
		return "met " + game.CardShortNL(c) + " kan er in deze slag roem bij komen voor jullie, want " + m.runCards(c) + "."
	}
	if hi, ok := m.partnerHigh(s); ok && !m.oppMayRuff(s) {
		return m.partnerSaid(hi) + "."
	}
	if p := m.partner(); m.voidIn(p, s) && m.mayTrump(p) && !m.oppMayRuff(s) {
		return "je maat heeft geen " + suit + " meer en kan troeven."
	}
	if low := cheapest(m.legal.appendCards(nil), m.t.trump); low != c && m.fakeSignal(low) {
		return "met " + game.CardShortNL(low) + " zou je kleintje boer seinen (“ik heb de troefboer”), maar die heb je niet."
	}
	if m.hand.countSuit(s) == 1 && m.hand.inSuit(m.t.trump) != 0 {
		return "dit is je laatste " + suit + ". Dan ben je die kleur kwijt en kun je later troeven."
	}
	if c.Rank <= game.Nine {
		return "een lage kaart kost weinig, en je hoge kaarten bewaar je voor later."
	}
	return "dit is je goedkoopste uitkomst. Je hogere kaarten bewaar je voor later."
}

// runCards says which cards still out could make roem with c in its
// trick, the highest first: "♠B, ♠10 en ♠9 zijn nog in het spel".
func (m *mover) runCards(c game.Card) string {
	_, cards, _ := m.openRuns(c)
	names := cardNames(highRank(cards))
	if len(names) == 1 {
		return names[0] + " is nog in het spel"
	}
	return joinNL(names) + " zijn nog in het spel"
}

// partnerHas opens the reason for a card on the partner's trick that the
// policy counts as safe: sure, or only a trump can still take it.
func (m *mover) partnerHas() string {
	if m.certain(m.t.best) {
		return "je maat heeft de slag zeker"
	}
	return "je maat heeft de slag (alleen een troef kan er nog overheen)"
}

// unbeaten says, after "daarmee pak je de slag", who can still beat c, a
// safe winner: nobody, or only a trump.
func (m *mover) unbeaten(c game.Card) string {
	if m.certain(c) {
		return ", en niemand na je kan er nog overheen"
	}
	return ", tenzij iemand na je troeft"
}

// otherWinners is the sentence, starting with a space, on why c and not
// another legal card that wins the trick too (with safe: and cannot be
// beaten, as bestWinner): a higher one stays in hand, and with bank a
// lower side card brings fewer points (rank and points go together); ""
// without another.
func (m *mover) otherWinners(c game.Card, safe, bank bool) string {
	t := m.t
	var higher []string
	lower := false
	for s := m.legal &^ bit(c); s != 0; s &= s - 1 {
		x := game.CardFromIndex(trailing(s))
		if !game.Beats(x, t.best, t.led(), t.trump) || safe && !m.safe(x, t.led()) ||
			m.equivalent(x, c) && game.Points(x, t.trump) == game.Points(c, t.trump) { // ♥7 or ♥8: no difference
			continue
		}
		if game.Beats(x, c, c.Suit, t.trump) {
			higher = append(higher, game.CardShortNL(x))
		} else if game.Points(x, t.trump) < game.Points(c, t.trump) {
			lower = true
		}
	}
	switch {
	case len(higher) > 0:
		return " Zo houd je de hogere " + joinNL(higher) + " over."
	case bank && lower && c.Suit != t.trump:
		return " Zo komen er de meeste punten in de slag."
	}
	return ""
}

// roemRisk is the sentence, starting with a space, on the roem that the
// other legal cards would add to a trick that either team may take, those
// that add more than c, with how much and which roem when they all add the
// same; "" when none does.
func (m *mover) roemRisk(c game.Card) string {
	var names []string
	var first game.Card
	same := true
	for s := m.legal; s != 0; s &= s - 1 {
		x := game.CardFromIndex(trailing(s))
		if m.roemGain(x) <= m.roemGain(c) {
			continue
		}
		if names == nil {
			first = x
		}
		same = same && m.roemGain(x) == m.roemGain(first) && m.roemNames(x) == m.roemNames(first)
		names = append(names, game.CardShortNL(x))
	}
	if names == nil {
		return ""
	}
	who := names[len(names)-1]
	if len(names) > 1 {
		who = strings.Join(names[:len(names)-1], ", ") + " of " + who
	}
	if !same {
		return " Met " + who + " zou er roem bij komen, voor wie de slag haalt."
	}
	return " Met " + who + " zou er " + strconv.Itoa(m.roemGain(first)-m.roemGain(c)) + " roem bij komen (" + m.roemNames(first) + "), voor wie de slag haalt."
}

// certain reports whether w, winning the trick once the mover has played,
// cannot be beaten: it is safe (no higher card of its suit behind, no
// known void that trumps), and as a side card no opponent behind may hold
// a trump.
func (m *mover) certain(w game.Card) bool {
	if !m.safe(w, m.t.led()) {
		return false
	}
	if w.Suit == m.t.trump {
		return true
	}
	after, n := m.afterMe()
	for _, p := range after[:n] {
		if p.Team() != m.seat.Team() && m.mayTrump(p) {
			return false
		}
	}
	return true
}

// smearWhy says what c gives to the partner's trick, and why the card with
// the most points stays in hand when it does (keptWhy): "Met ♣V komen er 3
// punten en 40 roem bij (driekaart en stuk)."
func (m *mover) smearWhy(c game.Card) string {
	trump := m.t.trump
	pts, roem := game.Points(c, trump), m.roemGain(c)
	text := "Met " + game.CardShortNL(c) + " komen er "
	switch {
	case roem > 0 && pts > 0:
		text += count(pts, "punt", "punten") + " en " + strconv.Itoa(roem) + " roem bij (" + m.roemNames(c) + ")."
	case roem > 0:
		text += strconv.Itoa(roem) + " roem bij (" + m.roemNames(c) + ")."
	case pts == 1:
		text = "Met " + game.CardShortNL(c) + " komt er 1 punt bij."
	default:
		text += strconv.Itoa(pts) + " punten bij."
	}
	if p := m.richest(); game.Points(p, trump) > pts {
		if why := m.keptWhy(p, c, false); why != "" {
			text += " " + capital(why) + "."
		}
	}
	return text
}

// richest returns the legal side card worth the most points, or the first
// legal card when there is none.
func (m *mover) richest() game.Card {
	best, most := game.CardFromIndex(trailing(m.legal)), -1
	for s := m.legal &^ suitSet(m.t.trump); s != 0; s &= s - 1 {
		c := game.CardFromIndex(trailing(s))
		if p := game.Points(c, m.t.trump); p > most {
			best, most = c, p
		}
	}
	return best
}

// discardWhy says why discard chose c: why the plainly cheapest card stays
// in hand (keptWhy), or else that c is worth nothing or costs least.
func (m *mover) discardWhy(c game.Card, toOpp bool) string {
	if p := cheapest(m.legal.appendCards(nil), m.t.trump); p != c {
		if why := m.keptWhy(p, c, toOpp); why != "" {
			return capital(why) + "."
		}
	}
	cs := game.CardShortNL(c)
	if game.Points(c, m.t.trump) == 0 {
		return cs + " is niets waard."
	}
	return cs + " kost het minst."
}

// keptWhy says which of the policy's costs kept p in hand, a card that
// looks cheaper or richer than c, the card played: "" when none did.
func (m *mover) keptWhy(p, c game.Card, toOpp bool) string {
	t := m.t
	ps := game.CardShortNL(p)
	suit := game.SuitNameNL(p.Suit)
	switch {
	case p.Suit == t.trump && c.Suit != t.trump:
		return "je troeven houd je voor later"
	case toOpp && m.roemGain(p) > 0:
		return "met " + ps + " zou je de tegenstanders " + strconv.Itoa(m.roemGain(p)) + " roem geven (" + m.roemNames(p) + ")"
	case p.Suit != t.trump && m.isBoss(p) && m.unk.inSuit(p.Suit) != 0:
		if p.Rank == game.Ace { // always the highest
			return ps + " kan zelf nog een slag halen"
		}
		return ps + " is de hoogste " + suit + " en kan zelf nog een slag halen"
	case m.falseLow(p):
		return "je maat zou " + ps + " lezen als “speel " + suit + ", daar heb ik de hoogste van” (opseinen), maar die heb je niet"
	case m.falseAce(p):
		return "je maat zou " + ps + " lezen als “ik heb " + game.CardShortNL(tenOf(p.Suit)) + " ook” (met de aas seinen), maar die heb je niet"
	case m.guardPenalty(p) > 0:
		return ps + " houd je als dekking van je " + game.CardShortNL(tenOf(p.Suit))
	}
	return ""
}

// capital starts s with a capital letter.
func capital(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-'a'+'A') + s[1:]
}

// trickSwap says, for a trick that c takes and p, the card played, would
// have lost, what goes where, the trick's points as each card makes them:
// "Met ♦A gaat deze slag met 15 punten naar jullie. Met ♦9 gaat hij met 4
// punten naar de tegenstanders." With players still to come, who add their
// cards to the trick, the points are "minstens" that many.
func (m *mover) trickSwap(c, p game.Card) string {
	t := m.t
	least := ""
	if _, n := m.afterMe(); n > 0 {
		least = "minstens "
	}
	return "Met " + game.CardShortNL(c) + " gaat deze slag met " + least + count(t.points+game.Points(c, t.trump), "punt", "punten") + " naar jullie. Met " +
		game.CardShortNL(p) + " gaat hij met " + least + count(t.points+game.Points(p, t.trump), "punt", "punten") + " naar de tegenstanders."
}

// trickWorth is the sentence, starting with a space, on the card points
// the trick holds once c is played, said as what it is worth so that it
// cannot be read as a difference: " De slag is dan 14 punten waard."; ""
// when it holds none.
func (m *mover) trickWorth(c game.Card) string {
	if n := m.t.points + game.Points(c, m.t.trump); n > 0 {
		return " De slag is dan " + count(n, "punt", "punten") + " waard."
	}
	return ""
}

// higherTrumpsKept is the sentence, starting with a space, naming the
// trumps in hand higher than c, which playing c keeps: " ♠H houd je achter
// de hand."; "" without one.
func (m *mover) higherTrumpsKept(c game.Card) string {
	kept := m.hand.inSuit(m.t.trump).higher(c, m.t.trump)
	if kept == 0 {
		return ""
	}
	return " " + joinNL(cardNames(highFirst(kept, m.t.trump))) + " houd je voor later."
}

// roemNote is the sentence, starting with a space, on the roem that c adds
// to a trick the mover takes; "" without roem.
func (m *mover) roemNote(c game.Card) string {
	if r := m.roemGain(c); r > 0 {
		return " Je maakt er " + strconv.Itoa(r) + " roem bij (" + m.roemNames(c) + ")."
	}
	return ""
}

// signalNote is the sentence, starting with a space, on what c tells the
// partner at this table (games/klaverjas/README.md#seinen-signals): a
// signal given truthfully, or a warning when the partner would read
// something untrue; "" otherwise. It names c, as a reason may compare two
// cards.
func (m *mover) signalNote(c game.Card) string {
	text, lie := m.signalSays(c)
	switch {
	case text == "":
		return ""
	case lie:
		return " " + text + ", maar die heb je niet."
	}
	return " " + text
}

// signalSays is what c tells the partner at this table, as signalNote
// says it, and whether the partner would read something untrue: then the
// text is what the partner would read, without the warning's end.
func (m *mover) signalSays(c game.Card) (text string, lie bool) {
	t := m.t
	cs := game.CardShortNL(c)
	if t.n == 0 {
		if !t.signalsBoer(m.seat, c) {
			return "", false
		}
		name := "kleintje boer"
		if c.Rank == game.Jack {
			name = "boer over boer"
		}
		if m.hand.has(jackOf(t.trump)) {
			return "Met " + cs + " zeg je ook dat jij de troefboer hebt (" + name + ").", false
		}
		return "Je maat kan " + cs + " lezen als " + name + " (“ik heb de troefboer”)", true
	}
	suit := game.SuitNameNL(c.Suit)
	if ten, ok := t.aceSignal(c); ok {
		switch {
		case m.hand.has(ten):
			return "Met " + cs + " zeg je ook dat je " + game.CardShortNL(ten) + " hebt (met de aas seinen). Zonder de aas is je 10 de hoogste " +
				suit + " en kan die nog een slag halen.", false
		case m.falseAce(c):
			return "Je maat kan " + cs + " lezen als “ik heb " + game.CardShortNL(ten) + " ook” (met de aas seinen)", true
		}
		return "", false
	}
	if hi, ok := t.lowSignal(c); ok {
		switch {
		case m.hand.has(hi):
			return "Met " + cs + " zeg je ook tegen je maat: “speel " + suit + ", daar heb ik de hoogste van” (opseinen).", false
		case m.falseLow(c):
			return "Je maat kan " + cs + " lezen als “speel " + suit + ", daar heb ik de hoogste van” (opseinen)", true
		}
		return "", false
	}
	if m.highDiscard(c) {
		return "Met " + cs + " zeg je ook dat je de hoogste " + suit + " niet hebt (afseinen).", false
	}
	return "", false
}

// searchWhy is the reason for res[i], the card the search rates clearly
// above res[j], the rule-based card (pairReason): its key sentence and the
// detail that matters most; without a key, what the card brings.
func (m *mover) searchWhy(res []playResult, i, j int) string {
	f := cardFacts(res, i, j)
	r := m.pairReason(res, i, j, f, -1)
	if r.key == "" {
		return lower(noFactWhy(res[i].card, res[j].card, f))
	}
	if r.tip != "" {
		return lower(r.key) + " " + r.tip
	}
	return lower(r.key)
}

// noFactWhy is a hint's reason for b against w where the search shows no
// fact: how much better b makes the difference with the opponents in the
// hand for the player's team, when that is clear, and in which tricks, as
// the review's line says it (Line); else that b brings more with nat and
// pit counted.
func noFactWhy(b, w game.Card, f pairFacts) string {
	bs, ws := game.CardShortNL(b), game.CardShortNL(w)
	if !f.handIsClear() {
		return "Met " + bs + " halen jullie meer dan met " + ws + " als je de kans op nat en pit meerekent."
	}
	l := f.line()
	text := "Met " + bs + " wordt het verschil in dit potje " + count(l.Hand, "punt", "punten") + " beter voor jullie dan met " + ws + " (zonder nat)"
	switch later := l.Hand - l.Trick; {
	case later == 0:
		return text + ", allemaal in deze slag."
	case l.Trick == 0:
		return text + ", allemaal in de latere slagen."
	default:
		return text + ". In deze slag " + betterWorse(count(max(l.Trick, -l.Trick), "punt", "punten"), l.Trick) + ", in de latere slagen " +
			betterWorse(strconv.Itoa(max(later, -later)), later) + "."
	}
}

// betterWorse is n, written as amount, with "beter" or "slechter": "3
// punten beter", "1 punt slechter".
func betterWorse(amount string, n int) string {
	if n < 0 {
		return amount + " slechter"
	}
	return amount + " beter"
}

// handClear is how many points of the hand (points and roem, ours minus
// theirs, before nat and pit) a pair must differ by, and two paired
// standard errors, for the review to name them; natNamed by how many
// percentage points a chance of nat must move, either way, as the two
// whole percentages are written, for a reason to name it (the owner, 30
// November 2026); natEitherWay the chance that the playing team goes nat
// with both options at least for nat not to move at all.
const (
	handClear    = 3
	natNamed     = 10
	natEitherWay = 95
)

// natLeads is how many times what the event of a reason brings nat's part
// of the value must be for nat to be the key instead (the owner, 30
// November 2026).
const natLeads = 2

// pairFacts is what one option of a search brings against another in the
// same deals: the difference in value, the difference in the hand's points
// and roem before nat and pit (Outcome.Hand), each with its paired
// standard error, the part of that in the card's own trick (cards only),
// and the chance in whole percent that our team, or the opponents, play
// and go nat, with the other option and with this one.
type pairFacts struct {
	value, valueSE float64
	hand, handSE   float64
	now            float64
	split          bool // now is known: a card
	natUs, natThem [2]int
	either         roemFact // a card, the playing team nat with both: the roem that differs (eitherRoem)
}

// cardFacts is pairFacts of res[i] against res[j].
func cardFacts(res []playResult, i, j int) pairFacts {
	b, w := res[i].outcome(), res[j].outcome()
	f := natFacts(b, w)
	f.value, f.valueSE = res[i].mean()-res[j].mean(), pairSE(res, i, j)
	f.hand, f.handSE = pairStat(res[i].ev, res[j].ev, func(e playEvent) float64 { return float64(e.raw) })
	f.now, _ = pairStat(res[i].ev, res[j].ev, func(e playEvent) float64 { return float64(e.now) })
	f.split = true
	if f.natEither() {
		f.either = eitherRoem(res[i], res[j], f)
	}
	return f
}

// optionFacts is pairFacts of option b against option w, which is option j
// of b's search (see optionStats.pairSE).
func optionFacts(b, w optionStats, j int) pairFacts {
	f := natFacts(b.outcome(), w.outcome())
	f.value, f.valueSE = b.mean()-w.mean(), b.pairSE(w, j)
	f.hand, f.handSE = b.outcome().Hand-w.outcome().Hand, b.handSE(w, j)
	return f
}

// natFacts is pairFacts with only the chances of nat of outcome b against
// outcome w, as whole percentages.
func natFacts(b, w Outcome) pairFacts {
	return pairFacts{natUs: [2]int{wholePercent(w.NatUs), wholePercent(b.NatUs)}, natThem: [2]int{wholePercent(w.NatThem), wholePercent(b.NatThem)}}
}

// handIsClear reports whether the option brings clearly more in the hand.
func (f pairFacts) handIsClear() bool { return f.hand >= handClear && f.hand >= 2*f.handSE }

// natIsNamed reports whether the option moves our team's chance of nat, or
// the opponents', by natNamed either way.
func (f pairFacts) natIsNamed() (us, them bool) {
	d := func(p [2]int) int { return max(p[1]-p[0], p[0]-p[1]) }
	return d(f.natUs) >= natNamed, d(f.natThem) >= natNamed
}

// natEither reports whether the playing team goes nat with both options in
// natEitherWay of the deals at least: nat does not move, and all the hand's
// points and roem go to one team.
func (f pairFacts) natEither() bool {
	return f.usEither() || f.natThem[0] >= natEitherWay && f.natThem[1] >= natEitherWay
}

// usEither reports whether our team plays and goes nat with both options
// (natEither).
func (f pairFacts) usEither() bool { return f.natUs[0] >= natEitherWay && f.natUs[1] >= natEitherWay }

// line is the Line of the pair: the hand's points when clear, with the
// part in the card's own trick for a card.
func (f pairFacts) line() Line {
	var l Line
	if f.handIsClear() {
		l.Hand = int(math.Round(f.hand))
		if f.split {
			l.Trick, l.Split = int(math.Round(f.now)), true
		}
	}
	return l
}

// reason is a reason in its layers (see Grade.Why): the key sentence,
// without numbers, or "" without a fact; fact, the one fact of the
// position the list shows with it; the other details in the order they
// are read; tip, what a hint adds to the key; and rule, whether it is the
// reason of a rule or a hint, which the review lists without a fact.
type reason struct {
	key, fact string
	more      []string
	tip       string
	rule      bool
}

// chooser is who chose the weaker option of a reason's pair (see
// pairReason): nobody (a hint, the reasoning sheet), the player (a fout or
// verbeterpunt), or the rule of thumb (a strong move).
type chooser uint8

const (
	byNobody chooser = iota
	byPlayer
	byRule
)

// pairReason is why res[i] brings more than res[j], two cards of one search
// with the figures f, in what happens at the table; played is the index of
// the player's choice in res, or -1. Its key is the event of the playouts
// that brings the most (pairEvents), when there is one; its fact the facts
// of the position that explain it (decisiveFact), else who had the trick
// (trickState); the details how often, who had the trick, each named
// chance of nat and what res[i] signals that res[j] does not (pairSignal).
// Nat in res[i]'s favour is the key when it is the only fact, or when its
// part of the value (the value less the hand's points) is at least
// natLeads times what the event brings: the fact is then the event's key
// with its facts, when it has any, never nat's chance. When the playing
// team goes nat either way and the hand shows no clear difference, the
// reason is what then comes to the other team. A hint adds the fact to the
// key, else the first detail.
func (m *mover) pairReason(res []playResult, i, j int, f pairFacts, played int) reason {
	b, w := res[i], res[j]
	bs, ws := game.CardShortNL(b.card), game.CardShortNL(w.card)
	worse := byNobody
	switch played {
	case j:
		worse = byPlayer
	case i:
		worse = byRule
	}
	nat := natReason("met "+bs, "met "+ws, f)
	us, them := f.natIsNamed()
	state := m.trickState(b.card, w.card, f)
	ev, hasEv := bestEvent(pairEvents(b.card, w.card, b.ev, w.ev, m.hand, m.t.trump))
	var r reason
	switch {
	case !f.handIsClear() && !us && !them && f.natEither():
		r = eitherWayReason(b, w, f)
	case nat.key != "" && (!hasEv || f.value-f.hand >= natLeads*ev.gain):
		r = reason{key: nat.key, more: nat.all}
		if hasEv {
			if fact := m.decisiveFact(&ev, b.card, w.card, worse); fact != "" {
				r.fact = ev.key + " " + fact // what the list shows; nat's chance stays a detail
			} else {
				r.more = append(r.more, ev.key)
			}
			r.more = append(r.more, ev.say)
		}
		if r.fact == "" {
			r.fact = m.decisiveFact(nil, b.card, w.card, worse) // the cards' own facts beside nat
		}
		r.more = appendSome(r.more, state)
	case hasEv:
		r = reason{key: ev.key, fact: m.decisiveFact(&ev, b.card, w.card, worse), more: []string{ev.say}}
		if r.fact == "" {
			r.fact, state = state, ""
		}
		r.more = append(appendSome(r.more, state), nat.all...)
	default:
		r = reason{fact: state, more: nat.all}
	}
	r.more = appendSome(r.more, m.pairSignal(b.card, w.card))
	switch {
	case r.key == "":
	case r.fact != "":
		r.tip = r.fact
	case len(r.more) > 0:
		r.tip = r.more[0]
	}
	return r
}

// appendSome appends to list those of ss that are not "".
func appendSome(list []string, ss ...string) []string {
	for _, s := range ss {
		if s != "" {
			list = append(list, s)
		}
	}
	return list
}

// natParts is what a reason says of the chances of nat that are named:
// key, a sentence without numbers on one that moves in the stronger
// option's favour ("" without one), and all, every chance named with what
// it means, the key's first.
type natParts struct {
	key string
	all []string
}

// natReason is natParts for the stronger option, called b ("met ♦V", "met
// ♣ als troef"), against w, with the figures f: the key "Met ♦V gaan de
// tegenstanders vaker nat.", the detail "De tegenstanders gaan nat in 45%
// van de gevallen met ♦V, tegen 34% met ♦7. Gaan zij nat, dan krijgen
// jullie alle punten en roem van het potje."
func natReason(b, w string, f pairFacts) natParts {
	var n natParts
	us, them := f.natIsNamed()
	for _, team := range []struct {
		named, us bool
		pair      [2]int
	}{{us, true, f.natUs}, {them, false, f.natThem}} {
		if !team.named {
			continue
		}
		more := team.pair[1] > team.pair[0]
		who, means := "de tegenstanders", "Gaan zij nat, dan krijgen jullie alle punten en roem van het potje."
		if team.us {
			who, means = "jullie", "Gaan jullie nat, dan krijgen de tegenstanders alle punten en roem."
		}
		detail := natShares(who, team.pair, b, w) + " " + means
		if team.us != more && n.key == "" {
			n.key = capital(b) + " gaan " + who + " " + map[bool]string{true: "vaker", false: "minder vaak"}[more] + " nat."
			n.all = append([]string{detail}, n.all...)
			continue
		}
		n.all = append(n.all, detail)
	}
	return n
}

// natShares says how often team who goes nat with option b and with w
// (pair: with w, with b): "Jullie gaan nat in 65% van de gevallen met ♦B,
// tegen 100% met ♣V."; "… in 100% van de gevallen, met ♠9 en met ♠H."
// when the two are written alike.
func natShares(who string, pair [2]int, b, w string) string {
	if pair[0] == pair[1] {
		return capital(who) + " gaan nat in " + strconv.Itoa(pair[1]) + "% van de gevallen, " + b + " en " + w + "."
	}
	return capital(who) + " gaan nat in " + strconv.Itoa(pair[1]) + "% van de gevallen " + b + ", tegen " + strconv.Itoa(pair[0]) + "% " + w + "."
}

// eitherWayReason is the reason for b against w when the playing team goes
// nat with both: all the hand's points and roem go to the other team, so
// what counts is the roem that comes with it (eitherRoem), its fact.
func eitherWayReason(b, w playResult, f pairFacts) reason {
	bs, ws := "met "+game.CardShortNL(b.card), "met "+game.CardShortNL(w.card)
	r := reason{key: "De tegenstanders gaan toch nat, dus alle punten en roem zijn voor jullie.", more: []string{natShares("de tegenstanders", f.natThem, bs, ws)}}
	if f.usEither() {
		r = reason{key: "Jullie gaan toch nat, dus alle punten en roem zijn voor de tegenstanders.", more: []string{natShares("jullie", f.natUs, bs, ws)}}
	}
	r.fact, r.more = f.either.key, appendSome(r.more, f.either.say)
	return r
}

// positionFact is what the player could see in the position that explains
// event e between b and w, or "", a fact that decides rather than one that
// always holds: the higher cards still out than the player's card that
// goes to the opponents, once its suit has been played; that b goes over
// the opponents' card on the table and w does not; that the card w kept
// for the last trick is the highest of its suit still out, unless it
// always is (a side ace, the trump boer), and that all trumps are out when
// it is a side card; which run of three the card kept can still make roem
// in, the other two cards still out with two other players, said as
// advice for the card the stronger option keeps and as a fact about the
// choice for the card the weaker option keeps (worse: who chose it); what
// the card adds to the roem on the table, or the cards still out add to it
// with the card in this trick (roemNowFact).
func (m *mover) positionFact(e event, b, w game.Card, worse chooser) string {
	t, trump := m.t, m.t.trump
	switch e.kind {
	case evLost:
		if t.played.inSuit(e.card.Suit) == 0 {
			return "" // nothing of the suit played yet: every card is still out
		}
		names := cardNames(highFirst(m.unk.higher(e.card, trump), trump))
		switch len(names) {
		case 0:
			return ""
		case 1:
			return names[0] + " is nog niet gespeeld."
		}
		return joinNL(names) + " zijn nog niet gespeeld."
	case evTrick:
		if t.n > 0 && t.win.Team() != m.seat.Team() && game.Beats(b, t.best, t.led(), trump) && !game.Beats(w, t.best, t.led(), trump) {
			return game.CardShortNL(b) + " gaat over " + game.CardShortNL(t.best) + " op tafel heen, " + game.CardShortNL(w) + " niet."
		}
	case evLast:
		if (m.unk|m.hand&^bit(b)).higher(w, trump) != 0 {
			return ""
		}
		var fact string
		suit := game.SuitNameNL(w.Suit)
		if w.Suit == trump {
			suit = "troef"
		}
		switch {
		case w.Suit == trump && w.Rank == game.Jack, w.Suit != trump && w.Rank == game.Ace:
			// Always the highest: no fact.
		case bit(b).higher(w, trump) != 0: // b is still in hand: w is the highest after it
			fact = "Na " + game.CardShortNL(b) + " is " + game.CardShortNL(w) + " de hoogste " + suit + " die er nog is."
		default:
			fact = game.CardShortNL(w) + " is de hoogste " + suit + " die er nog is."
		}
		if w.Suit != trump && (m.unk|m.hand&^bit(b)).inSuit(trump) == 0 {
			gone := "Alle troeven zijn al gespeeld."
			if b.Suit == trump {
				gone = "Na " + game.CardShortNL(b) + " zijn alle troeven gespeeld."
			}
			fact = strings.TrimSpace(fact + " " + gone)
		}
		return fact
	case evRoemLater:
		k := w // our roem: the card the better option keeps
		if e.theirs {
			k = b // theirs: the card the better option gives now, kept by the other
		}
		n, _, runs := m.openRuns(k)
		if n == 0 || e.theirs && runs[0].higher(k, trump) == 0 {
			return "" // theirs: a run that k would take is no reason
		}
		ks, run := game.CardShortNL(k), strings.Join(cardNames((runs[0]|bit(k)).appendCards(nil)), " ")
		kept := "Houd je " + ks + ", dan kan later " + run + " in één slag vallen."
		if e.theirs { // k is kept by the weaker option: a fact about that choice
			switch worse {
			case byPlayer:
				kept = "Je hield " + ks + ". Daarmee kan later " + run + " in één slag vallen."
			case byRule:
				kept = "Met " + game.CardShortNL(w) + " had je " + ks + " gehouden. Daarmee kan later " + run + " in één slag vallen."
			default:
				kept = "Met " + game.CardShortNL(w) + " houd je " + ks + ". Daarmee kan later " + run + " in één slag vallen."
			}
		}
		return joinNL(cardNames(highRank(runs[0]))) + " zijn nog niet gespeeld. " + kept
	case evRoemNow:
		k, o := b, w
		if e.theirs {
			k, o = w, b
		}
		if m.roemGain(k) > 0 {
			return game.CardShortNL(k) + " maakt met de kaarten op tafel " + m.roemNames(k) + "."
		}
		return m.roemNowFact(k, o)
	}
	return ""
}

// decisiveFact is the facts of the position that explain event e between
// b and w (positionFact; none without an event, for a key on nat), with
// those about the cards themselves that the player could count: that w,
// the card the stronger option keeps, is the highest trump still out ("♠9
// is de hoogste troef die er nog is.", "Na ♥B is ♥9 …" while b is a higher
// one); that w stays the highest of its side suit with no trump out
// elsewhere, for an event about w winning later (the last trick, w lost,
// our later roem): "♣A blijft de hoogste klaveren, en niemand anders heeft
// nog troef."; and, for who takes this trick, that w, led, is the last of
// its side suit, so that anyone may trump it ("♣H is de laatste klaveren
// die er nog is."). Each only when it is not said yet.
func (m *mover) decisiveFact(e *event, b, w game.Card, worse chooser) string {
	t, trump := m.t, m.t.trump
	var facts []string
	if e != nil {
		facts = append(facts, m.positionFact(*e, b, w, worse))
	}
	out := m.unk | m.hand&^bit(b)
	said := func(s string) bool { return strings.Contains(strings.Join(facts, " "), s) }
	later := e == nil || e.kind == evLast || e.kind == evLost && e.card == w || e.kind == evRoemLater && !e.theirs
	ws := game.CardShortNL(w)
	switch {
	case w.Suit == trump:
		if w.Rank != game.Jack && out.higher(w, trump) == 0 && !said("hoogste troef") {
			if bit(b).higher(w, trump) != 0 {
				facts = append(facts, "Na "+game.CardShortNL(b)+" is "+ws+" de hoogste troef die er nog is.")
			} else {
				facts = append(facts, ws+" is de hoogste troef die er nog is.")
			}
		}
	case e != nil && e.kind == evTrick && t.n == 0 && (out&^bit(w)).inSuit(w.Suit) == 0 && m.oppsMayTrump():
		facts = append(facts, ws+" is de laatste "+game.SuitNameNL(w.Suit)+" die er nog is.")
	case later && m.unk.inSuit(trump) == 0 && out.higher(w, trump) == 0 && !said("troeven"):
		// No higher card of the suit with the others or in hand, b apart:
		// after b, when b is higher, w is the highest.
		if bit(b).higher(w, trump) != 0 {
			facts = append(facts, "Na "+game.CardShortNL(b)+" is "+ws+" de hoogste "+game.SuitNameNL(w.Suit)+", en niemand anders heeft nog troef.")
		} else {
			facts = append(facts, ws+" blijft de hoogste "+game.SuitNameNL(w.Suit)+", en niemand anders heeft nog troef.")
		}
	}
	return strings.Join(appendSome(nil, facts...), " ")
}

// roemNowFact names the cards still out that, played after k in this
// trick, add roem with it, when one of them does not after o: "Valt ♦B of
// ♦9 nog in deze slag, dan maakt die met ♦10 erbij driekaart." Without
// one, and with two players after the mover or more, it names every run
// of three through k (openRuns) that o has not, with the roem it adds to
// the trick: "Met ♥9 erbij kan in deze slag nog driekaart vallen, met ♥8
// ♥9 ♥10 of ♥9 ♥10 ♥B." When o can be in no such run for a card in the
// player's own hand, it says so: "♥7 past niet in zo'n rij, want ♥8 heb je
// zelf.", when o is in k's suit or k leads. Else "".
func (m *mover) roemNowFact(k, o game.Card) string {
	t := m.t
	if t.n == 3 {
		return ""
	}
	withK := append(t.trick[:t.n:t.n], k)
	withO := append(t.trick[:t.n:t.n], o)
	var adds cardSet
	roem, differs := "", false
	for x := m.unk; x != 0; x &= x - 1 {
		c := game.CardFromIndex(trailing(x))
		with := game.RoemAdded(withK, c, t.trump)
		if with == 0 {
			continue
		}
		adds |= bit(c)
		differs = differs || with > game.RoemAdded(withO, c, t.trump)
		if r := addedRoemNames(withK, []game.Card{c}, t.trump); roem == "" || roem == r {
			roem = r
		} else {
			roem = "roem"
		}
	}
	ks := game.CardShortNL(k)
	var fact string
	switch n, _, runs := m.openRuns(k); {
	case differs:
		fact = "Valt " + strings.Join(cardNames(highRank(adds)), " of ") + " nog in deze slag, dan maakt die met " + ks + " erbij " + roem + "."
	case t.n <= 1 && n > 0:
		on, _, other := m.openRuns(o)
		var named []string
		roem = ""
		for _, run := range runs[:n] {
			if slices.Contains(other[:on], run) {
				continue // o makes a run with the same two cards
			}
			cs := (run | bit(k)).appendCards(nil)
			named = append(named, strings.Join(cardNames(cs), " "))
			if r := addedRoemNames(t.trick[:t.n], cs, t.trump); roem == "" || roem == r {
				roem = r
			} else {
				roem = "roem"
			}
		}
		if named == nil {
			return ""
		}
		fact = "Met " + ks + " erbij kan in deze slag nog " + roem + " vallen, met " + strings.Join(named, " of ") + "."
	default:
		return ""
	}
	if own := m.ownBlocks(o); own != 0 && (o.Suit == k.Suit || t.n == 0) { // a discard of another suit draws no run
		fact += " " + game.CardShortNL(o) + " past niet in zo'n rij, want " + joinNL(cardNames(own.appendCards(nil))) + " heb je zelf."
	}
	return fact
}

// ownBlocks is the player's own cards that keep o from a run of three in
// this trick whose other cards are still out, when o has no open run.
func (m *mover) ownBlocks(o game.Card) cardSet {
	if n, _, _ := m.openRuns(o); n > 0 {
		return 0
	}
	var own cardSet
	for lo := max(int(o.Rank)-2, 0); lo <= int(o.Rank) && lo+2 < game.NumRanks; lo++ {
		rest := cardSet(0b111) << (uint(o.Suit)*8 + uint(lo)) &^ bit(o)
		if mine := rest & m.hand; mine != 0 && rest&^mine&^m.unk == 0 {
			own |= mine
		}
	}
	return own
}

// highFirst is the cards of s, of one suit, the strongest in a trick first.
func highFirst(s cardSet, trump game.Suit) []game.Card {
	cs := s.appendCards(nil)
	slices.SortFunc(cs, func(a, b game.Card) int { return game.Order(b, trump) - game.Order(a, trump) })
	return cs
}

// highRank is the cards of s, of one suit, the highest rank first ("♦H en
// ♦B"); a run itself is named low to high, as players say it ("♦B ♦V
// ♦H").
func highRank(s cardSet) []game.Card {
	cs := s.appendCards(nil)
	slices.Reverse(cs)
	return cs
}

// cardNames names cards cs as the texts write them ("♦V").
func cardNames(cs []game.Card) []string {
	names := make([]string, len(cs))
	for i, c := range cs {
		names[i] = game.CardShortNL(c)
	}
	return names
}

// trickState is who had the trick for sure before the mover played, when
// neither b nor w changes that and the two differ in this trick, as f says:
// "Je maat had de slag al." or "De tegenstanders hadden de slag al met
// ♦A."; "" otherwise. That is why spekken, or keeping points off the
// opponents' trick, does not hold there; when w would have given the
// partner's trick more points and b brings more later, it says so: "Je
// maat had de slag al. Toch is ♦V houden hier beter dan spekken."
func (m *mover) trickState(b, w game.Card, f pairFacts) string {
	t := m.t
	if t.n == 0 || math.Round(f.now) == 0 || game.Beats(b, t.best, t.led(), t.trump) || game.Beats(w, t.best, t.led(), t.trump) {
		return ""
	}
	ours := t.win.Team() == m.seat.Team()
	after, n := m.afterMe()
	for _, p := range after[:n] {
		if (p.Team() == m.seat.Team()) != ours && m.canBeat(p, t.best, t.led(), n) {
			return ""
		}
	}
	switch {
	case ours && game.Points(w, t.trump) > game.Points(b, t.trump) && f.now < 0:
		return "Je maat had de slag al. Toch is " + game.CardShortNL(w) + " houden hier beter dan spekken."
	case ours:
		return "Je maat had de slag al."
	}
	return "De tegenstanders hadden de slag al met " + game.CardShortNL(t.best) + "."
}

// pairSignal is what b signals at the table where w does not signal the
// same, as a detail, or "": a false one with that b brings more all the
// same.
func (m *mover) pairSignal(b, w game.Card) string {
	text, lie := m.signalSays(b)
	other, otherLie := m.signalSays(w)
	bs, ws := game.CardShortNL(b), game.CardShortNL(w)
	if text == "" || lie == otherLie && strings.ReplaceAll(text, bs, "") == strings.ReplaceAll(other, ws, "") {
		return ""
	}
	if lie {
		return text + ". Dat klopt niet, maar " + bs + " levert toch meer op dan " + ws + "."
	}
	return text
}

// roemFact is a reason's fact about roem: its key form, without numbers,
// and how often.
type roemFact struct{ key, say string }

// eitherRoem says, when one team goes nat with both b and w (the figures
// f), how b makes roem more often in the hand when it all comes to us, or
// less often when it all goes to the opponents: in its own trick or later,
// the one that brings the most when clear ("Met ♠9 valt er later in het
// potje vaker roem.", with how often); none when neither is.
func eitherRoem(b, w playResult, f pairFacts) roemFact {
	bs, ws := game.CardShortNL(b.card), game.CardShortNL(w.card)
	sign, how := 1.0, "vaker"
	if f.usEither() {
		sign, how = -1, "minder vaak"
	}
	now := func(e playEvent) float64 { return sign * math.Abs(float64(e.roem)) }
	later := func(e playEvent) float64 { return sign * float64(e.roemUs+e.roemThem) }
	best, note := 0.0, roemFact{}
	for _, c := range []struct {
		f     func(e playEvent) float64
		where string
	}{{now, "in deze slag"}, {later, "later in het potje"}} {
		g, se := pairStat(b.ev, w.ev, c.f)
		has := func(e playEvent) bool { return c.f(e) != 0 }
		sb, sw := share(b.ev, has), share(w.ev, has)
		if g >= diffMin && g >= 2*se && g > best && sign*float64(wholePercent(sb)-wholePercent(sw)) >= shareMin {
			best = g
			note = roemFact{key: "Met " + bs + " valt er " + c.where + " " + how + " roem.",
				say: "Er valt " + c.where + " roem in " + percent(sb) + " van de gevallen met " + bs + ", tegen " + percent(sw) + " met " + ws + "."}
		}
	}
	return note
}

// lower starts s with a small letter, as a hint's reason after "Speel ♠V: ".
func lower(s string) string {
	if s == "" || s[0] < 'A' || s[0] > 'Z' {
		return s
	}
	return string(s[0]-'A'+'a') + s[1:]
}

// optionWhy is the reason in the reasoning's row of res[i], a card the
// search values below res[best]: how much more the best brings, with the
// chance of nat counted as in the table, whether that may be noise, and
// why (pairReason, all of it; no fallback, which would say the first
// sentence again).
func (m *mover) optionWhy(res []playResult, best, i int) string {
	gap := res[best].mean() - res[i].mean()
	b, o := game.CardShortNL(res[best].card), game.CardShortNL(res[i].card)
	if math.Round(gap) == 0 {
		return b + " en " + o + " zijn even goed. Het verschil is minder dan een half punt."
	}
	text := b + " brengt gemiddeld " + tenthsNL(gap) + " punten meer dan " + o + ", met de kans op nat meegerekend."
	if gap < 2*pairSE(res, best, i) {
		text += " Dat verschil is kleiner dan twee keer de standaardfout en kan toeval zijn."
	}
	r := m.pairReason(res, best, i, cardFacts(res, best, i), -1)
	return strings.Join(appendSome([]string{text}, append([]string{r.key, r.fact}, r.more...)...), " ")
}

// percent is a share as a whole percentage: "25%".
func percent(f float64) string { return strconv.Itoa(wholePercent(f)) + "%" }

func wholePercent(f float64) int { return int(math.Round(100 * f)) }

// noRuns reports whether c has no open run (see openRuns).
func (m *mover) noRuns(c game.Card) bool {
	n, _, _ := m.openRuns(c)
	return n == 0
}

// partnerSaid says how the partner told that it holds hi, the highest card
// of its suit (see partnerHigh), and so why a lead in that suit goes to
// the partner: "je maat gooide ♠A bij en zei daarmee “ik heb ♠10 ook”
// (met de aas seinen), dus zo speel je schoppen naar je maat toe".
func (m *mover) partnerSaid(hi game.Card) string {
	s := hi.Suit
	name := game.SuitNameNL(s)
	by := m.t.sigBy[m.partner()].inSuit(s)
	if a := aceOf(s); hi == tenOf(s) && by.has(a) {
		return "je maat gooide " + game.CardShortNL(a) + " bij en zei daarmee “ik heb " + game.CardShortNL(hi) +
			" ook” (met de aas seinen), dus zo speel je " + name + " naar je maat toe"
	}
	low, _ := by.bottom(s, m.t.trump)
	return "je maat gooide " + game.CardShortNL(low) + " bij en zei daarmee “speel " + name +
		", daar heb ik de hoogste van” (opseinen), dus zo speel je " + name + " naar je maat toe"
}

// highDiscard reports whether discarding c says truthfully what
// afseinen reads in it (games/klaverjas/README.md#seinen-signals), at a
// table that agreed on op- en afseinen: c is a 10 or plaatje of a side
// suit that was not led, on the partner's trick, and at most one other
// card of that suit stays, not the highest card of the suit still out: "de
// hoogste van deze kleur heb ik niet".
func (m *mover) highDiscard(c game.Card) bool {
	t := m.t
	if !t.sig.HoogLaag || !t.partnersTrick() || c.Suit == t.trump || c.Suit == t.led() {
		return false
	}
	switch c.Rank {
	case game.Ten, game.Jack, game.Queen, game.King:
	default:
		return false
	}
	rest := m.hand.inSuit(c.Suit) &^ bit(c)
	hi, ok := (suitSet(c.Suit) &^ t.played &^ bit(c)).top(c.Suit, t.trump)
	return ok && rest.count() <= 1 && !rest.has(hi)
}

// roemNames names the roem that c adds to the trick ("driekaart en stuk").
func (m *mover) roemNames(c game.Card) string {
	return addedRoemNames(m.t.trick[:m.t.n], []game.Card{c}, m.t.trump)
}

// sterkReason says why sterk plays res[i] although the search valued
// another card more (sterkChoose's w): a false signal it does not give for
// so little, or the rule-based card kept as close enough. "" when res[i] is
// a card the search valued most. A difference is rounded down and a
// tolerance up, so the text never contradicts its threshold.
func (m *mover) sterkReason(res []playResult, i int, w sterkWhy) string {
	top := res[i].total
	for _, r := range res {
		top = max(top, r.total)
	}
	if res[i].total == top {
		return ""
	}
	var text []string
	if w.liar >= 0 {
		l, h := res[w.liar], res[w.honest]
		text = append(text, game.CardShortNL(l.card)+" is volgens de berekening "+tenthsDownNL(l.mean()-h.mean())+" punten beter dan "+
			game.CardShortNL(h.card)+", maar "+m.lieWhat(l.card)+", en die heb je niet. Een vals sein speelt Sterk pas als het minstens "+
			count(int(w.lie), "punt", "punten")+" meer oplevert.")
	}
	p, o, d := game.CardShortNL(res[i].card), "", ""
	if w.kept != keptNone {
		o, d = game.CardShortNL(res[w.over].card), tenthsDownNL(res[w.over].mean()-res[i].mean())
	}
	switch w.kept {
	case keptNoise:
		text = append(text, o+" is volgens de berekening minder dan 1 punt beter: dan speelt Sterk de kaart van Normaal.")
	case keptBoer:
		text = append(text, p+" is "+boerSignal(res[i].card)+". Dat sein mag Sterk tot "+count(signalTolerance, "punt", "punten")+
			" kosten, en "+o+" is volgens de berekening "+d+" punten beter.")
	case keptAlike:
		text = append(text, p+" en "+o+" winnen en verliezen even vaak, en "+o+" is volgens de berekening "+d+
			" punten beter, minder dan "+toleranceNL(w.tol)+": dan speelt Sterk de kaart van Normaal.")
	case keptAbove:
		text = append(text, p+", de kaart van Normaal, is ook een vals sein, maar de berekening zet die hoger dan "+o+": die speelt Sterk.")
	}
	return strings.Join(text, " ")
}

// boerSignal names the signal of side card c led as the first card of the
// playing team: boer over boer with a boer, else kleintje boer.
func boerSignal(c game.Card) string {
	if c.Rank == game.Jack {
		return "boer over boer"
	}
	return "kleintje boer"
}

// lieWhat says what false signal c would give: "je maat zou ♦9 lezen als
// “speel ruiten, daar heb ik de hoogste van” (opseinen)" (see lieGain).
func (m *mover) lieWhat(c game.Card) string {
	cs := game.CardShortNL(c)
	switch {
	case m.falseAce(c):
		return "je maat zou " + cs + " lezen als “ik heb " + game.CardShortNL(tenOf(c.Suit)) + " ook” (met de aas seinen)"
	case m.fakeSignal(c):
		return "met " + cs + " zou je " + boerSignal(c) + " seinen (“ik heb de troefboer”)"
	}
	return "je maat zou " + cs + " lezen als “speel " + game.SuitNameNL(c.Suit) + ", daar heb ik de hoogste van” (opseinen)"
}

// hintKeptReason says why the hint keeps the rule-based card res[j] while
// sterk plays res[i] (see teachPick): the search does not rate sterk's card
// clearly higher.
func hintKeptReason(res []playResult, i, j int) string {
	return "De kaart van Sterk is volgens de berekening " + tenthsDownNL(res[i].mean()-res[j].mean()) + " punten beter dan de kaart van Normaal, minder dan " +
		toleranceNL(max(teachTolerance, 2*pairSE(res, i, j))) + ": dan blijft de tip bij die kaart."
}

// toleranceNL names the hints' tolerance tol, rounded up: "5 punten", or
// "twee keer de standaardfout van dat verschil (12,4 punten)" when two
// standard errors are more.
func toleranceNL(tol float64) string {
	if tol <= teachTolerance {
		return count(teachTolerance, "punt", "punten")
	}
	return "twee keer de standaardfout van dat verschil (" + tenthsNL(math.Ceil(10*tol)/10) + " punten)"
}

// tenthsDownNL is tenthsNL of x rounded down: a difference stays below the
// threshold it is measured against.
func tenthsDownNL(x float64) string { return tenthsNL(math.Floor(10*x+1e-9) / 10) } // a hair over: not floating-point noise

// tenthsNL writes x to one decimal with a decimal comma, as the reasoning's
// table does: "14,2".
func tenthsNL(x float64) string {
	return strings.Replace(strconv.FormatFloat(math.Round(10*x)/10, 'f', 1, 64), ".", ",", 1)
}

// playedAdds is what card c, played on the partner's trick where the rule
// gives points (spekken), added to it, as a detail, so that the difference
// in the trick adds up: "Met ♠H kwamen er 4 punten bij."; "" when it added
// nothing.
func (m *mover) playedAdds(c game.Card) string {
	pts, roem := game.Points(c, m.t.trump), m.roemGain(c)
	cs := game.CardShortNL(c)
	switch {
	case roem > 0 && pts > 0:
		return "Met " + cs + " kwamen er " + count(pts, "punt", "punten") + " en " + strconv.Itoa(roem) + " roem bij (" + m.roemNames(c) + ")."
	case roem > 0:
		return "Met " + cs + " kwam er " + strconv.Itoa(roem) + " roem bij (" + m.roemNames(c) + ")."
	case pts == 1:
		return "Met " + cs + " kwam er 1 punt bij."
	case pts > 0:
		return "Met " + cs + " kwamen er " + strconv.Itoa(pts) + " punten bij."
	}
	return ""
}
