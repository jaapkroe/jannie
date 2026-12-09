package main

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// The statistics of a period over the chosen games, from the table's
// records (docs/admin.md#statistieken). A match whose people all have one
// of the owner's names is left out, and so is every person with one of
// them.

// overview is what Statistieken shows of a period.
type overview struct {
	Matches  int            `json:"matches"`
	Finished int            `json:"finished"`
	Players  int            `json:"players"`  // different names of people
	Median   int            `json:"median"`   // seconds, of the finished matches
	Feedback int            `json:"feedback"` // written in the period, which the Feedback screen lists
	Own      int            `json:"own"`      // left out: only the owner's names at the table
	Devices  map[string]int `json:"devices"`  // people per device type, once per match
	Games    []*gameStats   `json:"games"`
}

// gameStats is one game's part of an overview.
type gameStats struct {
	Game    string         `json:"game"`
	Error   string         `json:"error,omitempty"`
	Matches int            `json:"matches"`
	Hours   map[string]int `json:"hours"`         // matches per UTC hour of their start, "2026-11-29T13"
	Low     bool           `json:"low,omitempty"` // the winner has the fewest points (lowScores)
	Top     []score        `json:"top"`
	Leaders []standing     `json:"leaders"` // the Klassement's top five (leaders)
}

// score is a match in a game's top ten: the winning side's total, its
// rounds, and who held the winning seats at the end (name and bot only).
type score struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Score   int       `json:"score"`
	Rounds  int       `json:"rounds"`
	Winners []player  `json:"winners"`
}

// lowScores are the games whose totals are penalty points, so that the
// winner has the fewest and the best win is the lowest.
var lowScores = map[string]bool{"toepen": true}

// topScores is the length of a game's list of scores.
const topScores = 10

func (a *app) overview(games []string, f filter) *overview {
	o := &overview{Devices: map[string]int{}, Games: []*gameStats{}}
	names := map[string]bool{}
	var secs []int
	for _, g := range games {
		gs := &gameStats{Game: g, Hours: map[string]int{}, Low: lowScores[g], Top: []score{}, Leaders: []standing{}}
		o.Games = append(o.Games, gs)
		ms, notes, err := load(a.dir(g), g, f.From, f.To, "")
		if err != nil {
			gs.Error = a.unreadable(g, err)
			continue
		}
		for _, n := range notes {
			if n.T == "feedback" {
				o.Feedback++
			}
		}
		var top []score
		for _, m := range ms {
			people := m.people()
			if a.own(people) {
				o.Own++
				continue
			}
			o.Matches++
			gs.Matches++
			gs.Hours[m.rec.At.UTC().Format("2006-01-02T15")]++
			for _, p := range people {
				if k := fold(p.Name); !a.exclude[k] {
					names[k] = true
					o.Devices[deviceType(p.Device)]++
				}
			}
			if m.end == nil {
				continue
			}
			o.Finished++
			secs = append(secs, m.secs())
			r, ok := m.result()
			if !ok {
				continue
			}
			if s, ok := r.score(m); ok {
				top = append(top, s)
			}
		}
		gs.Top = best(top, gs.Low)
		gs.Leaders = leaders(a.standings(g, ms, ""))
	}
	o.Players = len(names)
	if len(secs) > 0 {
		slices.Sort(secs)
		o.Median = (secs[(len(secs)-1)/2] + secs[len(secs)/2]) / 2
	}
	return o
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

// result is how a finished match ended for its seats: who held each seat
// at the end, whose total each seat played for, the totals and the
// winner (-1 for a shared top).
type result struct {
	seats  []player
	scorer []int
	total  []int
	winner int
}

// result reads m's end. Each seat plays for its own total when there is
// one per seat, and four seats with two totals play in pairs, seat % 2
// (klaverjas's teams, bridge's NZ and OW); a match of another shape, or
// whose winner names no total, has none (ok false).
func (m *match) result() (result, bool) {
	e := m.end
	if e.Winner == nil || *e.Winner < -1 || *e.Winner >= len(e.Total) {
		return result{}, false
	}
	r := result{seats: m.atEnd(), total: e.Total, winner: *e.Winner}
	n := len(m.rec.Players)
	for _, p := range r.seats {
		switch {
		case p.Seat < 0 || p.Seat >= n:
			return result{}, false
		case len(e.Total) == n:
			r.scorer = append(r.scorer, p.Seat)
		case len(e.Total) == 2 && n == 4:
			r.scorer = append(r.scorer, p.Seat%2)
		default:
			return result{}, false
		}
	}
	return r, true
}

// score is m's entry for the top ten: the winning side's total, when a
// person held one of its seats at the end (a side of bots alone is no
// player's result) and the top is not shared.
func (r result) score(m *match) (score, bool) {
	if r.winner < 0 {
		return score{}, false
	}
	s := score{ID: m.rec.Match, At: m.rec.At, Score: r.total[r.winner], Rounds: m.rounds()}
	person := false
	for i, p := range r.seats {
		if r.scorer[i] == r.winner {
			s.Winners = append(s.Winners, player{Seat: p.Seat, Name: p.Name, Bot: p.Bot})
			person = person || p.Bot == ""
		}
	}
	return s, person
}

// best is the top ten of scores: the highest first, or with low the
// lowest; on a tie the earlier match first.
func best(scores []score, low bool) []score {
	slices.SortFunc(scores, func(x, y score) int {
		c := cmp.Compare(y.Score, x.Score)
		if low {
			c = -c
		}
		return cmp.Or(c, x.At.Compare(y.At))
	})
	return append([]score{}, scores[:min(topScores, len(scores))]...)
}

// deviceType is the kind of device of a User-Agent: iPhone, iPad,
// Android, Mac, Windows, Linux or overig. iPadOS's Safari says Macintosh,
// so most iPads count as Mac.
func deviceType(ua string) string {
	for _, d := range [...][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"},
		{"Macintosh", "Mac"}, {"Windows", "Windows"}, {"Linux", "Linux"}} {
		if strings.Contains(ua, d[0]) {
			return d[1]
		}
	}
	return "overig"
}

// deviceFamily is the browser and the kind of device of a User-Agent,
// "Safari · iPhone", for a match's players; "" for none.
func deviceFamily(ua string) string {
	if ua == "" {
		return ""
	}
	browser := "overig"
	for _, b := range [...][2]string{{"Edg", "Edge"}, {"SamsungBrowser/", "Samsung Internet"}, {"Firefox/", "Firefox"},
		{"FxiOS/", "Firefox"}, {"Chrome/", "Chrome"}, {"CriOS/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(ua, b[0]) {
			browser = b[1]
			break
		}
	}
	return browser + " · " + deviceType(ua)
}
