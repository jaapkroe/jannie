package server

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
)

// localQueue is how many messages from the page may wait for the reader; a
// page that sends more at once is disconnected, as a websocket would be by
// the rate limit.
const localQueue = 64

var errLocalClosed = errors.New("local connection closed")

// LocalConn is a connection from a page in the same process: an app's
// engine, the server in a worker beside the app's page
// (docs/app.md#the-engine). It speaks the websocket protocol without the
// websocket. Each one counts as an address of its own, so the limits per
// address, made for a public server, do not add up on one device.
type LocalConn struct{ p *localPipe }

// localPipe is a LocalConn as its client sees it.
type localPipe struct {
	in     chan []byte
	done   chan struct{}
	once   sync.Once
	recv   func([]byte)
	closed func()
	limit  atomic.Int64
}

// localConns numbers the local connections, for their addresses.
var localConns atomic.Uint64

// Connect opens a connection for a page in the same process. recv gets
// each message for the page, in order, on the connection's writer
// goroutine, and must not keep msg; closed is called once when the
// connection ends, from either side. Connect returns nil while the server
// shuts down.
func (s *Server) Connect(recv func(msg []byte), closed func()) *LocalConn {
	s.janitorO.Do(func() { go s.janitor() })
	p := &localPipe{in: make(chan []byte, localQueue), done: make(chan struct{}), recv: recv, closed: closed}
	p.limit.Store(maxMessageBytes)
	c := newClient(s, p, fmt.Sprintf("local-%d", localConns.Add(1)), "app")
	if !s.register(c) {
		return nil
	}
	go s.serve(c)
	return &LocalConn{p}
}

// Send hands the server a message from the page; it never blocks, and the
// server keeps msg. A message that does not fit the queue ends the
// connection.
func (l *LocalConn) Send(msg []byte) {
	select {
	case <-l.p.done:
	case l.p.in <- msg:
	default:
		l.p.shut()
	}
}

// Close ends the connection from the page's side.
func (l *LocalConn) Close() { l.p.shut() }

func (p *localPipe) shut() {
	p.once.Do(func() {
		close(p.done)
		p.closed()
	})
}

func (p *localPipe) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	select {
	case b := <-p.in:
		if int64(len(b)) > p.limit.Load() {
			p.shut()
			return 0, nil, errLocalClosed
		}
		return websocket.MessageText, b, nil
	case <-p.done:
		return 0, nil, errLocalClosed
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
}

func (p *localPipe) Write(_ context.Context, _ websocket.MessageType, b []byte) error {
	select {
	case <-p.done:
		return errLocalClosed
	default:
	}
	p.recv(b)
	return nil
}

// Ping answers at once: the page is in the same process.
func (p *localPipe) Ping(context.Context) error { return nil }

func (p *localPipe) Close(websocket.StatusCode, string) error { p.shut(); return nil }
func (p *localPipe) CloseNow() error                          { p.shut(); return nil }
func (p *localPipe) SetReadLimit(n int64)                     { p.limit.Store(n) }
