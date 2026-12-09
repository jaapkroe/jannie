package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// The watch over the reports (docs/admin.md#meldingen): every few seconds
// the admin reads what each game's log gained since its last look, applies
// the ban rule (rule.go) to all of the game's reports, adds the bans it
// holds to the game's ban file (bans.go) and tells the owner of each new
// report, and of each reporter it banned (ntfy.go). The first look at a
// game that succeeds tells only of the reports that came after the
// admin's first look: those from before count for the rule only. After
// that a report is told once, known by its identity, so a look that
// fails, or a log read again from the start, neither tells one twice nor
// skips one. The Meldingen screen and its Weren and Opheffen look first,
// so they show what the rule holds now.

// watch is what the admin keeps of the reports: per game, its reports and
// how far it read each month file, and the reports it knows. mu
// serializes the looks, so the ban files are written one change at a
// time.
type watch struct {
	mu      sync.Mutex
	games   map[string]*watched
	known   map[string]map[reportID]bool // per game, the reports of its last look that succeeded
	failed  map[string]string            // per game, the error last logged
	started time.Time                    // the first look's time
}

// reportID tells a report from the others: its time, table and people.
type reportID struct {
	at     int64
	room   string
	by, of who
}

func idOf(r record) reportID {
	return reportID{r.At.UnixNano(), r.Room, whoOf(r.By), whoOf(r.Of)}
}

type watched struct {
	read    map[string]int64 // per month "2006-01", the bytes of its file read
	reports []record         // in the order of the log
}

// errGone says that a month file shrank or went (the server's prune):
// the game is read again from the start.
var errGone = errors.New("a month file shrank or went")

// update reads the report records that dir's month files gained since
// the last call: whole lines only, so a line the server is writing waits
// for the next.
func (w *watched) update(dir string) error {
	files, err := months(dir)
	if err != nil {
		return err
	}
	for m := range w.read {
		if !slices.Contains(files, m) {
			return errGone
		}
	}
	for _, m := range files {
		f, err := os.Open(filepath.Join(dir, "games-"+m+".jsonl"))
		if err != nil {
			return err
		}
		data, err := readFrom(f, w.read[m])
		f.Close()
		if err != nil {
			return err
		}
		end := bytes.LastIndexByte(data, '\n')
		for line := range bytes.SplitSeq(data[:end+1], []byte("\n")) {
			if r, ok := head(line); len(line) > maxLine || ok && r.T != "report" {
				continue
			}
			if r, ok := read(line); ok && r.T == "report" {
				w.reports = append(w.reports, r)
			}
		}
		w.read[m] += int64(end + 1)
	}
	return nil
}

// readFrom reads f from offset on; errGone when f is shorter.
func readFrom(f *os.File, offset int64) ([]byte, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if fi.Size() < offset {
		return nil, errGone
	}
	if fi.Size() == offset {
		return nil, nil
	}
	return io.ReadAll(io.NewSectionReader(f, offset, fi.Size()-offset))
}

// look brings game's reports up to date, applies the rule, adds the bans
// it holds to the ban file and tells of each report it did not know, and
// of the reporter it banned, if it did; the first look that succeeds
// knows those from before the admin's first look. A log or ban file that cannot be read is an error with
// nothing else, and the next look reads the log from the start; a ban file
// that cannot be written is errUnwritable with the rest, and the next look
// writes the bans again. a.watch.mu must be held.
func (a *app) look(game string) (*watched, *banFile, judgement, error) {
	if a.watch.games == nil {
		a.watch.games, a.watch.known, a.watch.started = map[string]*watched{}, map[string]map[reportID]bool{}, a.now()
	}
	dir := a.dir(game)
	sweep(dir)
	w := a.watch.games[game]
	delete(a.watch.games, game) // until the look succeeds
	if w == nil {
		w = &watched{read: map[string]int64{}}
	}
	err := w.update(dir)
	if errors.Is(err, errGone) {
		a.log.Info("reports: a month file shrank or went, read again", "game", game)
		w = &watched{read: map[string]int64{}}
		err = w.update(dir)
	}
	if err != nil {
		return nil, nil, judgement{}, err
	}
	f, err := readBans(dir)
	if err != nil {
		return nil, nil, judgement{}, err
	}
	a.watch.games[game] = w
	j := decide(w.reports, f)
	if len(j.add) > 0 {
		for _, b := range j.add {
			f.add(b.Key, b.note())
		}
		if err = f.save(dir); err != nil {
			err = fmt.Errorf("%w: %w", errUnwritable, err)
		} else {
			a.log.Info("bans added", "game", game, "bans", len(j.add))
		}
	}
	known, now := a.watch.known[game], make(map[reportID]bool, len(w.reports))
	for i, r := range w.reports {
		id := idOf(r)
		now[id] = true
		if a.notify != nil && !known[id] && (known != nil || !r.At.Before(a.watch.started)) {
			a.notify(reportNotice(game, r, j.verdicts[i]))
			if j.verdicts[i].Flood {
				a.notify(floodNotice(game, r.By))
			}
		}
	}
	a.watch.known[game] = now
	return w, f, j, err
}

