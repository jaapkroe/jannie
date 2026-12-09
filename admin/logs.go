package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The game log as the admin reads it (docs/admin.md#the-data): every
// game's directory under the root, its month files games-YYYY-MM.jsonl
// and nothing else, one JSON record per line. The table's records carry
// the statistics; every other record is shown as it is.

// maxLine is the longest line the reader takes; a longer one is skipped.
// The writers' lines are a few kB at most.
const maxLine = 1 << 20

var gameName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// gameDirs lists the games under root, in the order of their names: its
// entries with a game's name that are directories; a link is none.
func gameDirs(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if gameName.MatchString(e.Name()) && e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func (a *app) dir(game string) string { return filepath.Join(a.root, game) }

// months lists the months of dir's log files, oldest first: regular
// files named games-YYYY-MM.jsonl, and nothing under dir (toepen's
// scores/ holds the hosts' tokens, and is never read).
func months(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		m, ok := strings.CutPrefix(e.Name(), "games-")
		m, ok2 := strings.CutSuffix(m, ".jsonl")
		if _, err := time.Parse("2006-01", m); ok && ok2 && err == nil && e.Type().IsRegular() {
			out = append(out, m)
		}
	}
	return out, nil
}

// scan calls fn with every line of dir's month files that can hold the
// records of matches started in [from, to): from the month of from to the
// month after that of to, since a match's last records can come after
// its month. A zero from or to has no bound.
func scan(dir string, from, to time.Time, fn func([]byte)) error {
	files, err := months(dir)
	if err != nil {
		return err
	}
	lo, hi := from.UTC().Format("2006-01"), "9999-12"
	if !to.IsZero() {
		hi = nextMonth(to).Format("2006-01")
	}
	for _, m := range files {
		if m >= lo && m <= hi {
			if err := scanMonth(dir, m, fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// scanMonth calls fn with every line of dir's file of month "2006-01".
func scanMonth(dir, month string, fn func([]byte)) error {
	f, err := os.Open(filepath.Join(dir, "games-"+month+".jsonl"))
	if err != nil {
		return err
	}
	defer f.Close()
	return eachLine(f, fn)
}

// nextMonth is the start of the UTC month after t's.
func nextMonth(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month()+1, 1, 0, 0, 0, 0, time.UTC)
}

// eachLine calls fn with every line of r, without its "\n", of at most
// maxLine bytes: a longer line is skipped, and so is a last line without
// "\n", which the writer may be appending. fn must not keep the slice.
func eachLine(r io.Reader, fn func([]byte)) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var buf []byte // a line longer than br's buffer, so far
	skip := false  // the line is longer than maxLine
	for {
		b, err := br.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			if buf = append(buf, b...); len(buf) > maxLine {
				buf, skip = buf[:0], true
			}
			continue
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if len(buf) > 0 {
			buf = append(buf, b...)
			b = buf
		}
		if !skip && len(b) <= maxLine+1 {
			fn(b[:len(b)-1])
		}
		buf, skip = buf[:0], false
	}
}

// player is a seat in the match and seat records: a person by name,
// address, device (the User-Agent) and the device's key, or a bot by
// persona and level.
type player struct {
	Seat   int    `json:"seat"`
	Name   string `json:"name"`
	IP     string `json:"ip,omitempty"`
	Device string `json:"device,omitempty"`
	Key    string `json:"key,omitempty"`
	Bot    string `json:"bot,omitempty"`
	Level  string `json:"level,omitempty"`
}

// chatLine is a line of a report: the last lines the person reported
// typed, with their time.
type chatLine struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// record is what the admin reads of a line: the start every record has,
// and the fields of the table's records (docs/server.md#game-log), of
// feedback and of a block or report.
type record struct {
	T       string         `json:"t"`
	Match   string         `json:"match"`
	At      time.Time      `json:"at"`
	Room    string         `json:"room"`
	Version string         `json:"version"`
	Seed    uint64         `json:"seed"`
	Opts    map[string]any `json:"opts"`
	Players []player       `json:"players"`
	Hand    int            `json:"hand"`
	Player  *player        `json:"player"`
	Total   []int          `json:"total"`
	Winner  *int           `json:"winner"`
	Reason  string         `json:"reason"`
	Name    string         `json:"name"`
	Text    string         `json:"text"`
	Trick   int            `json:"trick"`
	On      bool           `json:"on"`
	By      *player        `json:"by"`
	Of      *player        `json:"of"`
	Left    bool           `json:"left"`
	Lines   []chatLine     `json:"lines"`
}

// noted are the records the Feedback screen lists: what a player wrote,
// and a person's block or report of another, which a match may have or
// not (one in the lobby has no match). None is a match's own.
var noted = map[string]bool{"feedback": true, "block": true, "report": true}

// decoded are the records read in full; of the others, the games' own,
// the admin needs only their start.
var decoded = map[string]bool{"match": true, "seat": true, "end": true, "close": true, "feedback": true, "block": true, "report": true}

// read reads a line: in full for the records the admin uses and for a
// line that does not start as the writers start one, else only its t,
// match and at. A field of another type than the admin expects (an old
// shape) is left out, not the line.
func read(line []byte) (record, bool) {
	if r, ok := head(line); ok && !decoded[r.T] {
		return r, true
	}
	var r record
	if err := json.Unmarshal(line, &r); err != nil {
		var te *json.UnmarshalTypeError
		if !errors.As(err, &te) {
			return r, false
		}
	}
	return r, r.T != "" && (r.Match != "" || noted[r.T])
}

// head reads `{"t":"…","match":"…","at":"…"`.
func head(line []byte) (record, bool) {
	var r record
	var at string
	rest, ok := quoted(line, `{"t":"`, &r.T)
	if !ok {
		return r, false
	}
	if rest, ok = quoted(rest, `,"match":"`, &r.Match); !ok {
		return r, false
	}
	if _, ok = quoted(rest, `,"at":"`, &at); !ok {
		return r, false
	}
	var err error
	r.At, err = time.Parse(time.RFC3339Nano, at)
	return r, err == nil
}

// quoted cuts prefix and the string after it, up to its closing quote,
// from b; ok is false when b does not start with prefix or the string
// holds an escape.
func quoted(b []byte, prefix string, s *string) ([]byte, bool) {
	b, ok := bytes.CutPrefix(b, []byte(prefix))
	i := bytes.IndexByte(b, '"')
	if !ok || i < 0 || bytes.IndexByte(b[:i], '\\') >= 0 {
		return nil, false
	}
	*s = string(b[:i])
	return b[i+1:], true
}

// match is one match as its game's log tells it.
type match struct {
	game     string
	rec      record   // its match record
	seats    []player // the seats that changed hands, in order
	end      *record
	close    *record
	last     time.Time // of its latest record but close and the noted ones, which come after a wait
	own      []kind    // its records of the game's own types, per type in order of appearance
	feedback int
	played   []round // its rounds in full, when load was asked for them
}

// kind is a record type and how many records of it a match has.
type kind struct {
	t string
	n int
}

// rounds is how many rounds m had: its records of the game's own type
// that occurs most, the first on a tie (klaverjas's hand, toepen's
// round; docs/admin.md#the-data).
func (m *match) rounds() int {
	n := 0
	for _, k := range m.own {
		n = max(n, k.n)
	}
	return n
}

// round is what the Klassement reads of a round record: who held the
// seats then, as the number of m.seats applied, and the fields of
// klaverjas's hand and toepen's round it counts (docs/admin.md#klassement).
type round struct {
	seats  int
	Dealer int      `json:"dealer"`
	Cards  []string `json:"cards"`
	Acts   string   `json:"acts"`
	Result struct {
		Players int   `json:"players"`
		TrumpBy int   `json:"trumpBy"`
		Roem    []int `json:"roem"`
		Nat     bool  `json:"nat"`
		Pit     bool  `json:"pit"`
		PitTeam int   `json:"pitTeam"`
		Winner  int   `json:"winner"`
		Points  []int `json:"points"` // toepen's, after the round
	} `json:"result"`
}

// The ways a match ends, as counted and as lists name them: with an end
// record, a close record (left before game over), or neither (cut short
// by a restart, or still in play).
const (
	finished = iota
	abandoned
	open
)

var statusNames = [...]string{"finished", "abandoned", "open"}

func (m *match) status() int {
	switch {
	case m.end != nil:
		return finished
	case m.close != nil:
		return abandoned
	}
	return open
}

// secs is how long m took: to its end, or to its latest record.
func (m *match) secs() int {
	if m.end != nil {
		return int(m.end.At.Sub(m.rec.At).Seconds())
	}
	return int(m.last.Sub(m.rec.At).Seconds())
}

// people is who played m in person: the match record's people and the
// seats taken by one later, each name once.
func (m *match) people() []player {
	seen := map[string]bool{}
	var out []player
	for _, p := range slices.Concat(m.rec.Players, m.seats) {
		if p.Bot == "" && !seen[fold(p.Name)] {
			seen[fold(p.Name)] = true
			out = append(out, p)
		}
	}
	return out
}

// atEnd is who held each seat when m ended.
func (m *match) atEnd() []player { return m.seatsAt(len(m.seats)) }

// seatsAt is who held each seat after m's first k seat records: its
// match record's players with those applied in order. A stand-in (bot
// "invaller") plays for the person it names, who keeps the seat: the log
// writes no record when that person comes back (docs/admin.md#the-data).
func (m *match) seatsAt(k int) []player {
	out := slices.Clone(m.rec.Players)
	for _, p := range m.seats[:k] {
		if p.Bot == standIn {
			p = player{Seat: p.Seat, Name: p.Name}
		}
		if i := slices.IndexFunc(out, func(x player) bool { return x.Seat == p.Seat }); i >= 0 {
			out[i] = p
		}
	}
	return out
}

// standIn is the bot of a seat record that an AI plays for an absent
// person (docs/server.md#game-log).
const standIn = "invaller"

// fold is a name as names are compared: without case or surrounding space.
func fold(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// load reads game's matches that started in [from, to), oldest first,
// and the noted records written in [from, to). With rounds, the records
// of that type are read in full into each match's played rounds.
func load(dir, game string, from, to time.Time, rounds string) ([]*match, []record, error) {
	byID := map[string]*match{}
	var list []*match
	var notes []record
	err := scan(dir, from, to, func(b []byte) {
		r, ok := read(b)
		if !ok {
			return
		}
		inPeriod := !r.At.Before(from) && (to.IsZero() || r.At.Before(to))
		if r.T == "match" {
			if inPeriod && byID[r.Match] == nil {
				m := &match{game: game, rec: r, last: r.At}
				byID[r.Match] = m
				list = append(list, m)
			}
			return
		}
		if noted[r.T] && inPeriod {
			notes = append(notes, r)
		}
		m := byID[r.Match]
		if m == nil {
			return
		}
		switch r.T {
		case "block", "report":
			return
		case "seat":
			if r.Player != nil {
				m.seats = append(m.seats, *r.Player)
			}
		case "end":
			m.end = &r
		case "close":
			m.close = &r
			return
		case "feedback":
			m.feedback++
			return
		default:
			if i := slices.IndexFunc(m.own, func(k kind) bool { return k.t == r.T }); i >= 0 {
				m.own[i].n++
			} else {
				m.own = append(m.own, kind{r.T, 1})
			}
			if r.T == rounds {
				rd := round{seats: len(m.seats)}
				var te *json.UnmarshalTypeError
				if err := json.Unmarshal(b, &rd); err == nil || errors.As(err, &te) {
					m.played = append(m.played, rd)
				}
			}
		}
		if r.At.After(m.last) {
			m.last = r.At
		}
	})
	return list, notes, err
}

// detail is one match: its players, from its match and seat records (hand
// 0 and the hand of the change), and its lines as written, the first
// maxLines of them (cut when there are more).
type detail struct {
	Game    string   `json:"game"`
	ID      string   `json:"id"`
	Players []seated `json:"players"`
	Lines   []string `json:"lines"`
	Cut     bool     `json:"cut,omitempty"`
}

// maxLines caps a match's lines in its detail.
const maxLines = 10000

type seated struct {
	player
	Hand   int    `json:"hand"`
	Family string `json:"family,omitempty"` // of the device, deviceFamily
}

var matchID = regexp.MustCompile(`^[0-9a-f]{1,32}$`)

// matchDetail reads match id of game from every month of dir; nil when
// there is none.
func matchDetail(dir, game, id string) (*detail, error) {
	if !matchID.MatchString(id) {
		return nil, nil
	}
	needle := []byte(`"match":"` + id + `"`)
	d := &detail{Game: game, ID: id, Players: []seated{}}
	err := scan(dir, time.Time{}, time.Time{}, func(b []byte) {
		if !bytes.Contains(b, needle) {
			return
		}
		r, ok := read(b)
		if !ok || r.Match != id {
			return
		}
		if len(d.Lines) < maxLines {
			d.Lines = append(d.Lines, string(b))
		} else {
			d.Cut = true
		}
		switch r.T {
		case "match":
			for _, p := range r.Players {
				d.Players = append(d.Players, seated{p, 0, deviceFamily(p.Device)})
			}
		case "seat":
			if r.Player != nil {
				d.Players = append(d.Players, seated{*r.Player, r.Hand, deviceFamily(r.Player.Device)})
			}
		}
	})
	if err != nil || d.Lines == nil {
		return nil, err
	}
	return d, nil
}
