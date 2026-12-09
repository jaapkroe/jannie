package server

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// bans is the owner's ban file, bans.txt in the game log's directory
// (docs/server.md#the-ban-file): a device key (key:<32 hex digits>), an
// address or a range of addresses per line, # comments and blank lines
// left out. An address is turned away when its websocket opens, a key at
// create and join. The file is read when it is first needed and again
// when its time or size changed, looked at no more than once every
// bansEvery. A nil *bans bans nothing (no game log, as in an app's
// engine).
type bans struct {
	path  string
	log   *slog.Logger
	every time.Duration // bansEvery; tests may change it before use

	mu      sync.Mutex
	checked time.Time // when the file was last looked at
	mtime   time.Time // of the file as read
	size    int64
	failed  bool // the file could not be read (said once in the log)
	keys    map[string]bool
	nets    []netip.Prefix
}

const bansEvery = 10 * time.Second

// newBans is the ban file in dir, nil when dir is "".
func newBans(dir string, log *slog.Logger) *bans {
	if dir == "" {
		return nil
	}
	return &bans{path: filepath.Join(dir, "bans.txt"), log: log, every: bansEvery}
}

// key reports whether device key k is banned; "" never is.
func (b *bans) key(k string) bool {
	if b == nil || k == "" {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fresh(time.Now())
	return b.keys[k]
}

// ip reports whether the client address ip is banned.
func (b *bans) ip(ip string) bool {
	if b == nil {
		return false
	}
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap().WithZone("")
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fresh(time.Now())
	for _, p := range b.nets {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// fresh reads the file again when it changed, looking at it at most once
// every b.every; b.mu must be held. A file that is not there bans nothing.
func (b *bans) fresh(now time.Time) {
	if !b.checked.IsZero() && now.Sub(b.checked) < b.every {
		return
	}
	b.checked = now
	fi, err := os.Stat(b.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		b.mtime, b.size, b.failed, b.keys, b.nets = time.Time{}, 0, false, nil, nil
		return
	case err == nil && fi.ModTime().Equal(b.mtime) && fi.Size() == b.size && !b.failed:
		return
	}
	var data []byte
	if err == nil {
		data, err = os.ReadFile(b.path)
	}
	if err != nil {
		if !b.failed {
			b.log.Error("bans: cannot read the file", "file", b.path, "err", err.Error())
		}
		b.failed = true
		return
	}
	b.mtime, b.size, b.failed = fi.ModTime(), fi.Size(), false
	b.keys, b.nets = map[string]bool{}, nil
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line, _, _ := strings.Cut(sc.Text(), "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if k, ok := strings.CutPrefix(line, "key:"); ok && keyOf(&inMsg{Key: k}) != "" {
			b.keys[k] = true
		} else if p, ok := addrRange(line); ok {
			b.nets = append(b.nets, p)
		} else {
			b.log.Warn("bans: a line that is no key or address", "line", n)
		}
	}
	b.log.Info("bans read", "keys", len(b.keys), "addresses", len(b.nets))
}

// addrRange reads an address (198.51.100.7, 2001:db8::7) or a range of
// them (198.51.100.0/24, 2001:db8::/64).
func addrRange(s string) (netip.Prefix, bool) {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked(), true
	}
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return netip.Prefix{}, false
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), true
}
