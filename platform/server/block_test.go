package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Device keys of the tests' pages.
const (
	keyA = "0123456789abcdef0123456789abcdef"
	keyB = "fedcba9876543210fedcba9876543210"
	keyC = "00112233445566778899aabbccddeeff"
)

// createKey makes a room as a page with key does.
func (c *tclient) createKey(name, key string) {
	c.t.Helper()
	c.send(map[string]any{"t": "create", "name": name, "key": key})
	c.waitType("joined")
	c.waitType("chatlog")
	c.waitType("update")
}

// joinKey joins as a page with key does and returns the chat log it got.
func (c *tclient) joinKey(code, name, token, key string) []chatMsg {
	c.t.Helper()
	c.send(map[string]any{"t": "join", "code": code, "name": name, "token": token, "key": key})
	m := c.until(5*time.Second, "joined", func(m *msg) bool { return m.T == "joined" || m.T == "error" })
	if m.T == "error" {
		c.t.Fatalf("join failed: %s %s", m.Code, m.errMsg())
	}
	log := c.waitType("chatlog").Msgs
	c.waitType("update")
	return log
}

// blockSeat sends block for the person at seat k called name, as a tap
// on the seat does.
func (c *tclient) blockSeat(k int, name string, on bool) {
	c.t.Helper()
	c.send(map[string]any{"t": "block", "seat": k, "name": name, "on": on})
}

// keyAt is the device key the room keeps for seat i.
func keyAt(t *testing.T, s *Server, code string, i int) string {
	t.Helper()
	r := roomOf(t, s, code)
	var k string
	call(r, func() { k = r.seats[i].key })
	return k
}

// noChatUntil reads c's messages until the line marker, failing on a chat
// line with text banned or an rtc before it.
func noChatUntil(c *tclient, marker, banned string) {
	c.t.Helper()
	c.until(5*time.Second, "chat "+marker, func(m *msg) bool {
		if m.T == "rtc" {
			c.t.Fatalf("seat %d got a description across a block: %s", c.seat, m.raw)
		}
		if m.T != "chat" {
			return false
		}
		text := c.chats[len(c.chats)-1].Text
		if text == banned {
			c.t.Fatalf("seat %d got %q across a block", c.seat, banned)
		}
		return text == marker
	})
}

// chatTo waits until c has got the line text, unless it came already.
func chatTo(c *tclient, text string) {
	c.t.Helper()
	if hasLine(c.chats, text) {
		return
	}
	c.until(5*time.Second, "chat "+text, func(m *msg) bool { return m.T == "chat" && c.chats[len(c.chats)-1].Text == text })
}

// blockedAt is a state where the person at seat is blocked (or not).
func blockedAt(seat int, on bool) func(*state) bool {
	return func(s *state) bool { p := s.Players[seat]; return p != nil && !p.Bot && p.Blocked == on }
}

// hasLine reports whether log holds a line with text.
func hasLine(log []chatMsg, text string) bool {
	for _, m := range log {
		if m.Text == text {
			return true
		}
	}
	return false
}

// TestDeviceKey: the room keeps the key of a create or join when it is 32
// lowercase hex digits and none else; a reconnect by token without one
// keeps the seat's, one with another key brings it; a seat taken back by
// name has the joiner's key. Lobby only; a second or so for the reclaim's
// three minutes, scaled.
func TestDeviceKey(t *testing.T) {
	t.Parallel()
	s, ts := newTestServer(t)
	a := dial(t, ts)
	a.createKey("Anna", keyA)
	if k := keyAt(t, s, a.code, a.seat); k != keyA {
		t.Fatalf("created with key %q", k)
	}
	for _, bad := range []string{strings.ToUpper(keyB), keyB[:31], keyB + "0", "g" + keyB[1:], ""} {
		b := dial(t, ts)
		b.joinKey(a.code, "Bram", "", bad)
		if k := keyAt(t, s, a.code, b.seat); k != "" {
			t.Errorf("joined with %q: key %q", bad, k)
		}
		b.send(map[string]any{"t": "leave"})
		a.waitChat("Bram is vertrokken.")
		a.chats = nil
	}
	b := dial(t, ts)
	b.joinKey(a.code, "Bram", "", keyB)
	seat, token := b.seat, b.token
	b.conn.CloseNow()
	b = dial(t, ts)
	b.joinKey(a.code, "Bram", token, "") // an old app build sends none
	if k := keyAt(t, s, a.code, seat); k != keyB {
		t.Errorf("after a reconnect without a key: %q", k)
	}
	b.conn.CloseNow()
	b = dial(t, ts)
	b.joinKey(a.code, "Bram", token, keyC)
	if k := keyAt(t, s, a.code, seat); k != keyC {
		t.Errorf("after a reconnect with another key: %q", k)
	}
	// Gone long enough, the seat goes back by name to another device.
	b.conn.CloseNow()
	a.waitState("Bram away", func(s *state) bool { return s.Players[seat] != nil && !s.Players[seat].Connected })
	time.Sleep(time.Duration(float64(reclaimAfter)*s.scale) + 50*time.Millisecond)
	b = dial(t, ts)
	b.joinKey(a.code, "Bram", "", keyB)
	if k := keyAt(t, s, a.code, seat); b.seat != seat || k != keyB {
		t.Errorf("taken back by name at seat %d (of %d): key %q", b.seat, seat, k)
	}
}

