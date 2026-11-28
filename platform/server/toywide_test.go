package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jannie/platform/cards"
	"jannie/platform/server"
	"jannie/platform/server/servertest"
)

// toyWide is the toy game on the rest of the Table, as klaverjas uses it:
// a table that opens with options and a random bot of its own
// (Opening.Opts, RandomBot), bots that greet and reply as the game says
// (Chatter), a message again after a reconnect (Rejoiner), a match record
// of its own (Recorder), a summary that alone waits for ready
// (SummaryTogether), a pause the player holds (SetPauseEnd), and three
// messages of its own: wie (who sits where, and the table's reads), houd
// and verder (hold the next pause, end it), opnieuw (Resync) and veel
// (Limited).
type toyWide struct{ toy }

func (toyWide) New(t *server.Table) server.Play {
	return &toyWidePlay{toyPlay: &toyPlay{t: t, together: true}}
}

// Chat says hello, and answers a reply event the game made (Mine) with
// its text.
func (toyWide) Chat(id string, ev server.ChatEvent, rng *rand.Rand) string {
	switch {
	case ev.Kind == "greet":
		return "Hallo, ik ben " + id + "."
	case ev.Kind == "reply" && ev.Mine:
		return "Ja, " + ev.Text
	}
	return ""
}

// Open: with vast in create, three players at tempo rustig, aap at seat 2
// and a random bot at 1; an ai the table does not know is left as it was.
func (toyWide) Open(m server.Msg, o server.GameOptions) server.Opening {
	var c struct{ Vast bool }
	json.Unmarshal(m.Raw, &c)
	if !c.Vast {
		return server.Opening{}
	}
	return server.Opening{
		Bots: []string{"", server.RandomBot, "aap"},
		Opts: func(t *server.TableOpts) { t.Players, t.Tempo, t.AI = 3, "rustig", "geweldig" },
	}
}

type toyWidePlay struct {
	*toyPlay
	hold bool // the next pause waits for verder
}

// toySeat is one seat in the answer to wie.
type toySeat struct {
	Human  bool   `json:"human"`
	Bot    string `json:"bot"`
	Person uint64 `json:"person"`
	Left   bool   `json:"left"`
	IP     string `json:"ip"`
	Device string `json:"device"`
}

// toyWho answers wie: every seat, the seed, a second as the table runs it
// (ms), when the pause in progress ends (unix ms, 0: none or held) and a
// draw of the room's generator.
type toyWho struct {
	T         string    `json:"t"`
	Seats     []toySeat `json:"seats"`
	Seed      uint64    `json:"seed"`
	Paced     float64   `json:"paced"`
	PauseEnds int64     `json:"pauseEnds"`
	Draw      int       `json:"draw"`
}

func (p *toyWidePlay) Move(i cards.Seat, m server.Msg) error {
	t := p.t
	switch m.T {
	case "wie":
		w := toyWho{T: "wie", Seed: t.Seed(), Paced: float64(t.Paced(time.Second)) / float64(time.Millisecond), Draw: t.Rand().IntN(1000)}
		if e := t.PauseEnds(); !e.IsZero() {
			w.PauseEnds = e.UnixMilli()
		}
		for k := range t.Players() {
			s := cards.Seat(k)
			ts := toySeat{Human: t.Human(s), Person: t.Person(s), Left: !t.LeftAt(s).IsZero()}
			if b, ok := t.Bot(s); ok {
				ts.Bot = b.ID
			}
			ts.IP, ts.Device = t.Client(s)
			w.Seats = append(w.Seats, ts)
		}
		t.Send(i, w)
		return nil
	case "houd":
		p.hold = true
		return nil
	case "verder":
		if t.Pending() == 0 {
			return errors.New("Er is geen pauze.")
		}
		t.SetPauseEnd(time.Now())
		return nil
	case "opnieuw":
		t.Resync(i)
		return nil
	case "veel":
		return server.Limited(errors.New("Even rustig aan."))
	}
	return p.toyPlay.Move(i, m)
}

