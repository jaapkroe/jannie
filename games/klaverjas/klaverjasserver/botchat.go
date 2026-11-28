package klaverjasserver

import (
	"time"

	"jannie/games/klaverjas/game"
	"jannie/platform/server"
)

// greets reports whether the bot at seat i may say hello as the match starts:
// in the lesson on the basic game Juf Jannie introduces herself at once.
func (p *play) greets(i game.Seat) bool {
	return !p.inLesson(planBasis) || i != p.learner().Partner()
}

// chatTrump: the bot that made trump comments on it; if it says nothing (or
// a human chose), a bot of the other side may comment instead.
func (p *play) chatTrump(maker game.Seat) {
	if p.t.BotSay(maker, server.ChatEvent{Kind: "trump", Mine: true}, 700*time.Millisecond) {
		return
	}
	d := p.deal
	p.t.BotsReact(1, 1200*time.Millisecond, func(i game.Seat) (server.ChatEvent, bool) {
		return server.ChatEvent{Kind: "trump"}, d.Side(i) != d.Side(maker)
	})
}

// chatTrick: comments on roem, a big trick, or a partner's good trick.
// Roem that must be called is commented on once it is (callRoem).
func (p *play) chatTrick(t game.Trick) {
	d := p.deal
	team := d.Side(t.Winner)
	if t.RoemTotal() > 0 && !p.opts.meldRoem() {
		p.chatRoem(t)
		return
	}
	if t.Points < 25 || p.t.Rand().Float64() > 0.5 {
		return
	}
	if _, bot := p.t.Bot(t.Winner); bot {
		p.t.BotSay(t.Winner, server.ChatEvent{Kind: "wonTrick", Mine: true, Points: t.Points}, 700*time.Millisecond)
		return
	}
	// A human took it: the partner praises it, or else an opponent sighs.
	if pt := d.Partner(t.Winner); pt != game.NoSeat &&
		p.t.BotSay(pt, server.ChatEvent{Kind: "partnerGood", Mine: true, Points: t.Points}, 700*time.Millisecond) {
		return
	}
	p.t.BotsReact(1, 900*time.Millisecond, func(i game.Seat) (server.ChatEvent, bool) {
		return server.ChatEvent{Kind: "wonTrick", Points: t.Points}, d.Side(i) != team
	})
}

// chatRoem: one bot comments on the roem in trick t.
func (p *play) chatRoem(t game.Trick) {
	d, roem := p.deal, t.RoemTotal()
	p.t.BotsReact(1, 900*time.Millisecond, func(i game.Seat) (server.ChatEvent, bool) {
		return server.ChatEvent{Kind: "roem", Mine: d.Side(i) == d.Side(t.Winner), Points: roem}, true
	})
}

// chatHandEnd: one bot comments on pit, nat or the result.
func (p *play) chatHandEnd(res game.HandResult) {
	d := p.deal
	p.t.BotsReact(1, 1500*time.Millisecond, func(i game.Seat) (server.ChatEvent, bool) {
		team := d.Side(i)
		switch {
		case res.Pit:
			return server.ChatEvent{Kind: "pit", Mine: team == res.PitTeam, Points: game.PitBonus}, true
		case res.Nat && team == res.PlayingTeam:
			return server.ChatEvent{Kind: "nat", Mine: true}, true
		case res.Nat:
			return server.ChatEvent{Kind: "natOpp"}, true
		case res.Score[team] > res.Score[1-team]:
			return server.ChatEvent{Kind: "handWon", Mine: true, Points: res.Score[team]}, true
		default:
			return server.ChatEvent{Kind: "handLost", Mine: true, Points: res.Score[team]}, true
		}
	})
}

// chatGameOver: up to two bots say goodbye; nobody gloats over a draw.
func (p *play) chatGameOver() {
	if p.winner < 0 {
		return
	}
	p.t.BotsReact(2, 1800*time.Millisecond, func(i game.Seat) (server.ChatEvent, bool) {
		if game.ScorerOf(i, p.t.Players()) == p.winner {
			return server.ChatEvent{Kind: "gameWon", Mine: true}, true
		}
		return server.ChatEvent{Kind: "gameLost", Mine: true}, true
	})
}

// replyEvent is the event of the bot at seat i about the chat line text
// of seat from (Chatter). It says whether the bot is the speaker's
// partner and, while tricks are played, whether the bot's side made
// trump: "Nat!" means something else then. With fewer than four players
// partners exist only within a hand: the soloist's two opponents.
func (p *play) replyEvent(from, i game.Seat, text string) (server.ChatEvent, bool) {
	inHand := p.phase == phasePlay && p.deal != nil
	playing := -1
	if inHand {
		playing = p.deal.PlayingTeam()
	}
	partner := i.Team() == from.Team()
	side := i.Team()
	if p.t.Players() != 4 {
		partner, side = false, -2
		if p.deal != nil {
			partner, side = p.deal.Partner(i) == from, p.deal.Side(i)
		}
	}
	return server.ChatEvent{Kind: "reply", Text: text, Mine: partner,
		InHand: inHand, Playing: side == playing}, i != from
}
