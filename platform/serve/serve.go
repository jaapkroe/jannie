// Package serve is what the game servers' mains share (cmd/klaverjas,
// cmd/toepen): the flags, running the server and shutting it down
// gracefully, the health check the container runs, and, for development,
// the frontend (-static). One process serves one game at one address.
package serve

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"jannie/platform/mail"
	"jannie/platform/server"
)

// Site is one game's site.
type Site struct {
	Game  string // the game: its folder under games/ or extra/ (-static), and its name in the log ("klaverjas")
	Title string // the site's name, in the title of the 404 page ("Klaverjas")
	Verb  string // the 404 page's way back: "Terug naar klaverjassen"
	// Extras are services the site runs besides the game's table (toepen:
	// its score sheets), made from the flags when the server starts; their
	// Origins include the apps' (AppOrigins), as the table's do.
	Extras func(log *slog.Logger, f Flags) []Extra
	// MinAppBuild is the oldest build of the game's app whose page the
	// server still speaks with (server.Config.MinAppBuild); 0 refuses none.
	MinAppBuild int
}

// Extra is a service besides the table: its handler at Path (under /api/,
// which nginx passes on, websockets too), and its shutdown.
type Extra struct {
	Path     string
	Handler  http.Handler
	Shutdown func(context.Context)
}

// Flags are the command line of a game server.
type Flags struct {
	Addr        string   // listen address
	Static      string   // the repository, whose platform/web and the game's web/ are served too (development); "": none
	Fast        bool     // scale every game delay by 0.05 (tests)
	Games       string   // the directory of the game log (docs/server.md#game-log); "": none
	Origins     []string // websocket Origin patterns besides the request host
	Healthcheck bool     // check /api/health on Addr and exit
	Engine      bool     // be an app's native engine: messages on stdin and stdout, no HTTP (docs/app.md#the-native-engine)
}

type origins []string

func (o *origins) String() string     { return strings.Join(*o, ",") }
func (o *origins) Set(s string) error { *o = append(*o, s); return nil }

// Parse reads the flags of args (os.Args[1:]).
func Parse(name string, args []string) (Flags, error) {
	var f Flags
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.StringVar(&f.Addr, "addr", "127.0.0.1:8081", "listen address")
	fs.StringVar(&f.Static, "static", "", "also serve the frontend from this repository: platform/web and the game's web/ (development)")
	fs.BoolVar(&f.Fast, "fast", false, "scale all game delays by 0.05 (tests)")
	fs.BoolVar(&f.Healthcheck, "healthcheck", false, "check /api/health on -addr and exit 0 (healthy) or 1")
	fs.StringVar(&f.Games, "games", "", "keep the game log (docs/server.md#game-log) in this directory; empty keeps none")
	fs.Var((*origins)(&f.Origins), "origin", "allowed websocket Origin host pattern besides the request host (repeatable)")
	fs.BoolVar(&f.Engine, "engine", false, "be an app's native engine: serve the page's connections as messages on stdin and stdout, without HTTP")
	err := fs.Parse(args)
	return f, err
}

// AppOrigins are the websocket origins of the game's apps, which every
// server allows besides its own host and -origin (docs/app.md#tables-from-the-app):
// Android's asset loader, and the iOS shell's scheme, whose host is the
// game's name.
func AppOrigins(game string) []string {
	return []string{"appassets.androidplatform.net", game}
}

// NewEngine is the server of an app's engine (docs/app.md#the-engine), in
// a worker or native: no game log, warnings to stderr, -fast as the flags
// say.
func NewEngine(f Flags, version string, game server.Game) *server.Server {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	return server.New(server.Config{Game: game, Fast: f.Fast, Version: version, Logger: log})
}

// Run serves game until SIGINT or SIGTERM, then shuts down: the players
// are told the server restarts, and connections get a few seconds to
// finish. Reports and blocks are mailed to the owner when the mail's
// settings are mounted (platform/mail).
func Run(log *slog.Logger, site Site, version string, game server.Game, f Flags) error {
	f.Origins = append(AppOrigins(site.Game), f.Origins...)
	var static http.Handler
	if f.Static != "" {
		h, err := StaticHandler(f.Static, site)
		if err != nil {
			return err
		}
		static = h
	}
	srv := server.New(server.Config{
		Game:           game,
		Fast:           f.Fast,
		AllowedOrigins: f.Origins,
		Version:        version,
		Logger:         log,
		GameLog:        f.Games,
		MinAppBuild:    site.MinAppBuild,
		Notify:         mail.New(site.Game, log).Notify,
	})
	api := srv.Handler()
	mux := http.NewServeMux()
	mux.Handle("/ws", api)
	mux.Handle("/api/", api)
	var extras []Extra
	if site.Extras != nil {
		extras = site.Extras(log, f)
	}
	for _, x := range extras {
		mux.Handle(x.Path, x.Handler)
	}
	if static != nil {
		mux.Handle("/", static)
	} else {
		mux.Handle("/", http.NotFoundHandler())
	}

	hs := &http.Server{
		Addr:              f.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	ln, err := net.Listen("tcp", f.Addr)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	log.Info(site.Game+" listening", "addr", ln.Addr().String(), "version", version, "fast", f.Fast, "static", f.Static != "")

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	srv.Shutdown(sctx)
	for _, x := range extras {
		if x.Shutdown != nil {
			x.Shutdown(sctx)
		}
	}
	if err := hs.Shutdown(sctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

// Healthcheck asks the running server at addr for /api/health (the image
// has no curl): 0 when healthy, else 1.
func Healthcheck(addr string) int {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/api/health")
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	var h struct {
		OK bool `json:"ok"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&h) != nil || !h.OK {
		fmt.Fprintln(os.Stderr, "healthcheck: unhealthy, status", resp.StatusCode)
		return 1
	}
	return 0
}
