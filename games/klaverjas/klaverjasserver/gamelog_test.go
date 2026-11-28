package klaverjasserver

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"jannie/games/klaverjas/game"
)

// TestGameLog plays a match of two people with the game log on, then gives
// feedback, and reads the log back: the match with its seed and who
// played, every hand with its cards and moves, the end, both reviews and
// the feedback (docs/server.md#game-log,
// games/klaverjas/README.md#game-log-records). With another person at
// the table a player asks no reasoning and gives no feedback about one
// decision; mark is an unknown message.
func TestGameLog(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srv, ts := newTestServerWith(t, newGradeAI(false), gameLog(dir))
	host := dial(t, ts)
	host.create("Host", map[string]any{"hands": 4, "seed": 4242}, false, false)
	guest := dial(t, ts)
	guest.join(host.code, "Gast", "")
	host.waitState("both seated", func(s *wire) bool { return s.Players[guest.seat] != nil && !s.Players[guest.seat].Bot })
	host.send(map[string]any{"t": "start"})
	playGame(t, rand.New(rand.NewPCG(21, 22)), 4, host, guest)
	s := host.waitState("the review", func(s *wire) bool { return s.Review != nil && !s.Review.Pending })
	// A seed chosen in the options is named at game over too, not at the start.
	start := "Het spel begint: 4 potjes, Utrechts/Amsterdams. Veel plezier!"
	if !slices.ContainsFunc(guest.chats, func(m chatMsg) bool { return m.Sys && m.Text == start }) {
		t.Errorf("no start line in %+v", guest.chats)
	}
	guest.waitChat("De seed van dit spel was 4242.")
	if s.Review.Seed != 4242 {
		t.Errorf("review seed %d, want 4242", s.Review.Seed)
	}
	played := s.Review.Replay[0].Tricks[0].Cards[0]
	host.send(map[string]any{"t": "mark", "hand": 1, "trick": 1, "seat": int(played.Seat), "card": played.Card.String()})
	host.waitError(errInvalid)
	host.send(map[string]any{"t": "why", "hand": 1, "trick": 1})
	host.waitError(errInvalid)

	host.send(map[string]any{"t": "feedback", "text": "Mooi spel.\n\nMaar  ♠A\tdaar?", "hand": 1, "trick": 2})
	host.waitType("saved")
	guest.send(map[string]any{"t": "feedback", "text": "   "})
	guest.waitError(errInvalid)
	guest.send(map[string]any{"t": "feedback", "text": "Alles goed"})
	guest.waitType("saved")

	srv.Shutdown(context.Background()) // the game log written out
	files, _ := filepath.Glob(filepath.Join(dir, "games-*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("game log files %v", files)
	}
	recs := readGameLog(t, files[0])
	kinds := map[string]int{}
	for _, r := range recs {
		kinds[r["t"].(string)]++
	}
	if kinds["match"] != 1 || kinds["hand"] != 4 || kinds["end"] != 1 || kinds["review"] != 2 || kinds["mark"] != 0 || kinds["feedback"] != 2 {
		t.Errorf("records %v", kinds)
	}
	for _, r := range recs {
		switch r["t"] {
		case "match":
			var m struct {
				logMatch
				Opts Options `json:"opts"`
			}
			remarshal(t, r, &m)
			if m.Seed != 4242 || m.Room != host.code || m.Opts.Seed != 4242 || len(m.Players) != 4 || m.Version != "dev" {
				t.Errorf("match record %+v", m)
			}
			for _, p := range m.Players {
				human := p.Seat == host.seat || p.Seat == guest.seat
				if human != (p.IP != "" && p.Device == "klaverjas-test/1.0" && p.Bot == "") || !human && (p.Bot == "" || p.Level != "normaal") {
					t.Errorf("player %+v", p)
				}
			}
		case "hand":
			var h logHand
			remarshal(t, r, &h)
			plays := 0
			for _, a := range strings.Fields(h.Acts) {
				if len(a) == 3 && a[1] != 't' && a[1] != 'b' {
					plays++
				}
			}
			all := ""
			for _, c := range h.Cards {
				all += c
			}
			if len(h.Cards) != 4 || len(all) != 64 || plays != 32 || h.Result.Players != 4 {
				t.Errorf("hand record %d: cards %v, %d plays in %q", h.Hand, h.Cards, plays, h.Acts)
			}
		case "review":
			var rv logReview
			remarshal(t, r, &rv)
			if rv.Review == nil || rv.Review.Pending || rv.Review.Replay != nil || rv.Review.Seed != 4242 {
				t.Errorf("review record %+v", rv)
			}
		case "feedback":
			var f logFeedback
			remarshal(t, r, &f)
			if f.Name == "Host" && (f.Text != "Mooi spel.\nMaar ♠A daar?" || f.Hand != 0 || f.Trick != 0 || f.By != nil || f.Device != "klaverjas-test/1.0") {
				t.Errorf("feedback record %+v", f)
			}
		}
	}
}

func readGameLog(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var r map[string]any
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, r)
	}
	return out
}

