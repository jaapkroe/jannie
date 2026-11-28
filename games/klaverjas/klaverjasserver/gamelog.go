package klaverjasserver

import (
	"strconv"
	"strings"
	"time"

	"jannie/games/klaverjas/game"
	"jannie/platform/server"
)

// logMatch is klaverjas's match record: no game, but whether it is
// training (games/klaverjas/README.md#game-log-records).
type logMatch struct {
	T        string             `json:"t"` // "match"
	Match    string             `json:"match"`
	Room     string             `json:"room"`
	At       time.Time          `json:"at"`
	Version  string             `json:"version"` // of the server: the git commit it was built from ("dev" from source)
	Seed     uint64             `json:"seed"`
	Training bool               `json:"training"`
	Opts     any                `json:"opts"`
	Players  []server.LogPlayer `json:"players"`
}

// logHand is a finished hand: the cards dealt per seat (and the talon with
// three players), every decision in order (see actToken), with roem
// melden the tricks whose roem was called, and the result.
type logHand struct {
	T      string          `json:"t"` // "hand"
	Match  string          `json:"match"`
	At     time.Time       `json:"at"`
	Hand   int             `json:"hand"`
	Dealer game.Seat       `json:"dealer"`
	Turned game.Suit       `json:"turned"`
	Cards  []string        `json:"cards"`
	Talon  string          `json:"talon,omitempty"`
	Acts   string          `json:"acts"`
	Called []int           `json:"called,omitempty"` // tricks 1–16
	Result game.HandResult `json:"result"`
}

// logReview is a player's review once every grade is in, without the
// replay (the hand records hold the cards).
type logReview struct {
	T      string       `json:"t"` // "review"
	Match  string       `json:"match"`
	At     time.Time    `json:"at"`
	Seat   int          `json:"seat"`
	Name   string       `json:"name"`
	Review *reviewState `json:"review"`
}

type logFeedback struct {
	T      string    `json:"t"` // "feedback"
	Match  string    `json:"match"`
	At     time.Time `json:"at"`
	Seat   int       `json:"seat"`
	Name   string    `json:"name"`
	IP     string    `json:"ip"`
	Device string    `json:"device"`
	Hand   int       `json:"hand,omitempty"` // 0: about the game as a whole
	Trick  int       `json:"trick,omitempty"`
	By     *int      `json:"by,omitempty"` // the reasoning sheet: the seat of the decision commented on (their own)
	Text   string    `json:"text"`
}

// actToken is one decision of a hand in the "acts" of a hand record: the
// seat, then for a card the card ("2AS"), else a letter and its value:
// b1/b0 spelen or passen (gedraaid), tH a trump suit, a90 a bid in the
// auction (a0: pas), dJS7H the two cards laid away.
func actToken(i game.Seat, a action) string {
	s := string(rune('0' + i))
	switch a.kind {
	case actPlay:
		return s + a.card.String()
	case actBid:
		if a.play {
			return s + "b1"
		}
		return s + "b0"
	case actTrump:
		return s + "t" + a.suit.String()
	case actAuction:
		return s + "a" + strconv.Itoa(a.bid)
	case actDiscard:
		return s + "d" + a.cards[0].String() + a.cards[1].String()
	}
	return s + "?"
}

// cardsString is cards as one compact string: "7SAS9H".
func cardsString(cards []game.Card) string {
	var b strings.Builder
	for _, c := range cards {
		b.WriteString(c.String())
	}
	return b.String()
}

// Record is klaverjas's match record (server.Recorder).
func (p *play) Record(rec server.MatchRecord) any {
	return logMatch{T: rec.T, Match: rec.Match, Room: rec.Room, At: rec.At, Version: rec.Version, Seed: rec.Seed,
		Training: p.training, Opts: rec.Opts, Players: rec.Players}
}

// logHand records the hand just finished.
func (p *play) logHand(res game.HandResult) {
	rec := logHand{T: "hand", Match: p.t.MatchID(), At: time.Now().UTC(), Hand: p.handNo, Dealer: p.deal.Dealer(),
		Turned: p.deal.Turned(), Acts: p.acts, Talon: cardsString(p.dealt.talon), Result: res}
	for i := range p.t.Players() {
		rec.Cards = append(rec.Cards, cardsString(p.dealt.hands[i]))
	}
	for k := range 16 {
		if p.called&(1<<k) != 0 {
			rec.Called = append(rec.Called, k+1)
		}
	}
	p.t.Log(rec)
}

// logReview records the review of seat i once, when it is complete.
func (p *play) logReview(i game.Seat, rv *review) {
	if rv.logged {
		return
	}
	out := p.reviewFor(i)
	if out == nil || out.Pending {
		return
	}
	rv.logged = true
	out.Replay = nil
	p.t.Log(logReview{T: "review", Match: p.t.MatchID(), At: time.Now().UTC(), Seat: int(i), Name: p.t.DisplayName(i), Review: out})
}
