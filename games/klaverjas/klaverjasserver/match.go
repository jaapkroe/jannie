package klaverjasserver

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"jannie/games/klaverjas/game"
	"jannie/platform/server"
)

type actKind uint8

const (
	actTrump actKind = iota + 1
	actBid
	actAuction
	actDiscard
	actPlay
)

// action is one decision by a seat: a trump suit, spelen or passen, a bid
// in the auction (0: pass), two cards to lay away or a card to play.
type action struct {
	kind  actKind
	suit  game.Suit
	play  bool
	bid   int
	cards [2]game.Card
	card  game.Card
}

var errBadBrain = errors.New("brain answered something illegal")

// decide asks brain b for the decision of view v; an illegal answer
// falls back to a safe legal choice (and a panic does, in the table's
// guard: Play.Decision).
func decide(b Brain, v game.View, log *slog.Logger) action {
	switch v.Phase {
	case game.PhaseTrump:
		s := b.ChooseTrump(v)
		if s >= game.NumSuits || (turnedBarred(v) && s == v.Turned) {
			log.Error("bot chose an invalid trump", "err", errBadBrain)
			return fallback(v)
		}
		return action{kind: actTrump, suit: s}
	case game.PhaseBid:
		return action{kind: actBid, play: b.Bid(v)}
	case game.PhaseAuction:
		bid := b.Auction(v)
		if bid != 0 && (bid < v.MinNextBid() || bid > game.MaxBid || bid%game.BidStep != 0) {
			log.Error("bot made an invalid bid", "err", errBadBrain)
			return fallback(v)
		}
		return action{kind: actAuction, bid: bid}
	case game.PhaseDiscard:
		cs := b.Discard(v)
		if cs[0] == cs[1] || !slices.Contains(v.Hand, cs[0]) || !slices.Contains(v.Hand, cs[1]) {
			log.Error("bot laid away cards it does not hold", "err", errBadBrain)
			return fallback(v)
		}
		return action{kind: actDiscard, cards: cs}
	case game.PhasePlay:
		c := b.Play(v)
		if !slices.Contains(v.Legal, c) {
			log.Error("bot played an illegal card", "err", errBadBrain)
			return fallback(v)
		}
		return action{kind: actPlay, card: c}
	}
	return fallback(v)
}

// fallback is a legal decision without any thought: the longest allowed
// suit as trump, pass, the last two cards to lay away, or the first legal
// card.
func fallback(v game.View) action {
	switch v.Phase {
	case game.PhaseTrump:
		var n [game.NumSuits]int
		for _, c := range v.Hand {
			n[c.Suit]++
		}
		barred := turnedBarred(v)
		best := game.Suit(0)
		if barred && v.Turned == best {
			best = 1
		}
		for s := game.Suit(0); s < game.NumSuits; s++ {
			if !(barred && s == v.Turned) && n[s] > n[best] {
				best = s
			}
		}
		return action{kind: actTrump, suit: best}
	case game.PhaseBid:
		return action{kind: actBid}
	case game.PhaseAuction:
		return action{kind: actAuction}
	case game.PhaseDiscard:
		a := action{kind: actDiscard}
		if n := len(v.Hand); n >= 2 {
			a.cards = [2]game.Card{v.Hand[n-2], v.Hand[n-1]}
		}
		return a
	default:
		legal := v.Legal
		if len(legal) == 0 {
			legal = game.LegalMoves(v.Hand, v.Current, v.Seat, v.Trump, v.Rules)
		}
		if len(legal) == 0 {
			return action{kind: actPlay}
		}
		return action{kind: actPlay, card: legal[0]}
	}
}

// turnedBarred reports whether the turned suit may not be chosen as trump:
// gedraaid after everyone passed. A forced soloist with three players
// chooses freely.
func turnedBarred(v game.View) bool { return v.Forced && v.Players != 3 }

// startKlaverjas deals the first hand of a match of klaverjas.
func (p *play) startKlaverjas() {
	p.total = make([]int, game.Scorers(p.t.Players()))
	p.startReviews()
	// Without the seed: the chat names it at game over (docs/server.md#the-seed).
	p.t.SysChat("Het spel begint: %d potjes, %s. Veel plezier!", p.opts.Hands, p.opts.variantNL())
	p.signalChat()
	p.roemChat()
	p.startHand()
}

