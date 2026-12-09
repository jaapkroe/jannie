package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The statistics, the Klassement and Start against synthetic records
// written by each test. Every test here takes milliseconds.

// rec is a log line: t, match and at first, as the writers start one.
func rec(t, id, at string, fields ...any) string {
	var b strings.Builder
	fmt.Fprintf(&b, `{"t":%q,"match":%q,"at":%q`, t, id, at)
	for i := 0; i+1 < len(fields); i += 2 {
		v, _ := json.Marshal(fields[i+1])
		fmt.Fprintf(&b, `,%q:%s`, fields[i], v)
	}
	return b.String() + "}\n"
}

// person and bot are a seat of a match or seat record.
func person(seat int, name string) player {
	return player{Seat: seat, Name: name, IP: "192.0.2.1", Device: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X)"}
}
func bot(seat int) player {
	return player{Seat: seat, Name: "Kees de Visser (AI)", Bot: "kees", Level: "normaal"}
}

// logs writes files ("game/games-2026-11.jsonl": lines) under a new root.
func logs(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// at is a time on 10 November 2026, "15:04".
func at(hm string) string { return "2026-11-10T" + hm + ":00Z" }

// A game's top ten: the winning side's total, highest first for
// klaverjas and lowest first for toepen, with the rounds and who held the
// winning seats at the end; a draw, a side of bots alone and a winner
// that names no total are left out, and the list stops at ten.
func TestScores(t *testing.T) {
	var kj, tp strings.Builder
	for i := range 13 {
		id := fmt.Sprintf("k%02d", i)
		start := at(fmt.Sprintf("10:%02d", i))
		kj.WriteString(rec("match", id, start, "players", []player{person(0, "Anna"), bot(1), person(2, "Kees"), bot(3)}))
		for h := range i%3 + 1 {
			kj.WriteString(rec("hand", id, at(fmt.Sprintf("11:%02d", i)), "hand", h+1))
		}
		kj.WriteString(rec("review", id, at(fmt.Sprintf("11:%02d", i))))
		winner := 0
		switch i {
		case 3:
			winner = -1 // a draw
		case 4:
			winner = 1 // the bots' side
		case 5:
			winner = 2 // no such total
		}
		kj.WriteString(rec("end", id, at(fmt.Sprintf("12:%02d", i)), "total", []int{1000 + i, 900}, "winner", winner))
	}
	// Seat 2 changes hands: the seat record's player is a winner.
	kj.WriteString(rec("match", "k99", at("13:00"), "players", []player{person(0, "Anna"), bot(1), person(2, "Kees"), bot(3)}))
	kj.WriteString(rec("seat", "k99", at("13:10"), "hand", 2, "player", person(2, "Mies")))
	kj.WriteString(rec("end", "k99", at("13:20"), "total", []int{2000, 10}, "winner", 0))
	for i, total := range [][]int{{3, 10, 11}, {0, 12, 10}, {10, 7, 11}} {
		id := fmt.Sprintf("t%d", i)
		tp.WriteString(rec("match", id, at(fmt.Sprintf("14:%02d", i)), "players", []player{person(0, "Lotte"), bot(1), person(2, "Henk")}))
		tp.WriteString(rec("round", id, at(fmt.Sprintf("14:%02d", i)), "hand", 1))
		tp.WriteString(rec("end", id, at(fmt.Sprintf("15:%02d", i)), "total", total, "winner", slices.Index(total, slices.Min(total))))
	}
	h := testApp(t, logs(t, map[string]string{"klaverjas/games-2026-11.jsonl": kj.String(), "toepen/games-2026-11.jsonl": tp.String()}))
	var o overview
	getJSON(t, h, "/api/stats", &o)
	k, p := o.Games[0].Top, o.Games[1].Top
	if len(k) != topScores || k[0].ID != "k99" || k[0].Score != 2000 || k[1].Score != 1012 || k[9].Score != 1001 {
		t.Fatalf("klaverjas: %+v", k)
	}
	names := []string{}
	for _, w := range k[0].Winners {
		names = append(names, w.Name)
	}
	if strings.Join(names, ",") != "Anna,Mies" || k[2].Rounds != 3 || k[1].Rounds != 1 || k[0].Rounds != 0 || k[0].Winners[0].IP != "" {
		t.Errorf("klaverjas winners %v, rounds %d %d %d", k[0].Winners, k[2].Rounds, k[1].Rounds, k[0].Rounds)
	}
	for _, s := range k {
		if s.ID == "k03" || s.ID == "k04" || s.ID == "k05" {
			t.Errorf("left out: %+v", s)
		}
	}
	// Toepen: the bot's win (7, t2) is no person's; Lotte's 0 comes first.
	if !o.Games[1].Low || len(p) != 2 || p[0].Score != 0 || p[1].Score != 3 || p[0].Rounds != 1 {
		t.Errorf("toepen: %+v", p)
	}
}

// klaverjasLog is three matches and two of the owner for the Klassement:
// four seats with a pit, nat and two seat changes mid-match; three seats,
// where the soloist chose trump and the other two are a side; and two
// seats, a draw, with Anna spelled otherwise.
func klaverjasLog() string {
	hand := func(id, at string, players, trumpBy int, nat, pit bool, pitTeam int, roem []int) string {
		return rec("hand", id, at, "hand", 1, "result", map[string]any{"players": players, "trumpBy": trumpBy, "nat": nat,
			"pit": pit, "pitTeam": pitTeam, "roem": roem, "points": []int{81, 81}})
	}
	return rec("match", "m1", at("10:00"), "players", []player{person(0, "Anna"), bot(1), person(2, "Kees"), bot(3)}) +
		hand("m1", at("10:05"), 4, 0, false, true, 0, []int{120, 0}) +
		rec("seat", "m1", at("10:06"), "hand", 2, "player", player{Seat: 2, Name: "Kees", Bot: "invaller"}) +
		hand("m1", at("10:10"), 4, 1, true, false, -1, []int{0, 50}) +
		rec("seat", "m1", at("10:11"), "hand", 3, "player", person(2, "Piet")) +
		hand("m1", at("10:15"), 4, 2, true, false, -1, []int{50, 0}) +
		rec("end", "m1", at("10:20"), "total", []int{900, 700}, "winner", 0) +
		rec("match", "m2", at("11:00"), "players", []player{person(0, "Anna"), person(1, "Bram"), bot(2)}) +
		hand("m2", at("11:05"), 3, 1, false, true, 0, []int{120, 20}) +
		hand("m2", at("11:10"), 3, 0, true, false, -1, []int{0, 70}) +
		rec("end", "m2", at("11:20"), "total", []int{300, 420, 380}, "winner", 1) +
		rec("match", "m3", at("12:00"), "players", []player{person(0, " anna "), bot(1)}) +
		hand("m3", at("12:05"), 2, 0, false, false, -1, []int{40, 0}) +
		rec("end", "m3", at("12:20"), "total", []int{800, 800}, "winner", -1) +
		rec("match", "m4", at("13:00"), "players", []player{person(0, "Eigenaar"), bot(1), bot(2), bot(3)}) +
		rec("end", "m4", at("13:20"), "total", []int{1, 0}, "winner", 0) +
		rec("match", "m5", at("14:00"), "players", []player{person(0, "Anna"), person(1, "Eigenaar"), bot(2), bot(3)}) +
		rec("end", "m5", at("14:20"), "total", []int{100, 50}, "winner", 1) +
		rec("match", "m6", at("15:00"), "players", []player{person(0, "Anna"), bot(1), bot(2), bot(3)}) +
		hand("m6", at("15:05"), 4, 0, false, false, -1, []int{20, 0})
}

// rows reads a Klassement from the admin over root.
func ranking(t *testing.T, root, game, query string) map[string]standing {
	t.Helper()
	var out struct {
		Low  bool
		Rows []standing
	}
	getJSON(t, testApp(t, root), "/api/ranking/"+game+"?"+query, &out)
	m := map[string]standing{}
	for _, r := range out.Rows {
		m[r.Name] = r
	}
	return m
}

// Klaverjas's Klassement: a finished match goes to who held the seat at
// its end, a hand to who held it then; the sides of four, three and two
// seats; pits, roem without the pit's 100, trump chosen and made; a draw;
// one name in several spellings; the owner left out; an open match
// counts its hands only. Against the AI alone keeps the matches of one
// person, against people the others.
func TestKlassementKlaverjas(t *testing.T) {
	root := logs(t, map[string]string{"klaverjas/games-2026-11.jsonl": klaverjasLog()})
	r := ranking(t, root, "klaverjas", "")
	type want struct{ matches, won, lost, tied, best, pits, roem, trumps, made int }
	got := func(s standing) want {
		best := -1
		if s.Best != nil {
			best = *s.Best
		}
		return want{s.Matches, s.Won, s.Lost, s.Tied, best, s.Pits, s.Roem, s.Trumps, s.Made}
	}
	for name, w := range map[string]want{
		"Anna": {4, 1, 2, 1, 900, 1, 50, 4, 3},
		"Kees": {0, 0, 0, 0, -1, 1, 20, 0, 0},
		"Piet": {1, 1, 0, 0, 900, 0, 50, 1, 0},
		"Bram": {1, 1, 0, 0, 420, 1, 70, 1, 1},
	} {
		if g := got(r[name]); g != w {
			t.Errorf("%s: %+v, want %+v", name, g, w)
		}
	}
	if len(r) != 4 {
		t.Errorf("rows: %v", r)
	}
	if ai := ranking(t, root, "klaverjas", "against=ai"); ai["Anna"].Matches != 1 || ai["Anna"].Tied != 1 || len(ai) != 1 {
		t.Errorf("against the AI: %+v", ai)
	}
	if people := ranking(t, root, "klaverjas", "against=people"); people["Anna"].Matches != 3 || people["Anna"].Pits != 1 ||
		people["Anna"].Trumps != 2 || people["Bram"].Matches != 1 {
		t.Errorf("against people: %+v", people)
	}
}

// Toepen's Klassement: a win without a penalty point, a round won after
// a toep (an overtoep is none, a toep in a lost round fails), and claims
// of a vuile was let pass by all (one taken over by a new player in its
// round) or checked; a claim on armoede, shown, does not count. Bots get
// no row.
func TestKlassementToepen(t *testing.T) {
	round := func(id, at string, acts string, winner int) string {
		return rec("round", id, at, "hand", 1, "dealer", 3, "cards", []string{"AS", "KS", "QS", "JS"}, "acts", acts,
			"result", map[string]any{"winner": winner})
	}
	log := rec("match", "t1", at("10:00"), "players", []player{person(0, "Lotte"), bot(1), person(2, "Henk"), bot(3)}) +
		round("t1", at("10:05"), "2w 0w 1c0 2c0 3c0 3c0 0c1 0t 1a1 2a0 3a1 0AS", 0) +
		round("t1", at("10:10"), "1w 2c0 3c0 0c0 2t 3a1 0a0 1a1", 3) +
		round("t1", at("10:15"), "0t 2o 0a1", 2) +
		round("t1", at("10:20"), "3w 0t 1a1", 1) +
		rec("seat", "t1", at("10:21"), "hand", 5, "player", person(2, "Mies")) +
		round("t1", at("10:25"), "2w 3c0 0c0 1c0", 1) +
		rec("end", "t1", at("10:30"), "total", []int{0, 10, 11, 12}, "winner", 0)
	r := ranking(t, logs(t, map[string]string{"toepen/games-2026-11.jsonl": log}), "toepen", "")
	type want struct{ matches, won, lost, best, clean, toeps, washes int }
	for name, w := range map[string]want{
		"Lotte": {1, 1, 0, 0, 1, 1, 1},
		"Henk":  {0, 0, 0, -1, 0, 0, 0},
		"Mies":  {1, 0, 1, 11, 0, 0, 1},
	} {
		s := r[name]
		best := -1
		if s.Best != nil {
			best = *s.Best
		}
		if g := (want{s.Matches, s.Won, s.Lost, best, s.Clean, s.Toeps, s.Washes}); g != w {
			t.Errorf("%s: %+v, want %+v", name, g, w)
		}
	}
	if len(r) != 3 {
		t.Errorf("rows: %v", r)
	}
}

// A stand-in keeps the seat for the person it names, whether they came
// back or not (the log writes no record on their return): Anna, replaced
// at hand 2, has the match's win, the hands from then on, and the top
// score. A shared top with three players is a draw for the seats at the
// top and a loss for the one below. Milliseconds.
func TestStandInAndSharedTop(t *testing.T) {
	hand := func(id, at string, roem int) string {
		return rec("hand", id, at, "hand", 1, "result", map[string]any{"players": 4, "trumpBy": 0, "roem": []int{roem, 0}})
	}
	log := rec("match", "a1", at("10:00"), "players", []player{person(0, "Anna"), person(1, "Bram"), bot(2), bot(3)}) +
		hand("a1", at("10:05"), 20) +
		rec("seat", "a1", at("10:06"), "hand", 2, "player", player{Seat: 0, Name: "Anna", Bot: "invaller", Level: "normaal"}) +
		hand("a1", at("10:10"), 50) + hand("a1", at("10:15"), 100) +
		rec("end", "a1", at("10:20"), "total", []int{900, 700}, "winner", 0) +
		rec("match", "a2", at("11:00"), "players", []player{person(0, "Cor"), person(1, "Dina"), person(2, "Eva")}) +
		rec("end", "a2", at("11:20"), "total", []int{500, 500, 300}, "winner", -1)
	root := logs(t, map[string]string{"klaverjas/games-2026-11.jsonl": log})
	r := ranking(t, root, "klaverjas", "")
	if a := r["Anna"]; a.Matches != 1 || a.Won != 1 || a.Roem != 100 || a.Trumps != 3 {
		t.Errorf("Anna: %+v", a)
	}
	if r["Cor"].Tied != 1 || r["Dina"].Tied != 1 || r["Eva"].Lost != 1 || r["Eva"].Tied != 0 {
		t.Errorf("shared top: %+v %+v %+v", r["Cor"], r["Dina"], r["Eva"])
	}
	var o overview
	getJSON(t, testApp(t, root), "/api/stats", &o)
	if top := o.Games[0].Top; len(top) != 1 || top[0].Winners[0].Name != "Anna" || top[0].Winners[0].Bot != "" {
		t.Errorf("top: %+v", top)
	}
}

// A block or report, in a match or in the lobby, is no record of the
// match's own and does not lengthen it; the Feedback screen lists blocks
// and reports with the feedback, by the names of who blocked or reported
// whom, a report with its reason and text, while the statistics count only
// the feedback. Milliseconds.
func TestBlocks(t *testing.T) {
	block := func(id, at string, on bool) string {
		return rec("block", id, at, "room", "ABCD", "on", on, "by", person(0, "Anna"), "of", person(1, "Bram"))
	}
	log := block("", at("09:55"), true) +
		rec("match", "b1", at("10:00"), "room", "ABCD", "players", []player{person(0, "Anna"), person(1, "Bram")}) +
		rec("hand", "b1", at("10:05"), "hand", 1) +
		block("b1", at("10:30"), false) +
		rec("report", "b1", at("10:30"), "room", "ABCD", "reason", "grof", "text", "scheldt", "by", person(1, "Bram"), "of", person(0, "Anna"),
			"lines", []map[string]string{{"at": at("10:29"), "text": "regel"}}) +
		rec("feedback", "b1", at("10:31"), "name", "Anna", "text", "proef")
	h := testApp(t, logs(t, map[string]string{"proef/games-2026-11.jsonl": log}))
	var list struct{ Matches []row }
	getJSON(t, h, "/api/matches?game=proef", &list)
	if len(list.Matches) != 1 || list.Matches[0].Rounds != 1 || list.Matches[0].Secs != 300 || list.Matches[0].Feedback != 1 {
		t.Errorf("matches: %+v", list.Matches)
	}
	var notes struct {
		Feedback []note
		Total    int
	}
	getJSON(t, h, "/api/feedback?game=proef", &notes)
	want := []note{
		{Kind: "feedback", Game: "proef", Match: "b1", Name: "Anna", Text: "proef"},
		{Kind: "block", Game: "proef", Match: "b1", Room: "ABCD", Name: "Anna", Of: "Bram"},
		{Kind: "report", Game: "proef", Match: "b1", Room: "ABCD", Name: "Bram", Of: "Anna", Reason: "grof", Text: "scheldt"},
		{Kind: "block", Game: "proef", Room: "ABCD", Name: "Anna", Of: "Bram", On: true},
	}
	for i := range notes.Feedback {
		notes.Feedback[i].At = time.Time{}
	}
	if !slices.Equal(notes.Feedback, want) || notes.Total != 4 {
		t.Errorf("notes: %+v", notes)
	}
	var o overview
	getJSON(t, h, "/api/stats?game=proef", &o)
	if o.Feedback != 1 || o.Matches != 1 {
		t.Errorf("stats: %d matches, %d feedback", o.Matches, o.Feedback)
	}
}

// The Feedback screen holds the newest 1,000 notes and says how many
// there are, and a match's detail its first 10,000 lines, said to be cut.
// 1,005 notes and 10,005 lines; milliseconds.
func TestCaps(t *testing.T) {
	var fb, long strings.Builder
	fb.WriteString(rec("match", "f1", at("10:00"), "players", []player{person(0, "Anna")}))
	for i := range 1005 {
		fb.WriteString(rec("feedback", "f1", fmt.Sprintf("2026-11-10T10:%02d:%02dZ", i/60, i%60), "name", "Anna", "text", "proef"))
	}
	long.WriteString(rec("match", "abc1", at("10:00"), "players", []player{person(0, "Anna")}))
	for i := range 10004 {
		long.WriteString(rec("hand", "abc1", at("11:00"), "hand", i+1))
	}
	h := testApp(t, logs(t, map[string]string{"proef/games-2026-11.jsonl": fb.String(), "lang/games-2026-11.jsonl": long.String()}))
	var notes struct {
		Feedback []note
		Total    int
	}
	getJSON(t, h, "/api/feedback?game=proef", &notes)
	if len(notes.Feedback) != maxNotes || notes.Total != 1005 || notes.Feedback[0].At.Minute() != 16 {
		t.Errorf("feedback: %d of %d, newest %v", len(notes.Feedback), notes.Total, notes.Feedback[0].At)
	}
	var d detail
	getJSON(t, h, "/api/match/lang/abc1", &d)
	if len(d.Lines) != maxLines || !d.Cut || !strings.Contains(d.Lines[0], `"t":"match"`) {
		t.Errorf("lines: %d, cut %v", len(d.Lines), d.Cut)
	}
}

// unchecked settles the claims from voorhand and tells each asking from
// the next by the order of the seats: claims made out of that order;
// another time for a was; a claim on armoede (a seat on limit − 1), shown
// and asked of nobody; a checker of a real was who goes out, so is not
// asked again, beside a claim on armoede; a seat out of the match, which
// voorhand skips; the review's smallest case, where the claimant asked
// next never acts again. Four seats, dealer 3, limit 10, unless said; the
// engine's own answers are in TestUncheckedEngine.
func TestUnchecked(t *testing.T) {
	four, three := []string{"AS", "KS", "QS", "JS"}, []string{"AS", "KS", "QS"}
	for _, c := range []struct {
		acts    string
		cards   []string
		dealer  int
		start   []int
		armoede bool
		want    []int
	}{
		{"1w 2c0 3c0 0c0 1t", four, 3, nil, true, []int{1}},
		{"1w 2c0 3c1", four, 3, nil, true, nil},
		{"2w 0w 1c0 2c0 3c0 3c0 0c1", four, 3, nil, true, []int{0}},
		{"0w 1c0 2c0 3c0 0w 1c1", four, 3, nil, true, []int{0}},
		{"0w 2w 3c0 0c0 1c0 3t 0a1 1a1 2a1", four, 3, []int{9, 0, 0, 0}, true, []int{2}},
		// Seat 2, on 9 without armoede, checks seat 0's real was and goes out; seat 1's claim is put to seat 0 alone.
		{"0w 1w 2w 1c0 2c1 0c0", three, 2, []int{0, 0, 9}, false, []int{1}},
		// Seat 0 is on armoede, then checks seat 1's real was and goes out; seat 2's claim is put to seat 1.
		{"0w 1w 2w 2c0 0c1 1c0 1t 2a1", three, 2, []int{9, 0, 0}, true, []int{2}},
		// Seat 2 is out of the match: voorhand is 3, and seat 2 is never asked.
		{"0w 3w 0c0 1c0 1c0 3c0", []string{"AS", "KS", "", "JS"}, 1, nil, true, []int{3, 0}},
		// Claim 1 let through, seat 2's on armoede shown, claim 0 checked by seat 2 and caught.
		{"2w 0w 1w 2c0 0c0 1c0 2c1 1a1 2KS 1AS", three, 0, []int{0, 0, 9}, true, []int{1}},
		{"0w 1c0 2c0", three, 2, nil, true, []int{0}},
		{"", four, 3, nil, true, nil},
	} {
		if got := unchecked(c.acts, c.cards, c.dealer, c.start, 10, c.armoede); !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.acts, got, c.want)
		}
	}
}

