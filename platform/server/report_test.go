package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// reportSeat sends a report of the person at seat k called name.
func (c *tclient) reportSeat(k int, name, reason, text string) {
	c.t.Helper()
	c.send(map[string]any{"t": "report", "seat": k, "name": name, "reason": reason, "text": text})
}

// logLines is every line of the game log in dir whose t is kind, in the
// order written.
func logLines(t *testing.T, dir, kind string) [][]byte {
	t.Helper()
	var out [][]byte
	files, _ := filepath.Glob(filepath.Join(dir, "games-*.jsonl"))
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var head struct{ T string }
			if json.Unmarshal(sc.Bytes(), &head) == nil && head.T == kind {
				out = append(out, slices.Clone(sc.Bytes()))
			}
		}
		fh.Close()
	}
	return out
}

// told is what a test's Config.Notify heard: the kind and the record.
type told struct {
	kind string
	rec  any
}

// logged is the tweak of a test server with a game log in a directory of
// its own, dir, and a Notify that passes on what it hears.
func logged(t *testing.T) (dir string, heard chan told, tweak func(*Server)) {
	dir = t.TempDir()
	heard = make(chan told, 16)
	return dir, heard, func(s *Server) {
		s.games = newGameLog(dir, s.log)
		s.cfg.Notify = func(kind string, rec any) { heard <- told{kind, rec} }
	}
}

// TestReport: a report goes into the game log with the room, the match
// ("" in the lobby), the reason, the text cleaned, both people with seat,
// name, address, device and key, and the last 10 lines the person reported
// typed, oldest first, nobody else's; the reporter has the person
// blocked, which is a block record of its own, and gets the state, the
// chat log without the person's lines and reported, in that order. Notify
// hears of the report, and not of the block, nor of the same block made
// again, nor of a second report of the same person, which the game log
// has. Lobby of three; well under a second.
func TestReport(t *testing.T) {
	t.Parallel()
	dir, heard, tweak := logged(t)
	s, ts := newTestServer(t, tweak)
	a, b, c := dial(t, ts), dial(t, ts), dial(t, ts)
	a.createKey("Anna", keyA)
	b.joinKey(a.code, "Bram", "", keyB)
	c.joinKey(a.code, "Cor", "", keyC)
	// Twelve lines of Bram's, earlier ones put straight into the chat
	// log, the last one typed; a line of Cor's in between.
	r := roomOf(t, s, a.code)
	call(r, func() {
		p := r.seats[b.seat].party()
		for n := range 11 {
			r.addChat(chatMsg{Seat: b.seat, Name: "Bram", Text: fmt.Sprintf("regel %d", n+1), TS: time.Now().UnixMilli(), from: &p})
		}
	})
	c.send(map[string]any{"t": "chat", "text": "van Cor"})
	chatTo(a, "van Cor")
	b.send(map[string]any{"t": "chat", "text": "regel 12"})
	chatTo(a, "regel 12")

	a.reportSeat(b.seat, "Bram", "grof", "  scheldt​   steeds ")
	// The state with the block, then the chat log without Bram's lines,
	// then reported.
	if m := a.until(5*time.Second, "the answer", func(m *msg) bool { return m.T == "chatlog" || m.T == "reported" }); m.T != "chatlog" ||
		hasLine(m.Msgs, "regel 12") || !hasLine(m.Msgs, "van Cor") || !a.s.Players[b.seat].Blocked {
		t.Errorf("before reported: %s, Bram %+v", m.raw, a.s.Players[b.seat])
	}
	a.waitType("reported")
	got := <-heard
	if got.kind != "report" {
		t.Fatalf("Notify heard %q first", got.kind)
	}
	// Lifted and made again: no word of the block; reported again: the game
	// log has it, Notify hears nothing.
	a.blockSeat(b.seat, "Bram", false)
	a.waitState("lifted", blockedAt(b.seat, false))
	a.blockSeat(b.seat, "Bram", true)
	a.waitState("blocked again", blockedAt(b.seat, true))
	a.reportSeat(b.seat, "Bram", "anders", "")
	a.waitType("reported")
	s.games.close()
	select {
	case more := <-heard:
		t.Errorf("Notify heard %q too", more.kind)
	case <-time.After(50 * time.Millisecond):
	}

	reports := logLines(t, dir, "report")
	if len(reports) != 2 {
		t.Fatalf("%d report records", len(reports))
	}
	var rec logReport
	if err := json.Unmarshal(reports[0], &rec); err != nil {
		t.Fatal(err)
	}
	if rec.T != "report" || rec.Match != "" || rec.Room != a.code || rec.Reason != "grof" || rec.Text != "scheldt steeds" || rec.Left {
		t.Errorf("record %s", reports[0])
	}
	if rec.By != (LogPlayer{Seat: a.seat, Name: "Anna", IP: rec.By.IP, Device: "server-test/1.0", Key: keyA}) || rec.By.IP == "" ||
		rec.Of != (LogPlayer{Seat: b.seat, Name: "Bram", IP: rec.Of.IP, Device: "server-test/1.0", Key: keyB}) || rec.Of.IP == "" {
		t.Errorf("by %+v, of %+v", rec.By, rec.Of)
	}
	var texts []string
	for _, l := range rec.Lines {
		texts = append(texts, l.Text)
		if l.At.IsZero() {
			t.Errorf("line without a time: %+v", l)
		}
	}
	if want := "regel 3,regel 4,regel 5,regel 6,regel 7,regel 8,regel 9,regel 10,regel 11,regel 12"; strings.Join(texts, ",") != want {
		t.Errorf("lines %q", texts)
	}
	if !slices.Equal(texts, func() []string { // the told record is the logged one
		var x []string
		for _, l := range got.rec.(logReport).Lines {
			x = append(x, l.Text)
		}
		return x
	}()) {
		t.Errorf("told %+v", got.rec)
	}
	blocks := logLines(t, dir, "block")
	if len(blocks) != 3 {
		t.Fatalf("%d block records", len(blocks))
	}
	var blk logBlock
	json.Unmarshal(blocks[0], &blk)
	if !blk.On || blk.By.Key != keyA || blk.Of.Key != keyB || blk.Of.Name != "Bram" {
		t.Errorf("the report's block: %s", blocks[0])
	}
}

