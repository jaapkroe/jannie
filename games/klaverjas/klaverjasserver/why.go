package klaverjasserver

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"

	"jannie/games/klaverjas/game"
	"jannie/platform/server"
)

// The reasoning of the AI (games/klaverjas/README.md#the-reasoning-on-the-server):
// a player alone with bots at a table of four asks the engine's reasoning
// for their own decisions (why) and comments on them (feedback), which
// goes to the game log, while the match runs and after it. Looking back at
// a hand is the review's (handReview).

// maxReasoningFeedback limits the feedback lines in a match of a player who
// comments from the reasoning sheet.
const maxReasoningFeedback = 200

// handData is hand h (its number) of the match as dealt and its decisions
// so far, as tokens (actToken): a finished hand or the one in play.
func (p *play) handData(h int) (dealtCards, []string, bool) {
	if k := h - 1; k >= 0 && k < len(p.handDealt) {
		return p.handDealt[k], strings.Fields(p.handActs[k]), true
	}
	if h == p.handNo && p.deal != nil && p.t.InHand() {
		return p.dealt, strings.Fields(p.acts), true
	}
	return dealtCards{}, nil, false
}

// dealOf starts the deal of cards dc.
func (p *play) dealOf(dc dealtCards) *game.Deal {
	return game.NewDealFor(p.t.Players(), dc.dealer, dc.hands, dc.talon, p.opts.TrumpMode, p.opts.Rules, dc.turned)
}

// handReplay is finished hand h as the replay shows it
// (games/klaverjas/README.md#the-review): the cards as dealt, sorted under
// its trump, the tricks as written, and the graded decisions of rv's player in it,
// with every option's figures or (figures false) without.
func (p *play) handReplay(h int, rv *review, figures bool) replayHand {
	dc, acts, _ := p.handData(h)
	d := p.dealOf(dc)
	out := replayHand{Hand: h, Choices: rv.choicesIn(h, figures)}
	for _, tok := range acts {
		seat, a, err := parseAct(tok)
		if err != nil || applyAct(d, seat, a) != nil {
			break
		}
	}
	trump, known := d.Trump()
	for s := range p.t.Players() {
		out.Cards[s] = game.SortHand(dc.hands[s], trump, known)
	}
	out.Tricks = p.writtenTricks(d.Tricks(), h)
	return out
}

// decision finds the decision of seat in trick t (1–8; 0: the seat's last
// decision before the first card, or the one awaited now) of hand h, and
// rebuilds the deal up to it. done is what was decided, or nil for the
// decision awaited now: the hand in play, the seat's turn. ok is false
// when there is no such decision (yet).
func (p *play) decision(h, t int, seat game.Seat) (d *game.Deal, done *action, ok bool) {
	dc, acts, found := p.handData(h)
	if !found || !seat.ValidFor(p.t.Players()) || t < 0 || t > 8 {
		return nil, nil, false
	}
	live := h == p.handNo && p.t.InHand()
	// Before the first card a seat may decide twice (gedraaid: a pass, then
	// trump once everyone passed): on its turn, the decision awaited now.
	awaited := t == 0 && live && p.deal.Turn() == seat && (p.deal.Phase() == game.PhaseBid || p.deal.Phase() == game.PhaseTrump)
	at, cards := -1, 0
	for k, tok := range acts {
		s, a, err := parseAct(tok)
		if err != nil {
			return nil, nil, false
		}
		switch {
		case a.kind == actPlay:
			if s == seat && cards/p.t.Players()+1 == t {
				at = k
			}
			cards++
		case t == 0 && s == seat && !awaited:
			at = k
		}
	}
	d = p.dealOf(dc)
	upTo := acts
	if at >= 0 {
		upTo = acts[:at]
	}
	for _, tok := range upTo {
		s, a, _ := parseAct(tok)
		if applyAct(d, s, a) != nil {
			return nil, nil, false
		}
	}
	if at >= 0 {
		_, a, _ := parseAct(acts[at])
		return d, &a, true
	}
	play := d.Phase() == game.PhasePlay
	now := live && d.Turn() == seat && (t == 0) != play && (t == 0 || cards/p.t.Players()+1 == t)
	return d, nil, now
}

// reasoning reports whether the player here may ask the engine's reasoning
// for their decisions (why) and comment on them while the match runs:
// alone with bots, at a table of four (the engine reasons for four). With
// other people at the table it would be help nobody else has.
func (p *play) reasoning() bool { return p.t.Players() == 4 && p.t.HumanCount() == 1 }

// matchView is what seat knew in deal d, a moment of hand h, with the
// match fields filled in as viewFor does, and the signals the table plays
// with by now (p.signals: none before the lesson on them).
func (p *play) matchView(d *game.Deal, seat game.Seat, h int) game.View {
	v := d.View(seat)
	v.HandNo, v.HandsTotal = h, p.opts.Hands
	v.MatchScore = make([]int, len(p.total))
	for _, row := range p.scores {
		if row.Hand < h {
			for k, g := range row.Gains {
				v.MatchScore[k] += g
			}
		}
	}
	sig := p.signals()
	v.Signals = &sig
	return v
}

// decisionArgs reads the decision of the sender a why or feedback is
// about: hand and trick.
func decisionArgs(m *inMsg) (h, t int, ok bool) {
	if m.Hand == nil || m.Trick == nil {
		return 0, 0, false
	}
	return *m.Hand, *m.Trick, true
}

