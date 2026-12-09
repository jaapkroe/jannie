package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// admin/testdata holds synthetic logs of klaverjas (October and November
// 2026, across the DST change; tables of four, three and two, a draw, a
// seat that changed hands), toepen (penalty totals, the winner fewest)
// and a made-up third game, hartenjagen: made-up names, documentation
// addresses, generic User-Agents. "Eigenaar" plays the owner. Every test
// here takes milliseconds.

const token = "proef-token"

// newTestApp is the admin over root with the token and "Eigenaar" as the
// owner's name, its clock at 29 November 2026, 14:10 UTC.
func newTestApp(t *testing.T, root string) *app {
	t.Helper()
	sum := sha256.Sum256([]byte(token))
	a, err := newApp(root, "", hex.EncodeToString(sum[:]), " eigenaar ,")
	if err != nil {
		t.Fatal(err)
	}
	a.now = func() time.Time { return time.Date(2026, 11, 29, 14, 10, 0, 0, time.UTC) }
	return a
}

func testApp(t *testing.T, root string) http.Handler { return newTestApp(t, root).handler() }

// do sends a request to h, with the token unless pass says otherwise, and
// a JSON body when body is not empty.
func do(h http.Handler, method, url, pass, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	if pass != "" {
		r.SetBasicAuth("beheer", pass)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const nov = "from=2026-11-01T00:00:00Z&to=2026-12-01T00:00:00Z"

// routes are a request to every route of the admin, the page included.
var routes = [][3]string{
	{"GET", "/", ""}, {"GET", "/js/main.js", ""}, {"GET", "/api/games", ""}, {"GET", "/api/start?" + nov, ""},
	{"GET", "/api/stats?" + nov, ""}, {"GET", "/api/ranking/klaverjas?" + nov, ""}, {"GET", "/api/matches?" + nov, ""},
	{"GET", "/api/feedback?" + nov, ""}, {"POST", "/api/search", `{"q":"Anna"}`}, {"GET", "/api/match/klaverjas/0123456789ab", ""},
	{"GET", "/api/reports", ""}, {"POST", "/api/ban", unknownKey}, {"POST", "/api/lift", unknownKey},
}

// unknownKey is a ban or a lift of a key that admin/testdata neither names
// nor bans, so a route's test changes no ban file.
const unknownKey = `{"game":"klaverjas","key":"0000000000000000000000000000000f"}`

// Every route but /api/health refuses without the token and with a wrong
// one, asking for Basic credentials; /api/health says only that it is up.
func TestAuth(t *testing.T) {
	h := testApp(t, "testdata")
	for _, rt := range routes {
		for _, pass := range []string{"", "fout", token + " "} {
			w := do(h, rt[0], rt[1], pass, rt[2])
			if w.Code != http.StatusUnauthorized || !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic ") {
				t.Errorf("%s %s with %q: %d %q", rt[0], rt[1], pass, w.Code, w.Header().Get("WWW-Authenticate"))
			}
		}
		if w := do(h, rt[0], rt[1], token, rt[2]); w.Code == http.StatusUnauthorized {
			t.Errorf("%s %s with the token: %d", rt[0], rt[1], w.Code)
		}
	}
	if w := do(h, "GET", "/api/health", "", ""); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"ok":true}` {
		t.Errorf("/api/health: %d %q", w.Code, w.Body.String())
	}
}

// Every answer, a refusal included, has the security headers; the API's
// are never stored, and no answer allows another origin.
func TestHeaders(t *testing.T) {
	h := testApp(t, "testdata")
	for _, c := range []struct{ url, pass, cache string }{
		{"/", token, "no-cache"}, {"/api/games", token, "no-store"}, {"/api/games", "", "no-store"}, {"/api/health", "", "no-store"},
	} {
		w := do(h, "GET", c.url, c.pass, "")
		for k, v := range map[string]string{"Content-Security-Policy": csp, "X-Content-Type-Options": "nosniff",
			"Referrer-Policy": "no-referrer", "Cache-Control": c.cache, "Access-Control-Allow-Origin": ""} {
			if got := w.Header().Get(k); got != v {
				t.Errorf("%s (token %v): %s %q, want %q", c.url, c.pass != "", k, got, v)
			}
		}
	}
	if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Error(csp)
	}
}

// A POST from another site is refused, and so is one that is not JSON or
// longer than 64 KiB; the same POST from the page itself is answered.
func TestPost(t *testing.T) {
	h := testApp(t, "testdata")
	body := `{"q":"Anna","from":"2026-11-01T00:00:00Z","to":"2026-12-01T00:00:00Z"}`
	if w := do(h, "POST", "/api/search", token, body, "Sec-Fetch-Site", "cross-site"); w.Code != http.StatusForbidden {
		t.Errorf("cross-site: %d", w.Code)
	}
	if w := do(h, "POST", "/api/search", token, body, "Content-Type", "text/plain"); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain: %d", w.Code)
	}
	if w := do(h, "POST", "/api/search", token, body, "Sec-Fetch-Site", "same-origin"); w.Code != 200 {
		t.Errorf("same-origin: %d %s", w.Code, w.Body)
	}
	if w := do(h, "POST", "/api/search", token, `{"q":"`+strings.Repeat("a", 64<<10)+`"}`); w.Code != http.StatusBadRequest {
		t.Errorf("over 64 KiB: %d", w.Code)
	}
	if w := do(h, "GET", "/api/search?q=Anna", token, ""); w.Code == 200 {
		t.Errorf("GET /api/search: %d", w.Code)
	}
}

// The API's URLs take only game, from, to, offset and against (people or
// ai), each once: a name or an address in a query is refused on every
// route, so none can end up in a URL.
func TestNoNameInQuery(t *testing.T) {
	h := testApp(t, "testdata")
	for _, rt := range routes {
		if !strings.HasPrefix(rt[1], "/api/") {
			continue
		}
		path, _, _ := strings.Cut(rt[1], "?")
		for _, q := range []string{"q=Anna", "name=Anna", "ip=192.0.2.10", "game=klaverjas&naam=Anna", "game=klaverjas&game=Anna",
			"against=Anna", "against=ai&against=people", "name=Anna%zz", "q;=Anna"} {
			if w := do(h, rt[0], path+"?"+q, token, rt[2]); w.Code != http.StatusBadRequest {
				t.Errorf("%s %s?%s: %d", rt[0], path, q, w.Code)
			}
		}
	}
	for _, path := range []string{"/api/start", "/api/stats", "/api/ranking/klaverjas", "/api/matches", "/api/feedback"} {
		if w := do(h, "GET", path+"?game=klaverjas&"+nov+"&offset=0&against=ai", token, ""); w.Code != 200 {
			t.Errorf("%s with the filters: %d", path, w.Code)
		}
	}
}

// The reader takes a line longer than its buffer, skips one longer than
// maxLine and goes on after it, and skips a last line without "\n".
func TestEachLine(t *testing.T) {
	long := strings.Repeat("x", 200<<10)
	tooLong := strings.Repeat("y", maxLine+1)
	var got []string
	eachLine(strings.NewReader("a\n"+long+"\n"+tooLong+"\nb\n\npartial"), func(b []byte) { got = append(got, string(b)) })
	if len(got) != 4 || got[0] != "a" || got[1] != long || got[2] != "b" || got[3] != "" {
		t.Errorf("lines %d: %.20q", len(got), got)
	}
}

// read takes the writers' lines by their start, a game's unknown record
// included (only its start), decodes a line in another order in full,
// keeps an old shape's other fields, and refuses what is no record.
func TestRead(t *testing.T) {
	for _, c := range []struct {
		line   string
		ok     bool
		t      string
		hand   int
		player string
	}{
		{`{"t":"potje","match":"ab12","at":"2026-11-03T10:00:00.5Z","hand":3,"cards":["7SAS"]}`, true, "potje", 0, ""},
		{`{"t":"onbekend","match":"ab12","at":"2026-11-03T10:00:00Z"}`, true, "onbekend", 0, ""},
		{`{"at":"2026-11-03T10:00:00Z","match":"ab12","t":"seat","hand":2,"player":{"seat":1,"name":"Kees"}}`, true, "seat", 2, "Kees"},
		{`{"t":"seat","match":"ab12","at":"2026-11-03T10:00:00Z","hand":"twee","player":{"seat":1,"name":"Kees"}}`, true, "seat", 0, "Kees"},
		{`{"t":"hand","match":"ab12"`, false, "", 0, ""},
		{`{"t":"hand"}`, false, "hand", 0, ""},
		{`niets`, false, "", 0, ""},
	} {
		r, ok := read([]byte(c.line))
		name := ""
		if r.Player != nil {
			name = r.Player.Name
		}
		if ok != c.ok || ok && (r.T != c.t || r.Hand != c.hand || name != c.player || r.At.IsZero()) {
			t.Errorf("%s: %v %+v", c.line, ok, r)
		}
	}
}

func getJSON(t *testing.T, h http.Handler, url string, v any) {
	t.Helper()
	w := do(h, "GET", url, token, "")
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", url, w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatal(err)
	}
}

// The statistics per game and month against the counts of
// admin/testdata: matches, finished, the owner's left out, the feedback,
// and a match of 31 October whose end is in November's file; the hours
// add up, the median and the players are there, and every person counts
// one device per match.
func TestStats(t *testing.T) {
	h := testApp(t, "testdata")
	type want struct{ matches, finished, own, feedback int }
	for _, c := range []struct {
		game, month string
		want
	}{
		{"klaverjas", "from=2026-10-01T00:00:00Z&to=2026-11-01T00:00:00Z", want{13, 10, 1, 1}},
		{"klaverjas", nov, want{24, 18, 0, 2}},
		{"toepen", nov, want{18, 12, 0, 0}},
		{"hartenjagen", nov, want{10, 8, 0, 1}},
	} {
		var o overview
		getJSON(t, h, "/api/stats?game="+c.game+"&"+c.month, &o)
		got := want{o.Matches, o.Finished, o.Own, o.Feedback}
		if len(o.Games) != 1 || got != c.want || o.Games[0].Error != "" || o.Games[0].Matches != o.Matches {
			t.Errorf("%s %s: %+v, want %+v (%+v)", c.game, c.month, got, c.want, o.Games)
		}
		hours, devices := 0, 0
		for _, n := range o.Games[0].Hours {
			hours += n
		}
		for _, n := range o.Devices {
			devices += n
		}
		if hours != o.Matches || o.Median <= 0 || o.Players == 0 || devices < o.Matches {
			t.Errorf("%s: hours %d, median %d, players %d, devices %v", c.game, hours, o.Median, o.Players, o.Devices)
		}
	}
	var o overview
	getJSON(t, h, "/api/stats?"+nov, &o)
	if len(o.Games) != 3 || o.Games[0].Game != "hartenjagen" || o.Matches != 52 || !o.Games[2].Low || o.Games[1].Low ||
		len(o.Games[1].Top) != topScores || len(o.Games[2].Top) == 0 {
		t.Errorf("every game: %d matches, %+v", o.Matches, o.Games)
	}
}

// A name search finds the matches of that name, case aside, the owner's
// included; an address search those of that address; both sum them up.
func TestSearch(t *testing.T) {
	h := testApp(t, "testdata")
	search := func(q string) (out struct {
		Total   int
		Matches []row
		Summary summary
	}) {
		w := do(h, "POST", "/api/search", token, `{"q":"`+q+`"}`)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body)
		}
		return out
	}
	own := search(" EIGENAAR")
	if own.Total != 2 || own.Summary.Kind != "name" || own.Summary.Others != 1 || own.Summary.PerGame["toepen"] != 1 {
		t.Errorf("Eigenaar: %+v", own)
	}
	// Written another way than the log's 2001:db8:0:1::7.
	ip := search("2001:DB8:0:1:0:0:0:7")
	if ip.Total == 0 || ip.Summary.Kind != "address" || ip.Summary.Others != 1 || !ip.Summary.First.Before(ip.Summary.Last) {
		t.Errorf("2001:db8:0:1::7: %+v", ip.Summary)
	}
	if shared := search("198.51.100.25"); shared.Summary.Others != 2 {
		t.Errorf("198.51.100.25, two names: %+v", shared.Summary)
	}
	// Piet's seat went to a stand-in AI and back: the row counts the AIs
	// of the match record, two, and Kees, who took a seat later.
	for _, m := range search("Piet").Matches {
		if m.ID != "64484fa2b006" {
			continue
		}
		bots, names := 0, []string{}
		for _, p := range m.Players {
			if p.Bot != "" {
				bots++
			} else {
				names = append(names, p.Name)
			}
		}
		if bots != 2 || strings.Join(names, ",") != "Anna,Piet,Kees,Piet" {
			t.Errorf("row of 64484fa2b006: %d AIs, people %v", bots, names)
		}
	}
	for _, m := range ip.Matches {
		for _, p := range m.Players {
			if p.IP != "" || p.Device != "" {
				t.Errorf("a list shows an address or device: %+v", p)
			}
		}
	}
}

// A match's detail holds every line of it, from both months of the match
// that crossed into November, and its players with their devices.
func TestMatchDetail(t *testing.T) {
	h := testApp(t, "testdata")
	oct, err := os.ReadFile("testdata/klaverjas/games-2026-10.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var last record
	for _, l := range bytes.Split(bytes.TrimSpace(oct), []byte("\n")) {
		if r, _ := read(l); r.T == "match" {
			last = r
		}
	}
	var d detail
	getJSON(t, h, "/api/match/klaverjas/"+last.Match, &d)
	months := map[string]bool{}
	for _, l := range d.Lines {
		r, _ := read([]byte(l))
		months[r.At.Format("2006-01")] = true
	}
	if !months["2026-10"] || !months["2026-11"] || !strings.Contains(d.Lines[len(d.Lines)-1], `"t":"review"`) ||
		len(d.Players) != 4 || d.Players[0].IP == "" || d.Players[0].Family == "" {
		t.Errorf("detail: months %v, players %+v", months, d.Players)
	}
	for _, url := range []string{"/api/match/klaverjas/0123456789ab", "/api/match/klaverjas/..%2Fx", "/api/match/bestaatniet/" + last.Match} {
		if w := do(h, "GET", url, token, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", url, w.Code)
		}
	}
}

// The admin reads only a game's month files: never toepen's scores/,
// whose sheets hold the hosts' tokens, nor a file linked from the
// directory, nor a game's directory that is a link. A game whose
// directory cannot be read says so in Dutch in its own block; the OS's
// words go to the admin's log only.
func TestOnlyMonthFiles(t *testing.T) {
	root := t.TempDir()
	game := filepath.Join(root, "toepen")
	line := `{"t":"match","match":"aa11","room":"ABCD","at":"2026-11-02T10:00:00Z","players":[{"seat":0,"name":"Anna"}]}` + "\n"
	secret := strings.Replace(line, "Anna", "geheim-token", 1)
	for name, text := range map[string]string{"games-2026-11.jsonl": line, "scores/ABCD.json": `{"token":"geheim-token"}`,
		"scores/games-2026-11.jsonl": secret, "elders/x.jsonl": secret} {
		os.MkdirAll(filepath.Dir(filepath.Join(game, name)), 0o755)
		os.WriteFile(filepath.Join(game, name), []byte(text), 0o644)
	}
	os.Symlink(filepath.Join(game, "elders/x.jsonl"), filepath.Join(game, "games-2026-10.jsonl"))
	os.Symlink(game, filepath.Join(root, "kwijt"))
	h := testApp(t, root)
	all := ""
	for _, rt := range append(routes, [3]string{"POST", "/api/search", `{"q":"geheim-token"}`},
		[3]string{"GET", "/api/match/toepen/aa11", ""}, [3]string{"GET", "/api/stats", ""}, [3]string{"GET", "/api/start", ""}) {
		all += do(h, rt[0], rt[1], token, rt[2]).Body.String()
	}
	if strings.Contains(all, "geheim") || !strings.Contains(all, "Anna") {
		t.Errorf("answers: %s", all)
	}
	var out overview
	getJSON(t, h, "/api/stats", &out)
	if len(out.Games) != 1 || out.Games[0].Game != "toepen" || out.Games[0].Matches != 1 {
		t.Errorf("games: %+v", out.Games)
	}
	if e := newTestApp(t, root).overview([]string{"weg"}, filter{}).Games[0].Error; e != "Niet gevonden." {
		t.Errorf("an unreadable game: %q", e)
	}
}

// The list pages by a hundred, newest first, from any offset, a huge or a
// negative one included; it leaves out and counts the owner's matches,
// and so do the statistics, whose Feedback counts all feedback written
// in the period, the owner's too, as the Feedback screen lists it. 150
// matches; milliseconds.
func TestPaging(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := range 150 {
		name := "Anna"
		if i%50 == 7 {
			name = "Eigenaar"
		}
		at := time.Date(2026, 11, 1, 0, i, 0, 0, time.UTC).Format(time.RFC3339)
		fmt.Fprintf(&b, `{"t":"match","match":"%04d","room":"ABCD","at":"%s","players":[{"seat":0,"name":"%s"}]}`+"\n", i, at, name)
		if i%50 == 7 {
			fmt.Fprintf(&b, `{"t":"feedback","match":"%04d","at":"%s","name":"Eigenaar","text":"proef"}`+"\n", i, at)
		}
	}
	os.MkdirAll(filepath.Join(root, "proef"), 0o755)
	os.WriteFile(filepath.Join(root, "proef", "games-2026-11.jsonl"), []byte(b.String()), 0o644)
	h := testApp(t, root)
	for _, c := range []struct {
		offset      string
		rows        int
		first, last string
	}{
		{"0", 100, "0149", "0048"}, {"100", 47, "0047", "0000"}, {"146", 1, "0000", "0000"},
		{"147", 0, "", ""}, {"9223372036854775807", 0, "", ""}, {"-5", 100, "0149", "0048"},
	} {
		var out struct {
			Total, Own int
			Matches    []row
		}
		getJSON(t, h, "/api/matches?offset="+c.offset, &out)
		first, last := "", ""
		if n := len(out.Matches); n > 0 {
			first, last = out.Matches[0].ID, out.Matches[n-1].ID
		}
		if out.Total != 147 || out.Own != 3 || len(out.Matches) != c.rows || first != c.first || last != c.last {
			t.Errorf("offset %s: total %d, own %d, %d rows %s..%s", c.offset, out.Total, out.Own, len(out.Matches), first, last)
		}
	}
	var out overview
	getJSON(t, h, "/api/stats", &out)
	if out.Matches != 147 || out.Own != 3 || out.Feedback != 3 {
		t.Errorf("stats: %d matches, %d own, %d feedback", out.Matches, out.Own, out.Feedback)
	}
}
