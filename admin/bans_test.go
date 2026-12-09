package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// The ban rule, the ban file, the notifications and the Meldingen screen's
// answers, against reports written by each test. Every test here takes
// milliseconds.

// Device keys of the tests' people.
var (
	kAnna = strings.Repeat("a", 32)
	kBram = strings.Repeat("b", 32)
	kCor  = strings.Repeat("c", 32)
	kDirk = strings.Repeat("d", 32)
	kKees = strings.Repeat("e", 32)
	kLies = strings.Repeat("f", 32)
)

var keyNames = map[string]string{kAnna: "Anna", kBram: "Bram", kCor: "Cor", kDirk: "Dirk", kKees: "Kees", kLies: "Lies"}

// hours is a time n hours after 10 November 2026, 10:00 UTC.
func hours(n float64) time.Time {
	return time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC).Add(time.Duration(n * float64(time.Hour)))
}

// rep is a report record at hours(h) of the key of by of the key of, ""
// for a person without one.
func rep(h float64, by, of string) record {
	p := func(k string) *player {
		if n := keyNames[k]; n != "" {
			return &player{Name: n, Key: k}
		}
		return &player{Name: "Gast"}
	}
	return record{T: "report", At: hours(h), Room: "ABCD", Reason: "grof", By: p(by), Of: p(of)}
}

// file is a ban file of lines.
func file(lines ...string) *banFile { return parseBans(lines) }

