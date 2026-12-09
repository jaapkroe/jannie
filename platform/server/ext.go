package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"sync/atomic"
	"time"

	"jannie/platform/cards"
)

// extPlay is the game on a room's table, on the exported API (api.go): it
// keeps the room's GameOptions and the Play of the match (or of the
// lobby), drives the table after every call into the Play, and turns the
// errors of Move into replies. Every method runs on the room goroutine.
type extPlay struct {
	r        *room
	t        *Table
	g        Game
	opts     GameOptions
	p        Play
	gen      atomic.Int64  // bumped with every new Play: callbacks of an old one are dropped (current)
	summary  time.Duration // the hand summary on the table moves on after this; 0: on ready
	together bool          // the summary waits for ready while one person sits at the table (SummaryTogether)
}

// stepExt is where the game's pauses start among the room's steps: a
// game's Step s is the room's stepExt+s.
const stepExt step = 64

// newExt puts the server's game on the table of a new room, at the game's
// own number of players.
func (r *room) newExt() {
	g := r.srv.game
	x := &extPlay{r: r, g: g, opts: g.NewOptions()}
	x.t = &Table{r: r}
	_, _, def := g.Seats()
	r.opts.Players = def
	r.x = x
	x.fresh()
}

// fresh starts a new Play: for the lobby, or for a match.
func (x *extPlay) fresh() {
	x.gen.Add(1)
	x.summary, x.together = 0, false
	x.p = x.g.New(x.t)
}

// current returns a func that reports whether the Play of now is still
// the room's: false once fresh has replaced it (a new match or the lobby)
// or the room has stopped. The func is safe on any goroutine.
func (x *extPlay) current() func() bool {
	gen, done := x.gen.Load(), x.r.done
	return func() bool {
		select {
		case <-done:
			return false
		default:
			return x.gen.Load() == gen
		}
	}
}

// wire is the options object of the state and the game log.
func (x *extPlay) wire() any { return x.opts.Wire(x.t.Opts()) }

func (x *extPlay) start() {
	r := x.r
	r.total = nil
	x.fresh()
	r.logMatch()
	x.p.Start()
	r.log.Info("match started", "game", x.g.Name(), "players", r.players(), "humans", r.humanCount(),
		"variant", x.p.Variant(), "ai", r.opts.AI)
	r.drive()
}

func (x *extPlay) lobby() { x.fresh() }

func (x *extPlay) turn() cards.Seat { return x.p.Turn() }

func (x *extPlay) handLen(i cards.Seat) int { return x.p.HandLen(i) }

func (x *extPlay) state(i cards.Seat) any { return x.p.State(i) }

func (x *extPlay) move(c *client, i cards.Seat, m *inMsg) bool {
	err := x.p.Move(i, Msg{T: m.T, Raw: m.raw})
	switch {
	case errors.Is(err, ErrUnknownMsg):
		return false
	case err == nil, errors.Is(err, ErrIgnore):
	case errors.Is(err, ErrNotYourTurn), errors.Is(err, ErrPaused):
		c.sendError(errNotTurn, err.Error())
	case errors.Is(err, ErrLimited):
		c.sendError(errLimit, err.Error())
	default:
		c.sendError(errInvalid, err.Error())
	}
	x.r.drive()
	return true
}

func (x *extPlay) decision(i cards.Seat, bb *brainBox) (func() any, any) {
	think, safe := x.p.Decision(i, bb.brain)
	return func() any { return bb.guard(think, safe) }, safe
}

func (x *extPlay) apply(i cards.Seat, a any) error {
	err := x.p.Apply(i, a)
	x.r.drive()
	return err
}

func (x *extPlay) single() bool { return x.p.Single() }

func (x *extPlay) resume(s step) {
	switch {
	case s == stepNextHand: // the summary of Table.Summary
		x.next()
		return
	case s > stepExt:
		x.p.Resume(Step(s - stepExt))
	}
	x.r.drive()
}

