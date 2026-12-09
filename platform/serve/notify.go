//go:build !js

package serve

import (
	"log/slog"

	"jannie/platform/mail"
)

// notifier is the server.Config.Notify of game's server: the owner gets
// each report and block by mail (platform/mail). It is in a file of its
// own, so an app's engine, built for js/wasm, links no mail or SMTP.
func notifier(game string, log *slog.Logger) func(kind string, record any) {
	return mail.New(game, log).Notify
}