// unchecked against rounds the toepen engine played, written as the
// server writes them (admin/testdata/claims.jsonl, made by a throwaway
// program outside the admin): the 33 rounds of 170,741 that an earlier
// rule got wrong, each with a claim on armoede, and 330 others with
// claims, each with the claims the engine itself let pass. 363 rounds;
// milliseconds.
func TestUncheckedEngine(t *testing.T) {
	b, err := os.ReadFile("testdata/claims.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var c struct {
			Dealer  int
			Cards   []string
			Acts    string
			Start   []int
			Limit   int
			Armoede bool
			Want    []int
		}
		if err := json.Unmarshal([]byte(l), &c); err != nil {
			t.Fatal(err)
		}
		n++
		if got := unchecked(c.Acts, c.Cards, c.Dealer, c.Start, c.Limit, c.Armoede); !slices.Equal(got, c.Want) && len(got)+len(c.Want) > 0 {
			t.Errorf("%s: %v, want %v", l, got, c.Want)
		}
	}
	if n < 300 {
		t.Errorf("%d rounds", n)
	}
}

// The Klassement keeps the 500 names with the most matches, the most
// first, and Statistieken's top five takes at least five matches, the
// most wins first, then the share won. 503 matches.
func TestKlassementCap(t *testing.T) {
	var b strings.Builder
	for i := range 503 {
		name := fmt.Sprintf("Speler %03d", i)
		if i < 3 {
			name = "Vaste"
		}
		id := fmt.Sprintf("p%03d", i)
		b.WriteString(rec("match", id, at("10:00"), "players", []player{person(0, name), bot(1)}))
		b.WriteString(rec("end", id, at("10:30"), "total", []int{10, 5}, "winner", 0))
	}
	var out struct{ Rows []standing }
	getJSON(t, testApp(t, logs(t, map[string]string{"proef/games-2026-11.jsonl": b.String()})), "/api/ranking/proef", &out)
	if len(out.Rows) != maxRows || out.Rows[0].Name != "Vaste" || out.Rows[0].Matches != 3 {
		t.Errorf("%d rows, first %+v", len(out.Rows), out.Rows[0])
	}
	s := func(name string, matches, won int) standing { return standing{Name: name, Matches: matches, Won: won} }
	got := []string{}
	for _, l := range leaders([]standing{s("A", 6, 4), s("B", 10, 4), s("C", 4, 4), s("D", 5, 5), s("E", 8, 1), s("F", 9, 2), s("G", 7, 3)}) {
		got = append(got, l.Name)
	}
	if strings.Join(got, "") != "DABGF" {
		t.Errorf("leaders %v", got)
	}
}

