package server

import (
	"slices"
	"time"

	"jannie/platform/cards"
)

// Reports: a person at the table reports another to the owner
// (docs/server.md#reporting). The game log gets a report record with both
// people and the last lines the person reported typed in the room,
// Config.Notify hears of the first report of one person by another at
// once (platform/mail mails it), and the reporter blocks the person
// reported (block.go). Someone who left the room a moment ago can be
// reported too: the room keeps the last people to leave it.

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

// target is the departed person as a block or report names them.
func (d *departed) target() target {
	return target{who: d.who, party: d.party, lines: d.lines, left: true}
}

// cmdReport reports a person to the owner, and blocks them for the
// reporter: a report record in the game log; to the reporter the state
// (when the block is new), the chat log as they see it now and
// `reported`; the record to Config.Notify, once for a person's reports of
// another in the room, as for blocks (later ones are in the game log
// only). The person is found as for a block (target). A seat may report 3
// times at once, then once every 20 seconds.
func (r *room) cmdReport(c *client, i cards.Seat, m *inMsg) {
	of, why := r.target(i, m, "melden")
	switch {
	case why != "":
		c.refuse("report", errInvalid, why)
		return
	case !reportReasons[m.Reason]:
		c.refuse("report", errInvalid, "Kies waarom je iemand meldt.")
		return
	case !r.seats[i].report.take(time.Now()):
		c.refuse("report", errLimit, "Je hebt net al iemand gemeld. Probeer het over een minuut opnieuw.")
		return
	}
	by := r.lastSeen(i)
	rec := logReport{T: "report", Match: r.matchOrLobby(), At: time.Now().UTC(), Room: r.code, Reason: m.Reason,
		Text: cleanText(m.Text, maxReportRunes), By: by, Of: of.who, Left: of.left, Lines: of.lines}
	r.srv.games.write(rec)
	// The block: a record of its own, of which the report's mail tells.
	b := newBlock(r.seats[i].party(), of.party)
	if !slices.ContainsFunc(r.blocks, sameBlock(b)) {
		r.blocks = append(r.blocks, b)
		r.srv.games.write(r.blockRecord(by, of.who, true))
		r.tell("block", b)
		r.emitState()
	}
	r.sendChatlog(c, i)
	c.send(mustJSON(reportedMsg{T: "reported"}))
	if r.tell("report", b) {
		r.notify("report", rec)
	}
}