// TestReportLeft: someone who left the room can be reported by the seat
// and name they had, while another sits there: the record says they left
// and has the lines they typed before they went. The block holds for
// their key when they come back under another name. A table of two;
// well under a second.
func TestReportLeft(t *testing.T) {
	t.Parallel()
	dir, heard, tweak := logged(t)
	s, ts := newTestServer(t, tweak)
	a, b := dial(t, ts), dial(t, ts)
	a.send(map[string]any{"t": "create", "name": "Anna", "key": keyA, "opts": map[string]any{"players": 2}})
	a.waitType("joined")
	a.waitType("update")
	b.joinKey(a.code, "Bram", "", keyB)
	b.send(map[string]any{"t": "chat", "text": "weg ermee"})
	chatTo(a, "weg ermee")
	seat := b.seat
	b.send(map[string]any{"t": "leave"})
	a.waitChat("Bram is vertrokken.")
	d := dial(t, ts)
	d.joinKey(a.code, "Dirk", "", keyC)
	if d.seat != seat {
		t.Fatalf("Dirk at %d, Bram was at %d", d.seat, seat)
	}

	a.reportSeat(seat, "Bram", "bedreigend", "")
	a.waitType("reported")
	if k := (<-heard).kind; k != "report" {
		t.Fatalf("Notify heard %q", k)
	}
	if p := a.s.Players[seat]; p.Blocked {
		t.Error("Dirk blocked for Bram's report")
	}
	// Bram, back under another name on the same device, is blocked.
	d.send(map[string]any{"t": "leave"})
	a.waitChat("Dirk is vertrokken.")
	b2 := dial(t, ts)
	b2.joinKey(a.code, "Bea", "", keyB)
	a.waitState("Bea blocked", blockedAt(b2.seat, true))
	s.games.close()

	var rec logReport
	reports := logLines(t, dir, "report")
	if len(reports) != 1 || json.Unmarshal(reports[0], &rec) != nil {
		t.Fatalf("report records %q", reports)
	}
	if !rec.Left || rec.Of.Name != "Bram" || rec.Of.Seat != seat || rec.Of.Key != keyB || rec.Of.IP == "" || rec.Reason != "bedreigend" || rec.Text != "" ||
		len(rec.Lines) != 1 || rec.Lines[0].Text != "weg ermee" {
		t.Errorf("record %s", reports[0])
	}
}

