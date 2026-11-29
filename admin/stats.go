package main

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

// stats is one game's figures over a period, from the table's records
// (docs/admin.md#overzicht). The owner's own matches are left out.
type stats struct {
	Game      string             `json:"game"`
	Error     string             `json:"error,omitempty"`
	Matches   int                `json:"matches"`
	Finished  int                `json:"finished"`
	Abandoned int                `json:"abandoned"`
	Open      int                `json:"open"`
	Own       int                `json:"own"`       // left out: only names of ADMIN_EXCLUDE at the table
	Hours     map[string]*[3]int `json:"hours"`     // per UTC hour of the start ("2026-11-29T13"): finished, abandoned, open
	Median    int                `json:"median"`    // seconds, of the finished matches
	People    map[string]int     `json:"people"`    // matches per number of people at the table
	Options   map[string]int     `json:"options"`   // matches per option, "key=value", nested keys as "a.b"
	Extra     map[string]int     `json:"extra"`     // matches per other value of the match record, "training=true"
	Devices   map[string]int     `json:"devices"`   // people at a table per browser and system
	Versions  map[string]int     `json:"versions"`  // matches per server version
	Closed    map[string]int     `json:"closed"`    // abandoned matches per hand they were left in
	Names     int                `json:"names"`     // different names of people
	Addresses int                `json:"addresses"` // different addresses
	Feedback  int                `json:"feedback"`  // on the matches counted
}

// own reports whether people are all the owner's names (and there is one).
func (a *app) own(people []player) bool {
	for _, p := range people {
		if !a.exclude[fold(p.Name)] {
			return false
		}
	}
	return len(people) > 0
}

func (a *app) overview(game string, f filter) *stats {
	s := &stats{Game: game, Hours: map[string]*[3]int{}, People: map[string]int{}, Options: map[string]int{},
		Extra: map[string]int{}, Devices: map[string]int{}, Versions: map[string]int{}, Closed: map[string]int{}}
	ms, _, err := load(a.dir(game), game, f.From, f.To)
	if err != nil {
		s.Error = "Het logboek is niet leesbaar: " + err.Error()
		return s
	}
	names, addrs := map[string]bool{}, map[string]bool{}
	var secs []int
	for _, m := range ms {
		people := m.people()
		if a.own(people) {
			s.Own++
			continue
		}
		s.Matches++
		s.Feedback += m.feedback
		st := m.status()
		k := m.rec.At.UTC().Format("2006-01-02T15")
		if s.Hours[k] == nil {
			s.Hours[k] = new([3]int)
		}
		s.Hours[k][st]++
		switch st {
		case finished:
			s.Finished++
			secs = append(secs, m.secs())
		case abandoned:
			s.Abandoned++
			s.Closed[strconv.Itoa(m.close.Hand)]++
		default:
			s.Open++
		}
		s.People[strconv.Itoa(len(people))]++
		flatten("", map[string]any(m.rec.Opts), s.Options)
		for k, v := range m.extra {
			s.Extra[k+"="+scalar(v)]++
		}
		s.Versions[m.rec.Version]++
		for _, p := range people {
			names[fold(p.Name)] = true
			if p.IP != "" {
				addrs[p.IP] = true
			}
			s.Devices[deviceFamily(p.Device)]++
		}
	}
	s.Names, s.Addresses = len(names), len(addrs)
	if len(secs) > 0 {
		slices.Sort(secs)
		s.Median = (secs[(len(secs)-1)/2] + secs[len(secs)/2]) / 2
	}
	return s
}

// flatten counts the values of v as "key=value", those of a nested
// object as "key.sub=value".
func flatten(key string, v any, out map[string]int) {
	if obj, ok := v.(map[string]any); ok {
		for k, x := range obj {
			if key != "" {
				k = key + "." + k
			}
			flatten(k, x, out)
		}
		return
	}
	if key != "" {
		out[key+"="+scalar(v)]++
	}
}

