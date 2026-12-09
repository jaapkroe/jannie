package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

//go:embed web
var embedded embed.FS

// app is the admin: where the games' logs are, the page, the token's hash,
// the names left out of the statistics, for Start the clock and where the
// machine's numbers are read, and the watch over the reports with whom it
// tells of them.
type app struct {
	root    string // one directory per game
	files   fs.FS  // the page
	auth    [sha256.Size]byte
	exclude map[string]bool // fold()ed names (ADMIN_EXCLUDE)
	now     func() time.Time
	proc    string // /proc
	log     *slog.Logger
	watch   watch
	notify  func(notice) // nil: nobody is told (no ntfy settings)
}

// newApp is the admin over root's games; auth is the hex SHA-256 of the
// token, exclude a comma-separated list of the owner's own names, and web
// a directory to serve the page from instead of the embedded one.
func newApp(root, web, auth, exclude string) (*app, error) {
	a := &app{root: root, exclude: map[string]bool{}, now: time.Now, proc: "/proc", log: slog.New(slog.DiscardHandler)}
	b, err := hex.DecodeString(strings.TrimSpace(auth))
	if err != nil || len(b) != sha256.Size {
		return nil, errors.New("ADMIN_AUTH must be the hex SHA-256 of the token (docs/admin.md#protection)")
	}
	copy(a.auth[:], b)
	for _, n := range strings.Split(exclude, ",") {
		if n = fold(n); n != "" {
			a.exclude[n] = true
		}
	}
	if web != "" {
		a.files = os.DirFS(web)
	} else if a.files, err = fs.Sub(embedded, "web"); err != nil {
		return nil, err
	}
	return a, nil
}

// csp allows the page its own scripts, styles and requests, and nothing
// else (docs/admin.md#protection).
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// handler serves the page and its API: every request but /api/health
// needs the token, a POST must be same-origin JSON, and no GET changes
// anything but the ban files, as the rule holds (docs/admin.md#protection).
func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/games", a.serveGames)
	mux.HandleFunc("GET /api/start", a.serveStart)
	mux.HandleFunc("GET /api/stats", a.serveStats)
	mux.HandleFunc("GET /api/ranking/{game}", a.serveRanking)
	mux.HandleFunc("GET /api/matches", a.serveMatches)
	mux.HandleFunc("POST /api/search", a.serveSearch)
	mux.HandleFunc("GET /api/match/{game}/{id}", a.serveMatch)
	mux.HandleFunc("GET /api/feedback", a.serveFeedback)
	mux.HandleFunc("GET /api/reports", a.serveReports)
	mux.HandleFunc("POST /api/ban", a.serveBan)
	mux.HandleFunc("POST /api/lift", a.serveLift)
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Onbekende vraag.", http.StatusNotFound)
	})
	mux.Handle("GET /", http.FileServerFS(a.files))
	guarded := http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := query(r); err != nil && strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, "Onbekende vraag.", http.StatusBadRequest)
			return
		}
		if r.Method == http.MethodPost {
			if t, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); t != "application/json" {
				http.Error(w, "Alleen JSON.", http.StatusUnsupportedMediaType)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		}
		mux.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		} else {
			h.Set("Cache-Control", "no-cache")
		}
		if r.URL.Path == "/api/health" {
			writeJSON(w, map[string]bool{"ok": true})
			return
		}
		if !a.authorized(r) {
			h.Set("WWW-Authenticate", `Basic realm="Jannie beheer", charset="UTF-8"`)
			http.Error(w, "Niet ingelogd.", http.StatusUnauthorized)
			return
		}
		guarded.ServeHTTP(w, r)
	})
}

// authorized reports whether r carries the token as its Basic password
// (any user name), compared by hash in constant time.
func (a *app) authorized(r *http.Request) bool {
	_, pass, ok := r.BasicAuth()
	sum := sha256.Sum256([]byte(pass))
	return ok && subtle.ConstantTimeCompare(sum[:], a.auth[:]) == 1
}

// unreadable writes why game's log cannot be read, the OS's own words,
// to the admin's log, and gives the reason in short and in Dutch, for the
// page to put under or after the game's name: "Geen leesrecht.".
func (a *app) unreadable(game string, err error) string {
	a.log.Warn("a game's log cannot be read", "game", game, "err", err.Error())
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "Geen leesrecht."
	case errors.Is(err, fs.ErrNotExist):
		return "Niet gevonden."
	}
	return "De reden staat in het log van de beheerpagina."
}