// TestDeparted: a room keeps the last 8 people to leave, the oldest
// going first, and a report finds the newest of a seat and name. No room
// goroutine; microseconds.
func TestDeparted(t *testing.T) {
	t.Parallel()
	s, _ := newTestServer(t)
	r := newRoom(s, "TEST")
	r.seats[0] = r.newHuman("Anna", keyA)
	for n := range departedKept + 1 {
		r.seats[1] = r.newHuman(fmt.Sprintf("Speler %d", n%departedKept), "")
		r.seats[1].ip = fmt.Sprint(n)
		r.depart(1)
	}
	r.seats[1] = seat{}
	if len(r.departed) != departedKept || r.departed[0].who.IP != "1" {
		t.Fatalf("kept %+v", r.departed)
	}
	// "Speler 0" left twice: the newest is found.
	one := 1
	if who, why := r.target(0, &inMsg{Seat: &one, Name: "Speler 0"}, "melden"); why != "" || who.who.IP != fmt.Sprint(departedKept) || !who.left {
		t.Errorf("Speler 0: %+v %q", who, why)
	}
}

// TestReportRefused: no report of oneself, a bot, an empty seat, a seat
// off the table, a name that is not there, nor without a reason of the
// list, each with a text and for "report", and none of them counts; then
// three reports pass, each answered, and the fourth gets limiet. Lobby;
// well under a second.
func TestReportRefused(t *testing.T) {
	t.Parallel()
	_, ts := newTestServer(t)
	a, b := dial(t, ts), dial(t, ts)
	a.createKey("Anna", keyA)
	b.joinKey(a.code, "Bram", "", keyB)
	empty := -1
	for k, p := range a.waitState("Bram at the table", func(s *state) bool { return s.Players[b.seat] != nil }).Players {
		if p == nil && empty < 0 {
			empty = k
		}
	}
	a.send(map[string]any{"t": "bot", "seat": empty, "id": "dirk"})
	a.waitState("a bot", func(s *state) bool { return s.Players[empty] != nil && s.Players[empty].Bot })
	free := -1
	for k, p := range a.s.Players {
		if p == nil {
			free = k
		}
	}
	for _, m := range []map[string]any{
		{"seat": a.seat, "name": "Anna", "reason": "grof"},
		{"seat": empty, "name": "Opa Dirk (AI)", "reason": "grof"},
		{"seat": free, "name": "", "reason": "grof"},
		{"seat": 9, "name": "Bram", "reason": "grof"},
		{"seat": -1, "name": "Bram", "reason": "grof"},
		{"name": "Bram", "reason": "grof"},
		{"seat": b.seat, "name": "Bea", "reason": "grof"},
		{"seat": b.seat, "reason": "grof"},
		{"seat": b.seat, "name": "Bram", "reason": "vals"},
		{"seat": b.seat, "name": "Bram"},
	} {
		m["t"] = "report"
		a.send(m)
		if e := a.waitError(errInvalid); e.errMsg() == "" || e.For != "report" {
			t.Errorf("%v: text %q, for %q", m, e.errMsg(), e.For)
		}
	}
	for _, reason := range []string{"grof", "seksueel", "anders"} {
		a.reportSeat(b.seat, "Bram", reason, "")
		a.waitType("reported")
	}
	a.reportSeat(b.seat, "Bram", "grof", "")
	if e := a.waitError(errLimit); e.For != "report" {
		t.Errorf("the fourth report's limiet: for %q", e.For)
	}
}