func (x *extPlay) next() {
	r := x.r
	r.pending = stepNone
	r.pendingAt, r.nextAt = time.Time{}, time.Time{}
	x.summary, x.together = 0, false
	for i := range r.seats {
		r.seats[i].ready = false
	}
	x.p.Next()
	r.drive()
}

// timeSummary sets when the summary moves on: after the game's time,
// whoever is at the table (or, with SummaryTogether, while more than one
// person sits there); without one it waits for ready.
func (x *extPlay) timeSummary(from time.Time) {
	r := x.r
	r.pendingAt, r.nextAt = time.Time{}, time.Time{}
	if x.summary <= 0 || x.together && r.humanCount() == 1 {
		return
	}
	r.pendingAt = from.Add(r.paced(x.summary))
	r.nextAt = r.pendingAt
}

// guard calls think under the brain's lock; a panic gives safe instead.
func (bb *brainBox) guard(think func() any, safe any) (a any) {
	bb.mu.Lock()
	defer bb.mu.Unlock()
	defer func() {
		if p := recover(); p != nil {
			bb.log.Error("bot panicked", "panic", fmt.Sprint(p))
			a = safe
		}
	}()
	return think()
}

// brainOf is the brain that plays seat i: its bot's, or the substitute's.
func (r *room) brainOf(i cards.Seat) *brainBox {
	st := &r.seats[i]
	if st.brain == nil { // the substitute of a human
		st.brain = r.newBrain("", "normaal")
	}
	return st.brain
}

// ---- options ----

// optFields reads an options object; nil for none.
func optFields(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil, errors.New("Ongeldige spelregels.")
	}
	return fields, nil
}

// tableKeys are the options the table reads itself (TableOpts).
var tableKeys = []string{"players", "ai", "tempo", "seed"}

// tablePatch is a change of the table's options; nil fields stay.
type tablePatch struct {
	Players   *int
	AI, Tempo *string
	Seed      *int
}

// apply sets the fields of p on o, except Players (setPlayers moves the
// seats).
func (p tablePatch) apply(o *TableOpts) {
	if p.AI != nil {
		o.AI = *p.AI
	}
	if p.Tempo != nil {
		o.Tempo = *p.Tempo
	}
	if p.Seed != nil {
		o.Seed = *p.Seed
	}
}

// tableOpts reads the table's options of fields, with the game's range of
// players, and takes them out of fields. With lenient, invalid values are
// skipped (create: stale settings must not block a new game); otherwise
// the first invalid value is an error with a Dutch message.
func (x *extPlay) tableOpts(fields map[string]json.RawMessage, lenient bool) (tablePatch, error) {
	var p tablePatch
	fail := func(msg string) error {
		if lenient {
			return nil
		}
		return errors.New(msg)
	}
	var err error
	for _, k := range tableKeys {
		v, ok := fields[k]
		if !ok || err != nil {
			continue
		}
		switch k {
		case "players":
			least, most, _ := x.g.Seats()
			var n int
			switch {
			case json.Unmarshal(v, &n) == nil && n >= least && n <= most:
				p.Players = &n
			case least == most:
				err = fail(fmt.Sprintf("Dit spel speel je met %d spelers.", least))
			default:
				err = fail("Kies " + rangeNL(least, most) + " spelers.")
			}
		case "ai":
			var s string
			if json.Unmarshal(v, &s) != nil || !validLevels[s] {
				err = fail("Onbekend niveau voor de AI.")
			} else {
				p.AI = &s
			}
		case "tempo":
			var s string
			if json.Unmarshal(v, &s) != nil || !validTempo(s) {
				err = fail("Onbekend tempo.")
			} else {
				p.Tempo = &s
			}
		case "seed":
			var n *int
			if json.Unmarshal(v, &n) != nil || n != nil && (*n < 0 || *n > maxSeed) {
				err = fail("Een seed is een getal van 1 tot 999999999, of leeg.")
			} else {
				seed := 0
				if n != nil {
					seed = *n
				}
				p.Seed = &seed
			}
		}
	}
	if err != nil {
		return tablePatch{}, err
	}
	for _, k := range tableKeys {
		delete(fields, k)
	}
	return p, nil
}