// The rule: two different reporters ban a person, one reporter twice
// does not; the report of a reporter who helped ban someone in the last
// day waits and counts at a report of the same person after that day,
// whether it came before or after that ban, and a later report alone
// decides; a banned reporter does not count, nor do their open reports
// from before the ban, also after a lift; more than ten reports in a day
// ban the reporter, ten do not; a lift lets old reports go and new ones
// count; a key the file bans by hand is not added again, nor are the
// rule's own bans once they are in the file; a report of a person without
// a key cannot ban. 13 small cases; microseconds.
func TestRule(t *testing.T) {
	t.Run("two reporters", func(t *testing.T) {
		j := decide([]record{rep(0, kAnna, kKees), rep(1, kBram, kKees)}, file())
		if j.verdicts[0].Reporters != 1 || !slices.Equal(j.verdicts[1].Banned, []string{"Anna", "Bram"}) ||
			len(j.add) != 1 || j.add[0].Key != kKees || !j.add[0].At.Equal(hours(1)) || j.add[0].Flood {
			t.Errorf("%+v", j)
		}
		if want := "automatisch 2026-11-10T11:00:00Z: Kees, gemeld door Anna en Bram"; j.add[0].note() != want {
			t.Errorf("note %q", j.add[0].note())
		}
	})
	t.Run("one reporter twice", func(t *testing.T) {
		j := decide([]record{rep(0, kAnna, kKees), rep(1, kAnna, kKees)}, file())
		if len(j.add) != 0 || !j.verdicts[1].Counts || j.verdicts[1].Reporters != 1 || len(j.open[kKees]) != 1 {
			t.Errorf("%+v", j)
		}
	})
	t.Run("a waiting report counts at a later one", func(t *testing.T) {
		j := decide([]record{rep(0, kAnna, kKees), rep(1, kBram, kKees), // Kees banned at 1: Anna and Bram wait till 25
			rep(2, kAnna, kLies), rep(3, kCor, kLies), // Anna's waits, Cor's alone does not ban
			rep(25, kAnna, kDirk), rep(25.5, kCor, kDirk), // a day later Anna counts, and with Cor bans Dirk
		}, file())
		if v := j.verdicts[2]; !v.Counts || v.Why != "" || v.Reporters != 1 || v.Waiting != 1 {
			t.Errorf("Anna's within the day: %+v", v)
		}
		if v := j.verdicts[3]; !v.Counts || v.Reporters != 2 || v.Waiting != 1 || v.Banned != nil {
			t.Errorf("Cor's with Anna's waiting: %+v", v)
		}
		if v := j.verdicts[4]; !v.Counts || v.Waiting != 0 {
			t.Errorf("Anna's a day later: %+v", v)
		}
		// No report of Lies came after Anna's day: still open, Anna's
		// waiting until 25 and Dirk's ban, Cor's until 49.5.
		if keys := addedKeys(j); !slices.Equal(keys, []string{kKees, kDirk}) ||
			!slices.EqualFunc(j.open[kLies], []time.Time{hours(49.5), hours(49.5)}, time.Time.Equal) {
			t.Errorf("added %q, Lies open %v", keys, j.open[kLies])
		}
	})
	t.Run("a waiting report, before or after the ban", func(t *testing.T) {
		// Anna's report of Lies comes after Bram's ban of Kees, or before:
		// either way it waits, and with Cor's a day later bans Lies.
		for _, reps := range [][]record{
			{rep(0, kAnna, kKees), rep(1, kBram, kKees), rep(2, kAnna, kLies), rep(30, kCor, kLies)},
			{rep(0, kAnna, kKees), rep(0, kAnna, kLies), rep(1, kBram, kKees), rep(30, kCor, kLies)},
		} {
			j := decide(reps, file())
			if keys := addedKeys(j); !slices.Equal(keys, []string{kKees, kLies}) || !j.add[1].At.Equal(hours(30)) ||
				!slices.Equal(j.add[1].By, []string{"Anna", "Cor"}) {
				t.Errorf("added %+v", j.add)
			}
			if j = decide(reps[:3], file()); len(j.add) != 1 || !slices.EqualFunc(j.open[kLies], []time.Time{hours(25)}, time.Time.Equal) {
				t.Errorf("before Cor's: %+v", j)
			}
		}
	})
	t.Run("a reporter banned after reporting", func(t *testing.T) {
		// Anna reports Kees, then is banned: by hand, for too many reports,
		// or by hand and lifted. Bram's report of Kees makes one reporter.
		flood := []record{rep(0, kAnna, kKees)}
		for n := range 10 {
			flood = append(flood, rep(0.5+float64(n)/100, kAnna, ""))
		}
		for _, c := range []struct {
			reps []record
			f    *banFile
		}{
			{[]record{rep(0, kAnna, kKees), rep(2, kBram, kKees)}, file("key:" + kAnna + "  # met de hand 2026-11-10T11:00:00Z: Anna")},
			{append(flood, rep(2, kBram, kKees)), file()},
			{[]record{rep(0, kAnna, kKees), rep(2, kBram, kKees)},
				file("# opgeheven key:" + kAnna + " 2026-11-10T11:30:00Z: met de hand 2026-11-10T11:00:00Z: Anna")},
		} {
			j := decide(c.reps, c.f)
			v := j.verdicts[len(c.reps)-1]
			if !v.Counts || v.Reporters != 1 || v.Banned != nil || slices.Contains(addedKeys(j), kKees) || len(j.open[kKees]) != 1 {
				t.Errorf("%+v", j)
			}
		}
	})
	t.Run("a banned reporter", func(t *testing.T) {
		j := decide([]record{rep(1, kAnna, kKees), rep(2, kBram, kKees), // Anna is banned by hand at 0.5
			rep(3, kCor, kDirk), rep(4, kBram, kDirk), // Dirk banned
			rep(5, kDirk, kLies), rep(6, kKees, kLies), // Dirk's does not count
		}, file("key:"+kAnna+"  # met de hand 2026-11-10T10:30:00Z: Anna"))
		if v := j.verdicts[0]; v.Why != "banned" || v.Counts {
			t.Errorf("Anna's: %+v", v)
		}
		if v := j.verdicts[4]; v.Why != "banned" {
			t.Errorf("Dirk's: %+v", v)
		}
		if keys := addedKeys(j); !slices.Equal(keys, []string{kDirk}) {
			t.Errorf("added %q", keys)
		}
	})
	t.Run("eleven reports in a day", func(t *testing.T) {
		var reps []record
		for n := range 11 {
			reps = append(reps, rep(2*float64(n), kAnna, "")) // ten within 18 hours, the eleventh at 20
		}
		j := decide(reps, file())
		if !j.verdicts[10].Flood || len(j.add) != 1 || j.add[0].Key != kAnna || !j.add[0].Flood || j.verdicts[10].Why != "nokey" {
			t.Errorf("%+v", j)
		}
		if want := "automatisch 2026-11-11T06:00:00Z: Anna, meer dan 10 meldingen op een dag"; j.add[0].note() != want {
			t.Errorf("note %q", j.add[0].note())
		}
		if j := decide(reps[:10], file()); len(j.add) != 0 {
			t.Errorf("ten: %+v", j.add)
		}
		reps[10].At = hours(24) // a day after the first: ten in the day again
		if j := decide(reps, file()); len(j.add) != 0 {
			t.Errorf("ten a day: %+v", j.add)
		}
	})
	t.Run("a lift", func(t *testing.T) {
		reps := []record{rep(0, kAnna, kKees), rep(1, kBram, kKees), rep(4, kCor, kKees), rep(5, kDirk, kKees)}
		lift := "# opgeheven key:" + kKees + " 2026-11-10T13:00:00Z: automatisch 2026-11-10T11:00:00Z: Kees, gemeld door Anna en Bram"
		j := decide(reps[:2], file(lift))
		if len(j.add) != 0 {
			t.Errorf("lifted, added again: %+v", j.add)
		}
		j = decide(reps[:3], file(lift))
		if len(j.add) != 0 || j.verdicts[2].Reporters != 1 {
			t.Errorf("one after the lift: %+v", j)
		}
		j = decide(reps, file(lift))
		if len(j.add) != 1 || !j.add[0].At.Equal(hours(5)) || !slices.Equal(j.add[0].By, []string{"Cor", "Dirk"}) {
			t.Errorf("two after the lift: %+v", j.add)
		}
	})
	t.Run("a ban by hand, lifted", func(t *testing.T) {
		// Kees banned by hand from 9:00 to 12:00: the reports in between do
		// not count and charge nobody, so Anna's next counts.
		lift := "# opgeheven key:" + kKees + " 2026-11-10T12:00:00Z: met de hand 2026-11-10T09:00:00Z: Kees"
		j := decide([]record{rep(0, kAnna, kKees), rep(1, kBram, kKees), rep(3, kAnna, kLies)}, file(lift))
		if j.verdicts[0].Why != "already" || j.verdicts[1].Why != "already" || !j.verdicts[2].Counts || len(j.add) != 0 {
			t.Errorf("%+v", j)
		}
	})
	t.Run("banned by hand", func(t *testing.T) {
		j := decide([]record{rep(0, kAnna, kKees), rep(1, kBram, kKees)}, file("key:"+kKees+"  # Kees, met de hand"))
		if len(j.add) != 0 || j.verdicts[1].Why != "already" {
			t.Errorf("%+v", j)
		}
	})
	t.Run("the same after a restart", func(t *testing.T) {
		reps := []record{rep(0, kAnna, kKees), rep(1, kBram, kKees), rep(2, kAnna, kLies), rep(3, kCor, kLies)}
		for n := range 11 {
			reps = append(reps, rep(4+float64(n)/10, kDirk, kCor))
		}
		f := file()
		j := decide(reps, f)
		for _, b := range j.add {
			f.add(b.Key, b.note())
		}
		again := decide(reps, parseBans(f.lines))
		if len(j.add) != 2 || len(again.add) != 0 || !reflect.DeepEqual(j.verdicts, again.verdicts) {
			t.Errorf("first %+v, again %+v", j, again)
		}
	})
	t.Run("no key", func(t *testing.T) {
		j := decide([]record{rep(0, kAnna, ""), rep(1, kBram, ""), rep(2, "", kKees), rep(3, kKees, kKees)}, file())
		if j.verdicts[0].Why != "nokey" || j.verdicts[1].Why != "nokey" || j.verdicts[2].Why != "anon" || j.verdicts[3].Why != "self" ||
			len(j.add) != 0 {
			t.Errorf("%+v", j)
		}
	})
}

