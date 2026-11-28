package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// TestGameLogClosed: writes after close are dropped, and a nil log takes
// any write.
func TestGameLogClosed(t *testing.T) {
	t.Parallel()
	g := newGameLog(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	g.write(logEnd{T: "end"})
	g.close()
	g.write(logEnd{T: "end"}) // must not panic
	g.close()
	var none *gameLog
	none.write(logEnd{T: "end"})
	none.close()
}

// TestGameLogRetention: the writer keeps the current month and the eleven
// before it, at its start and as time goes on; other files stay.
func TestGameLogRetention(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"games-2025-09.jsonl", "games-2025-10.jsonl", "games-2025-11.jsonl", "games-2026-10.jsonl", "games-x.jsonl", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files := func() []string {
		es, _ := os.ReadDir(dir)
		var out []string
		for _, e := range es {
			out = append(out, e.Name())
		}
		return out
	}
	var mu sync.Mutex
	at := time.Date(2026, 10, 31, 23, 0, 0, 0, time.UTC)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	g := startGameLog(dir, slog.New(slog.NewTextHandler(io.Discard, nil)), clock)
	g.write(map[string]string{"t": "test"}) // after the prune at the start
	g.close()
	if got, want := files(), []string{"games-2025-11.jsonl", "games-2026-10.jsonl", "games-x.jsonl", "notes.txt"}; !slices.Equal(got, want) {
		t.Errorf("on 31 Oct 2026: %v, want %v", got, want)
	}
	// A month later the oldest month goes; the prune is the same one the
	// writer runs every pruneEvery.
	mu.Lock()
	at = time.Date(2026, 11, 1, 0, 30, 0, 0, time.UTC)
	mu.Unlock()
	g.prune()
	if got, want := files(), []string{"games-2026-10.jsonl", "games-x.jsonl", "notes.txt"}; !slices.Equal(got, want) {
		t.Errorf("on 1 Nov 2026: %v, want %v", got, want)
	}
}

// TestSeedOption: a seed is a number from 1 to 999999999; null or 0 means a
// new seed per match.
func TestSeedOption(t *testing.T) {
	t.Parallel()
	x := &extPlay{g: testGame{}}
	for _, tc := range []struct {
		raw  string
		want int
		ok   bool
	}{
		{`4242`, 4242, true},
		{`null`, 0, true},
		{`0`, 0, true},
		{`999999999`, 999999999, true},
		{`1000000000`, 0, false},
		{`-1`, 0, false},
		{`"12"`, 0, false},
		{`1.5`, 0, false},
	} {
		p, err := x.tableOpts(map[string]json.RawMessage{"seed": json.RawMessage(tc.raw)}, false)
		if (err == nil) != tc.ok || tc.ok && (p.Seed == nil || *p.Seed != tc.want) {
			t.Errorf("%s: patch %v, err %v", tc.raw, p.Seed, err)
		}
	}
}

// TestDrawnSeeds: a match without a chosen seed draws its own, 1 to
// 999999999, another for every match.
func TestDrawnSeeds(t *testing.T) {
	t.Parallel()
	s, ts := newTestServer(t)
	seed := func() uint64 {
		c := dial(t, ts)
		c.create("A", nil, false, true)
		var n uint64
		r := roomOf(t, s, c.code)
		call(r, func() { n = r.seed })
		return n
	}
	if a, b := seed(), seed(); a == b || a < 1 || a > maxSeed || b < 1 || b > maxSeed {
		t.Errorf("drawn seeds %d and %d", a, b)
	}
}