// signalChat puts the table's agreements on signals in the chat at the
// start of a match with four players
// (games/klaverjas/README.md#chat-at-the-start-of-a-match), each with what
// it says. A lesson has none to tell: Juf Jannie gives them herself in the
// lesson on signals, and the other lessons play without.
func (p *play) signalChat() {
	if p.t.Players() != 4 || p.lessonsOn() {
		return
	}
	rules := signalRules(p.signals())
	if len(rules) == 0 {
		p.t.SysChat("Aan deze tafel spreken we geen seinen af.")
		return
	}
	p.t.SysChat("Seinen aan deze tafel:")
	for _, text := range rules {
		p.t.SysChat("%s", text)
	}
}

// startHand shuffles and deals the next hand from the match's seed; the
// first dealer is drawn from it too.
func (p *play) startHand() {
	n := p.t.Players()
	var dealer game.Seat
	if p.deal != nil {
		dealer = p.deal.Voorhand()
	} else {
		dealer = p.firstDealer()
	}
	p.handNo++
	p.t.SetHand(p.handNo)
	p.missed, p.misses = nil, nil
	hands, talon := game.ShuffleFor(n, p.t.Deals())
	turned := game.Suit(p.t.Deals().IntN(game.NumSuits))
	p.dealt = dealtCards{dealer: dealer, talon: slices.Clone(talon), turned: turned}
	for i := range hands {
		p.dealt.hands[i] = slices.Clone(hands[i])
	}
	p.acts = ""
	p.deal = game.NewDealFor(n, dealer, hands, talon, p.opts.TrumpMode, p.opts.Rules, turned)
	p.setPhase(string(p.deal.Phase()))
	p.collected = false
	p.lastTrick = nil
	p.calling, p.called, p.unwritten = false, 0, [2]int{}
	p.nextAt = time.Time{}
	p.t.Pause(stepDealt, p.t.Pace().Deal)
	p.gradeHands()
	p.emit(evDeal{Type: "deal", HandNo: p.handNo, Dealer: dealer})
}

// firstDealer draws the dealer of the match's first hand from its seed.
func (p *play) firstDealer() game.Seat { return game.Seat(p.t.Deals().IntN(p.t.Players())) }

// resumeKlaverjas goes on after pause s of a hand of klaverjas.
func (p *play) resumeKlaverjas(s server.Step) {
	switch s {
	case stepDealt:
		p.openTurn()
		if p.deal.Mode() == game.Gedraaid {
			p.emit(evTurned{Type: "turned", Suit: p.deal.Turned()})
		} else {
			p.emit(nil)
		}
	case stepContract, stepAnnounced:
		p.openTurn()
		p.emit(nil)
	case stepCollect:
		p.closeCall()
		p.collected = true
		p.nextAt = time.Time{}
		w := p.deal.Current().Winner
		if p.deal.Phase() == game.PhaseDone {
			p.emit(evCollect{Type: "collect", Winner: w})
			p.endHand()
			return
		}
		p.openTurn()
		p.emit(evCollect{Type: "collect", Winner: w})
	}
}

// viewFor is what seat i knows, with the match fields filled in.
func (p *play) viewFor(i game.Seat) game.View {
	v := p.deal.View(i)
	v.HandNo = p.handNo
	v.HandsTotal = p.opts.Hands
	v.MatchScore = slices.Clone(p.total)
	sig := p.signals()
	v.Signals = &sig
	return v
}

// humanAct applies a decision of a connected human; an error goes back to
// them (Move).
func (p *play) humanAct(i game.Seat, a action) error {
	if !p.t.InHand() {
		return errors.New("Dat kan nu niet.")
	}
	miss := p.missedHintFor(i, a)
	if a.kind == actPlay {
		p.missed = miss // explained with the trick
		if p.t.Pending() == 0 {
			p.clearLesson() // the lesson of the turn has done its job
		}
	}
	v, graded := p.beforeChoice(i, a)
	opened, on := p.openedAt, p.openedOn
	err := p.act(i, a)
	switch {
	case err != nil:
		p.missed = nil
		if graded {
			p.reviewOf(i).roemAt = 0
		}
	case miss != nil && a.kind != actPlay:
		p.misses = append(p.misses, *miss) // explained with the first trick
	}
	if err == nil && graded {
		p.timeChoice(i, opened, on, &v)
		p.gradeChoice(i, v, a)
	}
	if errors.Is(err, game.ErrNotYourTurn) {
		return server.NotYourTurn(err)
	}
	return err
}

