package klaverjasserver

import (
	"errors"
	"strings"
	"time"

	"jannie/games/klaverjas/game"
)

// Roem melden (games/klaverjas/README.md#roem-melden): with option roem
// iedereen or eigen the roem of a trick is written once someone calls it,
// while the complete trick lies on the table: roemWindow, or until soon
// after the call. The engine counts all roem as before; the table keeps
// what was called and scores that.

// The values of option roem. Automatisch, "automatisch" on the wire, is ""
// in Options: a table that writes roem by itself sends no roem in its
// options, and an old log line without it reads the same.
const (
	roemAuto     = ""
	roemIedereen = "iedereen"
	roemEigen    = "eigen"
)

// meldRoem reports whether roem is written only when called.
func (o Options) meldRoem() bool { return o.Roem == roemIedereen || o.Roem == roemEigen }

// How long a trick with roem lies for its call, at every tempo: the
// flight of its last card on the client (roemLead), before the button
// shows, then the time to call (roemWindow); and how long it stays after
// a call (at least the tempo's trick pause from when it was complete).
const (
	roemLead   = 400 * time.Millisecond
	roemWindow = 3 * time.Second
	roemLinger = 800 * time.Millisecond
)

// trickPause is how long complete trick t lies before it is collected:
// roemLead and roemWindow when its roem is to be called, else the tempo's
// pause.
func (p *play) trickPause(t game.Trick) time.Duration {
	if p.opts.meldRoem() && t.RoemTotal() > 0 {
		return roemLead + roemWindow
	}
	return p.t.Pace().Trick
}

// writtenRoem is the roem per side of the hand in play that counts: all
// of it but what nobody called.
func (p *play) writtenRoem() [2]int {
	h := p.deal.HandRoem()
	return [2]int{h[0] - p.unwritten[0], h[1] - p.unwritten[1]}
}

// lastCalled reports whether the roem of the last complete trick of the
// hand in play was called.
func (p *play) lastCalled() bool {
	n := p.deal.TrickCount()
	return n > 0 && p.called&(1<<(n-1)) != 0
}

// writtenTrick is the last complete trick of the hand in play as written:
// without its roem while nobody called it.
func (p *play) writtenTrick(t *game.Trick) *game.Trick {
	if t == nil || len(t.Roem) == 0 || !p.opts.meldRoem() || p.lastCalled() {
		return t
	}
	w := *t
	w.Roem = nil
	return &w
}

// writtenTricks is ts, the tricks of finished hand h, as written: the roem
// nobody called left out, all of it for a hand not finished.
func (p *play) writtenTricks(ts []game.Trick, h int) []game.Trick {
	if !p.opts.meldRoem() {
		return ts
	}
	var called uint16
	if h >= 1 && h <= len(p.handCalled) {
		called = p.handCalled[h-1]
	}
	for k := range ts {
		if called&(1<<k) == 0 {
			ts[k].Roem = nil
		}
	}
	return ts
}

// mayCall reports whether seat i may call the roem of the last complete
// trick now: the call is open (a trick with roem, still on the table), and
// with option eigen seat i's side took the trick.
func (p *play) mayCall(i game.Seat) bool {
	return p.calling && (p.opts.Roem != roemEigen || p.deal.Side(i) == p.deal.Side(p.lastTrick.Winner))
}

// openCall opens the call of trick t, just complete, when it holds roem:
// the roem is not written, nextAt says when the window ends, and an AI
// player of the side that took it calls when no person plays for that
// side (botCaller).
func (p *play) openCall(t *game.Trick) {
	if !p.opts.meldRoem() || t.RoemTotal() == 0 {
		return
	}
	p.calling = true
	p.nextAt = p.t.PauseEnds()
	p.unwritten[p.deal.Side(t.Winner)] += t.RoemTotal()
	p.botCall()
}

// closeCall ends the call of the last trick's roem when the trick is
// collected (an AI player's call that is due comes first). Roem nobody
// called is lost: it is in the review of every human of the side that
// took the trick (Roem niet gemeld).
func (p *play) closeCall() {
	p.dueCall()
	if !p.calling {
		return
	}
	p.calling = false
	t := p.lastTrick
	roem := t.RoemTotal()
	if roem == 0 || !p.reviewing() {
		return
	}
	for i := range p.reviews {
		if rv := p.reviewAt(game.Seat(i)); rv != nil && game.Seat(i).Team() == t.Winner.Team() {
			rv.uncalled += roem
			rv.uncalledN++
		}
	}
}