// errUnwritable says that a ban file could not be written.
var errUnwritable = errors.New("the ban file cannot be written")

// watchLoop looks at every game every interval, from now on; a game that
// cannot be looked at is said in the log once, until its error changes.
func (a *app) watchLoop(every time.Duration) {
	for {
		a.lookAll()
		time.Sleep(every)
	}
}

func (a *app) lookAll() {
	games, err := gameDirs(a.root)
	a.watch.mu.Lock()
	defer a.watch.mu.Unlock()
	if err != nil {
		a.watchFailed("", err)
		return
	}
	for _, g := range games {
		_, _, _, err := a.look(g)
		a.watchFailed(g, err)
	}
}

// watchFailed logs err of game ("" for the games' directory) when it is
// new; nil clears it.
func (a *app) watchFailed(game string, err error) {
	if a.watch.failed == nil {
		a.watch.failed = map[string]string{}
	}
	why := ""
	if err != nil {
		why = err.Error()
	}
	if why != "" && why != a.watch.failed[game] {
		a.log.Warn("reports: cannot watch a game's log", "game", game, "err", why)
	}
	a.watch.failed[game] = why
}

// The Meldingen screen's answers.

// reportRow is a report as the screen lists it: the record's fields, and
// its status now: "auto" or "hand" (the person reported is banned by the
// rule or by hand), "lifted" (a ban of them was lifted after it), "nokey"
// (they have no key), else "open", with the reporters of the person's
// open reports and those of them who wait now (judgement.open); and why it
// did not count, if it did not.
type reportRow struct {
	Game      string     `json:"game"`
	At        time.Time  `json:"at"`
	Match     string     `json:"match"`
	Room      string     `json:"room"`
	Reason    string     `json:"reason"`
	Text      string     `json:"text"`
	Left      bool       `json:"left,omitempty"`
	By        who        `json:"by"`
	Of        who        `json:"of"`
	Lines     []chatLine `json:"lines"`
	Status    string     `json:"status"`
	Reporters int        `json:"reporters,omitempty"`
	Waiting   int        `json:"waiting,omitempty"`
	Why       string     `json:"why,omitempty"`
}

// who is a person of a report: name and device key.
type who struct {
	Name string `json:"name"`
	Key  string `json:"key,omitempty"`
}

func whoOf(p *player) who {
	if p == nil {
		return who{}
	}
	return who{Name: p.Name, Key: keyOf(p)}
}

// gameBans is a game's ban file as the screen shows it, and a sentence
// when its log cannot be read (no bans then) or the file not written.
type gameBans struct {
	Game  string    `json:"game"`
	Bans  []banLine `json:"bans"`
	Error string    `json:"error,omitempty"`
}