// tempoOnly reports whether the options object raw holds the tempo and
// nothing else, the one option anyone at the table changes at any time,
// and reads it.
func tempoOnly(raw json.RawMessage) (tempo string, ok bool, err error) {
	fields, _ := optFields(raw)
	v, ok := fields["tempo"]
	if !ok || len(fields) != 1 {
		return "", false, nil
	}
	if json.Unmarshal(v, &tempo) != nil || !validTempo(tempo) {
		return "", true, errors.New("Onbekend tempo.")
	}
	return tempo, true, nil
}

// rangeNL names the table sizes least..most for "Kies … spelers.": up to
// three listed ("2, 3 of 4"), more as a range ("2 tot en met 6").
func rangeNL(least, most int) string {
	switch most - least {
	case 1:
		return fmt.Sprintf("%d of %d", least, most)
	case 2:
		return fmt.Sprintf("%d, %d of %d", least, least+1, most)
	}
	return fmt.Sprintf("%d tot en met %d", least, most)
}

// create sets up a new room from the create message m: its options, and
// how the game opens it (Opener).
func (x *extPlay) create(m *inMsg) Opening {
	x.createOpts(m.Opts)
	op, ok := x.g.(Opener)
	if !ok {
		return Opening{}
	}
	o := op.Open(Msg{T: m.T, Raw: m.raw}, x.opts)
	if o.Opts != nil {
		x.openOpts(o.Opts)
	}
	return o
}

// openOpts lets an Opening set the table options of its room; a value
// the table would refuse is logged and left as it was.
func (x *extPlay) openOpts(set func(*TableOpts)) {
	r := x.r
	t := x.t.Opts()
	set(&t)
	least, most, _ := x.g.Seats()
	if t.Players >= least && t.Players <= most {
		r.opts.Players = t.Players
	} else {
		r.log.Error("opening set players off the game's range", "players", t.Players)
	}
	if validLevels[t.AI] {
		r.opts.AI = t.AI
	} else {
		r.log.Error("opening set an unknown ai", "ai", t.AI)
	}
	if validTempo(t.Tempo) {
		r.opts.Tempo = t.Tempo
	} else {
		r.log.Error("opening set an unknown tempo", "tempo", t.Tempo)
	}
	if t.Seed >= 0 && t.Seed <= maxSeed {
		r.opts.Seed = t.Seed
	} else {
		r.log.Error("opening set a seed off the range", "seed", t.Seed)
	}
}

// createOpts sets the options of a new room, skipping bad values.
func (x *extPlay) createOpts(raw json.RawMessage) {
	r := x.r
	fields, _ := optFields(raw)
	p, _ := x.tableOpts(fields, true)
	x.opts.Set(fields, true)
	p.apply(&r.opts)
	if p.Players != nil {
		r.opts.Players = *p.Players
	}
}

// setOpts changes the options in the lobby: all of them, or none and an
// error.
func (x *extPlay) setOpts(raw json.RawMessage) error {
	r := x.r
	fields, err := optFields(raw)
	if err != nil {
		return err
	}
	p, err := x.tableOpts(fields, false)
	if err != nil {
		return err
	}
	seats := p.Players != nil && *p.Players != r.opts.Players
	if seats && r.locked != "" {
		return errors.New(msgLocked)
	}
	if h := r.humanCount(); seats && h > *p.Players {
		return fmt.Errorf("Er zitten al %d mensen aan tafel.", h)
	}
	if err := x.opts.Set(fields, false); err != nil {
		return err
	}
	if seats {
		r.setPlayers(*p.Players)
	}
	p.apply(&r.opts)
	return nil
}

// ---- the table ----