// unreadableLine is the whole sentence, for an answer that is nothing
// else: "Het logboek van Klaverjas is niet leesbaar. Geen leesrecht."
func (a *app) unreadableLine(game string, err error) string {
	return "Het logboek van " + gameTitle(game) + " is niet leesbaar. " + a.unreadable(game, err)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// filter is what a request asks for: a game (empty: every one), the
// period [from, to) of the matches' start, a page's offset, a search,
// and for the Klassement the matches against people or the AI alone.
type filter struct {
	Game    string    `json:"game"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Offset  int       `json:"offset"`
	Q       string    `json:"q"`
	Against string    `json:"-"` // "", "people" or "ai"
}

// query reads a request's filter from its URL. Every API request is
// refused with another key, or against with another value (handler), so
// a name or an address can never travel in a URL, which the proxy logs
// (docs/admin.md#protection); a search is a POST.
func query(r *http.Request) (filter, error) {
	var f filter
	vals, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return f, err // a pair Query would drop, as "q;=Anna"
	}
	for k, v := range vals {
		s := v[0]
		if len(v) != 1 {
			return f, errors.New(k)
		}
		switch k {
		case "game":
			f.Game = s
		case "from":
			f.From, err = time.Parse(time.RFC3339, s)
		case "to":
			f.To, err = time.Parse(time.RFC3339, s)
		case "offset":
			f.Offset, err = strconv.Atoi(s)
		case "against":
			if f.Against = s; s != "people" && s != "ai" {
				err = errors.New(k)
			}
		default:
			err = errors.New(k)
		}
		if err != nil {
			return f, err
		}
	}
	return f, nil
}

// games is the games of f: every directory under the root with a game's
// name, or the one f names (404 when it is none).
func (a *app) games(w http.ResponseWriter, f filter) ([]string, bool) {
	all, err := gameDirs(a.root)
	if err != nil {
		a.log.Warn("the games' directory cannot be read", "err", err.Error())
		http.Error(w, "De map met de logboeken is niet leesbaar.", http.StatusInternalServerError)
		return nil, false
	}
	if f.Game == "" {
		return all, true
	}
	for _, g := range all {
		if g == f.Game {
			return []string{g}, true
		}
	}
	http.Error(w, "Onbekend spel.", http.StatusNotFound)
	return nil, false
}

func (a *app) serveGames(w http.ResponseWriter, r *http.Request) {
	if g, ok := a.games(w, filter{}); ok {
		writeJSON(w, map[string]any{"version": version, "games": g})
	}
}

// serveStart answers Start: every game's card, with the matches of the
// period the page calls today, and the machine.
func (a *app) serveStart(w http.ResponseWriter, r *http.Request) {
	f, _ := query(r) // handler refused a bad one
	games, ok := a.games(w, f)
	if !ok {
		return
	}
	now := a.now()
	out := []gameStart{}
	for _, g := range games {
		out = append(out, a.start(g, f, now))
	}
	writeJSON(w, map[string]any{"version": version, "games": out, "machine": a.machine(games)})
}

func (a *app) serveStats(w http.ResponseWriter, r *http.Request) {
	f, _ := query(r) // handler refused a bad one
	if games, ok := a.games(w, f); ok {
		writeJSON(w, a.overview(games, f))
	}
}

// serveRanking answers a game's Klassement, its low flag with it.
func (a *app) serveRanking(w http.ResponseWriter, r *http.Request) {
	f, _ := query(r)             // handler refused a bad one
	f.Game = r.PathValue("game") // never empty: a wildcard takes a whole segment
	if _, ok := a.games(w, f); !ok {
		return
	}
	rows, err := a.ranking(f.Game, f)
	if err != nil {
		http.Error(w, a.unreadableLine(f.Game, err), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"game": f.Game, "low": lowScores[f.Game], "rows": rows})
}

func (a *app) serveMatches(w http.ResponseWriter, r *http.Request) {
	f, _ := query(r) // handler refused a bad one
	a.list(w, f)
}

func (a *app) serveSearch(w http.ResponseWriter, r *http.Request) {
	var f filter
	if err := json.NewDecoder(r.Body).Decode(&f); err != nil || strings.TrimSpace(f.Q) == "" {
		http.Error(w, "Onbekende vraag.", http.StatusBadRequest)
		return
	}
	a.list(w, f)
}

func (a *app) serveMatch(w http.ResponseWriter, r *http.Request) {
	game, id := r.PathValue("game"), r.PathValue("id")
	if game == "" {
		http.Error(w, "Onbekend spel.", http.StatusNotFound)
		return
	}
	if _, ok := a.games(w, filter{Game: game}); !ok {
		return
	}
	d, err := matchDetail(a.dir(game), game, id)
	switch {
	case err != nil:
		http.Error(w, a.unreadableLine(game, err), http.StatusInternalServerError)
	case d == nil:
		http.Error(w, "Geen partij met die id.", http.StatusNotFound)
	default:
		writeJSON(w, d)
	}
}

func (a *app) serveFeedback(w http.ResponseWriter, r *http.Request) {
	f, _ := query(r) // handler refused a bad one
	games, ok := a.games(w, f)
	if !ok {
		return
	}
	writeJSON(w, a.feedback(games, f))
}