// act applies one decision of seat i, emits the events and moves on.
func (p *play) act(i game.Seat, a action) error {
	if !p.t.InHand() {
		return game.ErrWrongPhase
	}
	if p.t.Pending() != 0 {
		return server.ErrPaused
	}
	d := p.deal
	pace := p.t.Pace()
	switch a.kind {
	case actTrump:
		forced := d.Forced()
		if err := d.ChooseTrump(i, a.suit); err != nil {
			return err
		}
		p.setPhase(phasePlay)
		p.t.Pause(stepAnnounced, pace.Announce)
		p.emit(evTrump{Type: "trump", Seat: i, Suit: a.suit, Forced: forced})
		p.chatTrump(i)
	case actAuction:
		if err := d.Auction(i, a.bid); err != nil {
			return err
		}
		p.setPhase(string(d.Phase()))
		if d.Phase() == game.PhaseDiscard {
			soloist, bid := d.Contract()
			p.t.Pause(stepContract, pace.Announce)
			p.emit(evAuction{Type: "auction", Seat: i, Bid: a.bid})
			p.emit(evContract{Type: "contract", Seat: soloist, Bid: bid, Forced: d.Forced()})
			break
		}
		p.openTurn()
		p.emit(evAuction{Type: "auction", Seat: i, Bid: a.bid})
		if a.bid == 0 {
			p.t.BotSay(i, server.ChatEvent{Kind: "pass", Mine: true}, 300*time.Millisecond)
		}
	case actDiscard:
		if err := d.Discard(i, a.cards[:]); err != nil {
			return err
		}
		p.setPhase(string(d.Phase()))
		p.openTurn()
		p.emit(evSeat{Type: "discard", Seat: i})
	case actBid:
		if err := d.Bid(i, a.play); err != nil {
			return err
		}
		if a.play {
			p.setPhase(phasePlay)
			p.t.Pause(stepAnnounced, pace.Announce)
			p.emit(evBid{Type: "bid", Seat: i, Play: true})
			p.emit(evTrump{Type: "trump", Seat: i, Suit: d.Turned()})
			p.chatTrump(i)
		} else {
			p.setPhase(string(d.Phase()))
			p.openTurn()
			p.emit(evBid{Type: "bid", Seat: i})
			p.t.BotSay(i, server.ChatEvent{Kind: "pass", Mine: true}, 300*time.Millisecond)
		}
	case actPlay:
		if err := d.Play(i, a.card); err != nil {
			return err
		}
		t := d.Current()
		if len(t.Cards) < d.Players() {
			p.openTurn()
			p.emit(evPlay{Type: "play", Seat: i, Card: a.card})
			if p.t.Rand().Float64() < 0.1 {
				p.t.BotSay(i, server.ChatEvent{Kind: "play", Mine: true}, 300*time.Millisecond)
			}
			break
		}
		p.collected = false
		p.lastTrick = &t
		p.trickNo++
		p.t.Trick()
		tips := p.trickTips(t)
		p.t.Pause(stepCollect, p.trickPause(t))
		lesson := p.trickLessons(t, tips)
		switch read := readTime(tips); {
		case lesson != nil:
			p.t.SetPauseEnd(time.Time{}) // the trick waits for the lesson, its explanation first
		case d.Phase() == game.PhaseDone && read > 0:
			// Training: the summary would cover the last tip at once, so
			// the last trick stays until it is read (or tipRead).
			p.t.Pause(stepCollect, max(pace.Trick, read))
			p.nextAt = p.t.PauseEnds()
		}
		p.openCall(&t)
		p.emit(evPlay{Type: "play", Seat: i, Card: a.card})
		roem := t.Roem
		if roem == nil || p.opts.meldRoem() {
			roem = []game.RoemItem{} // called roem comes with the event roem
		}
		if lesson != nil {
			p.startLesson(lesson) // on screen with the trick
		}
		p.emit(evTrick{Type: "trick", Winner: t.Winner, Points: t.Points, Roem: roem, Last: d.Phase() == game.PhaseDone})
		p.reviewTrick(t)
		if lesson == nil {
			p.sendTips(tips)
		}
		p.chatTrick(t)
	default:
		return errors.New("onbekende actie")
	}
	if p.acts != "" {
		p.acts += " "
	}
	p.acts += actToken(i, a)
	return nil
}