func scalar(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// row is a match in a list: the players of its match record and the
// people who took a seat later, without address and device. The AIs that
// stood in for someone are left out, so the AIs count once per seat.
type row struct {
	Game     string    `json:"game"`
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Room     string    `json:"room"`
	Players  []player  `json:"players"`
	Hands    int       `json:"hands"`
	Status   string    `json:"status"`
	Secs     int       `json:"secs"`
	Total    []int     `json:"total,omitempty"`
	Feedback int       `json:"feedback"`
}

// summary sums up a search's matches: per game, the first and last
// start, how many were finished, and how many addresses (a name was
// searched) or names (an address was searched) they hold.
type summary struct {
	Kind     string         `json:"kind"` // "name" or "address"
	PerGame  map[string]int `json:"perGame"`
	First    time.Time      `json:"first"`
	Last     time.Time      `json:"last"`
	Finished int            `json:"finished"`
	Others   int            `json:"others"`
}

const pageSize = 100

// list answers a list of matches, newest first, a page from f.Offset on:
// those of f's games and period, without the owner's own; or, with a
// search f.Q, those where a person of that name (or that address) sat,
// the owner's own included, with their summary.
func (a *app) list(w http.ResponseWriter, f filter) {
	games, ok := a.games(w, f)
	if !ok {
		return
	}
	q := strings.TrimSpace(f.Q)
	addr, err := netip.ParseAddr(q)
	byAddr := err == nil
	var hits []*match
	own := 0
	errs := map[string]string{}
	sum := summary{Kind: "name", PerGame: map[string]int{}}
	if byAddr {
		sum.Kind = "address"
	}
	others := map[string]bool{}
	for _, g := range games {
		ms, _, err := load(a.dir(g), g, f.From, f.To)
		if err != nil {
			errs[g] = "Het logboek is niet leesbaar: " + err.Error()
			continue
		}
		for _, m := range ms {
			people := m.people()
			if q == "" {
				if a.own(people) {
					own++
				} else {
					hits = append(hits, m)
				}
				continue
			}
			found := false
			for _, p := range slices.Concat(m.rec.Players, m.seats) {
				pa, err := netip.ParseAddr(p.IP)
				switch {
				case p.Bot != "":
				case byAddr && err == nil && pa == addr:
					found = true
					others[fold(p.Name)] = true
				case !byAddr && fold(p.Name) == fold(q):
					found = true
					if p.IP != "" {
						others[p.IP] = true
					}
				}
			}
			if found {
				hits = append(hits, m)
				sum.PerGame[g]++
				if m.status() == finished {
					sum.Finished++
				}
				if sum.First.IsZero() || m.rec.At.Before(sum.First) {
					sum.First = m.rec.At
				}
				if m.rec.At.After(sum.Last) {
					sum.Last = m.rec.At
				}
			}
		}
	}
	sum.Others = len(others)
	slices.SortStableFunc(hits, func(x, y *match) int { return y.rec.At.Compare(x.rec.At) })
	rows := []row{}
	off := min(max(f.Offset, 0), len(hits))
	for _, m := range hits[off : off+min(pageSize, len(hits)-off)] {
		r := row{Game: m.game, ID: m.rec.Match, At: m.rec.At, Room: m.rec.Room, Hands: m.hands,
			Status: statusNames[m.status()], Secs: m.secs(), Feedback: m.feedback}
		for i, p := range slices.Concat(m.rec.Players, m.seats) {
			if p.Bot == "" || i < len(m.rec.Players) {
				r.Players = append(r.Players, player{Seat: p.Seat, Name: p.Name, Bot: p.Bot, Level: p.Level})
			}
		}
		if m.end != nil {
			r.Total = m.end.Total
		}
		rows = append(rows, r)
	}
	out := map[string]any{"total": len(hits), "own": own, "errors": errs, "matches": rows}
	if q != "" {
		out["summary"] = sum
	}
	writeJSON(w, out)
}

// note is a feedback record in the list of feedback.
type note struct {
	Game  string    `json:"game"`
	Match string    `json:"match"`
	At    time.Time `json:"at"`
	Name  string    `json:"name"`
	Text  string    `json:"text"`
	Hand  int       `json:"hand,omitempty"`
	Trick int       `json:"trick,omitempty"`
}

// feedback is the feedback written in f's period to games, newest first.
func (a *app) feedback(games []string, f filter) map[string]any {
	notes := []note{}
	errs := map[string]string{}
	for _, g := range games {
		_, fb, err := load(a.dir(g), g, f.From, f.To)
		if err != nil {
			errs[g] = "Het logboek is niet leesbaar: " + err.Error()
		}
		for _, r := range fb {
			notes = append(notes, note{Game: g, Match: r.Match, At: r.At, Name: r.Name, Text: r.Text, Hand: r.Hand, Trick: r.Trick})
		}
	}
	slices.SortStableFunc(notes, func(x, y note) int { return y.At.Compare(x.At) })
	return map[string]any{"feedback": notes, "errors": errs}
}

// deviceFamily is the browser and system of a User-Agent, "Safari ·
// iPhone"; "" for none. iPadOS says Macintosh, hence "Mac/iPad".
func deviceFamily(ua string) string {
	if ua == "" {
		return ""
	}
	has := func(s ...string) bool {
		return slices.ContainsFunc(s, func(x string) bool { return strings.Contains(ua, x) })
	}
	sys := "overig"
	switch {
	case has("iPhone"):
		sys = "iPhone"
	case has("iPad"):
		sys = "iPad"
	case has("Android"):
		sys = "Android"
	case has("Macintosh"):
		sys = "Mac/iPad"
	case has("Windows"):
		sys = "Windows"
	case has("CrOS"):
		sys = "ChromeOS"
	case has("Linux"):
		sys = "Linux"
	}
	browser := "overig"
	switch {
	case has("Edg/", "EdgA/", "EdgiOS/"):
		browser = "Edge"
	case has("SamsungBrowser/"):
		browser = "Samsung Internet"
	case has("Firefox/", "FxiOS/"):
		browser = "Firefox"
	case has("Chrome/", "CriOS/"):
		browser = "Chrome"
	case has("Safari/"):
		browser = "Safari"
	}
	return browser + " · " + sys
}
