package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Start: per game the server version and the matches as the log tells
// them, and the machine as the admin sees it (docs/admin.md#start).

// gameStart is a game's card on Start.
type gameStart struct {
	Game    string    `json:"game"`
	Error   string    `json:"error,omitempty"`
	Version string    `json:"version"` // of the newest match record
	Last    time.Time `json:"last"`    // that record's start; zero for none
	Today   int       `json:"today"`   // matches started in [from, to), the owner's left out
	Playing int       `json:"playing"` // in play by the log's estimate (recent)
	Bytes   int64     `json:"bytes"`   // of its month files
	Written time.Time `json:"written"` // when its newest month file was last written
}

// playingWindow is how recent a match's newest line must be for it to
// count as in play.
const playingWindow = 30 * time.Minute

func (a *app) start(game string, f filter, now time.Time) gameStart {
	gs := gameStart{Game: game}
	dir := a.dir(game)
	files, err := months(dir)
	if err == nil {
		gs.Bytes, gs.Written, err = sizes(dir, files)
	}
	if err == nil {
		gs.Playing, gs.Version, gs.Last, err = recent(dir, files, now)
	}
	var ms []*match
	if err == nil {
		ms, _, err = load(dir, game, f.From, f.To, "")
	}
	if err != nil {
		gs.Error = a.unreadable(game, err)
		return gs
	}
	for _, m := range ms {
		if !a.own(m.people()) {
			gs.Today++
		}
	}
	return gs
}

// sizes is the size of dir's month files together and when the newest
// was last written.
func sizes(dir string, files []string) (int64, time.Time, error) {
	var n int64
	var at time.Time
	for _, m := range files {
		fi, err := os.Stat(filepath.Join(dir, "games-"+m+".jsonl"))
		if err != nil {
			return 0, at, err
		}
		n += fi.Size()
		at = fi.ModTime().UTC()
	}
	return n, at, nil
}

// recent reads dir's newest month files, files oldest first, for the
// matches in play at now and the newest match record's version and
// start. In play is an estimate: a match record with a person among its
// players or seats, no end or close, and a line in the 30 minutes up to
// now.
// It reads the month of now, and the month before when now is in the
// first 30 minutes of a month or a recent line belongs to a match that
// started then; the newest match record may come from older months.
func recent(dir string, files []string, now time.Time) (playing int, version string, last time.Time, err error) {
	type state struct {
		started, person, done bool
		at                    time.Time
	}
	seen := map[string]*state{}
	done := map[string]bool{} // the months read
	var newest *record
	readMonth := func(m string) error {
		if done[m] || !slices.Contains(files, m) {
			return nil
		}
		done[m] = true
		return scanMonth(dir, m, func(b []byte) {
			r, ok := read(b)
			if !ok {
				return
			}
			s := seen[r.Match]
			if s == nil {
				s = &state{}
				seen[r.Match] = s
			}
			switch r.T {
			case "match":
				s.started = true
				s.person = s.person || slices.ContainsFunc(r.Players, func(p player) bool { return p.Bot == "" })
				if newest == nil || r.At.After(newest.At) {
					newest = &r
				}
			case "seat":
				s.person = s.person || r.Player != nil && r.Player.Bot == ""
			case "end", "close":
				s.done = true
			}
			if r.At.After(s.at) && !r.At.After(now) {
				s.at = r.At
			}
		})
	}
	month := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	cut := now.Add(-playingWindow)
	if err = readMonth(month.Format("2006-01")); err != nil {
		return
	}
	before := !cut.After(month)
	for _, s := range seen {
		before = before || !s.started && !s.done && s.at.After(cut)
	}
	if before {
		if err = readMonth(month.AddDate(0, -1, 0).Format("2006-01")); err != nil {
			return
		}
	}
	for _, s := range seen {
		if s.started && s.person && !s.done && s.at.After(cut) {
			playing++
		}
	}
	// The newest match record, from older months when these hold none.
	for i := len(files) - 1; newest == nil && i >= 0; i-- {
		if err = readMonth(files[i]); err != nil {
			return
		}
	}
	if newest != nil {
		version, last = newest.Version, newest.At
	}
	return
}

// machine is the machine as the admin sees it from inside its container:
// the host's uptime, load and memory, and the file systems of the logs.
type machine struct {
	Uptime   int64   `json:"uptime"` // seconds
	Load     float64 `json:"load"`   // the 1-minute load average
	Load15   float64 `json:"load15"`
	CPUs     int     `json:"cpus"`
	MemTotal int64   `json:"memTotal"` // bytes
	MemFree  int64   `json:"memFree"`  // available, bytes
	Disks    []disk  `json:"disks"`
	Error    string  `json:"error,omitempty"`
}

// disk is a file system that holds games' logs.
type disk struct {
	Games []string `json:"games"`
	Size  int64    `json:"size"` // bytes
	Free  int64    `json:"free"` // available to the games' user, bytes
}

// machine reads uptime, loadavg and meminfo under proc (/proc), and the
// file system of each game's directory, one disk for games that share one.
func (a *app) machine(games []string) machine {
	m := machine{CPUs: runtime.NumCPU(), Disks: []disk{}}
	fail := func(err error) {
		a.log.Warn("the machine's numbers cannot be read", "err", err.Error())
		m.Error = "Niet alles van de machine is leesbaar."
	}
	if b, err := os.ReadFile(filepath.Join(a.proc, "uptime")); err != nil {
		fail(err)
	} else if f := strings.Fields(string(b)); len(f) > 0 {
		up, _ := strconv.ParseFloat(f[0], 64)
		m.Uptime = int64(up)
	}
	if b, err := os.ReadFile(filepath.Join(a.proc, "loadavg")); err != nil {
		fail(err)
	} else if f := strings.Fields(string(b)); len(f) > 2 {
		m.Load, _ = strconv.ParseFloat(f[0], 64)
		m.Load15, _ = strconv.ParseFloat(f[2], 64)
	}
	if b, err := os.ReadFile(filepath.Join(a.proc, "meminfo")); err != nil {
		fail(err)
	} else {
		sc := bufio.NewScanner(bytes.NewReader(b))
		for sc.Scan() {
			f := strings.Fields(sc.Text())
			if len(f) < 2 {
				continue
			}
			kb, _ := strconv.ParseInt(f[1], 10, 64)
			switch f[0] {
			case "MemTotal:":
				m.MemTotal = kb << 10
			case "MemAvailable:":
				m.MemFree = kb << 10
			}
		}
	}
	at := map[[2]int32]int{} // a file system's id: its place in Disks
	for _, g := range games {
		var st syscall.Statfs_t
		if err := syscall.Statfs(a.dir(g), &st); err != nil {
			fail(err)
			continue
		}
		i, ok := at[st.Fsid.X__val]
		if !ok {
			i = len(m.Disks)
			at[st.Fsid.X__val] = i
			m.Disks = append(m.Disks, disk{Size: int64(st.Blocks) * st.Bsize, Free: int64(st.Bavail) * st.Bsize})
		}
		m.Disks[i].Games = append(m.Disks[i].Games, g)
	}
	return m
}
