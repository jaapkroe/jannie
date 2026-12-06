//go:build !js

package serve

import (
	"encoding/json"
	"errors"
	"io"
	"sync"

	"jannie/platform/server"
)

// engineMsg is a message between an app's page and its native engine: the
// worker's messages (platform/app/web/engine-worker.js). To the engine:
// open, send (Data the protocol's text) and close; from it: open (Data
// whether it opened), msg (Data the text) and close.
type engineMsg struct {
	Op   string `json:"op"`
	ID   int64  `json:"id"`
	Data any    `json:"data,omitempty"`
}

// RunEngine serves srv as an app's native engine
// (docs/app.md#the-native-engine): no HTTP, the page's connections as
// messages read from in and written to out, one JSON object each, one a
// line. It returns nil when in ends (the shell is gone), or the error of a
// message that cannot be read or written.
func RunEngine(srv *server.Server, in io.Reader, out io.Writer) error {
	var (
		outMu  sync.Mutex
		outErr error
		connMu sync.Mutex
		// conns has an id from its open on; nil until Connect returns.
		conns = map[int64]*server.LocalConn{}
	)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	// write needs outMu held.
	write := func(m engineMsg) {
		if outErr == nil {
			outErr = enc.Encode(m)
		}
	}
	dec := json.NewDecoder(in)
	for {
		var m struct {
			Op   string `json:"op"`
			ID   int64  `json:"id"`
			Data string `json:"data"`
		}
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		outMu.Lock()
		err := outErr
		outMu.Unlock()
		if err != nil {
			return err
		}
		connMu.Lock()
		l, known := conns[m.ID]
		connMu.Unlock()
		switch m.Op {
		case "open":
			if known {
				continue
			}
			id := m.ID
			connMu.Lock()
			conns[id] = nil
			connMu.Unlock()
			// The open is written before anything else of the connection:
			// its messages and its close wait for outMu.
			outMu.Lock()
			l := srv.Connect(func(b []byte) {
				outMu.Lock()
				write(engineMsg{Op: "msg", ID: id, Data: string(b)})
				outMu.Unlock()
			}, func() {
				connMu.Lock()
				delete(conns, id)
				connMu.Unlock()
				outMu.Lock()
				write(engineMsg{Op: "close", ID: id})
				outMu.Unlock()
			})
			connMu.Lock()
			if _, still := conns[id]; still {
				if l == nil {
					delete(conns, id)
				} else {
					conns[id] = l
				}
			}
			connMu.Unlock()
			write(engineMsg{Op: "open", ID: id, Data: l != nil})
			outMu.Unlock()
		case "send":
			if l != nil {
				l.Send([]byte(m.Data))
			}
		case "close":
			if l != nil {
				l.Close()
			}
		}
	}
}