// Table is the table a Play plays at: what it may read and do there. Its
// methods run on the room goroutine only, as Play's do; a game's own
// goroutines go through Think, Later and Background, and only the func
// that Current returns may be called anywhere. Delays are game delays,
// scaled by the server (Config.Fast) and divided by the game's speed
// (Speeder).
type Table struct{ r *room }

// Code is the room's code.
func (t *Table) Code() string { return t.r.code }

// Opts are the options every game has.
func (t *Table) Opts() TableOpts {
	o := t.r.opts
	return TableOpts{Players: o.Players, AI: o.AI, Tempo: o.Tempo, Seed: o.Seed}
}

// Options are the game's own options of the room (Game.NewOptions).
func (t *Table) Options() GameOptions { return t.r.x.opts }

// Players is the number of seats at the table.
func (t *Table) Players() int { return t.r.players() }

// Deals is the stream the deals of the match come from: drawn from its
// seed, so the same seed and options give the same cards. The game does
// not see the seed before the match is over (Seed); the table names it at
// game over (docs/server.md#the-seed).
func (t *Table) Deals() *rand.Rand { return t.r.deals }

// MatchID is the match's id in the game log.
func (t *Table) MatchID() string { return t.r.matchID }

// DisplayName is how seat i appears in chat and texts: the name, a bot's
// with "(AI)".
func (t *Table) DisplayName(i cards.Seat) string { return t.r.displayName(i) }

// BotPlays reports whether a bot makes seat i's decisions: a bot seat, or
// a human who dropped out and whom the others let a substitute play for.
func (t *Table) BotPlays(i cards.Seat) bool { return t.r.botPlays(i) }

// HumanCount is the number of humans at the table.
func (t *Table) HumanCount() int { return t.r.humanCount() }

// Present reports whether a human sits at seat i and is connected.
func (t *Table) Present(i cards.Seat) bool {
	return t.Human(i) && t.r.seats[i].client != nil
}

// InHand reports whether a hand is being played: the phase is one of the
// game's (SetPhase), not the lobby, the summary or game over.
func (t *Table) InHand() bool { return t.r.inHand() }

// Pending is the game's pause in progress (Pause), 0 for none.
func (t *Table) Pending() Step {
	if p := t.r.pending; p > stepExt {
		return Step(p - stepExt)
	}
	return 0
}

// PauseEnds is when the game's pause in progress ends; the zero time for
// none, and for a pause held until the game ends it (SetPauseEnd).
func (t *Table) PauseEnds() time.Time {
	if t.Pending() == 0 {
		return time.Time{}
	}
	return t.r.pendingAt
}

// Paced is the game delay d as the table runs it now: scaled by the
// server and divided by the game's speed (Speeder), as Pause and Later
// take it; for arithmetic on PauseEnds.
func (t *Table) Paced(d time.Duration) time.Duration { return t.r.paced(d) }

// Rand is the room's own generator, for what is random but not dealt (a
// bot's chance to speak, a think time of the game's own): never the
// deals, which come from Deals. It draws for the table too (bots, faces,
// think times), so a game that draws in the same order as before keeps
// the same table (Server.TestSeed). Like the Table, it is for the room
// goroutine only: not for Background, Think or a game's own workers.
func (t *Table) Rand() *rand.Rand { return t.r.rng }

// Seed is the seed of the match once it is over (GameOver), for an
// analysis that names it; 0 before (docs/server.md#the-seed).
func (t *Table) Seed() uint64 {
	if t.r.phase != phaseGameOver {
		return 0
	}
	return t.r.seed
}

// Human reports whether a person sits at seat i, connected or not; a
// seat its player left is none.
func (t *Table) Human(i cards.Seat) bool {
	return i.ValidFor(t.r.players()) && t.r.seats[i].kind == seatHuman
}

