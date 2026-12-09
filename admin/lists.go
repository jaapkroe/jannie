package main

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// The lists: Partijen, a search and Feedback (docs/admin.md#partijen).

// row is a match in a list: the players of its match record and the
// people who took a seat later, without address and device. The AIs that
// stood in for someone are left out, so the AIs count once per seat.
type row struct {
	Game     string    `json:"game"`
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Room     string    `json:"room"`
	Players  []player  `json:"players"`
	Rounds   int       `json:"rounds"`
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
		ms, _, err := load(a.dir(g), g, f.From, f.To, "")
		if err != nil {
			errs[g] = a.unreadable(g, err)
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
		r := row{Game: m.game, ID: m.rec.Match, At: m.rec.At, Room: m.rec.Room, Rounds: m.rounds(),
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

// note is a noted record in the list of feedback: what a player wrote
// (kind "feedback"), or a person's block or report of another, Name's of
// Of, in Room; a report with the code of its Reason.
type note struct {
	Kind   string    `json:"kind"`
	Game   string    `json:"game"`
	Match  string    `json:"match"`
	At     time.Time `json:"at"`
	Room   string    `json:"room,omitempty"`
	Name   string    `json:"name"`
	Of     string    `json:"of,omitempty"`
	On     bool      `json:"on,omitempty"`
	Reason string    `json:"reason,omitempty"`
	Text   string    `json:"text"`
	Hand   int       `json:"hand,omitempty"`
	Trick  int       `json:"trick,omitempty"`
}

// maxNotes caps the Feedback screen: the newest so many.
const maxNotes = 1000

// feedback is the noted records written in f's period to games, newest
// first, the newest maxNotes of them, with how many there are.
func (a *app) feedback(games []string, f filter) map[string]any {
	notes := []note{}
	errs := map[string]string{}
	for _, g := range games {
		_, fb, err := load(a.dir(g), g, f.From, f.To, "")
		if err != nil {
			errs[g] = a.unreadable(g, err)
		}
		for _, r := range fb {
			n := note{Kind: r.T, Game: g, Match: r.Match, At: r.At, Room: r.Room, Name: r.Name, On: r.On, Text: r.Text, Hand: r.Hand, Trick: r.Trick}
			if r.By != nil {
				n.Name = r.By.Name
			}
			if r.Of != nil {
				n.Of = r.Of.Name
			}
			if r.T == "report" {
				n.Reason = r.Reason
			}
			notes = append(notes, n)
		}
	}
	slices.SortStableFunc(notes, func(x, y note) int { return y.At.Compare(x.At) })
	return map[string]any{"feedback": notes[:min(maxNotes, len(notes))], "total": len(notes), "errors": errs}
}
