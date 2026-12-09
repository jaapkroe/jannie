package server

import (
	"slices"
	"time"

	"jannie/platform/cards"
)

// Reports: a person at the table reports another to the owner
// (docs/server.md#reporting). The game log gets a report record with both
// people and the last lines the person reported typed in the room,
// Config.Notify hears of it at once (platform/mail mails it), and the
// reporter blocks the person reported (block.go). Someone who left the
// room a moment ago can be reported too: the room keeps the last people to
// leave it.

const (
	maxReportRunes = 300 // a report's text
	reportLines    = 10  // the person reported's last lines in a report
	departedKept   = 8   // the people a room keeps of those who left it
)

// reportReasons are the codes of a report's reason; the page has their
// Dutch labels (docs/protocol.md#client--server).
var reportReasons = map[string]bool{"grof": true, "seksueel": true, "bedreigend": true, "anders": true}

// departed is a person who left the room, as a report needs them.
type departed struct {
	who   LogPlayer // at the seat they left, with their last connection
	party party
	lines []logLine // the last they typed here
}

// depart keeps the person at seat i, who leaves the room now, among the
// last departedKept to leave it.
func (r *room) depart(i cards.Seat) {
	if len(r.departed) == departedKept {
		r.departed = slices.Delete(r.departed, 0, 1)
	}
	p := r.seats[i].party()
	r.departed = append(r.departed, departed{who: r.lastSeen(i), party: p, lines: r.linesOf(p)})
}

// lastSeen is the person at seat i as a report names them: with the
// address and device of their last connection, also while they are away.
func (r *room) lastSeen(i cards.Seat) LogPlayer {
	st := &r.seats[i]
	return LogPlayer{Seat: int(i), Name: st.name, IP: st.ip, Device: st.device, Key: st.key}
}

// linesOf is the last reportLines lines that p typed in the room's chat
// log, oldest first.
func (r *room) linesOf(p party) []logLine {
	lines := []logLine{}
	for k := len(r.chat) - 1; k >= 0 && len(lines) < reportLines; k-- {
		if m := &r.chat[k]; m.from != nil && m.from.is(p) {
			lines = append(lines, logLine{At: time.UnixMilli(m.TS).UTC(), Text: m.Text})
		}
	}
	slices.Reverse(lines)
	return lines
}

// reportee is the person a report is about.
type reportee struct {
	who   LogPlayer
	party party
	lines []logLine
	left  bool // they left the room
}

// reportee finds whom the person at seat i reports: the person at m.Seat
// called m.Name, the name the page showed, else the last of that name to
// leave from that seat. The text says why there is no one to report.
func (r *room) reportee(i cards.Seat, m *inMsg) (reportee, string) {
	if m.Seat == nil || *m.Seat < 0 || *m.Seat >= len(r.seats) {
		return reportee{}, "Die plaats bestaat niet."
	}
	k := cards.Seat(*m.Seat)
	named := func(name string) bool { return m.Name == name }
	switch st := &r.seats[k]; {
	case st.kind == seatHuman && named(st.name):
		if k == i {
			return reportee{}, "Jezelf melden kan niet."
		}
		return reportee{who: r.lastSeen(k), party: st.party(), lines: r.linesOf(st.party())}, ""
	case st.kind == seatBot && named(r.displayName(k)):
		return reportee{}, "Alleen mensen aan tafel kun je melden."
	}
	for _, d := range slices.Backward(r.departed) {
		if d.who.Seat == int(k) && named(d.who.Name) {
			return reportee{who: d.who, party: d.party, lines: d.lines, left: true}, ""
		}
	}
	return reportee{}, "Die speler is niet meer te vinden."
}

// cmdReport reports a person to the owner, and blocks them for the
// reporter: a report record in the game log, `reported` to the reporter,
// and the record to Config.Notify. A seat may report 3 people at once,
// then one every 20 seconds.
func (r *room) cmdReport(c *client, i cards.Seat, m *inMsg) {
	of, why := r.reportee(i, m)
	switch {
	case why != "":
		c.sendError(errInvalid, why)
		return
	case !reportReasons[m.Reason]:
		c.sendError(errInvalid, "Kies waarom je iemand meldt.")
		return
	case !r.seats[i].report.take(time.Now()):
		c.sendError(errLimit, "Je hebt net al iemand gemeld. Probeer het over een minuut opnieuw.")
		return
	}
	by := r.lastSeen(i)
	rec := logReport{T: "report", Match: r.matchOrLobby(), At: time.Now().UTC(), Room: r.code, Reason: m.Reason,
		Text: cleanText(m.Text, maxReportRunes), By: by, Of: of.who, Left: of.left, Lines: of.lines}
	r.srv.games.write(rec)
	c.send(mustJSON(reportedMsg{T: "reported"}))
	// The block: a record of its own, of which the report's mail tells.
	if b := newBlock(r.seats[i].party(), of.party); !slices.ContainsFunc(r.blocks, sameBlock(b)) {
		r.blocks = append(r.blocks, b)
		r.srv.games.write(r.blockRecord(by, of.who, true))
		r.tell(b)
		r.emitState()
	}
	r.notify("report", rec)
}
