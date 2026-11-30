//go:build !js

package serve

import (
	"errors"
	"flag"
	"log/slog"
	"os"

	"jannie/platform/server"
)

// Main is a game server's main: it serves game for site as the command
// line says, version being the server's (set by -ldflags), and exits.
func Main(site Site, version string, game server.Game) {
	f, err := Parse(site.Game, os.Args[1:])
	switch {
	case errors.Is(err, flag.ErrHelp):
		os.Exit(0)
	case err != nil:
		os.Exit(2)
	}
	if f.Healthcheck {
		os.Exit(Healthcheck(f.Addr))
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)
	if err := Run(log, site, version, game, f); err != nil {
		log.Error("server failed", "err", err.Error())
		os.Exit(1)
	}
}
