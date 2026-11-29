package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// The Klassement: per game the people's results over a period, from the
// log alone (docs/admin.md#klassement).

// standing is a person's line in a game's Klassement, by name, case and
// surrounding space aside, in its most frequent spelling.
type standing struct {
	Name    string `json:"name"`
	Matches int    `json:"matches"` // finished, holding a seat at the end
	Won     int    `json:"won"`
	Lost    int    `json:"lost"`
	Tied    int    `json:"tied"` // the top shared
	Best    *int   `json:"best"` // their own total at the end, the highest (the lowest in a game of lowScores)
	// klaverjas
	Pits   int `json:"pits"`   // hands their side took every trick
	Roem   int `json:"roem"`   // the most roem their side made in one hand, a pit's 100 left out
	Trumps int `json:"trumps"` // hands in which they chose trump
	Made   int `json:"made"`   // of those, the hands not nat
	// toepen
	Clean  int `json:"clean"`  // matches won without a penalty point
	Toeps  int `json:"toeps"`  // rounds won in which they toeped
	Washes int `json:"washes"` // claims of a vuile was nobody checked

	spellings map[string]int
}

// roundsOf is the round record the Klassement reads in full per game.
var roundsOf = map[string]string{"klaverjas": "hand", "toepen": "round"}

// ranking is game's Klassement over f's period, its records read in full.
func (a *app) ranking(game string, f filter) ([]standing, error) {
	ms, _, err := load(a.dir(game), game, f.From, f.To, roundsOf[game])
	if err != nil {
		return nil, err
	}
	return a.standings(game, ms, f.Against), nil
}

// standings is the Klassement of game's matches ms, the owner's own left
// out, and with against "people" only the matches with more than one
// person, with "ai" only those with one: the maxRows names with the most
// matches, the most first. A finished match counts for whoever held a
// seat at its end; a round for whoever held the seat then.
func (a *app) standings(game string, ms []*match, against string) []standing {
	byName := map[string]*standing{}
	low := lowScores[game]
	for _, m := range ms {
		people := m.people()
		if a.own(people) || against == "ai" && len(people) != 1 || against == "people" && len(people) < 2 {
			continue
		}
		// Each name once per match and once per round, its spelling once per match.
		seen := map[*standing]bool{}
		who := func(p player) *standing {
			k := fold(p.Name)
			if p.Bot != "" || k == "" || a.exclude[k] {
				return nil
			}
			s := byName[k]
			if s == nil {
				s = &standing{spellings: map[string]int{}}
				byName[k] = s
			}
			if !seen[s] {
				seen[s] = true
				s.spellings[strings.TrimSpace(p.Name)]++
			}
			return s
		}
		limit, _ := m.rec.Opts["limit"].(float64)
		armoede, _ := m.rec.Opts["armoede"].(bool)
		points := make([]int, len(m.rec.Players)) // toepen's at the start of a round
		for _, rd := range m.played {
			var washes []int
			if game == "toepen" {
				washes = unchecked(rd.Acts, rd.Cards, rd.Dealer, points, int(limit), armoede)
				if len(rd.Result.Points) == len(points) {
					points = rd.Result.Points
				}
			}
			once := map[*standing]bool{}
			for _, p := range m.seatsAt(rd.seats) {
				if s := who(p); s != nil && !once[s] {
					once[s] = true
					switch game {
					case "klaverjas":
						s.klaverjasHand(rd, p.Seat)
					case "toepen":
						s.toepenRound(rd, p.Seat, washes)
					}
				}
			}
		}
		if m.end == nil {
			continue
		}
		r, ok := m.result()
		if !ok {
			continue
		}
		once := map[*standing]bool{}
		for i, p := range r.seats {
			s := who(p)
			if s == nil || once[s] {
				continue
			}
			once[s] = true
			s.Matches++
			own := r.total[r.scorer[i]]
			if s.Best == nil || !low && own > *s.Best || low && own < *s.Best {
				s.Best = &own
			}
			switch {
			case r.winner < 0 && own == slices.Max(r.total):
				s.Tied++
			case r.scorer[i] == r.winner:
				s.Won++
				if game == "toepen" && own == 0 {
					s.Clean++
				}
			default:
				s.Lost++
			}
		}
	}
	out := make([]standing, 0, len(byName))
	for _, s := range byName {
		n := 0
		for name, c := range s.spellings {
			if c > n || c == n && name < s.Name {
				s.Name, n = name, c
			}
		}
		out = append(out, *s)
	}
	slices.SortFunc(out, func(x, y standing) int {
		return cmp.Or(cmp.Compare(y.Matches, x.Matches), strings.Compare(x.Name, y.Name))
	})
	return out[:min(maxRows, len(out))]
}

// maxRows caps a Klassement: the names with the most matches.
const maxRows = 500

// leaders is the top of a Klassement as Statistieken shows it: at least
// minLeader matches, the most wins first, then the share won, then the
// matches; at most five.
func leaders(rows []standing) []standing {
	out := slices.DeleteFunc(slices.Clone(rows), func(s standing) bool { return s.Matches < minLeader })
	slices.SortStableFunc(out, func(x, y standing) int {
		return cmp.Or(cmp.Compare(y.Won, x.Won), cmp.Compare(y.Won*x.Matches, x.Won*y.Matches), cmp.Compare(y.Matches, x.Matches))
	})
	return out[:min(5, len(out))]
}