func remarshal(t *testing.T, from map[string]any, to any) {
	t.Helper()
	b, _ := json.Marshal(from)
	if err := json.Unmarshal(b, to); err != nil {
		t.Fatal(err)
	}
}

// TestSeedDeals: the same seed deals the same cards, first dealer and
// turned suit included, and another seed others.
func TestSeedDeals(t *testing.T) {
	t.Parallel()
	s, ts, _ := newTestServer(t)
	deal := func(seed int) (dealtCards, game.Seat, game.Suit) {
		c := dial(t, ts)
		c.create("A", map[string]any{"seed": seed}, false, true)
		var dc dealtCards
		var dealer game.Seat
		var turned game.Suit
		s.run(t, c.code, func(p *play) { dc, dealer, turned = p.dealt, p.deal.Dealer(), p.deal.Turned() })
		return dc, dealer, turned
	}
	d1, dealer1, turned1 := deal(77)
	d2, dealer2, turned2 := deal(77)
	if dealer1 != dealer2 || turned1 != turned2 {
		t.Errorf("dealers %v %v, turned %v %v", dealer1, dealer2, turned1, turned2)
	}
	for i := range d1.hands {
		if !slices.Equal(d1.hands[i], d2.hands[i]) {
			t.Errorf("seat %d: %v, then %v", i, d1.hands[i], d2.hands[i])
		}
	}
	d3, _, _ := deal(78)
	if slices.Equal(d1.hands[0], d3.hands[0]) {
		t.Error("another seed deals the same cards")
	}
}

// TestSeedAtEnd: a seed the server draws reaches nobody before game over,
// in no message at all, and the chat names it then; a rematch draws a new
// one and keeps it as well (docs/server.md#the-seed).
func TestSeedAtEnd(t *testing.T) {
	t.Parallel()
	srv, ts, _ := newTestServer(t)
	host := dial(t, ts)
	host.keep = true
	host.create("Host", map[string]any{"hands": 4}, false, false)
	guest := dial(t, ts)
	guest.keep = true
	guest.join(host.code, "Gast", "")
	host.waitState("both seated", func(s *wire) bool { return s.Players[guest.seat] != nil && !s.Players[guest.seat].Bot })
	host.send(map[string]any{"t": "start"})
	rng := rand.New(rand.NewPCG(31, 32))
	var seeds []uint64
	for match := 1; match <= 2; match++ {
		if match > 1 {
			host.send(map[string]any{"t": "rematch"})
			host.waitEvent("deal")
			guest.waitEvent("deal")
		}
		playGame(t, rng, 4, host, guest)
		var seed uint64
		srv.run(t, host.code, func(p *play) { seed = p.t.Seed() })
		seeds = append(seeds, seed)
		for _, c := range []*tclient{host, guest} {
			c.waitChat(fmt.Sprintf("De seed van dit spel was %d.", seed))
			checkSeedAtEnd(t, c, match, seed)
		}
	}
	if seeds[0] == seeds[1] {
		t.Errorf("the rematch dealt from seed %d again", seeds[0])
	}
}

// checkSeedAtEnd checks the messages c kept: none before its n-th update
// with event gameOver names seed as a number, and a system line after it
// does. A seed of four digits or fewer (one in 100000) may be a score or a
// count: it is not looked for then.
func checkSeedAtEnd(t *testing.T, c *tclient, n int, seed uint64) {
	t.Helper()
	msgs := c.kept
	num := regexp.MustCompile(`(^|[^0-9])` + strconv.FormatUint(seed, 10) + `([^0-9]|$)`)
	line := fmt.Sprintf("De seed van dit spel was %d.", seed)
	over := 0
	for k, m := range msgs {
		if m.T == "update" && m.evType() == "gameOver" {
			if over++; over == n {
				for _, after := range msgs[k+1:] {
					var cm chatMsg
					if after.T == "chat" && json.Unmarshal(after.Msg, &cm) == nil && cm.Sys && cm.Text == line {
						return
					}
				}
				t.Errorf("seat %d: no line %q after game over %d", c.seat, line, n)
				return
			}
		}
		if seed >= 10000 && num.Match(m.raw) {
			t.Errorf("seat %d: seed %d before game over %d: %s", c.seat, seed, n, m.raw)
			return
		}
	}
	t.Errorf("seat %d: no game over %d in %d messages", c.seat, n, len(msgs))
}
