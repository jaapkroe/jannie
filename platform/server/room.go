package server

import (
	crand "crypto/rand"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"jannie/platform/cards"
	"jannie/platform/words"
)

// The table's phases on the wire; a hand has the game's (Table.SetPhase).
const (
	phaseLobby    = "lobby"
	phaseHandEnd  = "handEnd"
	phaseGameOver = "gameOver"
)

const (
	askAfter     = 10 * time.Second // a disconnected human's turn before the others are asked about an AI
	hostGrace    = 30 * time.Second // a disconnected host before another human takes over
	reclaimAfter = 3 * time.Minute  // a disconnected seat before its name alone takes it back
	refusedGap   = 30 * time.Second // at most one "wilde aanschuiven" notice per room this often
	chatLog      = 50
)

// msgLocked refuses a change to a game's fixed table (Opening.Locked).
const msgLocked = "Deze tafel ligt vast."

type seatKind uint8

const (
	seatEmpty seatKind = iota
	seatHuman
	seatBot
	seatLeft // its human left the match: nobody plays it until a joiner, or an AI everyone agreed to
)

// seat is one place at the table.
type seat struct {
	kind seatKind

	// Humans; a seat its player left keeps only the name.
	name   string
	person uint64 // Table.Person: new with every person who takes a seat
	key    string // the device's key (block.go), "" for none
	token  string
	client *client   // nil while disconnected
	ip     string    // the address of the last connection (report.go)
	device string    // and its device
	leftAt time.Time // when the connection went
	asked  bool      // gone on their turn so long that the others are asked about an AI
	away   bool      // the others let a substitute play for them until they return
	vote   *bool     // their answer to the question (takeover), nil: none yet; a no outlasts a drop-out a while (see disconnected)
	ready  bool
	chat   tokenBucket
	call   *callState  // in the call (call.go); ends with the connection
	signal tokenBucket // call and rtc messages
	report tokenBucket // reports (report.go)
	// blocks and their ends (block.go)
	blocking tokenBucket

	// Bots, and the substitute of a human.
	persona  Persona
	vacated  bool // a bot that took over a human who left; joiners may take it
	filled   bool // a bot that filled an empty seat at the start
	brain    *brainBox
	lastChat time.Time
	chatAt   int                 // trick number of the last line
	said     map[string][]string // per event kind, the latest lines (see botSay)
}

// room is one table. All fields below the channel block are owned by the
// room goroutine (loop) and must only be touched from commands it runs.
type room struct {
	srv  *Server
	code string
	log  *slog.Logger

	cmds     chan func()
	done     chan struct{}
	stopOnce sync.Once
	creator  string       // client address that made the room (Server.live)
	idle     atomic.Int64 // unix ns since no human is connected, 0 while one is; read by Server
	playing  atomic.Bool  // a match in progress with a person at the table; read by Server (/api/health)

	rng       *rand.Rand
	opts      TableOpts
	alwaysOn  bool     // tests: bots play on without a connected human
	seats     []seat   // as many as the game's largest table; seats 0..opts.Players-1 are at the table, the others stay empty
	x         *extPlay // the game on the table (ext.go)
	host      cards.Seat
	phase     string
	seq       int
	chat      []chatMsg
	idleSince time.Time
	overAt    time.Time
	retired   map[string]bool // seat tokens replaced when a seat was taken back by name
	refusedAt time.Time       // the last refused-join notice (see refused)
	locked    string          // a game's fixed table (Opening.Locked): the text that turns joiners away; "" for none
	blocks    []block         // who blocked whom (block.go), until the room goes
	told      []notice        // the blocks and reports handed to Config.Notify, once for each pair of people
	people    uint64          // the persons who took a seat here so far (newHuman)
	departed  []departed      // the last people to leave, whom a report may name (report.go)

	// The match.
	handNo    int
	pending   step      // a pause in progress (turn -1), ended by runPending
	pendingAt time.Time // when the pause ends
	turnAt    time.Time // when the current turn opened (or play resumed, or an AI took over): bots think from it
	openedAt  time.Time // when the current turn opened: an absent player's askAfter counts from it
	think     time.Duration
	asking    cards.Seat  // the seat the question (takeover) is about, as updates show it
	votesOn   cards.Seat  // the seat the votes answer: asking, or the question resting while nobody is connected
	gen       uint64      // bumped by drive; stale timers compare it
	timer     *time.Timer // what drive scheduled last
	step      int         // bumped when a turn opens (bot decision key)
	bot       botTurn     // the bot decision of the current turn
	total     []int       // per scorer (game.Scorers)
	winner    int
	nextAt    time.Time // when the summary moves on (zero: it waits for ready)
	trickNo   int       // tricks completed in this room, for bot chat limits

	// The deals and the game log (matchlog.go).
	matchID string
	seed    uint64     // of this match: every deal comes from it
	deals   *rand.Rand // the stream the deals come from (dealRNG)
}

// newRoom makes room code; the server holds s.mu (a test may call it on
// its own).
func newRoom(s *Server, code string) *room {
	var seed [16]byte
	crand.Read(seed[:])
	s.roomsMade++
	if ts := s.testSeed.Load(); ts != 0 {
		binary.LittleEndian.PutUint64(seed[:8], ts)
		binary.LittleEndian.PutUint64(seed[8:], s.roomsMade)
	}
	r := &room{
		srv:     s,
		code:    code,
		log:     s.log.With("room", code),
		cmds:    make(chan func(), 64),
		done:    make(chan struct{}),
		rng:     rand.New(rand.NewPCG(binary.LittleEndian.Uint64(seed[:8]), binary.LittleEndian.Uint64(seed[8:]))),
		opts:    TableOpts{AI: "normaal", Tempo: "normaal"},
		seats:   make([]seat, s.maxSeats),
		host:    cards.NoSeat,
		phase:   phaseLobby,
		asking:  cards.NoSeat,
		votesOn: cards.NoSeat,
		winner:  -1,
	}
	r.newExt()
	return r
}