// TestBlock: after Anna blocks Bram, the two get none of each other's
// chat lines, live or in the chat log of a reconnect, and none of each
// other's descriptions; Anna's state marks Bram blocked and out of the
// call, Bram's shows Anna out of the call only; Cor, at the same table,
// sees and gets everything, and the table's lines reach everyone. Lifting
// the block brings it all back. Lobby of three; well under a second.
func TestBlock(t *testing.T) {
	t.Parallel()
	_, ts := newTestServer(t)
	a, b, c := dial(t, ts), dial(t, ts), dial(t, ts)
	a.createKey("Anna", keyA)
	b.joinKey(a.code, "Bram", "", keyB)
	c.joinKey(a.code, "Cor", "", keyC)
	ac := &callState{ID: "annaCall01", Mic: true}
	bc := &callState{ID: "bramCall01", Mic: true}
	cc := &callState{ID: "corCall001", Mic: true}
	a.send(map[string]any{"t": "call", "id": ac.ID, "mic": true})
	b.send(map[string]any{"t": "call", "id": bc.ID, "mic": true})
	c.send(map[string]any{"t": "call", "id": cc.ID, "mic": true})
	for _, x := range []*tclient{a, b, c} {
		waitCall(x, a.seat, ac)
		waitCall(x, b.seat, bc)
		waitCall(x, c.seat, cc)
	}

	a.blockSeat(b.seat, "Bram", true)
	sa := a.waitState("Bram blocked", blockedAt(b.seat, true))
	if sa.Players[b.seat].Call != nil || !sameCall(sa.Players[c.seat].Call, cc) || sa.Players[c.seat].Blocked {
		t.Errorf("Anna sees Bram %+v, Cor %+v", sa.Players[b.seat], sa.Players[c.seat])
	}
	waitCall(b, a.seat, nil)
	if p := b.s.Players[a.seat]; p.Blocked || !sameCall(b.s.Players[c.seat].Call, cc) {
		t.Errorf("Bram sees Anna %+v, Cor %+v", p, b.s.Players[c.seat])
	}
	waitCall(c, c.seat, cc)
	if p, q := c.s.Players[a.seat], c.s.Players[b.seat]; p.Blocked || q.Blocked || !sameCall(p.Call, ac) || !sameCall(q.Call, bc) {
		t.Errorf("Cor sees Anna %+v, Bram %+v", p, q)
	}

	// Lines and descriptions between the two are dropped both ways; the
	// table's lines and Cor's reach both. Each sends its description to
	// the other before its line, and Cor's line follows both lines: what
	// crossed the block would come before it.
	b.send(map[string]any{"t": "rtc", "to": ac.ID, "desc": map[string]any{"type": "offer", "sdp": "v=0\r\n"}})
	b.send(map[string]any{"t": "chat", "text": "van Bram"})
	b.send(map[string]any{"t": "rtc", "to": cc.ID, "desc": map[string]any{"type": "offer", "sdp": "v=0\r\n"}})
	a.send(map[string]any{"t": "rtc", "to": bc.ID, "desc": map[string]any{"type": "offer", "sdp": "v=0\r\n"}})
	a.send(map[string]any{"t": "chat", "text": "van Anna"})
	if r := waitRTC(t, c); r.From != bc.ID || !hasLine(c.chats, "van Bram") {
		t.Errorf("Cor got a description from %s, lines %+v", r.From, c.chats)
	}
	chatTo(c, "van Anna")
	c.send(map[string]any{"t": "chat", "text": "van Cor"})
	noChatUntil(a, "van Cor", "van Bram")
	noChatUntil(b, "van Cor", "van Anna")

	// A reconnect's chat log leaves them out the same way.
	b.conn.CloseNow()
	a.waitState("Bram away", func(s *state) bool { return s.Players[b.seat] != nil && !s.Players[b.seat].Connected })
	b2 := dial(t, ts)
	log := b2.joinKey(a.code, "Bram", b.token, keyB)
	if hasLine(log, "van Anna") || !hasLine(log, "van Bram") || !hasLine(log, "van Cor") || !hasLine(log, "Cor schuift aan.") {
		t.Errorf("Bram's chat log after a reconnect: %+v", log)
	}
	a2 := dial(t, ts)
	if log := a2.joinKey(a.code, "Anna", a.token, keyA); hasLine(log, "van Bram") || !hasLine(log, "van Anna") {
		t.Errorf("Anna's chat log in another window: %+v", log)
	}
	if p := a2.s.Players[b.seat]; !p.Blocked || p.Call != nil {
		t.Errorf("Anna's new window sees Bram %+v", p)
	}

	// Lifted, the two see and reach each other again.
	b2.send(map[string]any{"t": "call", "id": "bramCall02", "mic": true})
	a2.send(map[string]any{"t": "call", "id": "annaCall02", "mic": true})
	waitCall(c, b.seat, &callState{ID: "bramCall02", Mic: true})
	waitCall(c, a.seat, &callState{ID: "annaCall02", Mic: true})
	a2.blockSeat(b.seat, "Bram", false)
	waitCall(a2, b.seat, &callState{ID: "bramCall02", Mic: true})
	waitCall(b2, a.seat, &callState{ID: "annaCall02", Mic: true})
	if a2.s.Players[b.seat].Blocked {
		t.Error("still blocked after the block was lifted")
	}
	b2.send(map[string]any{"t": "chat", "text": "weer van Bram"})
	chatTo(a2, "weer van Bram")
	a2.send(map[string]any{"t": "rtc", "to": "bramCall02", "desc": map[string]any{"type": "offer", "sdp": "v=0\r\n"}})
	if r := waitRTC(t, b2); r.From != "annaCall02" {
		t.Errorf("Bram got a description from %s", r.From)
	}
}