func (p *toyWidePlay) Apply(i cards.Seat, a any) error {
	err := p.toyPlay.Apply(i, a)
	if err == nil && p.hold && p.t.Pending() == stepShow {
		p.hold = false
		p.t.SetPauseEnd(time.Time{})
	}
	return err
}

// Greets: the bot at seat 1 opens with nothing.
func (p *toyWidePlay) Greets(i cards.Seat) bool { return i != 1 }

// Reply: every bot but the speaker answers, with "op" and the line.
func (p *toyWidePlay) Reply(from, i cards.Seat, text string) (server.ChatEvent, bool) {
	return server.ChatEvent{Kind: "reply", Text: "op " + text, Mine: true}, i != from
}

func (p *toyWidePlay) Rejoined(i cards.Seat) { p.t.Send(i, map[string]any{"t": "weer"}) }

// toyRecord is the toy's own match record: the table's fields it keeps,
// under names of its own.
type toyRecord struct {
	T       string             `json:"t"`
	Match   string             `json:"match"`
	Spel    string             `json:"spel"`
	Seed    uint64             `json:"seed"`
	Players []server.LogPlayer `json:"players"`
}

func (p *toyWidePlay) Record(rec server.MatchRecord) any {
	return toyRecord{T: rec.T, Match: rec.Match, Spel: rec.Game + " (eigen)", Seed: rec.Seed, Players: rec.Players}
}