// missedHint is a training hint the player did not follow: it advised
// another card, trump suit or bid than the one chosen.
type missedHint struct {
	seat game.Seat
	hint hint
}

// missedHintFor returns the hint seat i saw this turn when action a is not
// the advised one, else nil.
func (p *play) missedHintFor(i game.Seat, a action) *missedHint {
	h := p.hintVal
	if !p.tipsOn() || p.hintStep != p.step || h == nil || p.deal == nil || p.deal.Turn() != i {
		return nil
	}
	switch {
	case a.kind == actPlay && h.Card != nil && *h.Card != a.card:
	case a.kind == actTrump && h.Suit != nil && *h.Suit != a.suit:
	case a.kind == actBid && h.Play != nil && *h.Play != a.play:
	default:
		return nil
	}
	return &missedHint{seat: i, hint: *h}
}

// trickTips explains a finished trick to the player in training, per seat,
// and what the hint was when they played another card. The first trick of
// a hand also says so of a trump choice or bid that went against the hint.
func (p *play) trickTips(t game.Trick) (tips [4]string) {
	missed, choices := p.missed, p.misses
	p.missed, p.misses = nil, nil
	if !p.tipsOn() {
		return tips
	}
	trump, _ := p.deal.Trump()
	for i := range p.t.Players() {
		if !p.t.Present(game.Seat(i)) {
			continue
		}
		var names [4]string
		for k := range names {
			names[k] = p.t.DisplayName(game.Seat(k))
		}
		names[i] = "jij"
		parts := []string{p.explainTrick(t, trump, names)}
		for _, m := range choices {
			if m.seat == game.Seat(i) {
				parts = append(parts, p.missedText(game.Seat(i), &m))
			}
		}
		if missed != nil && missed.seat == game.Seat(i) {
			parts = append(parts, p.missedText(game.Seat(i), missed))
		}
		tips[i] = strings.TrimSpace(strings.Join(parts, " "))
	}
	return tips
}

// sendTips sends the tips of trickTips, each also in the chat as a line of
// Juf Jannie, to read back.
func (p *play) sendTips(tips [4]string) {
	for i, text := range tips {
		if text != "" && p.t.Send(game.Seat(i), tipMsg{T: "tip", Text: text}) {
			p.coachChat(text)
		}
	}
}

// readTime is how long the longest of the tips takes to read: a moment to
// look up and 250 ms a word, at most tipReadMax. 0 without a tip.
func readTime(tips [4]string) time.Duration {
	words := 0
	for _, text := range tips {
		words = max(words, len(strings.Fields(text)))
	}
	if words == 0 {
		return 0
	}
	return min(2*time.Second+time.Duration(words)*250*time.Millisecond, tipReadMax)
}

// missedText says what the hint advised, with its reason: "Juf Jannie had ♣9
// aangeraden: …", "Juf Jannie had ♥ als troef aangeraden: …", "Juf Jannie had
// aangeraden om te passen: …". The opening of the hint that only repeats
// the advice ("Speel ♣9: ", "Kies ♥ als troef: ", "Passen: ") is left out.
func (p *play) missedText(i game.Seat, m *missedHint) string {
	who := "De tip"
	if b, ok := p.t.Bot(i.Partner()); ok {
		who = b.Name
	}
	h := &m.hint
	var advised string
	switch {
	case h.Card != nil:
		advised = "had " + game.CardShortNL(*h.Card) + " aangeraden"
	case h.Suit != nil:
		advised = "had " + h.Suit.Symbol() + " als troef aangeraden"
	case h.Play != nil && *h.Play:
		advised = "had aangeraden om te spelen"
	case h.Play != nil:
		advised = "had aangeraden om te passen"
	}
	why, ok := hintWhy(h)
	switch {
	case ok && why != "":
		return who + " " + advised + ": " + why
	case h.Text == "":
		return who + " " + advised + "."
	}
	return who + " " + advised + ". " + h.Text
}

// hintWhy returns the reason in the text of hint h, after its opening that
// only names the advice: "Speel ♣9: ", "Kies ♥ als troef: ", "Spelen: ",
// "Passen: ". ok is false for a hint that opens otherwise.
func hintWhy(h *hint) (why string, ok bool) {
	switch {
	case h.Card != nil:
		why, ok = strings.CutPrefix(h.Text, "Speel "+game.CardShortNL(*h.Card)+": ")
	case h.Suit != nil:
		_, why, ok = strings.Cut(h.Text, "Kies "+h.Suit.Symbol()+" als troef: ")
	case h.Play != nil && *h.Play:
		why, ok = strings.CutPrefix(h.Text, "Spelen: ")
	case h.Play != nil:
		why, ok = strings.CutPrefix(h.Text, "Passen: ")
	}
	return why, ok
}

