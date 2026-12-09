package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

// A game's ban file, bans.txt next to its log, as the admin reads and
// writes it (docs/admin.md#weren-and-opheffen). The game's server reads it
// (docs/server.md#the-ban-file): a device key (key: and 32 hex digits),
// an address or a range a line, # comments. The admin adds a key's line
// for a ban, with a comment that says how and when, and takes it out for
// a lift, leaving a comment that marks the lift, which it reads back; the
// owner may edit the file by hand as well. The admin writes no other file.

const bansName = "bans.txt"

// banLine is a line of the ban file that bans: a key or an address, and
// its comment.
type banLine struct {
	Key  string    `json:"key,omitempty"`
	Addr string    `json:"addr,omitempty"`
	Hand bool      `json:"hand"`        // not the rule's: from the page's Weren, or written by the owner
	At   time.Time `json:"at,omitzero"` // the time in its comment, if any
	Note string    `json:"note"`        // its comment
}

// lifted is a lift the file marks: of key, at, and what the line lifted
// said: whether it was a ban by hand, and its time.
type lifted struct {
	key   string
	at    time.Time
	hand  bool
	since time.Time
}

// banFile is a game's ban file: its lines as they are, and what they say.
type banFile struct {
	lines []string
	bans  []banLine
	lifts []lifted
}

// readBans reads dir's ban file; one that is not there bans nothing.
func readBans(dir string) (*banFile, error) {
	b, err := os.ReadFile(filepath.Join(dir, bansName))
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(b) == 0 {
		return parseBans(nil), nil
	}
	if err != nil {
		return nil, err
	}
	return parseBans(strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")), nil
}

func parseBans(lines []string) *banFile {
	f := &banFile{lines: lines}
	for _, line := range lines {
		content, note, _ := strings.Cut(line, "#")
		content, note = strings.TrimSpace(content), strings.TrimSpace(note)
		hand := !strings.HasPrefix(note, "automatisch")
		if k, ok := strings.CutPrefix(content, "key:"); ok && validKey(k) {
			f.bans = append(f.bans, banLine{Key: k, Hand: hand, At: noteTime(note), Note: note})
		} else if p, err := netip.ParsePrefix(content); err == nil {
			f.bans = append(f.bans, banLine{Addr: p.String(), Hand: true, At: noteTime(note), Note: note})
		} else if a, err := netip.ParseAddr(content); err == nil {
			f.bans = append(f.bans, banLine{Addr: a.String(), Hand: true, At: noteTime(note), Note: note})
		} else if l, ok := liftMark(content, note); ok {
			f.lifts = append(f.lifts, l)
		}
	}
	return f
}

// liftMark reads the comment of a lift, "opgeheven key:<hex> <time>: <the
// comment of the line lifted>", on a line with nothing else.
func liftMark(content, note string) (lifted, bool) {
	rest, ok := strings.CutPrefix(note, "opgeheven key:")
	if content != "" || !ok || len(rest) < keyLen+1 || !validKey(rest[:keyLen]) {
		return lifted{}, false
	}
	at, was, _ := strings.Cut(strings.TrimSpace(rest[keyLen:]), " ")
	t, err := time.Parse(time.RFC3339, strings.TrimSuffix(at, ":"))
	if err != nil {
		return lifted{}, false
	}
	was = strings.TrimSpace(was)
	return lifted{key: rest[:keyLen], at: t, hand: !strings.HasPrefix(was, "automatisch"), since: noteTime(was)}, true
}

// noteTime is the first RFC 3339 time among a comment's words, a colon
// after it allowed: "met de hand 2026-12-09T14:03:12Z: Kees".
func noteTime(note string) time.Time {
	for w := range strings.FieldsSeq(note) {
		if t, err := time.Parse(time.RFC3339, strings.TrimSuffix(w, ":")); err == nil {
			return t
		}
	}
	return time.Time{}
}

// keyLen is the length of a device key: 16 bytes in lowercase hex.
const keyLen = 32

// validKey reports whether k is a device key, as the server takes one.
func validKey(k string) bool {
	if len(k) != keyLen {
		return false
	}
	for i := range len(k) {
		if ch := k[i]; !('0' <= ch && ch <= '9' || 'a' <= ch && ch <= 'f') {
			return false
		}
	}
	return true
}

// banned is the line that bans key, nil when none does.
func (f *banFile) banned(key string) *banLine {
	for i := range f.bans {
		if f.bans[i].Key == key {
			return &f.bans[i]
		}
	}
	return nil
}

// liftedAfter reports whether a lift of key comes after t.
func (f *banFile) liftedAfter(key string, t time.Time) bool {
	for _, l := range f.lifts {
		if l.key == key && l.at.After(t) {
			return true
		}
	}
	return false
}

// add adds a line that bans key, with comment note, unless a line bans
// it already; it reports whether it did.
func (f *banFile) add(key, note string) bool {
	if f.banned(key) != nil {
		return false
	}
	*f = *parseBans(append(slices.Clip(f.lines), "key:"+key+"  # "+note))
	return true
}

// lift takes out every line that bans key and adds the comment that marks
// the lift at t, with the comment of the line taken out; it reports
// whether a line banned key.
func (f *banFile) lift(key string, t time.Time) bool {
	b := f.banned(key)
	if b == nil {
		return false
	}
	mark := "# opgeheven key:" + key + " " + stamp(t)
	if b.Note != "" {
		mark += ": " + b.Note
	}
	var keep []string
	for _, line := range f.lines {
		content, _, _ := strings.Cut(line, "#")
		if strings.TrimSpace(content) != "key:"+key {
			keep = append(keep, line)
		}
	}
	*f = *parseBans(append(keep, mark))
	return true
}

// save writes the file in dir at once: a new file beside it, renamed over
// it, so the server never reads half a file. Its error names no temporary
// file, so the same failure reads the same each time.
func (f *banFile) save(dir string) error {
	if err := f.write(dir); err != nil {
		var pe *fs.PathError
		var le *os.LinkError
		switch {
		case errors.As(err, &pe):
			err = pe.Err
		case errors.As(err, &le):
			err = le.Err
		}
		return fmt.Errorf("writing %s: %w", bansName, err)
	}
	return nil
}

// tempPrefix starts the name of save's new file.
const tempPrefix = ".bans-"

func (f *banFile) write(dir string) error {
	tmp, err := os.CreateTemp(dir, tempPrefix+"*")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(strings.Join(f.lines, "\n") + "\n")
	if err == nil {
		err = tmp.Chmod(0o644) // readable by the user who runs the pods, as the game log is
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, bansName))
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// sweep removes from dir the new files of saves that died before their
// rename: save's names, more than a minute old.
func sweep(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), tempPrefix) {
			continue
		}
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > time.Minute {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// stamp is a time as the ban file's comments give it: RFC 3339, UTC, in
// seconds.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// oneLine is a name for a comment of the ban file: on one line, at most
// 40 characters.
func oneLine(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	if s == "" {
		return "?"
	}
	return s
}