// serveReports answers the Meldingen screen: every report of f's games,
// newest first, the newest maxNotes of them, and each game's bans.
func (a *app) serveReports(w http.ResponseWriter, r *http.Request) {
	f, _ := query(r) // handler refused a bad one
	games, ok := a.games(w, f)
	if !ok {
		return
	}
	rows, files, now := []reportRow{}, []gameBans{}, a.now()
	a.watch.mu.Lock()
	defer a.watch.mu.Unlock()
	for _, g := range games {
		wd, bf, j, err := a.look(g)
		if wd == nil {
			files = append(files, gameBans{Game: g, Bans: []banLine{}, Error: a.unreadableLine(g, err)})
			continue
		}
		gb := gameBans{Game: g, Bans: append([]banLine{}, bf.bans...)}
		if err != nil {
			gb.Error = unwritableLine(g)
		}
		files = append(files, gb)
		for i, rec := range wd.reports {
			row := reportRow{Game: g, At: rec.At, Match: rec.Match, Room: rec.Room, Reason: rec.Reason, Text: rec.Text,
				Left: rec.Left, By: whoOf(rec.By), Of: whoOf(rec.Of), Lines: rec.Lines, Why: whyNot(rec, j.verdicts[i])}
			switch b := bf.banned(row.Of.Key); {
			case row.Of.Key == "":
				row.Status = "nokey"
			case b != nil && b.Hand:
				row.Status = "hand"
			case b != nil:
				row.Status = "auto"
			case bf.liftedAfter(row.Of.Key, rec.At):
				row.Status = "lifted"
			default:
				row.Status, row.Reporters = "open", len(j.open[row.Of.Key])
				for _, until := range j.open[row.Of.Key] {
					if now.Before(until) {
						row.Waiting++
					}
				}
			}
			rows = append(rows, row)
		}
	}
	slices.SortStableFunc(rows, func(x, y reportRow) int { return y.At.Compare(x.At) })
	writeJSON(w, map[string]any{"reports": rows[:min(maxNotes, len(rows))], "total": len(rows), "games": files})
}

// banRequest is the body of a ban or a lift: a game and a device key.
type banRequest struct {
	Game string `json:"game"`
	Key  string `json:"key"`
}

// serveBan bans by hand a key that a report of the game names, from now
// on: a line in the ban file with the name the newest such report gives.
func (a *app) serveBan(w http.ResponseWriter, r *http.Request) {
	a.change(w, r, func(wd *watched, f *banFile, key string) (int, string) {
		name := ""
		for _, rec := range wd.reports {
			if keyOf(rec.Of) == key {
				name = rec.Of.Name
			}
		}
		switch {
		case name == "":
			return http.StatusNotFound, "Die sleutel staat in geen melding."
		case !f.add(key, "met de hand "+stamp(a.now())+": "+oneLine(name)):
			return http.StatusConflict, "Al geweerd."
		}
		return 0, ""
	})
}

// serveLift lifts a key's ban: its line out of the ban file, and the
// comment that marks the lift in.
func (a *app) serveLift(w http.ResponseWriter, r *http.Request) {
	a.change(w, r, func(_ *watched, f *banFile, key string) (int, string) {
		if !f.lift(key, a.now()) {
			return http.StatusNotFound, "Niet geweerd."
		}
		return 0, ""
	})
}

// change reads a ban or lift, looks at its game, lets do change the ban
// file (or refuse, with a status and its words), writes the file and
// looks again, so the rule holds what changed.
func (a *app) change(w http.ResponseWriter, r *http.Request, do func(*watched, *banFile, string) (int, string)) {
	var req banRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Game == "" || !validKey(req.Key) {
		http.Error(w, "Onbekende vraag.", http.StatusBadRequest)
		return
	}
	if _, ok := a.games(w, filter{Game: req.Game}); !ok {
		return
	}
	a.watch.mu.Lock()
	defer a.watch.mu.Unlock()
	wd, f, _, err := a.look(req.Game)
	if wd == nil {
		http.Error(w, a.unreadableLine(req.Game, err), http.StatusInternalServerError)
		return
	}
	if err == nil {
		if code, why := do(wd, f, req.Key); code != 0 {
			http.Error(w, why, code)
			return
		}
		if err = f.save(a.dir(req.Game)); err == nil {
			_, _, _, err = a.look(req.Game)
		}
	}
	if err != nil {
		a.log.Warn("bans: cannot change the ban file", "game", req.Game, "err", err.Error())
		http.Error(w, unwritableLine(req.Game), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// unwritableLine says that game's ban file cannot be written.
func unwritableLine(game string) string {
	return "Het bestand met weringen van " + gameTitle(game) + " is niet te schrijven."
}