// A match's rounds are its records of the game's own type that occurs
// most, a review or a note of another type aside.
func TestRounds(t *testing.T) {
	m := &match{}
	for _, k := range []string{"notitie", "potje", "potje", "review", "potje"} {
		if i := slices.IndexFunc(m.own, func(x kind) bool { return x.t == k }); i >= 0 {
			m.own[i].n++
		} else {
			m.own = append(m.own, kind{k, 1})
		}
	}
	if m.rounds() != 3 || (&match{}).rounds() != 0 {
		t.Errorf("rounds %d", m.rounds())
	}
}

// Bezig: a match without end or close, a person at the table and a
// line in the last 30 minutes, none after now. In the first 30 minutes
// of December the month before is read; later only for a match that
// started in it and still writes. The newest match record gives the
// version, from an older month when the recent ones hold none.
func TestPlaying(t *testing.T) {
	nov, dec := "g/games-2026-11.jsonl", "g/games-2026-12.jsonl"
	p := func(name string) []player { return []player{person(0, name), bot(1)} }
	files := map[string]string{
		nov: rec("match", "a", "2026-11-30T23:30:00Z", "version", "v1", "players", p("Anna")) + // open, 25 minutes ago
			rec("round", "a", "2026-11-30T23:55:00Z") +
			rec("match", "b", "2026-11-30T22:00:00Z", "version", "v1", "players", p("Bram")) + // open, its line in December
			rec("match", "e", "2026-11-30T21:00:00Z", "version", "v1", "players", p("Els")) + // stale
			rec("round", "e", "2026-11-30T23:45:00Z") +
			rec("match", "h", "2026-11-30T23:58:00Z", "version", "v1", "players", p("Henk")), // open, and writes at 4:50
		dec: rec("round", "b", "2026-12-01T00:10:00Z") +
			rec("match", "c", "2026-12-01T00:00:00Z", "version", "v2", "players", p("Cor")) + // ended
			rec("end", "c", "2026-12-01T00:18:00Z", "total", []int{1, 0}, "winner", 0) +
			rec("match", "d", "2026-12-01T00:01:00Z", "version", "v2", "players", p("Dirk")) + // closed
			rec("close", "d", "2026-12-01T00:12:00Z", "hand", 1) +
			rec("match", "f", "2026-12-01T00:02:00Z", "version", "v2", "players", []player{bot(0), bot(1)}) + // bots only
			rec("round", "f", "2026-12-01T00:19:00Z") +
			rec("match", "g", "2026-12-01T00:05:00Z", "version", "v3", "players", []player{bot(0), bot(1)}) + // a person took a seat
			rec("seat", "g", "2026-12-01T00:10:00Z", "player", person(1, "Gerrit")) +
			rec("round", "h", "2026-12-01T04:50:00Z"),
	}
	root := logs(t, files)
	dir := filepath.Join(root, "g")
	months := []string{"2026-11", "2026-12"}
	for _, c := range []struct {
		now     string
		playing int
	}{
		{"2026-12-01T00:20:00Z", 4}, // a, b, g, h
		{"2026-12-01T05:00:00Z", 1}, // h
	} {
		now, _ := time.Parse(time.RFC3339, c.now)
		n, v, last, err := recent(dir, months, now)
		if err != nil || n != c.playing || v != "v3" || !last.Equal(time.Date(2026, 12, 1, 0, 5, 0, 0, time.UTC)) {
			t.Errorf("%s: %d in play, version %q of %v, %v", c.now, n, v, last, err)
		}
	}
	// No match record in December or November: the version of September's.
	root = logs(t, map[string]string{"g/games-2026-09.jsonl": rec("match", "s", "2026-09-30T10:00:00Z", "version", "v0", "players", p("Sien")),
		"g/games-2026-12.jsonl": rec("round", "s", "2026-12-01T10:00:00Z")})
	n, v, _, err := recent(filepath.Join(root, "g"), []string{"2026-09", "2026-12"}, time.Date(2026, 12, 1, 10, 5, 0, 0, time.UTC))
	if err != nil || n != 0 || v != "v0" {
		t.Errorf("September: %d, %q, %v", n, v, err)
	}
}

