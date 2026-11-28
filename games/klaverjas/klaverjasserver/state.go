package klaverjasserver

import (
	"time"

	"jannie/games/klaverjas/game"
)

// stateFor builds the full state `s` for the player at seat i
// (games/klaverjas/README.md#state-s).
func (p *play) stateFor(i game.Seat) *state {
	sh := p.t.Shared(i)
	s := &state{
		Code:        sh.Code,
		Phase:       sh.Phase,
		Opts:        sh.Opts,
		Training:    p.room.training, // the room's: the lobby's play is older than create's options
		You:         sh.You,
		Host:        sh.Host,
		HandNo:      p.handNo,
		Hands:       p.room.Hands,
		Players:     sh.Players,
		Dealer:      -1,
		Voorhand:    -1,
		Bids:        make([]int, p.t.Players()),
		Bidder:      -1,
		Soloist:     -1,
		Talon:       []game.Card{},
		Discards:    []game.Card{},
		TrumpBy:     -1,
		PlayingTeam: -1,
		Turn:        -1,
		Takeover:    sh.Takeover,
		Hand:        []game.Card{},
		Scores:      p.scores,
		Total:       p.total,
		PrevHand:    p.prev,
		Winner:      -1,
	}
	if s.Scores == nil {
		s.Scores = []scoreRow{}
	}
	if p.training && i == p.learner() {
		s.Lesson = p.lesson
		if n, ok := p.trumpsLeft(); ok {
			s.TrumpsLeft = &n
		}
	}
	if s.Total == nil {
		s.Total = make([]int, game.Scorers(p.t.Players()))
	}
	for k := range s.Bids {
		s.Bids[k] = -1
	}
	switch sh.Phase {
	case phaseLobby:
		s.Roster = sh.Roster
		return s
	case phaseHandEnd:
		s.NextAt = sh.NextAt // the summary's countdown
	case phasePlay: // training's last trick kept for its tip, or roem melden's window
		s.NextAt = unixMilli(p.nextAt)
	case phaseGameOver:
		s.Winner = p.winner
		s.Review = p.reviewFor(i)
	}
	d := p.deal
	if d == nil {
		return s
	}
	s.Dealer, s.Voorhand = int(d.Dealer()), int(d.Voorhand())
	bids := d.Bids()
	copy(s.Bids, bids[:])
	s.Forced = d.Forced()
	if d.Mode() == game.Gedraaid && d.Players() != 3 {
		t := d.Turned()
		s.Turned = &t
	}
	if d.Players() == 3 {
		bidder, bid := d.Contract()
		s.Bid, s.Bidder = bid, int(bidder)
		if d.Phase() != game.PhaseAuction {
			s.Soloist = int(bidder)
		}
		if bidder == i && d.Phase() != game.PhaseAuction && p.t.InHand() {
			s.Talon = d.Talon()
			if ds := d.Discards(); ds != nil {
				s.Discards = ds
			}
		}
	}
	trump, known := d.Trump()
	if known {
		s.Trump = &trump
		s.TrumpBy = int(d.TrumpBy())
		s.PlayingTeam = d.PlayingTeam()
	}
	s.TricksWon, s.HandPoints, s.HandRoem = d.TricksWon(), d.HandPoints(), p.writtenRoem()
	s.LastTrick = p.writtenTrick(p.lastTrick)
	if d.Players() == 2 && p.t.InHand() {
		var piles [2][8]game.Pile
		var roem [2][]game.RoemItem
		for k := range game.Seat(2) {
			piles[k] = d.Piles(k)
			roem[k] = d.OpenRoem(k)
			if roem[k] == nil {
				roem[k] = []game.RoemItem{}
			}
		}
		s.Piles, s.OpenRoem = &piles, &roem
	}
	if !p.t.InHand() {
		return s
	}
	s.Hand = game.SortHand(d.Hand(i), trump, known)
	s.Trick = p.shownTrick()
	s.CallRoem = p.mayCall(i)
	if p.t.Pending() == 0 {
		s.Turn = int(d.Turn())
	}
	if s.Turn == int(i) {
		if d.Phase() == game.PhasePlay {
			legal := d.Legal()
			s.Legal = make([]game.Card, 0, len(legal))
			for _, c := range s.Hand {
				for _, l := range legal {
					if c == l {
						s.Legal = append(s.Legal, c)
					}
				}
			}
			s.Rule = d.Constraint()
		}
		if p.tipsOn() {
			s.Hint = p.hintFor(i)
		}
	}
	if p.opts.Open { // training only (roomOpts.fix)
		var all [4][]game.Card
		for k := range all {
			all[k] = game.SortHand(d.Hand(game.Seat(k)), trump, known)
		}
		s.Hands4 = &all
	}
	return s
}

// shownTrick is the trick on the table: the complete trick, as written,
// until it is collected, then the empty next trick led by its winner.
func (p *play) shownTrick() *game.Trick {
	t := p.deal.Current()
	if len(t.Cards) < p.deal.Players() {
		return &t
	}
	if p.collected {
		return &game.Trick{Leader: t.Winner, Winner: game.NoSeat, Cards: []game.Played{}}
	}
	return p.writtenTrick(&t)
}

// unixMilli is t in unix ms, 0 for the zero time.
func unixMilli(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}