// A notice's count of an open report's reporters, with those who wait
// apart: in words, and of Cor's report while Anna's waits. Microseconds.
func TestMelders(t *testing.T) {
	for _, c := range []struct {
		n, waiting int
		want       string
	}{
		{1, 0, "één melder"}, {2, 0, "2 melders"},
		{1, 1, "één melder, die de afgelopen 24 uur al iemand liet weren"},
		{2, 1, "2 melders, van wie 1 de afgelopen 24 uur al iemand liet weren"},
		{3, 2, "3 melders, van wie 2 de afgelopen 24 uur al iemand lieten weren"},
		{2, 2, "2 melders, die de afgelopen 24 uur al iemand lieten weren"},
	} {
		if got := melders(c.n, c.waiting); got != c.want {
			t.Errorf("%d, %d: %q", c.n, c.waiting, got)
		}
	}
	reps := []record{rep(0, kAnna, kKees), rep(1, kBram, kKees), rep(2, kAnna, kLies), rep(3, kCor, kLies)}
	j := decide(reps, file())
	if got, want := outcome(reps[3], j.verdicts[3]), "Nog niet geweerd: 2 melders, van wie 1 de afgelopen 24 uur al iemand liet weren."; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func addedKeys(j judgement) []string {
	var keys []string
	for _, b := range j.add {
		keys = append(keys, b.Key)
	}
	return keys
}

// The ban file: a ban's line added, a key banned once only; a lift takes
// the key's line out, keeps every other line in its place and adds its
// mark, which reads back with its time and what was lifted; save replaces
// the file at once (a reader of the old file still reads it whole) and
// leaves nothing beside it. Milliseconds.
func TestBanFile(t *testing.T) {
	dir := t.TempDir()
	f, err := readBans(dir)
	if err != nil || len(f.lines) != 0 {
		t.Fatalf("no file: %+v %v", f, err)
	}
	head := []string{"# de eerste regel", "", "203.0.113.0/24  # een netwerk", "key:" + kAnna + "  # Anna, met de hand", "2001:db8::7"}
	f = parseBans(head)
	if !f.add(kKees, "automatisch 2026-11-10T11:00:00Z: Kees, gemeld door Anna en Bram") || f.add(kKees, "nog eens") || f.add(kAnna, "nog eens") {
		t.Fatal("add")
	}
	if err := f.save(dir); err != nil {
		t.Fatal(err)
	}
	old, err := os.Open(filepath.Join(dir, bansName))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if f, err = readBans(dir); err != nil {
		t.Fatal(err)
	}
	if b := f.banned(kKees); b == nil || b.Hand || !b.At.Equal(hours(1)) || f.banned(kAnna) == nil || !f.banned(kAnna).Hand ||
		len(f.bans) != 4 || f.bans[0].Addr != "203.0.113.0/24" || f.bans[2].Addr != "2001:db8::7" {
		t.Errorf("read back: %+v", f.bans)
	}
	if !f.lift(kKees, hours(3)) || f.lift(kKees, hours(4)) {
		t.Fatal("lift")
	}
	if err := f.save(dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, bansName))
	want := strings.Join(head, "\n") + "\n# opgeheven key:" + kKees +
		" 2026-11-10T13:00:00Z: automatisch 2026-11-10T11:00:00Z: Kees, gemeld door Anna en Bram\n"
	if string(b) != want {
		t.Errorf("after the lift:\n%s\nwant\n%s", b, want)
	}
	if f, _ = readBans(dir); len(f.lifts) != 1 || f.lifts[0].key != kKees || !f.lifts[0].at.Equal(hours(3)) || f.lifts[0].hand ||
		!f.liftedAfter(kKees, hours(2)) || f.liftedAfter(kKees, hours(3)) || f.banned(kKees) != nil {
		t.Errorf("lifts: %+v", f.lifts)
	}
	first, _ := io.ReadAll(old)
	if !strings.Contains(string(first), "key:"+kKees) || strings.Contains(string(first), "opgeheven") {
		t.Errorf("the old file changed under its reader: %s", first)
	}
	entries, _ := os.ReadDir(dir)
	if fi, _ := os.Stat(filepath.Join(dir, bansName)); len(entries) != 1 || fi.Mode().Perm() != 0o644 {
		t.Errorf("beside it: %v, mode %v", entries, fi.Mode())
	}
}