// cmdWhy works out the engine's reasoning for a decision of the asker
// (games/klaverjas/README.md#client--server), made or awaited now. It
// runs in the background, one at a time per room and over all rooms (the
// search takes every core), and the answer goes to the asker.
func (p *play) cmdWhy(i game.Seat, m *inMsg) error {
	if !p.reasoning() {
		return errors.New("De redenering van de AI vraag je op aan een tafel van vier, zonder andere mensen.")
	}
	h, t, ok := decisionArgs(m)
	var d *game.Deal
	var done *action
	ok = ok && p.phase != phaseLobby // the lobby has no hands: nothing to explain
	if ok {
		d, done, ok = p.decision(h, t, i)
	}
	if !ok {
		return errors.New("Die beslissing is er (nog) niet.")
	}
	if p.explaining {
		return server.Limited(errors.New("Even geduld: de AI denkt nog na over de vorige vraag."))
	}
	p.explaining = true
	v := p.matchView(d, i, h)
	msg := whyMsg{T: "why", Hand: h, Trick: t, Seat: i, Options: []optionJSON{}}
	if done != nil {
		played := choiceOf(*done)
		msg.Played = &played
	}
	asker, log := p.t.Person(i), p.t.Logger()
	p.t.Background(func() any {
		p.g.explains <- struct{}{}
		defer func() { <-p.g.explains }()
		return explain(p.ai, log, v)
	}, func(a any) {
		p.explaining = false
		e, _ := a.(Explanation)
		msg.fill(e)
		if p.t.Person(i) == asker {
			p.t.Send(i, msg)
		}
	})
	return nil
}

// explain asks ai for the reasoning of view v; a panic gives none, and is
// logged to log.
func explain(ai AI, log *slog.Logger, v game.View) (e Explanation) {
	defer func() {
		if r := recover(); r != nil {
			log.Error("Explain panicked", "panic", fmt.Sprint(r))
			e = Explanation{}
		}
	}()
	return ai.Explain(v)
}

// tenths rounds points to tenths, share a share of deals to thousandths.
func tenths(x float64) float64 { return math.Round(10*x) / 10 }
func share(x float64) float64  { return math.Round(1000*x) / 1000 }

// figureOf is option o as the replay and the reasoning show it, rounded.
func figureOf(o Option) figureJSON {
	return figureJSON{choiceJSON: choiceJSON(o.Choice), Value: tenths(o.Value), SE: tenths(o.SE), NatUs: share(o.NatUs), NatThem: share(o.NatThem)}
}

// fill puts explanation e in msg, rounded as figureOf.
func (msg *whyMsg) fill(e Explanation) {
	msg.Normaal, msg.Rule, msg.Sterk = choiceJSON(e.Normaal), e.Rule, choiceJSON(e.Sterk)
	msg.SterkWhy, msg.HintWhy = e.SterkWhy, e.HintWhy
	msg.Hint, msg.HintText, msg.Worlds = choiceJSON(e.Hint), e.HintText, e.Worlds
	for _, o := range e.Options {
		oj := optionJSON{figureJSON: figureOf(o), Us: tenths(o.Us), Them: tenths(o.Them), Why: o.Why}
		for _, p := range o.Parts {
			oj.Parts = append(oj.Parts, tenths(p))
		}
		msg.Options = append(msg.Options, oj)
	}
}

// choiceOf is decision a as a choice: a card, a suit or a bid.
func choiceOf(a action) choiceJSON {
	switch a.kind {
	case actPlay:
		c := a.card
		return choiceJSON{Card: &c}
	case actTrump:
		s := a.suit
		return choiceJSON{Suit: &s}
	case actBid:
		p := a.play
		return choiceJSON{Play: &p}
	}
	return choiceJSON{}
}

var errBadAct = errors.New("onbekende actie")

// parseAct reads a token of actToken.
func parseAct(tok string) (game.Seat, action, error) {
	if len(tok) < 3 || tok[0] < '0' || tok[0] > '3' {
		return game.NoSeat, action{}, errBadAct
	}
	seat, rest := game.Seat(tok[0]-'0'), tok[1:]
	// A kind is a small letter; a card starts with a capital or a digit.
	switch rest[0] {
	case 'b':
		if rest == "b0" || rest == "b1" {
			return seat, action{kind: actBid, play: rest == "b1"}, nil
		}
	case 't':
		if s, err := game.ParseSuit(rest[1:]); err == nil {
			return seat, action{kind: actTrump, suit: s}, nil
		}
	case 'a':
		if n, err := strconv.Atoi(rest[1:]); err == nil {
			return seat, action{kind: actAuction, bid: n}, nil
		}
	case 'd':
		if len(rest) == 5 {
			a, errA := game.ParseCard(rest[1:3])
			b, errB := game.ParseCard(rest[3:5])
			if errA == nil && errB == nil {
				return seat, action{kind: actDiscard, cards: [2]game.Card{a, b}}, nil
			}
		}
	default:
		if c, err := game.ParseCard(rest); err == nil {
			return seat, action{kind: actPlay, card: c}, nil
		}
	}
	return game.NoSeat, action{}, errBadAct
}

// applyAct makes decision a of seat in deal d.
func applyAct(d *game.Deal, seat game.Seat, a action) error {
	switch a.kind {
	case actTrump:
		return d.ChooseTrump(seat, a.suit)
	case actBid:
		return d.Bid(seat, a.play)
	case actAuction:
		return d.Auction(seat, a.bid)
	case actDiscard:
		return d.Discard(seat, a.cards[:])
	case actPlay:
		return d.Play(seat, a.card)
	}
	return errBadAct
}
