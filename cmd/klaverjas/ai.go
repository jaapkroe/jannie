package main

import (
	"math/rand/v2"

	"jannie/games/klaverjas/bot"
	"jannie/games/klaverjas/game"
	"jannie/games/klaverjas/klaverjasserver"
	"jannie/platform/server"
)

// botAI adapts package bot to klaverjasserver.AI.
type botAI struct{}

// neutral plays for a human who is away: no character, average boldness.
var neutral = bot.Persona{ID: "", Name: "AI", Aggression: 0.5, Speed: 1}

func (botAI) Personas() []server.Persona {
	roster := bot.Roster()
	out := make([]server.Persona, len(roster))
	for i, p := range roster {
		out[i] = server.Persona{
			ID: p.ID, Name: p.Name, Emoji: p.Emoji, Color: p.Color, Bio: p.Bio,
			Chattiness: p.Chattiness, Speed: p.Speed,
		}
	}
	return out
}

func (botAI) NewBrain(personaID, level string, seed uint64) klaverjasserver.Brain {
	p, ok := bot.ByID(personaID)
	if !ok {
		p = neutral
	}
	lvl, _ := bot.ParseLevel(level)
	return bot.New(p, lvl, seed)
}

func (botAI) Advise(v game.View) klaverjasserver.Advice {
	a := bot.Advise(v)
	return klaverjasserver.Advice{Card: a.Card, Suit: a.Suit, Play: a.Play, Text: a.Text}
}

func (botAI) Grade(v game.View, c klaverjasserver.Choice) klaverjasserver.Grade {
	g := bot.GradeChoice(v, bot.Choice{Card: c.Card, Suit: c.Suit, Play: c.Play})
	return klaverjasserver.Grade{
		Stake: g.Stake, Lost: g.Lost, Gain: g.Gain, Text: g.Text, Nat: g.Nat,
		Better:  choice(g.Better),
		Obvious: choice(g.Obvious),
		Played:  klaverjasserver.Outcome(g.Played),
		Other:   klaverjasserver.Outcome(g.Other),
		Fault: klaverjasserver.Fault{Rule: choice(g.Fault.Rule), Points: g.Fault.Points, Text: g.Fault.Text,
			Outcome: klaverjasserver.Outcome(g.Fault.Outcome)},
		Options: options(g.Options),
		Worlds:  g.Worlds,
	}
}

// choice is a choice of package bot as the server's.
func choice(c bot.Choice) klaverjasserver.Choice {
	return klaverjasserver.Choice{Card: c.Card, Suit: c.Suit, Play: c.Play}
}

// options are options of package bot as the server's.
func options(opts []bot.Option) []klaverjasserver.Option {
	var out []klaverjasserver.Option
	for _, o := range opts {
		out = append(out, klaverjasserver.Option{
			Choice: choice(o.Choice), Value: o.Value, SE: o.SE, Outcome: klaverjasserver.Outcome(o.Outcome), Parts: o.Parts, Why: o.Why,
		})
	}
	return out
}

func (botAI) HandLuck(v game.View) float64 { return bot.HandLuck(v) }

func (botAI) Explain(v game.View) klaverjasserver.Explanation {
	e := bot.Explain(v)
	return klaverjasserver.Explanation{
		Normaal: choice(e.Normaal), Rule: e.Rule, Sterk: choice(e.Sterk), SterkWhy: e.SterkWhy,
		Hint: choice(e.Hint), HintText: e.HintText, HintWhy: e.HintWhy, Worlds: e.Worlds, Options: options(e.Options),
	}
}

func (botAI) ExplainTrick(t game.Trick, trump game.Suit, names [4]string) string {
	return bot.ExplainTrick(t, trump, names)
}

func (botAI) TrickSignals(v game.View) []klaverjasserver.Signal {
	var out []klaverjasserver.Signal
	for _, s := range bot.TrickSignals(v) {
		out = append(out, klaverjasserver.Signal(s))
	}
	return out
}

func (botAI) SignalChance(v game.View, prefer game.Card) (klaverjasserver.Signal, bool) {
	s, ok := bot.SignalChance(v, prefer)
	return klaverjasserver.Signal(s), ok
}

func (botAI) Chat(personaID string, ev server.ChatEvent, rng *rand.Rand) string {
	p, ok := bot.ByID(personaID)
	if !ok {
		return ""
	}
	return bot.Chat(p, bot.ChatEvent{Kind: ev.Kind, Mine: ev.Mine, Text: ev.Text, Points: ev.Points,
		InHand: ev.InHand, Playing: ev.Playing}, rng)
}
