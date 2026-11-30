//go:build js

package serve

import (
	"log/slog"
	"os"
	"syscall/js"

	"jannie/platform/server"
)

// Main, built for js/wasm, is the game's engine in an app: the same server
// without HTTP, in a worker beside the app's page (docs/app.md#the-engine).
// It sets globalThis.engine = {version, connect(recv, closed)}, where
// connect opens a connection like a websocket's and returns {send(text),
// close()}, or null; recv(text) gets each message for the page and
// closed() is called once the connection ends. It then runs until the
// worker ends. -fast is the one flag it reads (go.argv).
func Main(site Site, version string, game server.Game) {
	f, _ := Parse(site.Game, os.Args[1:])
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	srv := server.New(server.Config{Game: game, Fast: f.Fast, Version: version, Logger: log})
	connect := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 2 {
			return js.Null()
		}
		recv, closed := args[0], args[1]
		var l *server.LocalConn
		send := js.FuncOf(func(_ js.Value, a []js.Value) any {
			if len(a) > 0 {
				l.Send([]byte(a[0].String()))
			}
			return nil
		})
		end := js.FuncOf(func(js.Value, []js.Value) any {
			l.Close()
			return nil
		})
		// After closed() the page must not call send or close again: they
		// are released.
		l = srv.Connect(func(b []byte) { recv.Invoke(string(b)) }, func() {
			closed.Invoke()
			send.Release()
			end.Release()
		})
		if l == nil {
			send.Release()
			end.Release()
			return js.Null()
		}
		return js.ValueOf(map[string]any{"send": send, "close": end})
	})
	js.Global().Set("engine", js.ValueOf(map[string]any{"version": version, "connect": connect}))
	select {}
}