// who asks c's table wie and returns the answer.
func who(t *testing.T, c *servertest.Client) toyWho {
	t.Helper()
	c.Send(map[string]any{"t": "wie"})
	m := c.WaitType("wie")
	var w toyWho
	if err := json.Unmarshal(m.Raw, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

// TestToyTableReads: Human, Bot, Person, LeftAt, Client, Seed, Paced and
// Rand as a game sees them, through a move in the lobby, a second window,
// a lost connection, a match and a new player in a seat someone left;
// and Rejoined after each return. About 0.3 s.
func TestToyTableReads(t *testing.T) {
	t.Parallel()
	srv := servertest.Start(t, toyWide{})
	h := srv.Dial()
	h.Create("Jaap", map[string]any{"players": 3, "rounds": 1, "seed": 9}, false)
	g := srv.Dial()
	g.Join(h.Code, "Kees", "")
	g.Sit(2)
	moved := who(t, h).Seats[2].Person
	g.Sit(1)
	h.Send(map[string]any{"t": "bot", "seat": 2, "id": "mies"})
	h.WaitEvent("lobby")
	w := who(t, h)
	s0, s1, s2 := w.Seats[0], w.Seats[1], w.Seats[2]
	switch {
	case !s0.Human || s0.Person == 0 || s0.IP == "" || s0.Device != "servertest/1.0" || s0.Left:
		t.Errorf("seat 0: %+v", s0)
	case !s1.Human || s1.Person == 0 || s1.Person == s0.Person || s1.Person != moved:
		t.Errorf("seat 1: %+v (seat 0 %+v, before the move %d)", s1, s0, moved)
	case s2.Human || s2.Bot != "mies" || s2.Person != 0 || s2.IP != "":
		t.Errorf("seat 2: %+v", s2)
	case w.Seed != 0:
		t.Errorf("seed %d before game over", w.Seed)
	case w.Paced != 1000*servertest.Scale:
		t.Errorf("a second runs %v ms, want %v", w.Paced, 1000*servertest.Scale)
	}
	// A second window: the same person, and Rejoined.
	g2 := srv.Dial()
	g2.Join(h.Code, "Kees", g.Token)
	g2.WaitType("weer")
	g.Close()
	if w := who(t, h); w.Seats[1].Person != s1.Person || w.Seats[1].Left {
		t.Errorf("after a second window: %+v, want person %d", w.Seats[1], s1.Person)
	}
	// A lost connection: LeftAt, no client; back with the token.
	g2.Close()
	h.Until(5*time.Second, "Kees away", func(m *servertest.Msg) bool { return m.T == "update" && m.EvType() == "away" })
	if w := who(t, h); !w.Seats[1].Left || w.Seats[1].IP != "" || !w.Seats[1].Human || w.Seats[1].Person != s1.Person {
		t.Errorf("away: %+v", w.Seats[1])
	}
	g3 := srv.Dial()
	g3.Join(h.Code, "Kees", g.Token)
	g3.WaitType("weer")
	h.Send(map[string]any{"t": "start"})
	playToy(t, h, g3)
	if w := who(t, h); w.Seed != 9 {
		t.Errorf("seed %d after game over, want 9", w.Seed)
	}
	// Someone else in the seat Kees left: another person.
	g3.Send(map[string]any{"t": "leave"})
	h.WaitEvent("leave")
	if w := who(t, h); w.Seats[1].Human || w.Seats[1].Person != 0 {
		t.Errorf("left: %+v", w.Seats[1])
	}
	n := srv.Dial()
	n.Join(h.Code, "Wim", "")
	if w := who(t, h); !w.Seats[1].Human || w.Seats[1].Person == 0 || w.Seats[1].Person == s1.Person {
		t.Errorf("Wim in Kees's seat: %+v, Kees was %d", w.Seats[1], s1.Person)
	}
}

// TestToyHold: a held pause (SetPauseEnd with the zero time) ends only
// when the game says, PauseEnds is 0 meanwhile, and SetPauseEnd(now) ends
// it with Resume. The hold is checked for 40 times the pause. About 0.4 s.
func TestToyHold(t *testing.T) {
	t.Parallel()
	srv := servertest.Start(t, toyWide{})
	h := srv.Dial()
	h.Create("Jaap", map[string]any{"players": 2, "rounds": 1, "seed": 3}, true)
	m := h.WaitEvent("deal")
	s := decodeToy(t, m)
	if s.Turn != 0 {
		t.Fatalf("round 1 opens at seat %d", s.Turn)
	}
	h.Send(map[string]any{"t": "houd"})
	h.Send(map[string]any{"t": "play", "card": s.Hand[0].String()})
	h.Until(5*time.Second, "the bot's card", func(m *servertest.Msg) bool {
		return m.T == "update" && m.EvType() == "play" && decodeToy(t, m).Turn == -1
	})
	if w := who(t, h); w.PauseEnds != 0 {
		t.Errorf("held pause ends at %d", w.PauseEnds)
	}
	hold := 40 * time.Duration(float64(1500*time.Millisecond)*servertest.Scale)
	deadline := time.Now().Add(hold)
	for time.Now().Before(deadline) {
		if m := h.Poll(); m != nil && m.T == "update" && m.EvType() == "handEnd" {
			t.Fatal("the held pause ended by itself")
		}
		time.Sleep(time.Millisecond)
	}
	h.Send(map[string]any{"t": "verder"})
	h.WaitEvent("handEnd")
}

// TestToyTestRun: TestRun parks the room while f runs on the test's
// goroutine, so f reads the game's state as the room goroutine would;
// a code without a room gives false. About 0.05 s.
func TestToyTestRun(t *testing.T) {
	t.Parallel()
	srv := servertest.Start(t, toyWide{})
	h := srv.Dial()
	h.Create("Jaap", map[string]any{"players": 2, "seed": 3}, false)
	if srv.TestRun("ZZZZ", func() { t.Error("ran without a room") }) {
		t.Error("TestRun found a room ZZZZ")
	}
	ran := false
	if !srv.TestRun(h.Code, func() { ran = true }) || !ran {
		t.Errorf("TestRun on the room: ran %v", ran)
	}
	h.Send(map[string]any{"t": "wie"}) // the room goes on after f
	h.WaitType("wie")
}

// TestToyResyncLimited: Resync sends one seat its state again (same seq,
// no event) and the other person nothing, and a Limited error goes back
// as limiet. About 0.1 s.
func TestToyResyncLimited(t *testing.T) {
	t.Parallel()
	srv := servertest.Start(t, toyWide{})
	h := srv.Dial()
	h.Create("Jaap", map[string]any{"players": 2, "seed": 3}, false)
	g := srv.Dial()
	g.Join(h.Code, "Kees", "")
	h.Send(map[string]any{"t": "start"})
	h.WaitEvent("deal")
	g.WaitEvent("deal")
	seq := h.Seq
	h.Send(map[string]any{"t": "opnieuw"})
	m := h.WaitType("update")
	if m.Seq != seq || m.EvType() != "" || string(m.Ev) != "null" {
		t.Errorf("resync: seq %d (want %d), ev %s", m.Seq, seq, m.Ev)
	}
	g.Send(map[string]any{"t": "veel"})
	m = g.Until(5*time.Second, "a message besides chat", func(m *servertest.Msg) bool { return m.T != "chat" })
	if m.T != "error" || m.Code != "limiet" || m.ErrMsg() != "Even rustig aan." {
		t.Errorf("the other person's next message: %s, want the limiet error", m.Raw)
	}
}

// TestToySummaryTogether: alone the summary waits for ready; with two
// people it counts down and moves on by itself; when one leaves during
// the summary the countdown stops, and the summary stays past its time.
// The second table runs at 0.03, so the leave comes well within the
// summary's 360 ms. About 1.2 s.
func TestToySummaryTogether(t *testing.T) {
	t.Parallel()
	srv := servertest.Start(t, toyWide{})
	h := srv.Dial()
	h.Create("Jaap", map[string]any{"players": 2, "rounds": 3, "seed": 3}, true)
	for {
		s := decodeToy(t, h.WaitType("update"))
		if s.Phase == "handEnd" {
			if s.NextAt != 0 {
				t.Fatalf("alone: the summary counts down to %d", s.NextAt)
			}
			break
		}
		if s.Turn == s.You && len(s.Hand) == 1 {
			h.Send(map[string]any{"t": "play", "card": s.Hand[0].String()})
		}
	}

	srv2 := servertest.Start(t, toyWide{})
	srv2.TestMode(0.03)
	a := srv2.Dial()
	a.Create("Jaap", map[string]any{"players": 2, "rounds": 3, "seed": 3}, false)
	a.Sit(0)
	b := srv2.Dial()
	b.Join(a.Code, "Kees", "")
	a.Send(map[string]any{"t": "start"})
	// play reads both until a's update satisfies done; each plays its
	// card on its turn, and b leaves at the summary when asked to.
	play := func(leave bool, done func(toyState) bool) toyState {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			for _, c := range []*servertest.Client{a, b} {
				m := c.Poll()
				if m == nil || m.T != "update" {
					continue
				}
				s := decodeToy(t, m)
				switch {
				case c == a && done(s):
					return s
				case s.Turn == s.You && len(s.Hand) == 1:
					c.Send(map[string]any{"t": "play", "card": s.Hand[0].String()})
				case c == b && leave && s.Phase == "handEnd":
					b.Send(map[string]any{"t": "leave"})
				}
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("timeout")
		return toyState{}
	}
	if s := play(false, func(s toyState) bool { return s.Phase == "handEnd" }); s.NextAt == 0 {
		t.Fatal("together: the summary waits for ready")
	}
	play(false, func(s toyState) bool { return s.Phase == "play" }) // on by itself
	s := play(true, func(s toyState) bool { return s.Players[1] != nil && s.Players[1].Left })
	if s.Phase != "handEnd" || s.NextAt != 0 {
		t.Errorf("alone again: phase %s, countdown %d", s.Phase, s.NextAt)
	}
	deadline := time.Now().Add(time.Duration(float64(12*time.Second) * 0.03 * 1.5))
	for time.Now().Before(deadline) {
		if m := a.Poll(); m != nil && m.T == "update" && m.EvType() == "deal" {
			t.Fatal("the summary moved on by itself, alone")
		}
		time.Sleep(time.Millisecond)
	}
}

// TestToyOpeningOpts: an Opening sets the table options of its room (an
// ai it does not know stays as it was) and seats a random bot after the
// named one: with this room seed, a random bot seated first would take
// aap. About 0.1 s.
func TestToyOpeningOpts(t *testing.T) {
	t.Parallel()
	srv := servertest.Start(t, toyWide{})
	srv.TestSeed(2)
	h := srv.Dial()
	h.Create("Jaap", map[string]any{"players": 2, "tempo": "snel"}, false, map[string]any{"vast": true})
	if o := string(servertest.Field(t, h.State, "opts")); o != `{"players":3,"ai":"normaal","tempo":"rustig","seed":0,"rounds":2}` {
		t.Errorf("opts: %s", o)
	}
	s := decodeToy(t, &servertest.Msg{S: h.State})
	switch {
	case s.You != 0:
		t.Errorf("creator at seat %d", s.You)
	case s.Players[2] == nil || s.Players[2].BotID != "aap":
		t.Errorf("seat 2: %+v", s.Players[2])
	case s.Players[1] == nil || !s.Players[1].Bot || s.Players[1].BotID == "aap":
		t.Errorf("seat 1: %+v", s.Players[1])
	}
}

// TestToyChatter: the bot the game keeps quiet does not greet, the other
// does; a reply carries the game's event. With a seeded room the replies
// come where they come on every run. About 0.2 s.
func TestToyChatter(t *testing.T) {
	t.Parallel()
	srv := servertest.Start(t, toyWide{})
	srv.TestSeed(5)
	h := srv.Dial()
	h.Keep = true
	h.Create("Jaap", map[string]any{"players": 3, "rounds": 1, "seed": 3}, true)
	bot := func(m *servertest.Msg) (int, string, bool) {
		seat, _, text, isBot, _ := m.Chat()
		return seat, text, m.T == "chat" && isBot
	}
	h.Until(5*time.Second, "a greeting", func(m *servertest.Msg) bool {
		_, text, ok := bot(m)
		return ok && strings.HasPrefix(text, "Hallo")
	})
	replied := false
	for k := 0; k < 5 && !replied; k++ {
		h.Send(map[string]any{"t": "chat", "text": "hoi"})
		deadline := time.Now().Add(100 * time.Millisecond)
		for time.Now().Before(deadline) && !replied {
			m := h.Poll()
			if m == nil {
				time.Sleep(time.Millisecond)
				continue
			}
			_, text, ok := bot(m)
			replied = ok && text == "Ja, op hoi"
		}
	}
	if !replied {
		t.Error("no reply with the game's event to five lines")
	}
	for _, m := range h.Kept {
		if seat, text, ok := bot(m); ok && seat == 1 && strings.HasPrefix(text, "Hallo") {
			t.Errorf("seat 1 greeted: %q", text)
		}
	}
}

// TestToyRecorder: a game's own match record goes into the game log
// instead of the table's. About 0.2 s.
func TestToyRecorder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srv := servertest.Start(t, toyWide{}, func(c *server.Config) { c.GameLog = dir })
	h := srv.Dial()
	h.Create("Jaap", map[string]any{"players": 2, "rounds": 1, "seed": 31}, true)
	for s := (toyState{}); s.Phase != "gameOver"; {
		s = decodeToy(t, h.WaitType("update"))
		switch {
		case s.Phase == "handEnd":
			h.Send(map[string]any{"t": "ready"}) // alone, the summary waits for it
		case s.Turn == s.You && len(s.Hand) == 1:
			h.Send(map[string]any{"t": "play", "card": s.Hand[0].String()})
		}
	}
	srv.Shutdown(context.Background())
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("game log files: %v", files)
	}
	b, _ := os.ReadFile(files[0])
	first, _, _ := bytes.Cut(b, []byte("\n"))
	var rec map[string]json.RawMessage
	json.Unmarshal(first, &rec)
	switch {
	case string(rec["t"]) != `"match"` || string(rec["spel"]) != `"hoogste kaart (eigen)"` || string(rec["seed"]) != "31":
		t.Errorf("record: %s", first)
	case rec["game"] != nil || rec["opts"] != nil || !bytes.Contains(rec["players"], []byte(`"name":"Jaap"`)):
		t.Errorf("record: %s", first)
	}
}
