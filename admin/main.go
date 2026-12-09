// Command admin is the owner's page over every game's log
// (docs/admin.md): statistics, the matches, one match's records, the
// feedback and the reports, read from the game log files in each game's
// volume. It bans by the reports, in each game's ban file, and tells the
// owner of them through ntfy. It is no game and imports nothing of the
// module, so a change here restarts no game's pod.
//
//	ADMIN_AUTH=<hex SHA-256 of the token> admin -addr 127.0.0.1:18099 -games admin/testdata [-web admin/web]
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"
)

// version is the commit the admin was built from (-ldflags), "dev" from source.
var version = "dev"

func main() {
	fs := flag.NewFlagSet("admin", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	games := fs.String("games", "/games", "the directory with one directory per game, each holding that game's log")
	web := fs.String("web", "", "serve the page from this directory instead of the embedded one (development)")
	health := fs.Bool("healthcheck", false, "check /api/health on -addr and exit 0 (healthy) or 1")
	secrets := fs.String("secrets", secretsDir, "the directory of the ntfy settings, ntfy-url and ntfy-token (docs/admin.md#notifications); none: no notifications")
	poll := fs.Duration("poll", 10*time.Second, "how often to look for new reports")
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if *health {
		os.Exit(healthcheck(*addr))
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	a, err := newApp(*games, *web, os.Getenv("ADMIN_AUTH"), os.Getenv("ADMIN_EXCLUDE"))
	if err != nil {
		log.Error("admin: " + err.Error())
		os.Exit(2)
	}
	a.log = log
	switch n, err := loadNtfy(*secrets, log); {
	case err != nil:
		log.Error("ntfy: the settings cannot be used, so no notifications", "dir", *secrets, "err", err.Error())
	case n == nil:
		log.Info("ntfy: no settings, so no notifications", "dir", *secrets)
	default:
		log.Info("ntfy: settings read")
		go n.run()
		a.notify = n.tell
	}
	go a.watchLoop(*poll)
	hs := &http.Server{
		Addr:              *addr,
		Handler:           a.handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	log.Info("admin listening", "addr", *addr, "games", *games, "version", version)
	if err := hs.ListenAndServe(); err != nil {
		log.Error("admin failed", "err", err.Error())
		os.Exit(1)
	}
}

// healthcheck asks the admin at addr for /api/health (the image has no
// curl): 0 when healthy, else 1. As platform/serve's Healthcheck, which
// the admin cannot import.
func healthcheck(addr string) int {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://" + net.JoinHostPort(host, port) + "/api/health")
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
