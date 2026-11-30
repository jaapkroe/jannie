package klaverjasserver

import (
	"fmt"
	"time"

	"jannie/games/klaverjas/game"
	"jannie/platform/server"
)

// The phases on the wire: the table's lobby, handEnd and gameOver, and
// the phases of a hand (Table.SetPhase).
const (
	phaseLobby    = "lobby"
	phaseAuction  = "auction"
	phaseDiscard  = "discard"
	phaseTrump    = "trump"
	phaseBid      = "bid"
	phasePlay     = "play"
	phaseHandEnd  = "handEnd"
	phaseGameOver = "gameOver"
)

// The pauses of a hand (Table.Pause); while one is pending nobody may act.
const (
	stepDealt     server.Step = iota + 1 // the deal animation: then the first turn opens
	stepContract                         // three players: the auction is over: then the soloist lays two cards away
	stepAnnounced                        // trump was announced: then voorhand leads
	stepCollect                          // a complete trick lies on the table: then it is collected
)

// tipReadMax is the longest wait on the last trick of a hand in training,
// kept for reading its tip.
const tipReadMax = 20 * time.Second

// play is one match of klaverjas at a table, or the lobby before one. Like
// the table, it is owned by the room goroutine.
type play struct {
	g        *klaverjasGame
	ai       AI
	t        *server.Table
	room     *roomOpts // the room's own options, and what the room keeps over its matches
	opts     Options   // the options of the match: the table's and the room's
	training bool

	phase    string    // as the table's (Table.SetPhase, Summary, GameOver)
	handNo   int       // the hand in play, from 1
	total    []int     // per scorer (game.Scorers)
	winner   int       // at game over: the scorer who won, -1 for a draw
	step     int       // bumped when a turn opens: the hint's key
	openedAt time.Time // when the turn opened, or its lesson was read: the review times a decision from it
	openedOn bool      // the player whose turn opened was connected then (review timing)
	nextAt   time.Time // training: when the last trick, kept for its tip, goes; roem melden: when a trick's call ends
	trickNo  int       // tricks completed in this match (the roem call's timer checks it)

	// The match.
	deal      *game.Deal
	collected bool // the completed current trick has been collected
	hintStep  int
	hintVal   *hint
	missed    *missedHint  // training: the hint the player did not follow in this trick
	misses    []missedHint // training: trump and bid hints not followed in this hand, told with its first trick
	scores    []scoreRow
	prev      *prevHand
	lastTrick *game.Trick

	// Training with a lesson (lesson.go).
	lesson     *lessonStep    // on screen until read: a pause waits for it, or on the learner's turn the hint does
	lessons    []lessonStep   // the steps after it
	lessonChat bool           // lesson went to the chat
	taught     map[string]int // the parts of the lesson given in this match, and how often

	// The review of the humans' play (review.go).
	reviews    [4]*review     // per seat: the analysis of its person's play
	handTricks [][]game.Trick // the tricks of every finished hand of the match, as written
	remarks    map[uint64]int // per person (Table.Person): the feedback lines given (cmdFeedback)

	// Roem melden (roem.go).
	calling    bool     // the roem of the last complete trick may be called
	called     uint16   // the tricks of the hand in play whose roem was called: bit k for trick k+1
	unwritten  [2]int   // per side, the roem in the hand's tricks that nobody called (yet)
	handCalled []uint16 // called of every finished hand of the match

	// The deals and the game log (gamelog.go).
	dealt     dealtCards   // the cards of the hand in play as dealt
	acts      string       // the decisions of the hand in play (actToken), space-separated
	handActs  []string     // acts of every finished hand of the match
	handDealt []dealtCards // every finished hand of the match as dealt

	// The reasoning of the AI (why.go).
	explaining bool // an explanation is being worked out (cmdWhy)
}

// dealtCards is a hand as dealt: the dealer, the seats' cards, the talon
// (three players) and the turned suit.
type dealtCards struct {
	dealer game.Seat
	hands  [4][]game.Card
	talon  []game.Card
	turned game.Suit
}

