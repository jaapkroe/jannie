package server

import (
	"errors"
	"strings"
	"time"

	"jannie/games/klaverjas/game"
)

// Roem melden (games/klaverjas/README.md#roem-melden): with option roem
// iedereen or eigen the roem of a trick is written once someone calls it,
// from the moment the trick is complete until the next card (after the
// last trick, until the hand's result). The engine counts all roem as
// before; the table keeps what was called and scores that.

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

// trickPause is how long a complete trick lies before it is collected:
// when roem is called, at least tempo rustig's, with or without roem in it,
// so that the pause gives nothing away.
func (r *room) trickPause() time.Duration {
	p := r.pace().trick
	if r.opts.meldRoem() {
		p = max(p, pacings["rustig"].trick)
	}
	return p
}

// writtenRoem is the roem per side of the hand in play that counts: all
// of it but what nobody called.
func (r *room) writtenRoem() [2]int {
	h := r.deal.HandRoem()
	return [2]int{h[0] - r.unwritten[0], h[1] - r.unwritten[1]}
}

// lastCalled reports whether the roem of the last complete trick of the
// hand in play was called.
func (r *room) lastCalled() bool {
	n := r.deal.TrickCount()
	return n > 0 && r.called&(1<<(n-1)) != 0
}

// writtenTrick is the last complete trick of the hand in play as written:
// without its roem while nobody called it.
func (r *room) writtenTrick(t *game.Trick) *game.Trick {
	if t == nil || len(t.Roem) == 0 || !r.opts.meldRoem() || r.lastCalled() {
		return t
	}
	w := *t
	w.Roem = nil
	return &w
}

// writtenTricks is ts, the tricks of finished hand h, as written: the roem
// nobody called left out.
func (r *room) writtenTricks(ts []game.Trick, h int) []game.Trick {
	if !r.opts.meldRoem() || h < 1 || h > len(r.handCalled) {
		return ts
	}
	for k := range ts {
		if r.handCalled[h-1]&(1<<k) == 0 {
			ts[k].Roem = nil
		}
	}
	return ts
}

// mayCall reports whether seat i may call the roem of the last complete
// trick now: the call is open, and with option eigen seat i's side took
// the trick.
func (r *room) mayCall(i game.Seat) bool {
	return r.calling && (r.opts.Roem != roemEigen || r.deal.Side(i) == r.deal.Side(r.lastTrick.Winner))
}

// openCall opens the call of trick t, just complete, with its roem not
// written, and lets an AI player of the side that took it call roem in it.
func (r *room) openCall(t *game.Trick) {
	if !r.opts.meldRoem() {
		return
	}
	r.calling = true
	r.unwritten[r.deal.Side(t.Winner)] += t.RoemTotal()
	r.caller = game.NoSeat
	r.botCall(*t)
}

// closeCall ends the call of the last trick's roem at the next card or
// the hand's result. An AI player whose call is due calls now, should its
// timer run late. Roem nobody called is lost: it is in the review of every
// human of the side that took the trick (Roem niet gemeld).
func (r *room) closeCall() {
	if r.calling && r.caller != game.NoSeat && r.botPlays(r.caller) {
		r.callRoem(r.caller)
	}
	if !r.calling {
		return
	}
	r.calling = false
	t := r.lastTrick
	roem := t.RoemTotal()
	if roem == 0 || !r.reviewing() {
		return
	}
	for i := range r.seats {
		if rv := r.seats[i].review; rv != nil && r.seats[i].kind == seatHuman && game.Seat(i).Team() == t.Winner.Team() {
			rv.uncalled += roem
			rv.uncalledN++
		}
	}
}

// roemChat says at the start of a match that roem must be called, and who
// may call it (games/klaverjas/README.md#chat-at-the-start-of-a-match).
func (r *room) roemChat() {
	switch r.opts.Roem {
	case roemIedereen:
		r.sysChat("Roem melden: tik op Roem voordat de volgende kaart valt. Iedereen mag de roem van een slag melden. Roem die niemand meldt, telt niet.")
	case roemEigen:
		r.sysChat("Eigen roem melden: wie de slag haalt, of diens maat, tikt op Roem voordat de volgende kaart valt. Roem die niemand meldt, telt niet.")
	}
}

// cmdRoem calls the roem of the last complete trick for seat i.
func (r *room) cmdRoem(c *client, i game.Seat) {
	if err := r.callRoem(i); err != nil {
		c.sendError(errInvalid, err.Error())
	}
}

// callRoem writes the roem of the last complete trick, called by seat i,
// with an event roem and a line in the chat. A call after the roem was
// called changes nothing; one without roem is refused, and the call stays
// open.
func (r *room) callRoem(i game.Seat) error {
	switch {
	case r.inHand() && r.lastCalled():
		return nil // one call is enough
	case !r.inHand() || !r.mayCall(i):
		return errors.New("Dat kan nu niet.")
	}
	t := r.lastTrick
	roem := t.RoemTotal()
	if roem == 0 {
		return errors.New("In deze slag ligt geen roem.")
	}
	r.calling = false
	r.called |= 1 << (r.deal.TrickCount() - 1)
	r.unwritten[r.deal.Side(t.Winner)] -= roem
	r.emit(evRoem{Type: "roem", Seat: i, Winner: t.Winner, Roem: t.Roem})
	names := make([]string, len(t.Roem))
	for k, it := range t.Roem {
		names[k] = it.NameNL()
	}
	r.sysChat("%s meldt %d roem (%s).", r.displayName(i), roem, strings.Join(names, " en "))
	r.chatRoem(*t)
	return nil
}

// botCall lets an AI player of the side that took trick t call its roem
// after a short think, the winner first, before the trick is collected
// (or at the latest when the call closes): the AI players call their own
// side's roem, never the other side's.
func (r *room) botCall(t game.Trick) {
	if t.RoemTotal() == 0 {
		return
	}
	n := r.players()
	for k := range n {
		i := game.Seat((int(t.Winner) + k) % n)
		if r.deal.Side(i) != r.deal.Side(t.Winner) || !r.botPlays(i) {
			continue
		}
		no := r.trickNo
		r.caller = i
		think := time.Duration(float64(r.trickPause()) * (0.4 + 0.3*r.rng.Float64()))
		r.later(r.paced(think), func() {
			if r.trickNo == no && r.calling && r.botPlays(i) {
				r.callRoem(i)
			}
		})
		return
	}
}