// A save that fails says so the same each time, without its temporary
// file's name, and leaves nothing beside; sweep removes a temporary file
// of save's that is more than a minute old, and no newer one nor another
// file. Milliseconds.
func TestBanFileLeftovers(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, bansName, "vol"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := file("key:" + kAnna)
	e1, e2 := f.save(dir), f.save(dir)
	if e1 == nil || e2 == nil || e1.Error() != e2.Error() || strings.Contains(e1.Error(), tempPrefix) {
		t.Errorf("errors %v and %v", e1, e2)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("beside it: %v", entries)
	}
	old := time.Now().Add(-2 * time.Minute)
	for _, name := range []string{tempPrefix + "oud", tempPrefix + "nieuw", "games-oud.jsonl"} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte("x"), 0o644)
		if name != tempPrefix+"nieuw" {
			os.Chtimes(p, old, old)
		}
	}
	sweep(dir)
	var names []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{tempPrefix + "nieuw", bansName, "games-oud.jsonl"}; !slices.Equal(names, want) {
		t.Errorf("after the sweep %v, want %v", names, want)
	}
}

// ntfy: no ntfy-url, no notifier; an address that is no https one (http
// included), or a token with a space inside, refused without what the
// file holds in the error; both files trimmed, the token optional; a
// notice goes as a POST to the topic with the token as a bearer token,
// its title and tags and its text as the body, and no Click; a refusal of
// the server is an error. A local HTTPS server; milliseconds.
func TestNtfy(t *testing.T) {
	dir := t.TempDir()
	if n, err := loadNtfy(dir, nil); n != nil || err != nil {
		t.Errorf("no settings: %v %v", n, err)
	}
	set := func(u, tok string) (*ntfy, error) {
		os.WriteFile(filepath.Join(dir, "ntfy-url"), []byte(u), 0o600)
		os.Remove(filepath.Join(dir, "ntfy-token"))
		if tok != "" {
			os.WriteFile(filepath.Join(dir, "ntfy-token"), []byte(tok), 0o600)
		}
		return loadNtfy(dir, nil)
	}
	for _, bad := range [][2]string{{"geheim-onderwerp", ""}, {"ftp://ntfy.example/geheim", ""}, {"http://ntfy.example/geheim", ""},
		{"http://ntfy.example/geheim", "tk_proef"}, {"https://ntfy.example/t", "tk_ge heim"}} {
		if _, err := set(bad[0], bad[1]); err == nil || strings.Contains(err.Error(), "geheim") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if n, err := set("https://ntfy.example/t\n", ""); err != nil || n.url != "https://ntfy.example/t" || n.token != "" {
		t.Errorf("without a token: %+v %v", n, err)
	}
	type got struct {
		method, path, auth, title, tags, click, ctype, body string
	}
	reqs := make(chan got, 2)
	status := http.StatusOK
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		reqs <- got{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Title"), r.Header.Get("Tags"),
			r.Header.Get("Click"), r.Header.Get("Content-Type"), string(b)}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	n, err := set(" "+srv.URL+"/jannie-meldingen\n", "tk_proef\n")
	if err != nil {
		t.Fatal(err)
	}
	n.client = srv.Client() // trusts the server's certificate
	m := notice{title: "Melding bij Klaverjas", body: "Bram meldde Kees: grof of beledigend.\nNog niet geweerd: één melder.", tags: "warning"}
	if err := n.send(m); err != nil {
		t.Fatal(err)
	}
	if g := <-reqs; g != (got{"POST", "/jannie-meldingen", "Bearer tk_proef", m.title, "warning", "",
		"text/plain; charset=utf-8", m.body}) {
		t.Errorf("%+v", g)
	}
	status = http.StatusForbidden
	if err := n.send(m); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("refused: %v", err)
	}
}

