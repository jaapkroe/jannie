package klaverjasserver

import (
	"encoding/json"
	"errors"

	"jannie/games/klaverjas/game"
	"jannie/platform/server"
)

// Options are the room settings chosen by the host
// (games/klaverjas/README.md#options), the table's (players, ai, tempo,
// seed) among klaverjas's own: the state's opts, the match record's, and
// what a match plays by.
type Options struct {
	Players   int            `json:"players"`
	Hands     int            `json:"hands"`
	TrumpMode game.TrumpMode `json:"trumpMode"`
	Rules     game.Rules     `json:"rules"`
	AI        string         `json:"ai"`
	Tempo     string         `json:"tempo"`
	Open      bool           `json:"open"`
	Lesson    string         `json:"lesson"`         // training: the lesson Juf Jannie gives (lesson.go); "": vrij spelen
	Tips      bool           `json:"tips"`           // training: a hint on every turn and an explanation after every trick
	Signals   game.Signals   `json:"signals"`        // the table's agreements on signals (games/klaverjas/README.md#seinen-signals)
	Roem      string         `json:"roem,omitempty"` // how roem is written: roemAuto (left out), roemIedereen or roemEigen (roem.go)
	Seed      int            `json:"seed"`           // 1..999999999: every match deals the same cards; 0: a new seed per match
}

// roomOpts are klaverjas's own options of a room (server.GameOptions),
// and what the room keeps over its matches: whether it is a training
// table, and how many lesson steps it numbered.
type roomOpts struct {
	Hands     int
	TrumpMode game.TrumpMode
	Rules     game.Rules
	Open      bool
	Lesson    string
	Tips      bool
	Signals   game.Signals
	Roem      string

	training bool // a training table (Open)
	lessonN  int  // lesson steps numbered in this room: a rematch goes on counting
}

// baseRoomOpts are the defaults before the rules of training (fix).
func baseRoomOpts() roomOpts {
	return roomOpts{Hands: 16, TrumpMode: game.Utrechts, Rules: game.Amsterdams, Tips: true, Signals: game.DefaultSignals}
}

// defaultRoomOpts are the options of a new room: outside training no
// tips.
func defaultRoomOpts() *roomOpts {
	o := baseRoomOpts()
	o.fix()
	return &o
}

// flat is o with the table's options t.
func (o *roomOpts) flat(t server.TableOpts) Options {
	return Options{Players: t.Players, Hands: o.Hands, TrumpMode: o.TrumpMode, Rules: o.Rules, AI: t.AI, Tempo: t.Tempo,
		Open: o.Open, Lesson: o.Lesson, Tips: o.Tips, Signals: o.Signals, Roem: o.Roem, Seed: t.Seed}
}

// Wire is the state's opts.
func (o *roomOpts) Wire(t server.TableOpts) any { return o.flat(t) }

// fix keeps what belongs to training to its rooms: outside it no lesson,
// no tips and no open cards. In it roem is written automatically, a
// lesson has its own length, and the lesson on signals always something
// to teach: agreements (and bots that signal: Open).
func (o *roomOpts) fix() {
	if !o.training {
		o.Lesson, o.Tips, o.Open = "", false, false
		return
	}
	o.Roem = roemAuto
	if o.Lesson != "" {
		o.Hands = lessonLength
	}
	if o.Lesson == planSeinen && o.Signals == (game.Signals{}) {
		o.Signals = game.DefaultSignals
	}
}

var (
	validHands   = map[int]bool{4: true, 8: true, 12: true, 16: true, 20: true, 24: true}
	validLessons = map[string]bool{"": true, planBasis: true, planRoem: true, planSeinen: true}
	validRoem    = map[string]bool{"automatisch": true, roemIedereen: true, roemEigen: true}
)

// Set applies klaverjas's keys of fields, then the rules of training
// (fix). With lenient, invalid values are skipped (create: stale settings
// must not block a new game); otherwise the first invalid value is an
// error with a Dutch message and nothing changes.
func (o *roomOpts) Set(fields map[string]json.RawMessage, lenient bool) error {
	n := *o
	fail := func(msg string) error {
		if lenient {
			return nil
		}
		return errors.New(msg)
	}
	for key, val := range fields {
		var err error
		switch key {
		case "hands":
			var h int
			if json.Unmarshal(val, &h) != nil || !validHands[h] {
				err = fail("Kies 4, 8, 12, 16, 20 of 24 potjes.")
			} else {
				n.Hands = h
			}
		case "trumpMode":
			var m game.TrumpMode
			if json.Unmarshal(val, &m) != nil {
				err = fail("Onbekende troefkeuze.")
			} else {
				n.TrumpMode = m
			}
		case "rules":
			var r game.Rules
			if json.Unmarshal(val, &r) != nil {
				err = fail("Onbekende spelregels.")
			} else {
				n.Rules = r
			}
		case "open":
			var b bool
			if json.Unmarshal(val, &b) != nil {
				err = fail("Ongeldige waarde voor open kaarten.")
			} else {
				n.Open = b
			}
		case "lesson":
			var s string
			if json.Unmarshal(val, &s) != nil || !validLessons[s] {
				err = fail("Ongeldige les.")
			} else {
				n.Lesson = s
			}
		case "tips":
			var b *bool // null would otherwise switch them off
			if json.Unmarshal(val, &b) != nil || b == nil {
				err = fail("Ongeldige waarde voor tips.")
			} else {
				n.Tips = *b
			}
		case "roem":
			var s string
			if json.Unmarshal(val, &s) != nil || !validRoem[s] {
				err = fail("Onbekende keuze voor roem.")
			} else {
				if s == "automatisch" {
					s = roemAuto
				}
				n.Roem = s
			}
		case "signals":
			// Agreements left out keep their default.
			sig := game.DefaultSignals
			if json.Unmarshal(val, &sig) != nil {
				err = fail("Ongeldige afspraken over seinen.")
			} else {
				n.Signals = sig
			}
		}
		if err != nil {
			return err
		}
	}
	n.fix()
	*o = n
	return nil
}

// optFields reads an options object; nil for none or for one that does
// not decode.
func optFields(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	return fields, nil
}

// variantNL names the variant for system lines: "Utrechts/Amsterdams",
// with three players "drie spelers, bieden, Amsterdams", with two "twee
// spelers, Utrechts".
func (o Options) variantNL() string {
	switch o.Players {
	case 3:
		return "drie spelers, bieden, " + o.Rules.NameNL()
	case 2:
		return "twee spelers, " + o.TrumpMode.NameNL()
	}
	return o.TrumpMode.NameNL() + "/" + o.Rules.NameNL()
}