// TestBlockRejoin: a block holds for the device's key when the person
// blocked leaves and comes back under another name, and holds no one
// else, not even someone under the old name; Bram's own block of Anna
// marks her for him alone. Lobby; well under a second.
func TestBlockRejoin(t *testing.T) {
	t.Parallel()
	_, ts := newTestServer(t)
	a, b := dial(t, ts), dial(t, ts)
	a.createKey("Anna", keyA)
	b.joinKey(a.code, "Bram", "", keyB)
	a.blockSeat(b.seat, "Bram", true)
	a.waitState("Bram blocked", blockedAt(b.seat, true))
	b.send(map[string]any{"t": "leave"})
	a.waitChat("Bram is vertrokken.")

	d := dial(t, ts)
	d.joinKey(a.code, "Bram", "", keyC) // the old name, another device
	b2 := dial(t, ts)
	b2.joinKey(a.code, "Bea", "", keyB) // the same device, another name
	s := a.waitState("Bea at the table", func(s *state) bool { return s.Players[b2.seat] != nil && s.Players[d.seat] != nil })
	if !s.Players[b2.seat].Blocked || s.Players[d.seat].Blocked {
		t.Errorf("Anna sees Bea %+v, the new Bram %+v", s.Players[b2.seat], s.Players[d.seat])
	}
	b2.send(map[string]any{"t": "chat", "text": "van Bea"})
	chatTo(d, "van Bea")
	d.send(map[string]any{"t": "chat", "text": "van de nieuwe Bram"})
	noChatUntil(a, "van de nieuwe Bram", "van Bea")

	// Bea's block of Anna: Bea's state marks Anna, Anna's does not mark Bea
	// twice over, and lifting Anna's block leaves Bea's in force.
	b2.blockSeat(a.seat, "Anna", true)
	b2.waitState("Anna blocked", blockedAt(a.seat, true))
	a.blockSeat(b2.seat, "Bea", false)
	a.waitState("Bea no longer blocked", blockedAt(b2.seat, false))
	b2.send(map[string]any{"t": "chat", "text": "nog van Bea"})
	chatTo(d, "nog van Bea")
	d.send(map[string]any{"t": "chat", "text": "weer van de nieuwe Bram"})
	noChatUntil(a, "weer van de nieuwe Bram", "nog van Bea")
}

