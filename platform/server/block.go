package server

import (
	"slices"
	"time"

	"jannie/platform/cards"
)

// Blocking: a person at the table blocks another, and from then on
// neither sees the other's chat lines and the two are not in each other's
// call (docs/server.md#blocking). The room keeps its blocks by the device
// key the page sends with create and join, and by the room's person, so a
// block holds when the person blocked comes back under another name. The
// blocks end with the room.

// keyLen is the length of a device key: 16 bytes in lowercase hex.
const keyLen = 32

// keyOf is the device key of a create or join, "" when it has none or
// what it has is no key.
func keyOf(m *inMsg) string {
	if len(m.Key) != keyLen {
		return ""
	}
	for i := range len(m.Key) {
		if ch := m.Key[i]; !('0' <= ch && ch <= '9' || 'a' <= ch && ch <= 'f') {
			return ""
		}
	}
	return m.Key
}

// party is one side of a block: the device key of the person ("" for a
// page that sends none, such as an old app build) and the person
// (seat.person).
type party struct {
	key    string
	person uint64
}

// is reports whether p and o are one person: the same person, or the same
// device key.
func (p party) is(o party) bool {
	return p.person != 0 && p.person == o.person || p.key != "" && p.key == o.key
}

func (st *seat) party() party { return party{key: st.key, person: st.person} }

// block is one person's block of another.
type block struct{ by, of party }

// blockOf is the block of the person at seat k by the person at seat i.
func (r *room) blockOf(i, k cards.Seat) block {
	return newBlock(r.seats[i].party(), r.seats[k].party())
}

// newBlock is the block of of by by. Two seats on one device are told
// apart by their person alone.
func newBlock(by, of party) block {
	if by.key == of.key {
		by.key, of.key = "", ""
	}
	return block{by, of}
}

// sameBlock matches a block of the same two people as b.
func sameBlock(b block) func(block) bool {
	return func(x block) bool { return x.by.is(b.by) && x.of.is(b.of) }
}

// blockedBy reports whether a blocked b.
func (r *room) blockedBy(a, b party) bool {
	return slices.ContainsFunc(r.blocks, func(x block) bool { return x.by.is(a) && x.of.is(b) })
}

// apart reports whether one of a and b blocked the other.
func (r *room) apart(a, b party) bool { return r.blockedBy(a, b) || r.blockedBy(b, a) }

// seatsApart reports whether the people at seats i and k are apart.
func (r *room) seatsApart(i, k cards.Seat) bool {
	return len(r.blocks) > 0 && r.apart(r.seats[i].party(), r.seats[k].party())
}

// hideBlocked changes the players viewer i sees (Table.Shared): a person
// i blocked is marked blocked, and every person on the other side of a
// block with i is out of i's call, so the pages of both close their
// connection. To the person blocked the blocker looks hung up.
func (r *room) hideBlocked(i cards.Seat, players []*playerState) {
	if !i.ValidFor(len(players)) || r.seats[i].kind != seatHuman {
		return
	}
	me := r.seats[i].party()
	for k, p := range players {
		if p == nil || cards.Seat(k) == i || r.seats[k].kind != seatHuman {
			continue
		}
		switch o := r.seats[k].party(); {
		case r.blockedBy(me, o):
			p.Blocked, p.Call = true, nil
		case r.blockedBy(o, me):
			p.Call = nil
		}
	}
}

// chatFor is the chat log as the person at seat i gets it: without the
// lines of a person on the other side of a block with them.
func (r *room) chatFor(i cards.Seat) []chatMsg {
	me := r.seats[i].party()
	out := make([]chatMsg, 0, len(r.chat))
	for _, m := range r.chat {
		if m.from == nil || !r.apart(*m.from, me) {
			out = append(out, m)
		}
	}
	return out
}

// cmdBlock blocks the person at m.Seat (on) or lifts the block. Only
// another person at the table can be blocked; a block or its end counts
// against the chat bucket.
func (r *room) cmdBlock(c *client, i cards.Seat, m *inMsg) {
	k, ok := r.seatArg(m)
	switch {
	case !ok:
		c.sendError(errInvalid, "Die plaats bestaat niet.")
		return
	case m.On == nil:
		c.sendError(errInvalid, "Dat bericht begrijp ik niet.")
		return
	case k == i:
		c.sendError(errInvalid, "Jezelf blokkeren kan niet.")
		return
	case r.seats[k].kind != seatHuman:
		c.sendError(errInvalid, "Alleen mensen aan tafel kun je blokkeren.")
		return
	}
	b := r.blockOf(i, k)
	if slices.ContainsFunc(r.blocks, sameBlock(b)) == *m.On {
		return
	}
	if !r.seats[i].chat.take(time.Now()) {
		c.sendError(errLimit, "Even rustig aan: probeer het over een paar seconden opnieuw.")
		return
	}
	if *m.On {
		r.blocks = append(r.blocks, b)
	} else {
		r.blocks = slices.DeleteFunc(r.blocks, sameBlock(b))
	}
	rec := r.blockRecord(r.logPerson(i), r.logPerson(k), *m.On)
	r.srv.games.write(rec)
	if *m.On && r.tell(b) {
		r.notify("block", rec)
	}
	r.emitState()
}

// blockRecord is the game log's record of a block of of by by (on), or of
// its end.
func (r *room) blockRecord(by, of LogPlayer, on bool) logBlock {
	return logBlock{T: "block", Match: r.matchOrLobby(), At: time.Now().UTC(), Room: r.code, On: on, By: by, Of: of}
}

// matchOrLobby is the id of the match for a record that may come in the
// lobby too, "" in the lobby.
func (r *room) matchOrLobby() string {
	if r.phase == phaseLobby {
		return ""
	}
	return r.matchID
}

// tell reports whether Config.Notify is yet to hear of block b, the first
// block of a person by another in the room, and from now on counts it as
// heard of.
func (r *room) tell(b block) bool {
	if r.srv.cfg.Notify == nil || slices.ContainsFunc(r.told, sameBlock(b)) {
		return false
	}
	r.told = append(r.told, b)
	return true
}

// notify hands a record to Config.Notify, if set, on a goroutine of its
// own.
func (r *room) notify(kind string, rec any) {
	if n := r.srv.cfg.Notify; n != nil {
		go n(kind, rec)
	}
}