// Bot is the persona of the bot at seat i, false when no bot sits there
// (a substitute plays for a human: BotPlays).
func (t *Table) Bot(i cards.Seat) (Persona, bool) {
	if !i.ValidFor(t.r.players()) || t.r.seats[i].kind != seatBot {
		return Persona{}, false
	}
	return t.r.seats[i].persona, true
}

// Person is a number for the person at seat i, the same while they hold
// the seat (reconnects, a move in the lobby, back by name on another
// device) and new when someone else takes it; 0 for a seat without a
// person. The room counts its persons from 1, and a state has the number
// of everyone in the call (players[i].call.person), by which a page keeps
// what it settled about them (docs/protocol.md#the-shared-state). A game
// keeps what is one player's (an analysis of their play) with it.
func (t *Table) Person(i cards.Seat) uint64 {
	if !t.Human(i) {
		return 0
	}
	return t.r.seats[i].person
}

// LeftAt is when the connection of the human at seat i last went, the
// zero time if it never did.
func (t *Table) LeftAt(i cards.Seat) time.Time {
	if !t.Human(i) {
		return time.Time{}
	}
	return t.r.seats[i].leftAt
}

// Client is the address and browser (User-Agent, cut short) of the human
// at seat i while connected, as the game log writes a player; "" else.
// For a game's own records in the game log, never for the wire.
func (t *Table) Client(i cards.Seat) (ip, device string) {
	if !t.Present(i) {
		return "", ""
	}
	c := t.r.seats[i].client
	return c.ip, c.device
}

// Pace is the unscaled delays of the table's tempo.
func (t *Table) Pace() Pace {
	p := t.r.pace()
	return Pace{Think: p.think, Deal: p.deal, Announce: p.announce, Trick: p.trick, Summary: p.summary}
}

// Logger is the room's server log. Never log chat text or tokens.
func (t *Table) Logger() *slog.Logger { return t.r.log }

// Shared is the part of the state for seat i that every game shares.
func (t *Table) Shared(i cards.Seat) Shared {
	r := t.r
	s := Shared{
		Code: r.code, Phase: r.phase, Opts: r.x.wire(), You: int(i), Host: int(r.host),
		Players: make([]*playerState, r.players()), Turn: -1, NextAt: unixMilli(r.nextAt),
	}
	for k := range s.Players {
		s.Players[k] = r.playerState(cards.Seat(k))
	}
	if len(r.blocks) > 0 {
		r.hideBlocked(i, s.Players)
	}
	if r.phase == phaseLobby {
		s.Roster = r.roster()
	}
	if r.inHand() {
		if r.pending == stepNone {
			s.Turn = int(r.x.p.Turn())
		}
		if q := r.asking; q != cards.NoSeat {
			s.Takeover = &takeoverState{Seat: q, Left: r.seats[q].kind == seatLeft}
		}
	}
	return s
}

// SetPhase sets the room's phase to one of the game's own; the lobby,
// handEnd and gameOver are the table's (Summary, GameOver).
func (t *Table) SetPhase(phase string) {
	switch phase {
	case "", phaseLobby, phaseHandEnd, phaseGameOver:
		t.r.log.Error("game set a phase of the table", "phase", phase)
		return
	}
	t.r.phase = phase
}

// SetHand sets the number of the hand in play (the game log's).
func (t *Table) SetHand(n int) { t.r.handNo = n }

// Pause starts the game's pause s of d: nobody may act meanwhile, and
// Resume(s) follows (while nobody is connected only the summary waits).
func (t *Table) Pause(s Step, d time.Duration) {
	if s == 0 || int(s) > 255-int(stepExt) {
		t.r.log.Error("game paused with a bad step", "step", int(s))
		return
	}
	t.r.pause(stepExt+step(s), d)
}

// SetPauseEnd moves the end of the game's pause in progress to at (a
// pause that may end sooner). The zero time holds it: it ends only when
// the game says (SetPauseEnd again, or EndPause), as while a player reads
// something the pause waits for. The table does not end a held pause, not
// even when that player leaves: the game does.
func (t *Table) SetPauseEnd(at time.Time) {
	if t.Pending() == 0 {
		t.r.log.Error("game moved the end of no pause")
		return
	}
	t.r.pendingAt = at
}

