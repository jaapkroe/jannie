package server

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeBans writes the ban file in dir with its time set to at, so a
// rewrite within the same second is seen as a change.
func writeBans(t *testing.T, dir, text string, at time.Time) {
	t.Helper()
	p := filepath.Join(dir, "bans.txt")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// TestBansFile: the ban file holds keys, addresses and ranges, with
// comments, blank lines and lines it does not know left out; an address
// matches as v4, mapped into v6, or in a v6 range. It is looked at again
// only after the interval, read again when its time changed, and bans
// nothing once gone; no game log, no bans. Microseconds.
func TestBansFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	b := newBans(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	b.every = time.Hour
	if b.key(keyA) || b.ip("10.9.9.9") {
		t.Fatal("banned without a file")
	}
	b.checked = time.Time{}
	t0 := time.Now().Add(-time.Hour)
	writeBans(t, dir, "# Kees, 9 december\nkey:"+keyB+"  # na een melding\n\n10.9.9.9\n2001:db8:1::/64\nkey:XYZ\nonzin\n", t0)
	for _, c := range []struct {
		what   string
		banned bool
	}{
		{"key " + keyB, true}, {"key " + keyA, false}, {"key ", false},
		{"10.9.9.9", true}, {"::ffff:10.9.9.9", true}, {"10.9.9.8", false},
		{"2001:db8:1::5", true}, {"2001:db8:2::5", false}, {"geen adres", false},
	} {
		var got bool
		if k, ok := strings.CutPrefix(c.what, "key "); ok {
			got = b.key(k)
		} else {
			got = b.ip(c.what)
		}
		if got != c.banned {
			t.Errorf("%s: banned %v", c.what, got)
		}
	}
	// Changed: not seen before the interval is up, then read again.
	writeBans(t, dir, "key:"+keyA+"\n", t0.Add(time.Minute))
	if !b.key(keyB) || b.key(keyA) {
		t.Error("read again before the interval was up")
	}
	b.checked = time.Time{}
	if b.key(keyB) || !b.key(keyA) || b.ip("10.9.9.9") {
		t.Error("not read again after a change")
	}
	os.Remove(filepath.Join(dir, "bans.txt"))
	b.checked = time.Time{}
	if b.key(keyA) {
		t.Error("banned after the file went")
	}
	none := newBans("", nil)
	if none.key(keyA) || none.ip("10.9.9.9") {
		t.Error("banned without a game log")
	}
}

// TestBanned: an address of the ban file gets geweerd as its websocket
// opens, and the connection closes; a key of it gets geweerd at create and
// join, also a join with a seat token, and joins once its line is gone.
// Lobby; well under a second.
func TestBanned(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, ts := newTestServer(t, func(s *Server) {
		s.bans = newBans(dir, s.log)
		s.bans.every = 0
	})
	t0 := time.Now().Add(-time.Hour)
	writeBans(t, dir, "10.9.9.9\nkey:"+keyB+"\n", t0)
	for _, ip := range []string{"10.9.9.9", "::ffff:10.9.9.9"} {
		c, err := dialErr(ts, ip)
		if err != nil {
			t.Fatal(err)
		}
		c.t = t
		if e := c.waitError(errBanned); e.errMsg() != msgBanned {
			t.Errorf("%s: %q", ip, e.errMsg())
		}
		select {
		case _, open := <-c.in:
			if open {
				t.Errorf("%s: more after the error", ip)
			}
		case <-time.After(2 * time.Second):
			t.Errorf("%s: still open", ip)
		}
	}

	a := dial(t, ts)
	a.createKey("Anna", keyA)
	b := dial(t, ts)
	b.send(map[string]any{"t": "create", "name": "Bram", "key": keyB})
	b.waitError(errBanned)
	b.send(map[string]any{"t": "join", "code": a.code, "name": "Bram", "key": keyB})
	b.waitError(errBanned)
	b.send(map[string]any{"t": "join", "code": a.code, "name": "Anna", "token": a.token, "key": keyB})
	b.waitError(errBanned)
	writeBans(t, dir, "10.9.9.9\n", t0.Add(time.Minute))
	b.joinKey(a.code, "Bram", "", keyB)
}