// loop runs the room's commands until it stops.
func (r *room) loop() {
	for {
		select {
		case f := <-r.cmds:
			r.run(f)
		case <-r.done:
			return
		}
	}
}

func (r *room) run(f func()) {
	defer func() {
		if v := recover(); v != nil {
			r.log.Error("room command panicked", "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
		}
		// Every change to the room comes through here.
		r.playing.Store(r.phase != phaseLobby && r.phase != phaseGameOver && r.humanCount() > 0)
	}()
	f()
}

// post queues f for the room goroutine; false if the room has stopped.
func (r *room) post(f func()) bool {
	select {
	case <-r.done:
		return false
	default:
	}
	select {
	case r.cmds <- f:
		return true
	case <-r.done:
		return false
	}
}

// stop ends the room goroutine; pending timers and posts become no-ops.
func (r *room) stop() {
	r.stopOnce.Do(func() { close(r.done) })
}

// after runs f on the room goroutine after d, unless drive runs again
// first; drive stops the timer it set before.
func (r *room) after(d time.Duration, f func()) {
	gen := r.gen
	r.timer = time.AfterFunc(max(d, 0), func() {
		r.post(func() {
			if r.gen == gen {
				f()
			}
		})
	})
}

// later runs f on the room goroutine after d.
func (r *room) later(d time.Duration, f func()) {
	time.AfterFunc(max(d, 0), func() { r.post(f) })
}

// scaled applies the server's time scale (-fast) to a delay.
func (r *room) scaled(d time.Duration) time.Duration {
	return time.Duration(float64(d) * r.srv.scale)
}

// paced is a delay of the game as it runs now: scaled, and divided by the
// speed of a game that plays on faster (Speeder). The delays about people
// (askAfter, hostGrace) are scaled only.
func (r *room) paced(d time.Duration) time.Duration {
	d = r.scaled(d)
	if sp, ok := r.x.p.(Speeder); ok {
		if f := sp.Speed(); f > 1 {
			d = time.Duration(float64(d) / f)
		}
	}
	return d
}

// players is the number of seats at the table.
func (r *room) players() int { return r.opts.Players }

func (r *room) pace() pacing {
	if p, ok := pacings[r.opts.Tempo]; ok {
		return p
	}
	return pacings["normaal"]
}

// ---- seats ----

func (r *room) seatOf(c *client) cards.Seat {
	for i := range r.seats {
		if r.seats[i].kind == seatHuman && r.seats[i].client == c {
			return cards.Seat(i)
		}
	}
	return cards.NoSeat
}

func (r *room) seatByToken(token string) cards.Seat {
	if token == "" {
		return cards.NoSeat
	}
	for i := range r.seats {
		if r.seats[i].kind == seatHuman && r.seats[i].token == token {
			return cards.Seat(i)
		}
	}
	return cards.NoSeat
}

// setClient binds a connection to a human seat (nil: disconnected) and
// keeps the server's player count.
func (r *room) setClient(i cards.Seat, c *client) {
	st := &r.seats[i]
	switch {
	case st.client == nil && c != nil:
		r.srv.players.Add(1)
	case st.client != nil && c == nil:
		r.srv.players.Add(-1)
	}
	resumed := c != nil && r.connectedHumans() == 0
	if st.client != c {
		st.call = nil // a call belongs to its connection
	}
	st.client = c
	if c != nil {
		st.ip, st.device = c.ip, c.device
		r.idleSince = time.Time{}
		r.idle.Store(0)
	} else if r.connectedHumans() == 0 {
		r.idleSince = time.Now()
		r.idle.Store(r.idleSince.UnixNano())
	}
	if resumed {
		r.resume()
	}
}

// resume restarts the clock when a player returns to a room where nobody
// was connected: bots think again and the hand summary shows in full. The
// question about a player who has been gone askAfter on their turn is back
// at once: their absence counts as before the pause.
func (r *room) resume() {
	now := time.Now()
	r.turnAt = now
	if r.pending == stepNextHand {
		r.timeSummary(now)
	}
	if w := r.waitingFor(); w != cards.NoSeat {
		if st := &r.seats[w]; st.kind == seatHuman && now.Sub(latest(r.openedAt, st.leftAt)) >= r.scaled(askAfter) {
			st.asked = true
		}
	}
}

// humanCount counts the human seats; a seat its player left is none (for
// the host choice and the room timeouts as well).
func (r *room) humanCount() int {
	n := 0
	for i := range r.seats {
		if r.seats[i].kind == seatHuman {
			n++
		}
	}
	return n
}

func (r *room) connectedHumans() int {
	n := 0
	for i := range r.seats {
		if r.seats[i].kind == seatHuman && r.seats[i].client != nil {
			n++
		}
	}
	return n
}

// live reports whether the game runs: a human is connected (or a test
// keeps it going).
func (r *room) live() bool { return r.alwaysOn || r.connectedHumans() > 0 }

// botPlays reports whether a bot makes seat i's decisions: a bot seat, or
// a human who dropped out and whom the others let a substitute play for.
func (r *room) botPlays(i cards.Seat) bool {
	st := &r.seats[i]
	return st.kind == seatBot || (st.kind == seatHuman && st.away && st.client == nil)
}

// newHuman is the seat of a person who takes it now: the room's next
// person (Table.Person).
func (r *room) newHuman(name, key string) seat {
	r.people++
	return seat{
		kind:   seatHuman,
		name:   name,
		person: r.people,
		key:    key,
		token:  newToken(),
		chat:   tokenBucket{tokens: 5, max: 5, rate: 1},
		signal: tokenBucket{tokens: 10, max: 10, rate: 2},
		report: tokenBucket{tokens: 3, max: 3, rate: 3.0 / 60},
		// 5 blocks at once, then 1 a second.
		blocking: tokenBucket{tokens: 5, max: 5, rate: 1},
	}
}

func (r *room) newBot(p Persona) seat {
	return seat{kind: seatBot, persona: p, brain: r.newBrain(p.ID, r.opts.AI), chatAt: -1}
}

func (r *room) newBrain(personaID, level string) *brainBox {
	return &brainBox{brain: r.srv.game.NewBrain(personaID, level, r.rng.Uint64()), log: r.log}
}

// persona looks up a persona by ID.
func (r *room) persona(id string) (Persona, bool) {
	for _, p := range r.srv.personas {
		if p.ID == id {
			return p, true
		}
	}
	return Persona{}, false
}

// randomPersona picks a persona not seated at the table and not in skip.
func (r *room) randomPersona(skip ...string) Persona {
	used := map[string]bool{}
	for i := range r.seats {
		if r.seats[i].kind == seatBot {
			used[r.seats[i].persona.ID] = true
		}
	}
	for _, id := range skip {
		used[id] = true
	}
	var free []Persona
	for _, p := range r.srv.personas {
		if !used[p.ID] {
			free = append(free, p)
		}
	}
	if len(free) == 0 {
		free = r.srv.personas
	}
	return free[r.rng.IntN(len(free))]
}

func botName(p Persona) string { return p.Name + " (AI)" }

// seatsNL writes a number of seats, 2..8, as a Dutch word, for the texts
// about a full table of any game; other numbers in digits.
func seatsNL(n int) string {
	if n >= 2 && n <= 8 {
		return [...]string{"twee", "drie", "vier", "vijf", "zes", "zeven", "acht"}[n-2]
	}
	return fmt.Sprint(n)
}

// allSeatsNL names every seat of a table of n, for "… zijn bezet":
// "beide plaatsen" for two, else "alle vier de plaatsen".
func allSeatsNL(n int) string {
	if n == 2 {
		return "beide plaatsen"
	}
	return "alle " + seatsNL(n) + " de plaatsen"
}

// displayName is how a seat appears in chat and texts.
func (r *room) displayName(i cards.Seat) string {
	st := &r.seats[i]
	switch st.kind {
	case seatHuman, seatLeft:
		return st.name
	case seatBot:
		return botName(st.persona)
	}
	return "Lege plaats"
}

// setPlayers changes the table to n seats in the lobby. Humans keep their
// seat when it is still there and otherwise move to the first free one;
// bots keep theirs, but make way for humans and go with a seat that is
// removed. It fails when more humans are seated than n.
func (r *room) setPlayers(n int) error {
	if h := r.humanCount(); h > n {
		return fmt.Errorf("Er zitten al %d mensen aan tafel.", h)
	}
	for i := n; i < len(r.seats); i++ {
		st := r.seats[i]
		r.seats[i] = seat{}
		if st.kind != seatHuman {
			continue
		}
		to := cards.NoSeat
		for k := range n {
			if r.seats[k].kind == seatEmpty {
				to = cards.Seat(k)
				break
			}
		}
		for k := n - 1; to == cards.NoSeat && k >= 0; k-- {
			if r.seats[k].kind == seatBot {
				to = cards.Seat(k)
			}
		}
		r.seats[to] = st
		if r.host == cards.Seat(i) {
			r.host = to
		}
	}
	r.opts.Players = n
	return nil
}

// fillSeats puts random distinct bots on every empty seat and on every
// seat a human left.
func (r *room) fillSeats() {
	for i := range r.players() {
		if k := r.seats[i].kind; k == seatEmpty || k == seatLeft {
			r.seats[i] = r.newBot(r.randomPersona())
			r.seats[i].filled = true
		}
	}
}

// ---- messages to clients ----

// emit sends an update with ev to every connected human; fresh (a client
// that just joined) gets ev null instead, as a resync.
func (r *room) emit(ev any) { r.emitTo(ev, nil) }

func (r *room) emitTo(ev any, fresh *client) {
	r.settleQuestion()
	r.seq++
	for i := range r.seats {
		st := &r.seats[i]
		if st.kind != seatHuman || st.client == nil {
			continue
		}
		e := ev
		if st.client == fresh {
			e = nil
		}
		st.client.send(mustJSON(updateMsg{T: "update", Seq: r.seq, Ev: e, S: r.x.state(cards.Seat(i))}))
	}
}

// resync sends c its full state without an event.
func (r *room) resync(c *client, i cards.Seat) {
	c.send(mustJSON(updateMsg{T: "update", Seq: r.seq, Ev: nil, S: r.x.state(i)}))
}

// welcome sends joined and the chat log.
func (r *room) welcome(c *client, i cards.Seat) {
	c.send(mustJSON(joinedMsg{T: "joined", Code: r.code, Seat: int(i), Token: r.seats[i].token}))
	r.sendChatlog(c, i)
}

func (r *room) broadcast(b []byte) {
	for i := range r.seats {
		if c := r.seats[i].client; r.seats[i].kind == seatHuman && c != nil {
			c.send(b)
		}
	}
}

func (r *room) addChat(m chatMsg) {
	if len(r.chat) >= chatLog {
		r.chat = append(r.chat[:0], r.chat[len(r.chat)-chatLog+1:]...)
	}
	r.chat = append(r.chat, m)
	b := mustJSON(chatOut{T: "chat", Msg: m})
	if len(r.blocks) == 0 || m.from == nil {
		r.broadcast(b)
		return
	}
	// A person's line, with blocks in the room: not to anyone on the other
	// side of a block with them.
	for i := range r.seats {
		if st := &r.seats[i]; st.kind == seatHuman && st.client != nil && !r.apart(*m.from, st.party()) {
			st.client.send(b)
		}
	}
}

func (r *room) sysChat(format string, args ...any) {
	r.addChat(chatMsg{Seat: -1, Text: fmt.Sprintf(format, args...), TS: time.Now().UnixMilli(), Sys: true})
}

// ---- joining and leaving ----

func (r *room) handleCreate(c *client, m *inMsg) {
	o := r.x.create(m) // a game may open a room of its own kind (Opener)
	i := o.Seat        // seat 0, or where the game opens the room; a lobby's random seat follows
	if !i.ValidFor(r.players()) {
		r.log.Error("opening on a seat off the table", "seat", int(i))
		i = 0
	}
	// An ordinary room that waits in its lobby seats its creator at random
	// (docs/server.md#seats-and-the-lobby), but not with a chosen seed: who
	// makes the game again with that seed gets the same cards, at seat 0.
	if !m.Start && o.ordinary() && r.opts.Seed == 0 {
		i = r.randomSeat(func(st *seat) bool { return st.kind == seatEmpty })
	}
	r.seats[i] = r.newHuman(cleanName(m.Name), keyOf(m))
	r.setClient(i, c)
	r.host = i
	r.openBots(o.Bots)
	r.locked = o.Locked
	// One line for every game; a game's fixed table (Opening.Locked) adds
	// locked.
	logArgs := []any{"players", r.opts.Players, "start", m.Start || o.Start}
	if r.locked != "" {
		logArgs = append(logArgs, "locked", true)
	}
	r.log.Info("room created", logArgs...)
	r.welcome(c, i)
	r.emitTo(evLobby{Type: "lobby"}, c)
	if m.Start || o.Start {
		r.startMatch()
	}
}

// openBots seats the bots of a game's Opening, a persona ID per seat,
// those named first and then the random ones (RandomBot); one it cannot
// seat (on a seat that is taken or off the table, unknown, or at the
// table already) is logged and left out.
func (r *room) openBots(ids []string) {
	for _, random := range []bool{false, true} {
		for k, id := range ids {
			if id == "" || (id == RandomBot) != random {
				continue
			}
			i := cards.Seat(k)
			var p Persona
			ok := i.ValidFor(r.players()) && r.seats[i].kind == seatEmpty
			switch {
			case !ok:
			case random:
				p = r.randomPersona()
			default:
				p, ok = r.persona(id)
				ok = ok && r.firstSeat(func(st *seat) bool { return st.kind == seatBot && st.persona.ID == id }) == cards.NoSeat
			}
			if !ok {
				r.log.Error("opening bot not seated", "seat", k, "bot", id)
				continue
			}
			r.seats[i] = r.newBot(p)
		}
	}
}

// handleJoin seats c: back at its seat by token, at a seat taken back by
// name, in a random free lobby seat or in one a human left. With blocked (too
// many failed joins from this address) only the seat token still works.
func (r *room) handleJoin(c *client, m *inMsg, blocked bool) {
	key := keyOf(m)
	if i := r.seatOf(c); i != cards.NoSeat {
		r.welcome(c, i)
		r.resync(c, i)
		return
	}
	if i := r.seatByToken(m.Token); i != cards.NoSeat {
		if key != "" { // a page without one (an old app build) keeps the seat's
			r.seats[i].key = key
		}
		r.reconnect(c, i)
		return
	}
	if blocked {
		c.leaveRoom(r)
		c.sendError(errLimit, msgJoinBlocked)
		return
	}
	// A refusal counts against the address: guessing codes must stay slow.
	fail := func(code, msg string) {
		c.leaveRoom(r)
		c.sendError(code, msg)
		r.srv.joinFailed(c.ip)
	}
	if r.retired[m.Token] {
		fail(errUnknown, "Je plaats is overgenomen op een ander apparaat.")
		return
	}
	// A name of the list is refused before anything shows it, and counts
	// as no failed join: the code was right.
	name := cleanName(m.Name)
	if words.Offensive(name) {
		c.leaveRoom(r)
		c.sendError(errName, msgName)
		return
	}
	if i := r.reclaimable(name); i != cards.NoSeat {
		r.reclaim(c, i, key)
		return
	}
	if r.locked != "" {
		fail(errFull, r.locked)
		return
	}
	if r.phase == phaseLobby {
		i := r.randomSeat(func(st *seat) bool { return st.kind == seatEmpty })
		switch {
		case i != cards.NoSeat:
		case r.firstSeat(func(st *seat) bool { return st.kind == seatBot }) != cards.NoSeat:
			fail(errFull, "Deze tafel is vol. Vraag de host om een AI-speler weg te halen en probeer het dan opnieuw.")
		case r.players() < len(r.seats):
			fail(errFull, fmt.Sprintf("Deze tafel is vol: %s zijn bezet. Vraag de host om bij Spelers een plaats bij te zetten en probeer het dan opnieuw.", allSeatsNL(r.players())))
		default:
			fail(errFull, fmt.Sprintf("Deze tafel is vol: %s zijn bezet.", allSeatsNL(len(r.seats))))
		}
		if i == cards.NoSeat {
			r.refused(name)
			return
		}
		r.seats[i] = r.newHuman(name, key)
		r.setClient(i, c)
		if r.host == cards.NoSeat {
			r.host = i
		}
		r.welcome(c, i)
		r.sysChat("%s schuift aan.", name)
		r.emitTo(evSeat{Type: "join", Seat: i}, c)
		r.checkHost()
		return
	}
	// A running game: only a seat a human left can be taken over, still
	// waiting or played by a bot meanwhile. Who left gets their own seat
	// back (by name: their team, their cards); else the one whose turn it
	// is goes first.
	i := r.firstSeat(func(st *seat) bool { return st.kind == seatLeft && st.name == name })
	if i == cards.NoSeat {
		i = r.firstSeat(func(st *seat) bool { return st.kind == seatLeft })
		if w := r.waitingFor(); w != cards.NoSeat && r.seats[w].kind == seatLeft {
			i = w
		}
	}
	if i == cards.NoSeat {
		i = r.firstSeat(func(st *seat) bool { return st.kind == seatBot && st.vacated })
	}
	if i == cards.NoSeat && r.phase == phaseGameOver {
		fail(errStarted, "Dit spel is net afgelopen. Vraag de host om de tafel opnieuw klaar te zetten, dan kun je aanschuiven.")
		r.refused(name)
		return
	}
	if i == cards.NoSeat {
		fail(errStarted, "Dit spel is al begonnen.")
		return
	}
	old := r.displayName(i)
	r.seats[i] = r.newHuman(name, key)
	r.setClient(i, c)
	r.logSeat(i)
	if r.phase == phaseHandEnd && r.humanCount() == 2 {
		r.timeSummary(time.Now()) // no longer alone: the summary counts down
	}
	if r.host == cards.NoSeat {
		r.host = i
	}
	r.welcome(c, i)
	if old == name {
		// Their name again, but anyone with the code may type it (only
		// bots carry "(AI)"): a line that claims no more than that.
		r.sysChat("%s neemt de plaats weer in.", name)
	} else {
		r.sysChat("%s neemt de plaats van %s over.", name, old)
	}
	r.emitTo(evSeat{Type: "join", Seat: i}, c)
	r.checkHost()
	r.drive()
}

// refused tells the table that name was turned away from a full lobby or
// a finished game, where the host can make room: a system line, and for
// the host a `refused` message (a toast that says how). At most one per
// refusedGap per room, whatever the name, so a stream of joins (or of code
// guesses) does not flood the table.
func (r *room) refused(name string) {
	now := time.Now()
	if !r.refusedAt.IsZero() && now.Sub(r.refusedAt) < r.scaled(refusedGap) {
		return
	}
	r.refusedAt = now
	r.sysChat("%s wilde aanschuiven, maar de tafel is vol.", name)
	if r.host != cards.NoSeat {
		if c := r.seats[r.host].client; c != nil {
			c.send(mustJSON(refusedMsg{T: "refused", Name: name}))
		}
	}
}

// firstSeat returns the first seat at the table that ok accepts.
func (r *room) firstSeat(ok func(*seat) bool) cards.Seat {
	for i := range r.players() {
		if ok(&r.seats[i]) {
			return cards.Seat(i)
		}
	}
	return cards.NoSeat
}

// randomSeat returns a random one of the seats at the table that ok
// accepts. It draws from the room's own generator, as the bots' faces do:
// the deals have their own stream (dealRNG), which a seat never touches.
func (r *room) randomSeat(ok func(*seat) bool) cards.Seat {
	var free []cards.Seat
	for i := range r.players() {
		if ok(&r.seats[i]) {
			free = append(free, cards.Seat(i))
		}
	}
	if len(free) == 0 {
		return cards.NoSeat
	}
	return free[r.rng.IntN(len(free))]
}

// reclaimable finds the seat of a human called name who has been
// disconnected for reclaimAfter: someone who lost the seat token (another
// device, cleared storage) gets the place back by joining under the same
// name. Briefly gone players (a locked phone) keep their seat to themselves.
func (r *room) reclaimable(name string) cards.Seat {
	for i := range r.seats {
		st := &r.seats[i]
		if st.kind == seatHuman && st.client == nil && st.name == name && time.Since(st.leftAt) >= r.scaled(reclaimAfter) {
			return cards.Seat(i)
		}
	}
	return cards.NoSeat
}

// reclaim gives seat i to c, on the device with key, with a new token; the
// old token now gets onbekend.
func (r *room) reclaim(c *client, i cards.Seat, key string) {
	st := &r.seats[i]
	if r.retired == nil {
		r.retired = make(map[string]bool)
	}
	r.retired[st.token] = true
	st.token = newToken()
	st.key = key
	st.away = false // this line instead of "… is terug."
	r.sysChat("%s speelt verder op een ander apparaat.", st.name)
	r.reconnect(c, i)
	r.logSeat(i) // another address and device
}

// reconnect returns c to its seat (join with the seat token).
func (r *room) reconnect(c *client, i cards.Seat) {
	st := &r.seats[i]
	wasConnected := st.client != nil
	wasApp := wasConnected && st.client.app
	if old := st.client; old != nil && old != c {
		old.leaveRoom(r)
		old.sendError(errUnknown, "Je speelt nu verder in een ander venster.")
	}
	wasAway := st.away
	hadCall := st.call != nil
	if wasConnected {
		st.client = c // a new connection replaces the old one
		st.ip, st.device = c.ip, c.device
		st.call = nil
	} else {
		r.setClient(i, c)
	}
	st.away, st.asked = false, false // consent lasts until the return: a later drop-out asks again
	r.welcome(c, i)
	if wasAway {
		r.sysChat("%s is terug.", st.name)
	}
	if wasConnected {
		// Another window of the same player: nothing changes for the game,
		// so there is nothing to schedule either. Only a call of the old
		// window ends, and a window of an app in a browser's place (or the
		// other way round) changes the seat's app, for everyone to see.
		if hadCall || wasApp != c.app {
			r.emitTo(nil, c)
		} else {
			r.resync(c, i)
		}
		r.rejoined(i)
		r.checkHost()
		return
	}
	r.emitTo(evSeat{Type: "back", Seat: i}, c)
	r.rejoined(i)
	r.checkHost()
	r.drive()
}

// rejoined tells the game that the human at seat i is back on a new
// connection (Rejoiner), and drives the match after it.
func (r *room) rejoined(i cards.Seat) {
	if rj, ok := r.x.p.(Rejoiner); ok {
		rj.Rejoined(i)
		r.drive()
	}
}

// disconnected handles a connection that went away; the seat is kept.
func (r *room) disconnected(c *client) {
	i := r.seatOf(c)
	if i == cards.NoSeat {
		return
	}
	r.setClient(i, nil)
	st := &r.seats[i]
	st.leftAt = time.Now()
	// Only those at the table answer the question, but a no outlasts a
	// short drop-out (a reload, a phone switching apps): it holds for
	// askAfter, so the drop-out cannot complete a yes against it.
	if st.vote != nil && !*st.vote && r.asking != cards.NoSeat {
		at := st.leftAt
		r.later(r.scaled(askAfter), func() { r.dropVote(i, at) })
	} else {
		st.vote = nil
	}
	r.emit(evSeat{Type: "away", Seat: i})
	if i == r.host {
		r.later(r.scaled(hostGrace), r.checkHost)
	}
	// The others may all have been waiting for this player: to be ready,
	// or to answer the question.
	if r.phase == phaseHandEnd && r.allReady() {
		r.x.next()
		return
	}
	if r.tally() {
		return
	}
	r.drive()
}

// leave handles an explicit leave: in the lobby the seat empties; in a
// match, or after it, the seat keeps the name and waits, nobody playing
// it, until someone joins in that place or the others let an AI take it.
func (r *room) leave(c *client, i cards.Seat) {
	c.leaveRoom(r)
	name := r.seats[i].name
	r.depart(i)
	r.setClient(i, nil)
	if r.phase == phaseLobby {
		r.seats[i] = seat{}
		if r.humanCount() == 0 {
			r.close("leeg")
			return
		}
	} else {
		r.seats[i] = seat{kind: seatLeft, name: name}
	}
	r.sysChat("%s is vertrokken.", name)
	if i == r.host {
		r.host = cards.NoSeat
		r.pickHost(i)
	}
	if r.phase == phaseHandEnd && r.humanCount() == 1 {
		r.timeSummary(time.Now()) // alone now: the summary waits for ready
	}
	r.emit(evSeat{Type: "leave", Seat: i})
	// The others may all have been waiting for this player: to be ready,
	// or to answer the question.
	if r.phase == phaseHandEnd && r.allReady() {
		r.x.next()
		return
	}
	if r.tally() {
		return
	}
	r.drive()
}

// checkHost hands the host role to a connected human when the host has
// left or has been disconnected longer than the grace period. With nobody
// else connected the role stays, so a host who comes back first keeps it.
func (r *room) checkHost() {
	if r.host != cards.NoSeat {
		st := &r.seats[r.host]
		if st.kind == seatHuman && st.client != nil {
			return
		}
		if wait := r.scaled(hostGrace) - time.Since(st.leftAt); st.kind == seatHuman && wait > 0 {
			// Look again when the grace is up: the others have no button
			// for a host command, and the host may have got the role while
			// gone (from a leave), so no timer of its own runs.
			if r.connectedHumans() > 0 {
				r.later(wait, r.checkHost)
			}
			return
		}
	}
	if r.connectedHumans() == 0 {
		return
	}
	if r.pickHost(max(r.host, 0)) {
		r.emitState()
	}
}

// pickHost makes the first connected human after seat `from` the host,
// else the first human; it reports whether the host changed.
func (r *room) pickHost(from cards.Seat) bool {
	pick := cards.NoSeat
	n := cards.Seat(r.players())
	for k := cards.Seat(1); k <= n && pick == cards.NoSeat; k++ {
		i := (from + k) % n
		if st := &r.seats[i]; st.kind == seatHuman && st.client != nil {
			pick = i
		}
	}
	for k := cards.Seat(1); k <= n && pick == cards.NoSeat; k++ {
		if i := (from + k) % n; r.seats[i].kind == seatHuman {
			pick = i
		}
	}
	if pick == cards.NoSeat || pick == r.host {
		return false
	}
	r.host = pick
	r.sysChat("%s is nu de host.", r.seats[pick].name)
	return true
}

// checkIdle removes the room when it has been empty or finished too long:
// 30 min after game over; with nobody connected, after 30 min while a game
// runs that a human may come back to, or after 5 min in the lobby, after
// game over or once every human has left (docs/server.md#rooms-and-codes).
func (r *room) checkIdle() {
	now := time.Now()
	wait := r.srv.idleTimeout
	if r.phase == phaseLobby || r.phase == phaseGameOver || r.humanCount() == 0 {
		wait = r.srv.abandonTimeout
	}
	switch {
	case r.phase == phaseGameOver && now.Sub(r.overAt) >= r.srv.overTimeout:
		r.close("afgelopen")
	case r.connectedHumans() == 0 && !r.idleSince.IsZero() && now.Sub(r.idleSince) >= wait:
		r.close("verlaten")
	}
}

// close unregisters and stops the room, telling anyone still connected.
func (r *room) close(reason string) {
	for i := range r.seats {
		if c := r.seats[i].client; r.seats[i].kind == seatHuman && c != nil {
			c.leaveRoom(r)
			c.sendError(errUnknown, "Dit spel is afgelopen en opgeruimd.")
			r.setClient(cards.Seat(i), nil)
		}
	}
	r.logClose(reason)
	r.srv.removeRoom(r)
	r.stop()
	r.log.Info("room removed", "reason", reason, "hands", r.handNo)
}

// ---- commands from seated players ----

func (r *room) handle(c *client, m *inMsg) {
	i := r.seatOf(c)
	if i == cards.NoSeat {
		c.leaveRoom(r)
		if m.T != "leave" {
			c.sendError(errUnknown, "Je zit niet (meer) aan deze tafel.")
		}
		return
	}
	switch m.T {
	case "sit":
		r.cmdSit(c, i, m)
	case "bot":
		r.cmdBot(c, i, m)
	case "unbot":
		r.cmdUnbot(c, i, m)
	case "opts":
		r.cmdOpts(c, i, m)
	case "start":
		if r.lobbyHost(c, i) {
			r.startMatch()
		}
	case "ready":
		r.cmdReady(c, i)
	case "vote":
		r.cmdVote(c, i, m)
	case "chat":
		r.cmdChat(c, i, m)
	case "call":
		r.cmdCall(c, i, m)
	case "rtc":
		r.cmdRTC(c, i, m)
	case "block":
		r.cmdBlock(c, i, m)
	case "report":
		r.cmdReport(c, i, m)
	case "rematch":
		r.cmdRematch(c, i)
	case "lobby":
		r.cmdLobby(c, i)
	case "leave":
		r.leave(c, i)
	default:
		// The decisions of a hand, and what else belongs to the game.
		if !r.x.move(c, i, m) {
			c.sendError(errInvalid, "Dat bericht ken ik niet.")
		}
	}
}

// lobbyHost checks that a lobby command comes from the host.
func (r *room) lobbyHost(c *client, i cards.Seat) bool {
	if r.phase != phaseLobby {
		c.sendError(errStarted, "Het spel is al begonnen.")
		return false
	}
	if i != r.host {
		r.checkHost() // a host who has been gone a while hands over now
	}
	if i != r.host {
		c.sendError(errNotHost, "Alleen de host kan dat doen.")
		return false
	}
	return true
}

// seatArg reads the seat of a lobby command: one at the table.
func (r *room) seatArg(m *inMsg) (cards.Seat, bool) {
	if m.Seat == nil || !cards.Seat(*m.Seat).ValidFor(r.players()) {
		return cards.NoSeat, false
	}
	return cards.Seat(*m.Seat), true
}

func (r *room) cmdSit(c *client, i cards.Seat, m *inMsg) {
	if r.phase != phaseLobby {
		c.sendError(errStarted, "Het spel is al begonnen.")
		return
	}
	to, ok := r.seatArg(m)
	switch {
	case !ok:
		c.sendError(errInvalid, "Die plaats bestaat niet.")
		return
	case r.locked != "":
		c.sendError(errInvalid, msgLocked)
		return
	case to == i:
		return
	case r.seats[to].kind != seatEmpty:
		c.sendError(errInvalid, "Die plaats is bezet.")
		return
	}
	r.seats[to], r.seats[i] = r.seats[i], seat{}
	if r.host == i {
		r.host = to
	}
	r.emit(evLobby{Type: "lobby"})
}

func (r *room) cmdBot(c *client, i cards.Seat, m *inMsg) {
	if !r.lobbyHost(c, i) {
		return
	}
	to, ok := r.seatArg(m)
	switch {
	case !ok:
		c.sendError(errInvalid, "Die plaats bestaat niet.")
		return
	case r.locked != "":
		c.sendError(errInvalid, msgLocked)
		return
	case r.seats[to].kind == seatHuman:
		c.sendError(errInvalid, "Daar zit al iemand.")
		return
	}
	var p Persona
	if m.ID == "" {
		var skip []string
		if r.seats[to].kind == seatBot {
			skip = append(skip, r.seats[to].persona.ID)
		}
		p = r.randomPersona(skip...)
	} else {
		var found bool
		if p, found = r.persona(m.ID); !found {
			c.sendError(errInvalid, "Die AI-speler ken ik niet.")
			return
		}
		for k := range r.seats {
			if cards.Seat(k) != to && r.seats[k].kind == seatBot && r.seats[k].persona.ID == p.ID {
				c.sendError(errInvalid, botName(p)+" zit al aan tafel.")
				return
			}
		}
		if r.seats[to].kind == seatBot && r.seats[to].persona.ID == p.ID {
			return
		}
	}
	r.seats[to] = r.newBot(p)
	r.emit(evLobby{Type: "lobby"})
}

func (r *room) cmdUnbot(c *client, i cards.Seat, m *inMsg) {
	if !r.lobbyHost(c, i) {
		return
	}
	to, ok := r.seatArg(m)
	switch {
	case !ok:
		c.sendError(errInvalid, "Die plaats bestaat niet.")
		return
	case r.locked != "":
		c.sendError(errInvalid, msgLocked)
		return
	case r.seats[to].kind != seatBot:
		c.sendError(errInvalid, "Daar zit geen AI-speler.")
		return
	}
	r.seats[to] = seat{}
	r.emit(evLobby{Type: "lobby"})
}

// cmdOpts changes the options: the host in the lobby, and the tempo alone
// anyone at the table at any time (docs/server.md#table-options), as often
// as they may chat.
func (r *room) cmdOpts(c *client, i cards.Seat, m *inMsg) {
	if tempo, ok, err := tempoOnly(m.Opts); ok {
		switch {
		case err != nil:
			c.sendError(errInvalid, err.Error())
		case tempo == r.opts.Tempo:
		case !r.seats[i].chat.take(time.Now()):
			c.sendError(errLimit, "Wacht even voor je het tempo weer verandert.")
		default:
			r.opts.Tempo = tempo
			if r.phase != phaseLobby && r.humanCount() > 1 {
				r.sysChat("%s zet het tempo op %s.", r.displayName(i), tempo)
			}
			r.emitState()
		}
		return
	}
	if !r.lobbyHost(c, i) {
		return
	}
	if err := r.x.setOpts(m.Opts); err != nil {
		c.sendError(errInvalid, err.Error())
		return
	}
	r.emit(evLobby{Type: "lobby"})
}

func (r *room) cmdReady(c *client, i cards.Seat) {
	if r.inHand() {
		return // a tap on the summary just after it moved on by itself
	}
	if r.phase != phaseHandEnd {
		c.sendError(errInvalid, "Dat kan nu niet.")
		return
	}
	if r.seats[i].ready {
		return
	}
	r.seats[i].ready = true
	if r.allReady() {
		r.pending = stepNone
		r.x.next()
		return
	}
	r.emitState()
}

// allReady reports whether every connected human pressed ready.
func (r *room) allReady() bool {
	n := 0
	for i := range r.seats {
		st := &r.seats[i]
		if st.kind == seatHuman && st.client != nil {
			if !st.ready {
				return false
			}
			n++
		}
	}
	return n > 0
}

func (r *room) cmdChat(c *client, i cards.Seat, m *inMsg) {
	text := cleanChat(m.Text)
	if text == "" {
		return
	}
	st := &r.seats[i]
	if !st.chat.take(time.Now()) {
		c.sendError(errLimit, "Rustig aan met chatten; wacht even.")
		return
	}
	from := st.party()
	r.addChat(chatMsg{Seat: int(i), Name: st.name, Text: text, TS: time.Now().UnixMilli(), from: &from})
	r.botReply(i, text)
}

func (r *room) cmdRematch(c *client, i cards.Seat) {
	if r.phase != phaseGameOver {
		c.sendError(errInvalid, "Het spel is nog niet afgelopen.")
		return
	}
	if i != r.host {
		r.checkHost() // a host who has been gone a while hands over now
	}
	if i != r.host {
		c.sendError(errNotHost, "Alleen de host kan een nieuw spel starten.")
		return
	}
	r.sysChat("Nog een keer! Zelfde tafel, zelfde regels.")
	r.startMatch()
}

// cmdLobby takes a finished match back to the lobby, under the same code
// and options: humans keep their seats (unless gone for longer than the
// host grace), bots placed in the lobby stay, and the seats humans left, or
// that bots filled at the start or took over from a human who left, are
// free again, so friends can join and the host can change seats and
// options before the next start.
func (r *room) cmdLobby(c *client, i cards.Seat) {
	switch {
	case r.phase != phaseGameOver:
		c.sendError(errInvalid, "Het spel is nog niet afgelopen.")
		return
	case r.locked != "":
		c.sendError(errInvalid, msgLocked)
		return
	}
	if i != r.host {
		r.checkHost() // a host who has been gone a while hands over now
	}
	if i != r.host {
		c.sendError(errNotHost, "Alleen de host kan de tafel opnieuw klaarzetten.")
		return
	}
	for k := range r.seats {
		st := &r.seats[k]
		switch {
		case st.kind == seatLeft, st.kind == seatBot && (st.filled || st.vacated):
			*st = seat{}
		case st.kind == seatHuman && st.client == nil && time.Since(st.leftAt) >= r.scaled(hostGrace):
			r.sysChat("%s is er niet meer; de plaats is weer vrij.", st.name)
			r.depart(cards.Seat(k))
			*st = seat{}
		case st.kind == seatHuman:
			st.ready, st.away = false, false
		}
	}
	r.phase = phaseLobby
	r.handNo = 0
	r.x.lobby()
	r.pending = stepNone
	r.total = nil
	r.winner = -1
	r.overAt = time.Time{}
	r.nextAt = time.Time{}
	r.log.Info("back to the lobby", "humans", r.humanCount())
	if r.firstSeat(func(st *seat) bool { return st.kind == seatEmpty }) != cards.NoSeat {
		r.sysChat("%s zet de tafel opnieuw klaar. Wie wil, kan nu aanschuiven.", r.seats[i].name)
	} else {
		r.sysChat("%s zet de tafel opnieuw klaar.", r.seats[i].name)
	}
	r.emit(evLobby{Type: "lobby"})
}