// Start over admin/testdata: every game's version and newest start, its
// matches of the day the page asks for, its files' size and time, and
// the machine.
func TestStart(t *testing.T) {
	var out struct {
		Games   []gameStart
		Machine machine
	}
	getJSON(t, testApp(t, "testdata"), "/api/start?from=2026-11-28T23:00:00Z&to=2026-11-29T23:00:00Z", &out)
	if len(out.Games) != 3 {
		t.Fatalf("games: %+v", out.Games)
	}
	for _, g := range out.Games {
		if g.Error != "" || g.Version == "" || g.Last.IsZero() || g.Bytes == 0 || g.Written.IsZero() {
			t.Errorf("%+v", g)
		}
	}
	if kj := out.Games[1]; kj.Game != "klaverjas" || kj.Today != 1 || kj.Version != "f2427b6" || kj.Playing != 0 {
		t.Errorf("klaverjas: %+v", kj)
	}
	if m := out.Machine; m.CPUs == 0 || len(m.Disks) != 1 || len(m.Disks[0].Games) != 3 || m.Disks[0].Size == 0 {
		t.Errorf("machine: %+v", m)
	}
}

// The machine's numbers from fixture files of /proc: uptime, the load
// averages, total and available memory, and one file system for two
// games; a file that is missing says so and leaves the rest.
func TestMachine(t *testing.T) {
	root := logs(t, map[string]string{"proc/uptime": "93784.51 300000.00\n", "proc/loadavg": "0.52 0.61 0.70 1/345 12345\n",
		"proc/meminfo":                "MemTotal:       32768000 kB\nMemFree:         1000000 kB\nMemAvailable:   16384000 kB\n",
		"games/a/games-2026-11.jsonl": "", "games/b/games-2026-11.jsonl": ""})
	a := newTestApp(t, filepath.Join(root, "games"))
	a.proc = filepath.Join(root, "proc")
	m := a.machine([]string{"a", "b"})
	if m.Uptime != 93784 || m.Load != 0.52 || m.Load15 != 0.70 || m.MemTotal != 32768000<<10 || m.MemFree != 16384000<<10 ||
		m.CPUs < 1 || len(m.Disks) != 1 || strings.Join(m.Disks[0].Games, ",") != "a,b" || m.Disks[0].Free > m.Disks[0].Size || m.Error != "" {
		t.Errorf("%+v", m)
	}
	os.Remove(filepath.Join(root, "proc/loadavg"))
	if m := a.machine([]string{"a"}); m.Error == "" || m.Uptime != 93784 || m.Load != 0 {
		t.Errorf("without loadavg: %+v", m)
	}
}

// deviceType names the kind of device of the common User-Agents, iPadOS's
// "Macintosh" as Mac, and others as overig; deviceFamily adds the browser.
func TestDevice(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1": "Safari · iPhone",
		"Mozilla/5.0 (iPad; CPU OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0.6778.73 Mobile/15E148 Safari/604.1":   "Chrome · iPad",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15":                   "Safari · Mac",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0":           "Edge · Windows",
		"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36":                         "Chrome · Android",
		"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0":                                                                  "Firefox · Linux",
		"Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36":                          "Chrome · overig",
		"curl/8.0": "overig · overig",
		"":         "",
	} {
		if got := deviceFamily(ua); got != want {
			t.Errorf("%q: %q, want %q", ua, got, want)
		}
	}
	if deviceType("") != "overig" {
		t.Error("no User-Agent")
	}
}