// lineOf is the line with text that c got.
func lineOf(c *tclient, text string) chatMsg {
	c.t.Helper()
	for _, m := range c.chats {
		if m.Text == text {
			return m
		}
	}
	c.t.Fatalf("seat %d has no line %q", c.seat, text)
	return chatMsg{}
}

// TestBlockByLine: a block or report with the ts of a chat line is about
// the line's writer. Bram writes at one seat and moves to another in the
// lobby, and Dirk sits down where Bram wrote: Anna's block by seat and
// name is refused (Dirk sits there), by the line it blocks Bram, not
// Dirk, and its chat log leaves Bram's line out. Cor's block by a line
// gone from the log (a ts the room no longer has) finds Bram by his name
// where he sits now. A report of one's own line is refused. Once Bram
// left and another Bram sat down, such a block is refused; Cor reports
// the first by the line: the record says he left, from the seat he moved
// to, with his line. Lobby of four; well under a second.
func TestBlockByLine(t *testing.T) {
	t.Parallel()
	dir, _, tweak := logged(t)
	s, ts := newTestServer(t, tweak)
	a, b, c := dial(t, ts), dial(t, ts), dial(t, ts)
	a.createKey("Anna", keyA)
	b.joinKey(a.code, "Bram", "", keyB)
	c.joinKey(a.code, "Cor", "", keyC)
	b.send(map[string]any{"t": "chat", "text": "eerste"})
	chatTo(a, "eerste")
	chatTo(c, "eerste")
	line, at := lineOf(a, "eerste"), b.seat
	free := -1
	for k, p := range b.waitState("Cor at the table", func(s *state) bool { return s.Players[c.seat] != nil }).Players {
		if p == nil {
			free = k
		}
	}
	b.sit(free)
	d := dial(t, ts)
	d.joinKey(a.code, "Dirk", "", "")
	if d.seat != at {
		t.Fatalf("Dirk at %d, Bram wrote at %d", d.seat, at)
	}
	a.waitState("Dirk where Bram wrote", func(s *state) bool { return s.Players[at] != nil && s.Players[at].Name == "Dirk" })

	a.send(map[string]any{"t": "block", "seat": at, "name": "Bram", "on": true})
	if e := a.waitError(errInvalid); e.errMsg() != "Die speler zit daar niet meer." {
		t.Errorf("by seat and name: %q", e.errMsg())
	}
	a.send(map[string]any{"t": "block", "seat": at, "name": "Bram", "ts": line.TS, "on": true})
	if m := answer(a); m.T != "chatlog" || hasLine(m.Msgs, "eerste") {
		t.Errorf("by the line: %s", m.raw)
	}
	if p, q := a.s.Players[free], a.s.Players[at]; !p.Blocked || q.Blocked {
		t.Errorf("Anna sees Bram %+v, Dirk %+v", p, q)
	}
	c.send(map[string]any{"t": "block", "seat": at, "name": "Bram", "ts": 1, "on": true})
	if m := answer(c); m.T != "chatlog" {
		t.Errorf("by a line gone from the log: %s", m.raw)
	}
	c.waitState("Cor blocked Bram", func(s *state) bool { return s.Players[free] != nil && s.Players[free].Blocked })
	a.send(map[string]any{"t": "chat", "text": "van Anna"})
	chatTo(a, "van Anna")
	a.send(map[string]any{"t": "report", "seat": a.seat, "name": "Anna", "ts": lineOf(a, "van Anna").TS, "reason": "grof"})
	if e := a.waitError(errInvalid); e.errMsg() != "Jezelf melden kan niet." {
		t.Errorf("one's own line: %q", e.errMsg())
	}

	b.send(map[string]any{"t": "leave"})
	c.waitChat("Bram is vertrokken.")
	// Another Bram sits down: a line gone from the log is not his by the
	// name, as the Bram who left may have written it.
	b2 := dial(t, ts)
	b2.joinKey(a.code, "Bram", "", "")
	c.waitState("the second Bram", func(s *state) bool { return s.Players[b2.seat] != nil && s.Players[b2.seat].Name == "Bram" })
	c.send(map[string]any{"t": "block", "seat": at, "name": "Bram", "ts": 1, "on": true})
	if e := c.waitError(errInvalid); e.errMsg() != "Die speler zit daar niet meer." {
		t.Errorf("by a gone line, a Bram left and another sits: %q", e.errMsg())
	}
	c.send(map[string]any{"t": "report", "seat": at, "name": "Bram", "ts": line.TS, "reason": "grof"})
	c.waitType("reported")
	s.games.close()
	var rec logReport
	if reports := logLines(t, dir, "report"); len(reports) != 1 || json.Unmarshal(reports[0], &rec) != nil {
		t.Fatalf("report records %q", reports)
	}
	if !rec.Left || rec.By.Name != "Cor" || rec.Of.Name != "Bram" || rec.Of.Seat != free || rec.Of.Key != keyB ||
		len(rec.Lines) != 1 || rec.Lines[0].Text != "eerste" {
		t.Errorf("record %+v", rec)
	}
	var blk logBlock
	if blocks := logLines(t, dir, "block"); len(blocks) != 2 || json.Unmarshal(blocks[0], &blk) != nil ||
		blk.By.Name != "Anna" || blk.Of.Name != "Bram" || blk.Of.Seat != free {
		t.Errorf("block records %q", blocks)
	}
}

