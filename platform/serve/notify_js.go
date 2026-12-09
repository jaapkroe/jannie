//go:build js

package serve

import "log/slog"

// notifier, built for js/wasm (an app's engine, which never calls Run),
// is none: nobody is mailed.
func notifier(string, *slog.Logger) func(kind string, record any) { return nil }