func (p *play) explainTrick(t game.Trick, trump game.Suit, names [4]string) (text string) {
	defer func() {
		if v := recover(); v != nil {
			p.t.Logger().Error("ExplainTrick panicked", "panic", fmt.Sprint(v))
			text = ""
		}
	}()
	return p.ai.ExplainTrick(t, trump, names)
}

// hintFor returns the training hint for seat i on its turn, computed once
// per turn.
func (p *play) hintFor(i game.Seat) *hint {
	if p.hintStep == p.step && p.hintVal != nil {
		return p.hintVal
	}
	v := p.viewFor(i)
	a, ok := p.advise(v)
	if !ok {
		return nil
	}
	h := &hint{Text: a.Text}
	switch v.Phase {
	case game.PhaseTrump:
		if a.Suit != nil && *a.Suit < game.NumSuits && !(v.Forced && *a.Suit == v.Turned) {
			s := *a.Suit
			h.Suit = &s
		}
	case game.PhaseBid:
		if a.Play != nil {
			p := *a.Play
			h.Play = &p
		}
	case game.PhasePlay:
		if a.Card != nil && slices.Contains(v.Legal, *a.Card) {
			c := *a.Card
			h.Card = &c
		}
	}
	if h.Card == nil && h.Suit == nil && h.Play == nil && h.Text == "" {
		return nil
	}
	p.hintStep, p.hintVal = p.step, h
	return h
}

func (p *play) advise(v game.View) (a Advice, ok bool) {
	defer func() {
		if v := recover(); v != nil {
			p.t.Logger().Error("Advise panicked", "panic", fmt.Sprint(v))
			ok = false
		}
	}()
	return p.ai.Advise(v), true
}

// endHand scores the finished hand and shows the summary.
func (p *play) endHand() {
	d := p.deal
	res := d.ResultRoem(p.writtenRoem())
	gains := res.Gains[:len(p.total)]
	p.scores = append(p.scores, scoreRow{
		Hand: p.handNo, Dealer: res.Dealer, Trump: res.Trump, TrumpBy: res.TrumpBy,
		PlayingTeam: res.PlayingTeam, Bid: res.Bid, Points: res.Points, Roem: res.Roem, Score: res.Score,
		Gains: slices.Clone(gains), Nat: res.Nat, Pit: res.Pit,
	})
	for k, g := range gains {
		p.total[k] += g
	}
	p.handCalled = append(p.handCalled, p.called)
	tricks := p.writtenTricks(d.Tricks(), p.handNo)
	p.prev = &prevHand{Tricks: tricks, Result: res}
	p.handTricks = append(p.handTricks, tricks)
	p.handActs = append(p.handActs, p.acts)
	p.handDealt = append(p.handDealt, p.dealt)
	p.logHand(res)
	p.phase = phaseHandEnd
	// Alone at the table (training, or one person with bots) the player
	// looks back at the hand at leisure and goes on with ready.
	after := p.t.Pace().Summary
	if p.training {
		after = 0
	}
	p.t.SummaryTogether(evHandEnd{Type: "handEnd", Result: res}, after)
	p.chatLesson()
	p.chatHandEnd(res)
}

// nextHand deals the next hand, or ends the match after the last one.
func (p *play) nextHand() {
	p.nextAt = time.Time{}
	if p.handNo < p.opts.Hands {
		p.startHand()
		return
	}
	p.phase = phaseGameOver
	p.winner = topScorer(p.total)
	p.t.GameOver(p.total, p.winner)
	p.chatGameOver()
	for i := range p.reviews {
		if rv := p.reviewAt(game.Seat(i)); rv != nil {
			p.logReview(game.Seat(i), rv)
		}
	}
	p.t.Logger().Info("match over", "hands", p.handNo, "total", p.total)
}

// topScorer returns the index of the highest total, -1 when the highest
// is shared (a draw).
func topScorer(total []int) int {
	best, shared := -1, false
	for k, t := range total {
		switch {
		case best < 0 || t > total[best]:
			best, shared = k, false
		case t == total[best]:
			shared = true
		}
	}
	if shared {
		return -1
	}
	return best
}