// answer is c's answer to a block: the chat log, or an error.
func answer(c *tclient) *msg {
	c.t.Helper()
	return c.until(5*time.Second, "the answer to a block", func(m *msg) bool { return m.T == "chatlog" || m.T == "error" })
}

// TestBlockRefused: only another person at the table can be blocked: not
// oneself, a bot, an empty seat or a seat off the table, nor without on,
// nor by a name that does not sit at the seat (a sheet opened before
// someone else sat down there), each refusal with for "block"; blocking
// again changes nothing. Blocks have a bucket of their own, five at once:
// five chat lines take nothing of it, each block or end is answered with
// the chat log, the same again too, and the sixth gets limiet. Lobby;
// well under a second.
func TestBlockRefused(t *testing.T) {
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
		{"t": "block", "seat": a.seat, "name": "Anna", "on": true},
		{"t": "block", "seat": empty, "name": "Opa Dirk (AI)", "on": true}, // the bot's
		{"t": "block", "seat": free, "name": "", "on": true},
		{"t": "block", "seat": 4, "name": "Bram", "on": true},
		{"t": "block", "seat": 9, "name": "Bram", "on": true},
		{"t": "block", "seat": b.seat, "name": "Bram"},
		{"t": "block", "seat": b.seat, "on": true},
		{"t": "block", "seat": b.seat, "name": "Bea", "on": true},
	} {
		a.send(m)
		if e := a.waitError(errInvalid); e.errMsg() == "" || e.For != "block" {
			t.Errorf("%v: text %q, for %q", m, e.errMsg(), e.For)
		} else if m["name"] == "Bea" && e.errMsg() != "Die speler zit daar niet meer." {
			t.Errorf("another name at the seat: %q", e.errMsg())
		}
	}
	for n := range 5 {
		a.send(map[string]any{"t": "chat", "text": fmt.Sprint("regel ", n)})
		chatTo(a, fmt.Sprint("regel ", n))
	}
	// On and off, each a token; the same again changes nothing and is free,
	// and is answered as well.
	for k := range 5 {
		a.blockSeat(b.seat, "Bram", k%2 == 0)
		a.blockSeat(b.seat, "Bram", k%2 == 0)
		for again := range 2 {
			if m := answer(a); m.T != "chatlog" {
				t.Fatalf("block %d (again %d) answered %s", k+1, again, m.raw)
			}
		}
	}
	a.blockSeat(b.seat, "Bram", false)
	if m := answer(a); m.T != "error" || m.Code != errLimit || m.For != "block" {
		t.Errorf("the sixth answered %s", m.raw)
	}
}