// EndPause ends the game's pause in progress without Resume.
func (t *Table) EndPause() {
	if t.Pending() != 0 {
		t.r.pending = stepNone
	}
}

// OpenTurn marks the start of a turn (Turn): the bot's think time starts,
// and the time after which the others are asked about an absent player.
func (t *Table) OpenTurn() { t.r.openTurn() }

// Emit sends an update with event ev (nil: none) to every connected human.
func (t *Table) Emit(ev any) { t.r.emit(ev) }

// Later runs f on the room goroutine after d, unless a new match or the
// lobby has replaced the match by then (Current). Game over does not stop
// it: f checks the game's own phase if it must.
func (t *Table) Later(d time.Duration, f func()) {
	r, live := t.r, t.r.x.current()
	r.later(r.paced(d), func() {
		if !live() {
			return
		}
		f()
		r.drive()
	})
}

// Background runs f off the room goroutine, for work that takes a while
// (an analysis for a player), and then gets f's answer on the room
// goroutine at once, unless a new match or the lobby has replaced the
// match by then (Current). Game over does not stop it: then checks the
// game's own phase if it must. A panic in f gives nil.
func (t *Table) Background(f func() any, then func(any)) {
	r, live := t.r, t.r.x.current()
	go func() {
		var a any
		func() {
			defer func() {
				if p := recover(); p != nil {
					r.log.Error("background work panicked", "panic", fmt.Sprint(p))
				}
			}()
			a = f()
		}()
		r.post(func() {
			if !live() {
				return
			}
			then(a)
			r.drive()
		})
	}()
}

// Think lets the bot (or substitute) of seat i decide now, while others
// decide too: the time in which everyone answers at once. f runs off the
// room goroutine with the seat's brain, one call into it at a time (a
// panic gives nil); then gets f's answer on the room goroutine after the
// seat's think time, unless a new match or the lobby has replaced the
// match by then (Current). then checks that the answer is still wanted:
// game over does not stop it.
func (t *Table) Think(i cards.Seat, f func(brain any) any, then func(any)) {
	r, live := t.r, t.r.x.current()
	bb, delay := r.brainOf(i), r.thinkTime(i)
	go func() {
		a := bb.guard(func() any { return f(bb.brain) }, nil)
		r.later(delay, func() {
			if !live() {
				return
			}
			then(a)
			r.drive()
		})
	}()
}

// Current returns a func that reports whether the match of now (or the
// lobby) is still the room's: false once a new match or the lobby has
// replaced it, or the room has closed; game over changes nothing. The
// func is safe on any goroutine, so a game's own workers can skip a job
// of a match that is gone.
func (t *Table) Current() func() bool { return t.r.x.current() }

// Trick counts a completed trick: a bot says at most one line per trick.
func (t *Table) Trick() { t.r.trickNo++ }

// Summary ends the hand: the phase is handEnd, everyone may say ready, and
// the update with ev goes out. The summary moves on (Next) once everyone
// connected is ready, or after `after`; 0 waits for ready.
func (t *Table) Summary(ev any, after time.Duration) { t.summary(ev, after, false) }

// SummaryTogether is Summary that moves on after `after` only while more
// than one person sits at the table: alone, the player looks back at the
// hand at leisure and goes on with ready. A join or a leave during the
// summary starts or stops the countdown.
func (t *Table) SummaryTogether(ev any, after time.Duration) { t.summary(ev, after, true) }

func (t *Table) summary(ev any, after time.Duration, together bool) {
	r, x := t.r, t.r.x
	r.phase = phaseHandEnd
	for i := range r.seats {
		r.seats[i].ready = false
	}
	r.pending = stepNextHand
	x.summary, x.together = max(after, 0), together
	r.timeSummary(time.Now())
	r.emit(ev)
}