// newPlay is the play of a new match at table t, or of its lobby.
func (g *klaverjasGame) newPlay(t *server.Table) *play {
	room := t.Options().(*roomOpts)
	p := &play{g: g, ai: g.ai, t: t, room: room, opts: room.flat(t.Opts()), training: room.training,
		phase: phaseLobby, winner: -1}
	if g.made != nil {
		g.made(p)
	}
	return p
}

// emit sends an update with ev, then puts a lesson step it shows for the
// first time in the chat.
func (p *play) emit(ev any) {
	p.t.Emit(ev)
	p.chatLesson()
}

// setPhase sets the phase of a hand.
func (p *play) setPhase(phase string) {
	p.phase = phase
	p.t.SetPhase(phase)
}

// openTurn marks the start of a turn: the bot's think time
// (Table.OpenTurn), the hint's key, the review's clock, and on the
// learner's turn the lesson it brings.
func (p *play) openTurn() {
	p.t.OpenTurn()
	p.openedAt = time.Now()
	turn := p.Turn()
	p.openedOn = turn != game.NoSeat && p.t.Present(turn)
	p.step++
	p.turnLesson(turn)
}

// runPending ends the pause in progress now, as when its time is up: a
// lesson that held it was read, or a tip.
func (p *play) runPending() {
	s := p.t.Pending()
	p.t.EndPause()
	p.Resume(s)
}

// cmdTipRead moves on from the lesson step n on screen (readLesson), or
// ends the pause on the last trick of a hand in training, kept for reading
// its tip: the summary follows at once. Once that pause is over it is a
// late tap and changes nothing.
func (p *play) cmdTipRead(n *int) {
	if p.readLesson(n) {
		return
	}
	if n != nil {
		return // a lesson tap that came after its step went: no tip read
	}
	if p.t.Pending() != stepCollect || p.nextAt.IsZero() || p.calling {
		return // not the window of a roem call
	}
	p.runPending()
}

// ---- server.Play ----

func (p *play) Start() { p.startKlaverjas() }

func (p *play) Turn() game.Seat {
	if p.deal == nil {
		return game.NoSeat
	}
	return p.deal.Turn()
}

func (p *play) HandLen(i game.Seat) int {
	if p.deal == nil {
		return 0
	}
	return p.deal.HandLen(i)
}

func (p *play) State(i game.Seat) any { return p.stateFor(i) }

func (p *play) Decision(i game.Seat, brain any) (func() any, any) {
	v := p.viewFor(i)
	b, _ := brain.(Brain)
	log := p.t.Logger()
	return func() any { return decide(b, v, log) }, fallback(v)
}

func (p *play) Apply(i game.Seat, a any) error {
	act, _ := a.(action)
	return p.act(i, act)
}

func (p *play) Single() bool {
	d := p.deal
	return d != nil && d.Phase() == game.PhasePlay && len(d.Legal()) == 1
}

// Resume goes on after the pause s, unless a lesson is due first (teach):
// then the pause holds until it is read.
func (p *play) Resume(s server.Step) {
	if p.teach(s) {
		return
	}
	p.resumeKlaverjas(s)
}

func (p *play) Next() { p.nextHand() }

func (p *play) Variant() string {
	return fmt.Sprintf("%d hands, %s, %s, training %v", p.opts.Hands, p.opts.TrumpMode, p.opts.Rules, p.training)
}

// Greets: in the lesson on the basic game Juf Jannie introduces herself
// at once (Chatter).
func (p *play) Greets(i game.Seat) bool { return p.greets(i) }

// Reply is the event of the bot at seat i about the chat line text of
// seat from (Chatter, botReply).
func (p *play) Reply(from, i game.Seat, text string) (server.ChatEvent, bool) {
	return p.replyEvent(from, i, text)
}

// Rejoined sends the hand a player watched in the review again
// (Rejoiner).
func (p *play) Rejoined(i game.Seat) { p.rewatch(i) }
