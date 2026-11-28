// Package klaverjasserver is klaverjas (games/klaverjas/README.md) as a
// game for package server: its options, the hands at the table, the bots'
// decisions, the hints and lessons of training, roem melden, the review
// and the reasoning, the state and events on the wire and the game log's
// records. The rules are package game's; the bots and the analysis come
// in through AI (cmd/klaverjas adapts package bot to it).
package klaverjasserver

import (
	"encoding/json"
	"errors"
	"math/rand/v2"

	"jannie/games/klaverjas/game"
	"jannie/platform/server"
)

// New returns klaverjas for server.Config.Game, played and analysed by
// ai; it panics without an AI or with fewer than four personas.
func New(ai AI) server.Game {
	if ai == nil {
		panic("klaverjasserver: New needs an AI")
	}
	if len(ai.Personas()) < 4 {
		panic("klaverjasserver: the AI needs at least 4 personas")
	}
	return &klaverjasGame{ai: ai, grading: make(chan struct{}, gradeSlots()), explains: make(chan struct{}, 1)}
}

// klaverjasGame is klaverjas on one server: the AI, and the analyses its
// rooms share.
type klaverjasGame struct {
	ai       AI
	grading  chan struct{} // analysis slots over all rooms (see analyse)
	explains chan struct{} // the reasoning's why: one search at a time, on every core (see cmdWhy)
	made     func(*play)   // tests: told of every play, on its room goroutine
}

func (*klaverjasGame) Name() string                      { return "klaverjas" }
func (*klaverjasGame) Seats() (int, int, int)            { return 2, 4, 4 }
func (g *klaverjasGame) Personas() []server.Persona      { return g.ai.Personas() }
func (*klaverjasGame) NewOptions() server.GameOptions    { return defaultRoomOpts() }
func (g *klaverjasGame) New(t *server.Table) server.Play { return g.newPlay(t) }

func (g *klaverjasGame) NewBrain(personaID, level string, seed uint64) any {
	return g.ai.NewBrain(personaID, level, seed)
}

func (g *klaverjasGame) Chat(personaID string, ev server.ChatEvent, rng *rand.Rand) string {
	return g.ai.Chat(personaID, ev, rng)
}

// msgTraining refuses a joiner at a training table.
const msgTraining = "Dit is een oefenspel; daar kun je niet aan meedoen."

// Open makes a create with training a training table
// (games/klaverjas/README.md#training-mode): the learner at seat 0,
// Juf Jannie opposite, two random opponents, four players, tempo rustig
// unless create asks another, and nobody else joins. Its options are the
// defaults with create's, and the rules of training (roomOpts.fix).
func (*klaverjasGame) Open(m server.Msg, o server.GameOptions) server.Opening {
	var c struct {
		Training bool
		Opts     struct{ Tempo string }
	}
	json.Unmarshal(m.Raw, &c)
	if !c.Training {
		return server.Opening{}
	}
	ro := o.(*roomOpts)
	*ro = baseRoomOpts()
	ro.training = true
	var all struct{ Opts json.RawMessage }
	json.Unmarshal(m.Raw, &all)
	fields, _ := optFields(all.Opts)
	ro.Set(fields, true)
	return server.Opening{
		Bots:   []string{"", server.RandomBot, "jannie", server.RandomBot},
		Locked: msgTraining,
		Opts: func(t *server.TableOpts) {
			t.Players = 4 // with Juf Jannie as partner
			if t.Tempo != c.Opts.Tempo {
				t.Tempo = "rustig" // create asked none the table took
			}
			if ro.Lesson == planSeinen && t.AI == "makkelijk" {
				t.AI = "normaal" // the lesson on signals has bots that signal
			}
		},
	}
}

// inMsg is a message of a player to klaverjas: the decisions of a hand,
// and the requests of training, the review and the reasoning sheet
// (games/klaverjas/README.md#client--server).
type inMsg struct {
	Suit  string   `json:"suit"`
	Play  *bool    `json:"play"`
	Bid   *int     `json:"bid"`
	Cards []string `json:"cards"`
	Card  string   `json:"card"`
	Text  string   `json:"text"`  // feedback
	Hand  *int     `json:"hand"`  // why, feedback, handReview: the hand (its number)
	Trick *int     `json:"trick"` // why, feedback: the trick (1–8; 0: the trump choice or bid)
	N     *int     `json:"n"`     // tipRead: the lesson step read (lesson.go)
}

// errNotUnderstood answers a message whose fields do not decode, as the
// table answers one that is not JSON.
var errNotUnderstood = errors.New("Dat bericht begrijp ik niet.")

// Move handles the messages of klaverjas.
func (p *play) Move(i game.Seat, msg server.Msg) error {
	switch msg.T {
	case "auction", "discard", "trump", "bid", "play", "roem", "tipRead", "handReview", "why", "feedback":
	default:
		return server.ErrUnknownMsg
	}
	var m inMsg
	if json.Unmarshal(msg.Raw, &m) != nil {
		return errNotUnderstood
	}
	switch msg.T {
	case "auction":
		if m.Bid == nil {
			return errors.New("Bied een aantal punten of pas.")
		}
		return p.humanAct(i, action{kind: actAuction, bid: *m.Bid})
	case "discard":
		var a action
		if len(m.Cards) != 2 {
			return game.ErrBadDiscard
		}
		for k, code := range m.Cards {
			card, err := game.ParseCard(code)
			if err != nil {
				return errors.New("Die kaart bestaat niet.")
			}
			a.cards[k] = card
		}
		a.kind = actDiscard
		return p.humanAct(i, a)
	case "trump":
		s, err := game.ParseSuit(m.Suit)
		if err != nil {
			return errors.New("Kies een kleur: klaveren, ruiten, harten of schoppen.")
		}
		return p.humanAct(i, action{kind: actTrump, suit: s})
	case "bid":
		if m.Play == nil {
			return errors.New("Kies spelen of passen.")
		}
		return p.humanAct(i, action{kind: actBid, play: *m.Play})
	case "play":
		card, err := game.ParseCard(m.Card)
		if err != nil {
			return errors.New("Die kaart bestaat niet.")
		}
		return p.humanAct(i, action{kind: actPlay, card: card})
	case "roem":
		return p.callRoem(i)
	case "tipRead":
		p.cmdTipRead(m.N)
		return nil
	case "handReview":
		return p.cmdHandReview(i, &m)
	case "why":
		return p.cmdWhy(i, &m)
	}
	return p.cmdFeedback(i, &m)
}