// minLeader is the fewest matches for Statistieken's top five, as the
// Klassement's default "minimaal 5 partijen".
const minLeader = 5

// klaverjasHand counts a klaverjas hand for the player at seat: its side
// is its team (seat % 2) with four players, itself with two, and with
// three the soloist, who chose trump, or the other two
// (games/klaverjas/README.md#three-players-wikipedia-klaverjassen-met-drie-personen).
func (s *standing) klaverjasHand(rd round, seat int) {
	res := rd.Result
	side := seat % 2
	switch res.Players {
	case 2:
		side = seat
	case 3:
		side = 1
		if seat == res.TrumpBy {
			side = 0
		}
	}
	pit := res.Pit && res.PitTeam == side
	if pit {
		s.Pits++
	}
	if side < len(res.Roem) {
		roem := res.Roem[side]
		if pit {
			roem -= 100
		}
		s.Roem = max(s.Roem, roem)
	}
	if res.TrumpBy == seat {
		s.Trumps++
		if !res.Nat {
			s.Made++
		}
	}
}

// toepenRound counts a toepen round for the player at seat: a round won
// in which it toeped (its act t; an overtoep, o, is no toep), and its
// claims of a vuile was nobody checked (washes, of unchecked).
func (s *standing) toepenRound(rd round, seat int, washes []int) {
	if rd.Result.Winner == seat && slices.Contains(strings.Fields(rd.Acts), strconv.Itoa(seat)+"t") {
		s.Toeps++
	}
	for _, c := range washes {
		if c == seat {
			s.Washes++
		}
	}
}

// unchecked is the seats of a toepen round whose claim of a vuile was
// nobody checked, from its acts, the cards dealt per seat ("" for a seat
// out of the match), its dealer, and each seat's points at its start
// with the match's limit and armoede option (games/toepen/README.md#server).
//
// The claims of a time for a was (w) are settled one by one from
// voorhand, whatever their order in the acts. A claim on armoede (a seat
// on limit − 1 with armoede on) is shown and asked of nobody. Any other
// claim is asked of the others still in, in turn from the claimant's
// left, each checking (c1) or letting it pass (c0) until one checks; a
// claim all of them let pass counts. A claimant that went out meanwhile
// is skipped, which only a seat can whose points at the start and checks
// since reach the limit (a check of a real one costs the checker a point).
// An asking runs clockwise from its claimant and never reaches it, so the
// next asking starts at a seat no further from the claimant than the last
// one asked. Its claimant is the first claim still to settle that cannot
// have gone out, or, before it, one with no seat between it and the first
// seat asked that acts later in the round (so is still in); the claims
// before it were skipped.
func unchecked(acts string, cards []string, dealer int, start []int, limit int, armoede bool) []int {
	n := len(cards)
	toks := strings.Fields(acts)
	last := make([]int, n) // the place of each seat's last act, from 1
	for i, tok := range toks {
		if s := int(tok[0]) - '0'; s >= 0 && s < n {
			last[s] = i + 1
		}
	}
	points := func(s int) int {
		if s < len(start) {
			return start[s]
		}
		return 0
	}
	voorhand := 0
	for k := 1; k <= n; k++ {
		if s := (dealer + k) % n; dealer >= 0 && cards[s] != "" {
			voorhand = s
			break
		}
	}
	dist := func(from, to int) int { return (to - from + n) % n }
	checks := make([]int, n) // the checks each seat has made so far
	var out []int
	var claims []int       // of the present time for a was, still to settle, in voorhand's order
	claimant, far := -1, 0 // the claim asked about, and its last seat asked, counted from it
	asked := false         // since the last claim: a w after it opens another time for a was
	passed := func() {
		if claimant >= 0 {
			out = append(out, claimant)
			claimant = -1
		}
	}
	for i, tok := range toks {
		s := int(tok[0]) - '0'
		if len(tok) < 2 || s < 0 || s >= n {
			continue
		}
		switch act := tok[1:]; act {
		case "w":
			passed()
			if asked {
				claims, asked = nil, false
			}
			if armoede && limit > 0 && points(s) == limit-1 || slices.Contains(claims, s) {
				continue // shown, not asked about
			}
			claims = append(claims, s)
			slices.SortFunc(claims, func(a, b int) int { return dist(voorhand, a) - dist(voorhand, b) })
		case "c0", "c1":
			asked = true
			if claimant >= 0 && dist(claimant, s) <= far {
				passed()
			}
			if claimant < 0 {
				fits := func(c int) bool { // no seat still in between c and s
					for b := (c + 1) % n; b != s; b = (b + 1) % n {
						if last[b] > i {
							return false
						}
					}
					return c != s
				}
				k := slices.IndexFunc(claims, func(c int) bool {
					return limit > 0 && points(c)+checks[c] < limit || fits(c)
				})
				if k < 0 {
					continue
				}
				claimant, claims = claims[k], claims[k+1:]
			}
			far = dist(claimant, s)
			if act == "c1" {
				checks[s]++
				claimant = -1
			}
		default:
			passed()
		}
	}
	passed()
	return out
}
