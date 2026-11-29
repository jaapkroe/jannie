package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

//go:embed web
var embedded embed.FS

// app is the admin: where the games' logs are, the page, the token's hash
// and the names left out of the statistics.
type app struct {
	root    string // one directory per game
	files   fs.FS  // the page
	auth    [sha256.Size]byte
	exclude map[string]bool // fold()ed names (ADMIN_EXCLUDE)
}

// newApp is the admin over root's games; auth is the hex SHA-256 of the
// token, exclude a comma-separated list of the owner's own names, and web
// a directory to serve the page from instead of the embedded one.
func newApp(root, web, auth, exclude string) (*app, error) {
	a := &app{root: root, exclude: map[string]bool{}}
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
// anything (docs/admin.md#protection).
func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/games", a.serveGames)
	mux.HandleFunc("GET /api/overview", a.serveOverview)
	mux.HandleFunc("GET /api/matches", a.serveMatches)
	mux.HandleFunc("POST /api/search", a.serveSearch)
	mux.HandleFunc("GET /api/match/{game}/{id}", a.serveMatch)
	mux.HandleFunc("GET /api/feedback", a.serveFeedback)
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

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// filter is what a list asks for: a game (empty: every one), the period
// [from, to) of the matches' start, a page's offset and a search.
type filter struct {
	Game   string    `json:"game"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Offset int       `json:"offset"`
	Q      string    `json:"q"`
}

// query reads a request's filter from its URL. Every API request is
// refused with another key (handler), so a name or an address can never
// travel in a URL, which the proxy logs (docs/admin.md#protection); a
// search is a POST.
func query(r *http.Request) (filter, error) {
	var f filter
	var err error
	for k, v := range r.URL.Query() {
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

func (a *app) serveOverview(w http.ResponseWriter, r *http.Request) {
	f, _ := query(r) // handler refused a bad one
	games, ok := a.games(w, f)
	if !ok {
		return
	}
	out := []*stats{}
	for _, g := range games {
		out = append(out, a.overview(g, f))
	}
	writeJSON(w, map[string]any{"games": out})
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
		http.Error(w, "Het logboek van "+game+" is niet leesbaar.", http.StatusInternalServerError)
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