// appendLog adds lines to root's game proef's November file.
func appendLog(t *testing.T, root, lines string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(root, "proef", "games-2026-11.jsonl"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(lines); err != nil {
		t.Fatal(err)
	}
}

// line is a report as the server writes it.
func line(r record) string {
	return rec("report", r.Match, r.At.Format(time.RFC3339Nano), "room", r.Room, "reason", r.Reason, "text", "scheldt", "by", r.By, "of", r.Of,
		"lines", []chatLine{})
}

// The watch: the reports in the log at the first look are not told, and
// count for the rule; a report added later is told once, with what the
// rule made of it, and its ban goes into the ban file; a line still being
// written waits for its end; eleven reports in a day are told, and so is
// the reporter's ban; an admin started again over the same log tells
// nothing and adds nothing, and writes again, telling nobody, a ban of
// the rule whose line went. Milliseconds.
func TestWatch(t *testing.T) {
	root := logs(t, map[string]string{"proef/games-2026-11.jsonl": line(rep(0, kAnna, kKees))})
	a := newTestApp(t, root)
	var told []notice
	a.notify = func(n notice) { told = append(told, n) }
	a.lookAll()
	if len(told) != 0 {
		t.Errorf("told of the log's reports: %+v", told)
	}
	ban := line(rep(1, kBram, kKees))
	appendLog(t, root, ban[:40])
	a.lookAll()
	appendLog(t, root, ban[40:])
	a.lookAll()
	a.lookAll()
	if len(told) != 1 || told[0] != (notice{title: "Geweerd bij Proef", tags: "no_entry",
		body: "Bram meldde Kees: grof of beledigend.\n“scheldt”\nKees is geweerd, gemeld door Anna en Bram."}) {
		t.Errorf("told %+v", told)
	}
	b, _ := os.ReadFile(filepath.Join(root, "proef", bansName))
	if want := "key:" + kKees + "  # automatisch 2026-11-10T11:00:00Z: Kees, gemeld door Anna en Bram\n"; string(b) != want {
		t.Errorf("bans.txt %q", b)
	}
	told = nil
	var many strings.Builder
	for n := range 11 {
		many.WriteString(line(rep(3+float64(n)/10, kCor, "")))
	}
	appendLog(t, root, many.String())
	a.lookAll()
	if len(told) != 12 || told[0].body != "Cor meldde Gast: grof of beledigend.\n“scheldt”\nNiet te weren: Gast heeft geen sleutel (een oude app)." ||
		told[11] != (notice{title: "Geweerd bij Proef", tags: "no_entry", body: "Cor is geweerd: meer dan 10 meldingen op een dag."}) {
		t.Errorf("told %d: %+v", len(told), told)
	}
	before, _ := os.ReadFile(filepath.Join(root, "proef", bansName))
	again := newTestApp(t, root)
	again.notify = func(n notice) { t.Errorf("told after a restart: %+v", n) }
	again.lookAll()
	if after, _ := os.ReadFile(filepath.Join(root, "proef", bansName)); string(after) != string(before) || !strings.Contains(string(after), "key:"+kCor) {
		t.Errorf("bans.txt after a restart:\n%s\nbefore\n%s", after, before)
	}
	// A line of the rule's taken out by hand comes back, told to nobody.
	os.WriteFile(filepath.Join(root, "proef", bansName), []byte(strings.Replace(string(before), "key:"+kKees, "# weg", 1)), 0o644)
	again.lookAll()
	if after, _ := os.ReadFile(filepath.Join(root, "proef", bansName)); !strings.Contains(string(after), "\nkey:"+kKees+"  # automatisch") {
		t.Errorf("bans.txt after a line went:\n%s", after)
	}
}

// The watch tells each report once: after a first look that cannot read
// the ban file, the look that succeeds tells of the report that came after
// the first look and of none from before; a report added while a look
// fails, or with the server's prune, which makes the log read again from
// the start, is told once, at the next look that succeeds. Milliseconds.
func TestWatchKnown(t *testing.T) {
	root := logs(t, map[string]string{
		"proef/games-2026-10.jsonl": line(rep(-20*24, kAnna, kKees)),
		"proef/games-2026-11.jsonl": line(rep(0, kBram, kLies)),
	})
	a := newTestApp(t, root)
	var told []string
	a.notify = func(n notice) { told = append(told, n.body) }
	bans := filepath.Join(root, "proef", bansName)
	unreadable := func() {
		if err := os.Mkdir(bans, 0o755); err != nil {
			t.Fatal(err)
		}
		a.lookAll()
		os.Remove(bans)
	}
	unreadable()
	appendLog(t, root, line(rep(19*24+5, kCor, kBram))) // 29 November 15:00, after the first look (a.now)
	a.lookAll()
	if len(told) != 1 || !strings.HasPrefix(told[0], "Cor meldde Bram") {
		t.Errorf("after a first look that failed: %q", told)
	}
	told = nil
	appendLog(t, root, line(rep(1, kCor, kDirk)))
	unreadable()
	a.lookAll()
	a.lookAll()
	if len(told) != 1 || !strings.HasPrefix(told[0], "Cor meldde Dirk") {
		t.Errorf("after a look that failed: %q", told)
	}
	told = nil
	appendLog(t, root, line(rep(2, kDirk, kAnna)))
	os.Remove(filepath.Join(root, "proef", "games-2026-10.jsonl"))
	a.lookAll()
	a.lookAll()
	if len(told) != 1 || !strings.HasPrefix(told[0], "Dirk meldde Anna") {
		t.Errorf("after the prune: %q", told)
	}
}

// Weren and Opheffen: both need the token and the page's own origin; a
// ban by hand of a key a report names adds its line with the name and
// the time, once (409 again); a lift takes it out and marks it; the
// screen then shows the report's person banned by hand, then lifted. An
// unknown key, game or body is refused. Milliseconds.
func TestBanAndLift(t *testing.T) {
	root := logs(t, map[string]string{"proef/games-2026-11.jsonl": line(rep(0, kAnna, kKees))})
	h := testApp(t, root)
	body := `{"game":"proef","key":"` + kKees + `"}`
	if w := do(h, "POST", "/api/ban", "", body); w.Code != http.StatusUnauthorized {
		t.Errorf("without the token: %d", w.Code)
	}
	if w := do(h, "POST", "/api/ban", token, body, "Sec-Fetch-Site", "cross-site"); w.Code != http.StatusForbidden {
		t.Errorf("cross-site: %d", w.Code)
	}
	if w := do(h, "POST", "/api/lift", token, body, "Sec-Fetch-Site", "cross-site"); w.Code != http.StatusForbidden {
		t.Errorf("cross-site lift: %d", w.Code)
	}
	if _, err := os.Stat(filepath.Join(root, "proef", bansName)); err == nil {
		t.Fatal("a refused ban wrote the file")
	}
	for _, c := range []struct {
		path, body string
		code       int
	}{
		{"/api/ban", body, 200}, {"/api/ban", body, http.StatusConflict},
		{"/api/ban", `{"game":"proef","key":"` + kLies + `"}`, http.StatusNotFound},
		{"/api/ban", `{"game":"elders","key":"` + kKees + `"}`, http.StatusNotFound},
		{"/api/ban", `{"game":"proef","key":"KEES"}`, http.StatusBadRequest},
		{"/api/lift", `{"game":"proef","key":"` + kLies + `"}`, http.StatusNotFound},
	} {
		if w := do(h, "POST", c.path, token, c.body); w.Code != c.code {
			t.Errorf("%s %s: %d %s", c.path, c.body, w.Code, w.Body)
		}
	}
	b, _ := os.ReadFile(filepath.Join(root, "proef", bansName))
	if want := "key:" + kKees + "  # met de hand 2026-11-29T14:10:00Z: Kees\n"; string(b) != want {
		t.Errorf("after the ban: %q", b)
	}
	var out struct {
		Reports []reportRow
		Games   []gameBans
	}
	getJSON(t, h, "/api/reports", &out)
	if len(out.Reports) != 1 || out.Reports[0].Status != "hand" || out.Reports[0].Of != (who{"Kees", kKees}) ||
		len(out.Games) != 1 || len(out.Games[0].Bans) != 1 || !out.Games[0].Bans[0].Hand {
		t.Errorf("after the ban: %+v", out)
	}
	if w := do(h, "POST", "/api/lift", token, body); w.Code != 200 {
		t.Errorf("lift: %d %s", w.Code, w.Body)
	}
	b, _ = os.ReadFile(filepath.Join(root, "proef", bansName))
	if want := "# opgeheven key:" + kKees + " 2026-11-29T14:10:00Z: met de hand 2026-11-29T14:10:00Z: Kees\n"; string(b) != want {
		t.Errorf("after the lift: %q", b)
	}
	getJSON(t, h, "/api/reports", &out)
	if out.Reports[0].Status != "lifted" || len(out.Games[0].Bans) != 0 {
		t.Errorf("after the lift: %+v", out)
	}
	if w := do(h, "POST", "/api/lift", token, body); w.Code != http.StatusNotFound {
		t.Errorf("lift again: %d", w.Code)
	}
}

// copyTestdata is a copy of admin/testdata, for a test that may write a
// ban file.
func copyTestdata(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "testdata")
	if err := os.CopyFS(root, os.DirFS("testdata")); err != nil {
		t.Fatal(err)
	}
	return root
}

// admin/testdata's ban files hold every ban the rule makes of its
// reports, so `make admin-dev` writes nothing; its reports show every
// status. Milliseconds.
func TestTestdataBans(t *testing.T) {
	root := copyTestdata(t)
	h := testApp(t, root)
	var out struct {
		Reports []reportRow
		Games   []gameBans
	}
	getJSON(t, h, "/api/reports", &out)
	seen := map[string]bool{}
	for _, r := range out.Reports {
		seen[r.Status] = true
	}
	if !seen["auto"] || !seen["lifted"] || !seen["open"] || !seen["nokey"] {
		t.Errorf("statuses %v", seen)
	}
	for _, g := range []string{"klaverjas", "toepen", "hartenjagen"} {
		was, _ := os.ReadFile(filepath.Join("testdata", g, bansName))
		now, _ := os.ReadFile(filepath.Join(root, g, bansName))
		if string(was) != string(now) {
			t.Errorf("%s's ban file changed:\n%s", g, now)
		}
	}
	if b, _ := json.Marshal(out.Games); !strings.Contains(string(b), `"addr":"203.0.113.0/24"`) {
		t.Errorf("games %s", b)
	}
}
