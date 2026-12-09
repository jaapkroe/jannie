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

// cmdBlock blocks the person m names (on) or lifts the block: the person
// at m.Seat called m.Name, or the writer of the chat line of m.TS
// (target). A block or its end takes a token of the seat's own bucket;
// the same again changes nothing and is free. The blocker gets the state
// and then the chat log as they see it now, so the page shows what the
// server sends them; the same again gets the chat log alone, as every
// block the page sends is answered (docs/protocol.md#client--server).
func (r *room) cmdBlock(c *client, i cards.Seat, m *inMsg) {
	if m.On == nil {
		c.refuse("block", errInvalid, "Dat bericht begrijp ik niet.")
		return
	}
	of, why := r.target(i, m, "blokkeren")
	if why != "" {
		c.refuse("block", errInvalid, why)
		return
	}
	b := newBlock(r.seats[i].party(), of.party)
	if slices.ContainsFunc(r.blocks, sameBlock(b)) == *m.On {
		r.sendChatlog(c, i)
		return
	}
	if !r.seats[i].blocking.take(time.Now()) {
		c.refuse("block", errLimit, "Even rustig aan: probeer het over een paar seconden opnieuw.")
		return
	}
	if *m.On {
		r.blocks = append(r.blocks, b)
	} else {
		r.blocks = slices.DeleteFunc(r.blocks, sameBlock(b))
	}
	rec := r.blockRecord(r.lastSeen(i), of.who, *m.On)
	r.srv.games.write(rec)
	if *m.On && r.tell("block", b) {
		r.notify("block", rec)
	}
	r.emitState()
	r.sendChatlog(c, i)
}

// target is the person a block or a report is about.
type target struct {
	who   LogPlayer // as a record names them, with their last connection
	party party
	lines []logLine // the last they typed in the room
	left  bool      // they left the room
}

// target finds whom the person at seat i blocks or reports (verb, for the
// refusal): with m.TS, the writer of the line of the room's chat log at
// m.Seat, m.Name and m.TS, wherever they sit now or among the last to
// leave (findParty); without, or when that line is no longer in the log,
// the person at m.Seat called m.Name, else the last of that name to leave
// from that seat, else, for a line, the one other person of that name at
// the table (its writer moved since), while none of that name is among
// the last to leave (who may have written it). The text says why there is
// no one.
func (r *room) target(i cards.Seat, m *inMsg, verb string) (target, string) {
	if m.Seat == nil || *m.Seat < 0 || *m.Seat >= len(r.seats) {
		return target{}, "Die plaats bestaat niet."
	}
	k := cards.Seat(*m.Seat)
	if m.TS != 0 {
		for _, l := range slices.Backward(r.chat) {
			if l.TS == m.TS && l.Seat == int(k) && l.Name == m.Name {
				if l.from == nil {
					return target{}, "Alleen mensen aan tafel kun je " + verb + "."
				}
				return r.findParty(i, *l.from, verb)
			}
		}
	}
	switch st := &r.seats[k]; {
	case st.kind == seatHuman && st.name == m.Name:
		if k == i {
			return target{}, "Jezelf " + verb + " kan niet."
		}
		return r.seated(k), ""
	case st.kind == seatBot && r.displayName(k) == m.Name:
		return target{}, "Alleen mensen aan tafel kun je " + verb + "."
	}
	for _, d := range slices.Backward(r.departed) {
		if d.who.Seat == int(k) && d.who.Name == m.Name {
			return d.target(), ""
		}
	}
	if m.TS != 0 {
		var at []cards.Seat
		for j := range r.seats {
			if st := &r.seats[j]; st.kind == seatHuman && st.name == m.Name && cards.Seat(j) != i {
				at = append(at, cards.Seat(j))
			}
		}
		gone := slices.ContainsFunc(r.departed, func(d departed) bool { return d.who.Name == m.Name })
		if len(at) == 1 && !gone {
			return r.seated(at[0]), ""
		}
	}
	return target{}, "Die speler zit daar niet meer."
}

// findParty finds the person p for the person at seat i: by the person,
// at a seat (wherever they moved in the lobby) or among the last to leave,
// else by the device key, back under another name. A key the two share is
// no clue: two seats on one device are told apart by their person alone.
func (r *room) findParty(i cards.Seat, p party, verb string) (target, string) {
	me := r.seats[i].party()
	if p.person == me.person {
		return target{}, "Jezelf " + verb + " kan niet."
	}
	if p.key == me.key {
		p.key = ""
	}
	for _, same := range []func(party) bool{
		func(x party) bool { return x.person == p.person },
		func(x party) bool { return p.key != "" && x.key == p.key },
	} {
		for k := range r.seats {
			if st := &r.seats[k]; st.kind == seatHuman && same(st.party()) {
				return r.seated(cards.Seat(k)), ""
			}
		}
		for _, d := range slices.Backward(r.departed) {
			if same(d.party) {
				return d.target(), ""
			}
		}
	}
	return target{}, "Die speler is niet meer te vinden."
}

// seated is the person at seat k as a target.
func (r *room) seated(k cards.Seat) target {
	p := r.seats[k].party()
	return target{who: r.lastSeen(k), party: p, lines: r.linesOf(p)}
}

// sendChatlog sends c the room's chat log as the person at seat i gets
// it: after joined, and after a block, its end and a report.
func (r *room) sendChatlog(c *client, i cards.Seat) {
	msgs := r.chat
	if len(r.blocks) > 0 {
		msgs = r.chatFor(i)
	}
	if msgs == nil {
		msgs = []chatMsg{}
	}
	c.send(mustJSON(chatlogMsg{T: "chatlog", Msgs: msgs}))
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

// notice is what Config.Notify heard of: a block or a report (kind) of
// one person by another (b).
type notice struct {
	kind string
	b    block
}

// tell reports whether Config.Notify is yet to hear of the block or
// report (kind) of b's two people, the first of its kind of one by the
// other in the room, and from now on counts it as heard of.
func (r *room) tell(kind string, b block) bool {
	same := sameBlock(b)
	if r.srv.cfg.Notify == nil || slices.ContainsFunc(r.told, func(n notice) bool { return n.kind == kind && same(n.b) }) {
		return false
	}
	r.told = append(r.told, notice{kind, b})
	return true
}

// notify hands a record to Config.Notify, if set, on a goroutine of its
// own.
func (r *room) notify(kind string, rec any) {
	if n := r.srv.cfg.Notify; n != nil {
		go n(kind, rec)
	}
}