// TestBlockLog: a block and its end go into the game log as block records
// with the room, the match ("" in the lobby), on, and both people with
// seat, name, address and key; Config.Notify hears of a person's block of
// another once in a room, however often it is lifted and made again, also
// across a rejoin by the key. The match record has the people's keys.
// Lobby, then a match against bots; a second or so.
func TestBlockLog(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	told := make(chan logBlock, 8)
	s, ts := newTestServer(t, func(s *Server) {
		s.games = newGameLog(dir, s.log)
		s.cfg.Notify = func(kind string, rec any) {
			if b, ok := rec.(logBlock); kind == "block" && ok {
				told <- b
			}
		}
	})
	a, b := dial(t, ts), dial(t, ts)
	a.createKey("Anna", keyA)
	b.joinKey(a.code, "Bram", "", keyB)
	a.blockSeat(b.seat, "Bram", true)
	a.waitState("blocked", blockedAt(b.seat, true))
	a.blockSeat(b.seat, "Bram", false)
	a.waitState("lifted", blockedAt(b.seat, false))
	b.send(map[string]any{"t": "leave"})
	a.waitChat("Bram is vertrokken.")
	b = dial(t, ts)
	b.joinKey(a.code, "Bea", "", keyB)
	a.send(map[string]any{"t": "start"})
	a.waitState("the match", func(s *state) bool { return s.Phase != phaseLobby })
	a.blockSeat(b.seat, "Bea", true)
	a.waitState("blocked again", blockedAt(b.seat, true))
	var matchID string
	r := roomOf(t, s, a.code)
	call(r, func() { matchID = r.matchID })
	s.games.close()

	select {
	case rec := <-told:
		if !rec.On || rec.Match != "" || rec.By.Key != keyA || rec.Of.Key != keyB {
			t.Errorf("told %+v", rec)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Notify not called")
	}
	select {
	case rec := <-told:
		t.Errorf("told twice: %+v", rec)
	case <-time.After(50 * time.Millisecond):
	}

	var blocks []logBlock
	var match MatchRecord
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
			json.Unmarshal(sc.Bytes(), &head)
			switch head.T {
			case "block":
				var rec logBlock
				json.Unmarshal(sc.Bytes(), &rec)
				blocks = append(blocks, rec)
			case "match":
				json.Unmarshal(sc.Bytes(), &match)
			}
		}
		fh.Close()
	}
	if len(blocks) != 3 {
		t.Fatalf("%d block records: %+v", len(blocks), blocks)
	}
	// Blocked in the lobby, lifted, and blocked again in the match.
	for k, want := range []struct {
		match, of string
		on        bool
	}{{"", "Bram", true}, {"", "Bram", false}, {matchID, "Bea", true}} {
		rec := blocks[k]
		if rec.T != "block" || rec.Room != a.code || rec.Match != want.match || rec.On != want.on ||
			rec.By != (LogPlayer{Seat: a.seat, Name: "Anna", IP: rec.By.IP, Device: "server-test/1.0", Key: keyA}) || rec.By.IP == "" ||
			rec.Of.Name != want.of || rec.Of.Key != keyB || rec.Of.IP == "" {
			t.Errorf("record %d: %+v", k, rec)
		}
	}
	if blocks[2].Of.Seat != b.seat {
		t.Errorf("Bea at seat %d, logged at %d", b.seat, blocks[2].Of.Seat)
	}
	keys := map[string]string{}
	for _, p := range match.Players {
		keys[p.Name] = p.Key
	}
	if keys["Anna"] != keyA || keys["Bea"] != keyB || len(match.Players) != 4 {
		t.Errorf("match record players: %+v", match.Players)
	}
	for _, p := range match.Players {
		if p.Bot != "" && p.Key != "" {
			t.Errorf("a bot with a key: %+v", p)
		}
	}
}