// GameOver ends the match with the scores per seat (or side) and the
// winner (-1: a draw): the event gameOver goes out, the chat names the
// match's seed and the game log records the end. A line of the game's own
// about the end (who won) goes in the chat before GameOver, so the seed
// comes last.
func (t *Table) GameOver(total []int, winner int) {
	r := t.r
	r.pending = stepNone
	r.pendingAt, r.nextAt = time.Time{}, time.Time{}
	r.phase = phaseGameOver
	r.overAt = time.Now()
	r.total = slices.Clone(total)
	r.winner = winner
	r.emit(evGameOver{Type: "gameOver", Total: slices.Clone(total), Winner: winner})
	r.nameSeed()
	r.logEnd()
}

// SysChat puts a line of the table in the chat.
func (t *Table) SysChat(format string, args ...any) { t.r.sysChat(format, args...) }

// Resync sends the human at seat i, if connected, its state again without
// an event: for a change of the game's that only that player sees.
func (t *Table) Resync(i cards.Seat) {
	if t.Present(i) {
		t.r.resync(t.r.seats[i].client, i)
	}
}

// CoachChat puts text in the chat as a line of the bot at seat i, outside
// the limits of bot chat, marked coach: the client shows it as the
// coach's (a lesson step), not as a speech bubble
// (docs/protocol.md#server--client). A seat without a bot says nothing:
// no line goes in a human's name.
func (t *Table) CoachChat(i cards.Seat, text string) {
	r := t.r
	if !i.ValidFor(r.players()) || r.seats[i].kind != seatBot {
		r.log.Error("coach line for a seat without a bot", "seat", int(i))
		return
	}
	r.addChat(chatMsg{Seat: int(i), Name: r.displayName(i), Text: text, TS: time.Now().UnixMilli(), Bot: true, Coach: true})
}

// tableTypes are the types t of the table's own messages to a client
// (docs/protocol.md#server--client): Send refuses them.
var tableTypes = []string{"joined", "update", "chat", "chatlog", "refused", "rtc", "reported", "error", "pong"}

// Send sends msg, a message of the game's own, to the human at seat i if
// connected (an answer to that player alone, such as the review of one
// hand); it reports whether it went. The message is a JSON object whose t
// is none of the table's: such a message is refused and logged.
func (t *Table) Send(i cards.Seat, msg any) bool {
	r := t.r
	b, err := json.Marshal(msg)
	if err != nil {
		r.log.Error("game message does not marshal", "err", err)
		return false
	}
	// The key is t exactly: encoding/json would also match a field T
	// without a tag, which the client does not read.
	var head map[string]json.RawMessage
	var typ string
	if json.Unmarshal(b, &head) != nil || json.Unmarshal(head["t"], &typ) != nil || typ == "" || slices.Contains(tableTypes, typ) {
		r.log.Error("game message without a type of its own", "t", typ)
		return false
	}
	if !i.ValidFor(r.players()) {
		return false
	}
	st := &r.seats[i]
	if st.kind != seatHuman || st.client == nil {
		return false
	}
	st.client.send(b)
	return true
}

// BotSay lets the bot at seat i react to ev after delay, within the limits
// of bot chat (docs/server.md#bot-chat); it reports whether the bot speaks.
func (t *Table) BotSay(i cards.Seat, ev ChatEvent, delay time.Duration) bool {
	return t.r.botSay(i, ev, delay)
}

// BotsReact offers ev to the bots in random order until n of them spoke;
// mk adapts the event per seat, false: not this one.
func (t *Table) BotsReact(n int, delay time.Duration, mk func(i cards.Seat) (ChatEvent, bool)) {
	t.r.botsReact(n, delay, mk)
}

// Log writes rec, a struct of the game's own, as one line of the game log
// (docs/server.md#game-log).
func (t *Table) Log(rec any) { t.r.srv.games.write(rec) }