// roemChat says at the start of a match that roem must be called, and who
// may call it (games/klaverjas/README.md#chat-at-the-start-of-a-match).
func (p *play) roemChat() {
	switch p.opts.Roem {
	case roemIedereen:
		p.t.SysChat("Roem melden: ligt er roem in een slag, tik dan op Roem voordat de tijd om is. Iedereen mag de roem van een slag melden. Roem die niemand meldt, telt niet.")
	case roemEigen:
		p.t.SysChat("Eigen roem melden: alleen de kant die de slag haalt, meldt de roem. Ligt er roem in de slag, tik dan op Roem voordat de tijd om is. Roem die niemand meldt, telt niet.")
	}
}

// callRoem writes the roem of the last complete trick, called by seat i,
// with an event roem and a line in the chat, and lets the trick go soon.
// A call after the roem was called changes nothing; one without an open
// call (no roem, or too late) is refused.
func (p *play) callRoem(i game.Seat) error {
	switch {
	case p.t.InHand() && p.lastCalled():
		return nil // one call is enough
	case !p.t.InHand() || !p.mayCall(i):
		return errors.New("Dat kan nu niet.")
	}
	t := p.lastTrick
	roem := t.RoemTotal()
	p.calling = false
	p.called |= 1 << (p.deal.TrickCount() - 1)
	p.unwritten[p.deal.Side(t.Winner)] -= roem
	if p.t.Pending() == stepCollect { // else the trick is being collected now (dueCall)
		end := p.t.PauseEnds()
		done := end.Add(-p.t.Paced(roemLead + roemWindow))
		if at := latest(done.Add(p.t.Paced(p.t.Pace().Trick)), time.Now().Add(p.t.Paced(roemLinger))); at.Before(end) {
			p.t.SetPauseEnd(at)
		}
	}
	p.nextAt = time.Time{}
	p.emit(evRoem{Type: "roem", Seat: i, Winner: t.Winner, Roem: t.Roem})
	names := make([]string, len(t.Roem))
	for k, it := range t.Roem {
		names[k] = it.NameNL()
	}
	p.t.SysChat("%s meldt %d roem (%s).", p.t.DisplayName(i), roem, strings.Join(names, " en "))
	p.chatRoem(*t)
	return nil
}

// botCall lets an AI player call the roem of the last complete trick
// after a short think, a quarter to a half of the window (botCaller says
// who, then); dueCall makes sure of it, should the timer run late.
func (p *play) botCall() {
	no := p.trickNo
	think := time.Duration(float64(roemWindow) * (0.25 + 0.25*p.t.Rand().Float64()))
	p.t.Later(think, func() {
		if p.trickNo == no {
			p.dueCall()
		}
	})
}

// dueCall lets the AI player who calls the roem of the last complete trick
// call it now, if the call is open.
func (p *play) dueCall() {
	if !p.calling {
		return
	}
	if i := p.botCaller(); i != game.NoSeat {
		p.callRoem(i)
	}
}

// botCaller is the AI player who calls the roem of the last complete
// trick (callerOf).
func (p *play) botCaller() game.Seat {
	return callerOf(p.lastTrick.Winner, p.t.Players(), p.deal.Side, func(i game.Seat) (bool, bool) {
		return p.t.Human(i), p.t.BotPlays(i)
	})
}

// callerOf is the AI player who calls the roem of a trick w took at a
// table of n: the first seat of w's side, from w on, that a bot plays,
// when no person plays for that side (a person who is away counts as a
// bot, a seat its player left as nobody); NoSeat when a person does, who
// calls their own roem. The AI players never call the other side's roem.
// who says whether a person sits at a seat and whether a bot plays it.
func callerOf(w game.Seat, n int, side func(game.Seat) int, who func(game.Seat) (human, bot bool)) game.Seat {
	caller := game.NoSeat
	for k := range n {
		i := game.Seat((int(w) + k) % n)
		human, bot := who(i)
		switch {
		case side(i) != side(w):
		case human && !bot:
			return game.NoSeat
		case caller == game.NoSeat && bot:
			caller = i
		}
	}
	return caller
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
