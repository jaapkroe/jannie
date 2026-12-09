# The table

`platform/server` is the table every game is played at: rooms and codes,
seats and the lobby, bots and their chat, calls, reconnects, the takeover
question, pacing, the game log and the limits. One server plays one game
(`Config.Game`): `cmd/klaverjas` passes klaverjas's `server.Game`
(`games/klaverjas/klaverjasserver`,
[games/klaverjas/README.md](../games/klaverjas/README.md)) and
`cmd/toepen` toepen's (`games/toepen/toepenserver`,
[games/toepen/README.md](../games/toepen/README.md)). The table imports no
game: only `platform/cards`, for the seats and cards every game uses. Each
game's main package (`cmd/<game>`, or `<folder>/cmd/<game>` for a later
game) has an `ai.go` that adapts the game's bot package to the interface
its server side needs (`klaverjasserver.AI`, `toepenserver.AI`). The
table's own tests play a small game of their own, and the toy game
("servertest and the toy game" below).

Each room is an actor: one goroutine owning all room state, fed by a command
channel; timers via `time.AfterFunc` posting back into the channel. Each
connection has a reader and a writer goroutine with a bounded send queue (a
client that falls behind is disconnected; it resyncs on reconnect).

The messages on the wire are in [protocol.md](protocol.md).

## Go API

### Config and New

`New(Config)` makes the server of one game (`Config.Game`); its `Handler`
serves `/ws` and `/api/health`. `Config`'s fields are in its doc comment (`server.go`):
`Fast` scales every delay by 0.05 (tests), `MaxRooms` defaults to 1500,
`GameLog` is the directory of the game log ("Game log" below) and of the
ban file ("The ban file" below).

`/api/health` counts the rooms (`rooms`), the people connected to a seat
(`players`) and the matches in progress with a person at the table
(`playing`): a room past its lobby and before game over, with a human
seat its player has not left, connected or not. Those are the games a
restart ends; `make playing` asks for them, and `make deploy` waits for
none before it restarts the pod
([deployment.md, "Make targets"](deployment.md#make-targets)).

### The Game API

Every game plays on the exported API (`api.go`, `ext.go`): the table owns
codes and links, seats and the lobby, bots and their chat, calls,
reconnects, the takeover question, pacing, the hand summary, game over, the
game log and the limits; the game brings its rules, options, bots and
personas.

A game implements `Game` (its name, seat range, personas, options, the
bots' brains and chat) and, per match, `Play`: dealing, whose turn it is,
the state per seat, a human's move, a bot's decision and what follows a
pause. The methods, and what the table asks of each, are in the doc
comments of `api.go`.

`Seat` is the seat of `platform/cards` (`games/klaverjas/game` re-exports
it as `game.Seat`, the same type), as are the cards a game deals
("platform/cards" below).
`Shared` is the part of the state every game sends
([protocol.md, "The shared state"](protocol.md#the-shared-state)).

`Turn` is the seat whose decision the match waits for, and that is the
seat that decides: when one player plays the cards of two seats (a
partner's hand laid open on the table, say) it is that player's seat while
the other seat's card is due, so its bot decides, its persona's think time
counts and the question about an absent player is about it ("Takeover
consent" below). Which hand to play from is the game's own state. A
partnership the others may not see yet is the game's too: `State(i)` is
per seat, and the table shows no sides.

A game that implements `Opener` may open rooms of its own kind, such as a
training table: `Open` reads the create message (`m.Raw`, the game's own
fields) and the game options create set, and says where the creator sits,
which bots sit where, whether the match starts at once and whether the
table is fixed ("Rooms without a lobby" below). A game without it gets
ordinary rooms.

A `Play` that implements `Speeder` may play on faster while nobody at the
table has a decision left to wait for ("Pacing" below). One that
implements `Chatter` shapes the table's bot chat ("Bot chat" below), one
that implements `Rejoiner` hears when a player is back on a new
connection (to send again what it sent that player alone), and one that
implements `Recorder` writes a match record of its own shape ("Game log"
below).

### Table options

The options every game has (`TableOpts`), JSON keys on the wire; the
game's own options come after them in the state's `opts`:

| Key | Values | Default | Meaning |
|---|---|---|---|
| `players` | the game's seat range (`Game.Seats`) | the game's | Seats at the table. Empty seats at the start get random bots |
| `ai` | `makkelijk`, `normaal`, `sterk` | `normaal` | Strength of every bot in the room |
| `tempo` | `rustig`, `normaal`, `snel` | `normaal` | Pacing of bots and pauses ("Pacing" below) |
| `seed` | 1..999999999, or 0 / null | 0 | Every match deals from a seed: with this one the same cards for the same options and number of players, also on `rematch`; 0 draws a new seed per match. Before game over no message names a seed the server drew ("The seed" below). The client never remembers it in `kj.opts` |

The seed seeds every deal of a match and nothing else (`dealRNG`), so the
same seed and options give the same cards, whatever the players do.

The host changes the options in the lobby (`opts`). The tempo alone is
anyone's at the table, at any time: an `opts` with `tempo` and nothing
else, from any human seated, in the lobby, in a match or at game over,
sets it for everyone, with an update (none when it is the tempo already),
and in a match or at game over with another person at the table the
system line "Anna zet het tempo op snel."; a player changes it as often
as they may chat (else `limiet`, "Limits" below). It holds from the next
delay on ("Pacing" below).

### Table

`*Table` is the game's handle on its room: reads (`Code`, `Opts`,
`Options`, `Players`, `Deals`, `Rand`, `MatchID`, `Seed`, `DisplayName`,
`Human`, `Bot`, `Person`, `BotPlays`, `HumanCount`, `Present`, `LeftAt`,
`Client`, `InHand`, `Pending`, `PauseEnds`, `Pace`, `Paced`, `Logger`,
`Shared`, `Current`) and the moves of the table (`SetPhase`, `SetHand`,
`Pause`, `SetPauseEnd`, `EndPause`, `OpenTurn`, `Emit`, `Resync`, `Later`,
`Think` for a question everyone answers at once, `Background` for an
analysis off the room goroutine, `Trick`, `Summary`, `SummaryTogether`,
`GameOver`, `SysChat`, `BotSay`, `BotsReact`, `CoachChat`, `Send`, `Log`),
every duration scaled by the room's tempo.
`Person(i)` is a number for whoever holds seat `i`, new when someone else
takes it, so what is one player's (an analysis of their play) does not
pass to a joiner. `Rand` is the room's own generator, for chances that are
not dealt (a bot's line); the table draws from it too, in order, which is
what makes a seeded test table repeat (`Server.TestSeed`). `Client` is a
connected player's address and browser, for a game's own records in the
game log, never for the wire.
`Later`, `Think` and `Background` call back unless a new match or the
lobby has replaced the match they were asked in, or the room has closed:
game over does not stop them, so a callback that must not act after
game over checks the game's own phase. `Current()` returns that test as a
func that is safe on any goroutine (the table's other methods run on the
room goroutine only), so a game's own workers can skip a job of a match
that is gone.
`CleanText(s, limit)`, a function of the package, cleans text a person
sent for the game's own use (feedback, as klaverjas's) line by line,
each line as the table cleans a chat line ("Limits" below), lines with
nothing visible left out, at most `limit` characters in all.
`CoachChat(i, text)` puts a line of the bot at seat `i` in the chat
outside the limits of bot chat, marked `coach` (a lesson step; "Bot chat"
below); for a seat without a bot it puts nothing, so no line goes in a
human's name. `Send(i, msg)` sends a message of the game's own to the human at
seat `i` alone, if connected, and reports whether it went: an answer for
that player only (the review of one hand), where `Emit`'s event goes to
everyone. Its `t` must be none of the table's (`joined`, `update`,
`chat`, `chatlog`, `refused`, `rtc`, `error`, `pong`); such a message, or
one without a `t`, is logged and not sent
([protocol.md, "Server → client"](protocol.md#server--client)).
A game never sees the seed before the match is over, only the stream its
deals come from (`Deals`); `GameOver` names it in the chat ("The seed"
below), so a game's own line about the end goes before that call, and from
then on `Seed` has it (klaverjas's Spelanalyse shows it).
A `Move` that refuses a request for now (one too many, or too soon)
returns `Limited(err)`: it goes back as `limiet`.
The table drives the match after every call into the game and every
callback; a game never schedules itself. The table reads `players`,
`ai`, `tempo` and `seed` ("Kies 2, 3 of 4 spelers.", a range for more
table sizes, "Kies 2 tot en met 6 spelers.", or for a game of one table
size "Dit spel speel je met N spelers.") and hands the other keys to
`Set`; a game reads what it wants of `create` in `Opener.Open`
(klaverjas: `training`).

### servertest and the toy game

`servertest` is a test kit for a game's server tests (`Start`, a client
with `Create`, `Join`, `Until`, `WaitEvent`, `Poll` for several clients
in one loop, `Keep` to keep every message, …; `SeedAtEnd` checks a
client's messages for the seed, "The seed" below), and `toy_test.go` a toy
game ("hoogste kaart") that is the template for the next one. Its
variants show the rest of the API: `toyTable` a table of the game's own
(`Opener`) with coach lines (`CoachChat`) and messages to one seat
(`Send`), `toyThree` a game of one table size, `toyLate` work that
outlives game over (`Later`, `Background`, `Think`), `Current` and
`CleanText`, and `toyWide` the rest that klaverjas uses (`Opening.Opts`
and `RandomBot`, `Chatter`, `Rejoiner`, `Recorder`, `SummaryTogether`, a
held pause, `Resync`, `Limited`, and the reads of seats, seed and pace).
`Server.TestSeed` seeds the rooms' own generators, so a test that plays
the same way twice gets the same table, message for message, and
`Server.TestRun` runs a test's func while a room's goroutine waits, so a
game's tests can look inside a match or set one up (klaverjas's do).

### Personas

Personas: their identities (name, emoji, colour, chattiness, speed) are
`platform/persona`'s, the same at every game; bios and chat are per game
(`games/klaverjas/bot` for klaverjas, `games/toepen/toepbot` for toepen).
A bot's display name is always `"<Name> (AI)"`, built by the server into
`players[i].name`. Eight personas (IDs fixed):

| ID | Name | Emoji |
|---|---|---|
| `dirk` | Opa Dirk | 👴 |
| `truus` | Tante Truus | 👵 |
| `sjaak` | Sjaak | 🎲 |
| `fatima` | Fatima | 🧠 |
| `kees` | Kees de Visser | 🎣 |
| `jannie` | Juf Jannie | 👩‍🏫 |
| `bram` | Bram | 🛹 |
| `vera` | Bakker Vera | 🥐 |

### platform/serve

`platform/serve` is what every binary shares: `serve.Main(Site{Game,
Title, Verb, Extras}, version, game)` (`Extras`: services a site runs
besides its table, each a path, a handler and a shutdown; toepen's score
sheets at `/api/score`,
[games/toepen/README.md, "Score bijhouden"](../games/toepen/README.md#score-bijhouden))
with the flags `-addr 127.0.0.1:8081`, `-games DIR` (the game log),
`-static DIR` (dev only: `DIR` is the repository, and the server also
serves the frontend, the union of `DIR/platform/web` and the `web/` of
the game's folder, `DIR/games/<game>` or, for a game of the overlay,
`DIR/extra/<game>` (the one with `<game>.mk`), a path in both or a missing directory being a
start-up error; the same `/^[A-Za-z]{4}$/` → index.html rule as nginx,
`Cache-Control: no-cache`, the nginx CSP and the game's 404 page),
`-fast`, `-origin PATTERN` (repeatable; the apps' origins are allowed
without it, [docs/app.md, "Tables from the app"](app.md#tables-from-the-app)), `-healthcheck` (GET
`http://127.0.0.1:8081/api/health`, exit 0/1; the scratch image has no
curl). Logs with `log/slog` to stdout. Never log chat text or tokens; the
one place chat text is written down is a report: its record in the game
log holds the last lines of the person reported
([Reporting](#reporting)).
Built for js/wasm, `serve.Main` is the engine of a game's app instead: the
same server without HTTP, its connections offered to the page in the same
process ([docs/app.md, "The engine"](app.md#the-engine)).

### platform/cards

The seats and the 32-card deck (7 to ace) that every game uses, with their
wire codes and Dutch names; it imports nothing of the module
(`test/layout.test.mjs`). Klaverjas's `game` package re-exports these names
([games/klaverjas/README.md, "Package game"](../games/klaverjas/README.md#package-game)),
and toepen uses them as they are. A 52-card game brings its own `Card` and
`Rank`, and shares `Seat` and `Suit`.

### platform/words

The words a name may not hold ("Limits" below): Dutch and English
profanity, sexual words, insults and slurs, and the Dutch curses with a
disease (*kanker*, *tering*, *tyfus*, *klere*; not *pest*, which *pesten*,
the card game, holds), about 150 entries in `list.txt`, chosen for the
names people type rather than to be complete. Left out on purpose are
words that are Dutch names or common words (Dick, Cock, Willy, Fokke, Kok,
Prick, *kont*, *slag*) and words for who someone is (*homo*, *gay*), which a name
may say. An entry is a whole word (`kut`), a stem (`tering*`, so
*teringlijer*), an ending (`*lul`, so *dikkelul* but not *lullig*), a
part anywhere in a word (`*kanker*`) or words in a row (`sieg heil`);
an allowed word (`+negeren`, `+kleren`, `+steef`, `+schwarzenegger`)
lifts a hit inside it, and one written in parts (`+kan-kerkhof`) lifts
a hit only where the name has it in the same parts (the last may run on
within its part), so the double surnames *Kan-Kerkhof* and
*Kan-Kerkhofs* pass and *Kankerkhof* and *k a n k e r k h o f* do
not. `porn` is a whole word only, for the Thai names *Pornthip* and
*Pornchai*.

A name is read as a person reads it. Case and accents make no
difference, nor do look-alike letters (full width, Greek and Cyrillic of
the same shape, small capitals, superscripts, the mathematical and
enclosed alphabets), nor digits and symbols written for letters
(0 o, 1 and the bar i or l, 3 e, 4 and @ a, 5 and $ s, 7 t, 8 b), nor a
letter repeated (*kaaanker*; a letter an entry writes twice needs two, so
*mongool* is not *Mongolië*), nor marks and invisible characters inside a
word. A word spelled out (*k a n k e r*, *k.a.n.k.e.r*) or broken up
without spaces (*kan-ker*, *kan.ker*) counts from the start of one of its
parts, so two words side by side ("Dick Anker") never make one; only an
entry of words in a row reads across spaces (*Sieg Heil*). The
table's "(AI)" check reads letters with the same fold. A check takes about
a microsecond.

### Benchmarks

`go test -run '^$' -bench . ./platform/server` measures the table's own
cost: `BenchmarkGame` plays whole matches of its test game in process,
fake humans on connections without a socket. A game measures its own:
klaverjas's (`games/klaverjas/klaverjasserver`, `perf_test.go`) plays
whole matches over websockets with random legal decisions,
`BenchmarkGame` (a match of 16 hands: solo, gedraaid, four humans, three
and two players; and the lesson on the basic game, 8 hands),
`BenchmarkMarshalState` (every update of a solo match encoded again),
`BenchmarkStateGameOver` (the state after 24 hands, solo and in training
with open cards) and `BenchmarkWSGame` (a solo match with and without
permessage-deflate, with the bytes on the wire); `go test -run PerfWire -v
./games/klaverjas/klaverjasserver -args -perf.wire` lists what one
connection receives in a match, per kind of message and per key of the
state (skipped without the flag).

## Rooms and codes

- Code: 4 letters from `ABCDEFGHJKLMNPQRSTUVWXYZ` (no I, O), unique among live
  rooms, case-insensitive on input. Join link: `https://SITE/ABCD`
  (`https://klaverjas.kroes.dev/ABCD`).
- The creator is host, at the seat "Seats and the lobby" below gives. If
  the host leaves, the next human
  becomes host (a connected one first); if the host stays disconnected for
  30 s while another human is connected, the next connected human does. With
  nobody else connected the role stays, so a host who comes back first keeps
  it. This is checked when the host's 30 s are up, when a human joins or
  comes back, and when someone else gives a host command such as `rematch`
  or `lobby`; a check that finds the host gone for less than 30 s while
  someone else is connected (a leave may hand the role to a human gone a
  moment) runs again when the 30 s are up.
- A room is removed 30 min after game over (players
  still connected get `onbekend`) and at once when the last human leaves its
  lobby. With no human connected it is removed after 30 min while a game runs
  that still has a human seat, and after 5 min in the lobby, after game over,
  or once every human has left (a seat its player left counts as no human,
  here and for the host; it can be taken over until then). Max 1500 rooms
  (`Config.MaxRooms`): when full, a new game
  replaces the room that has had no human connected for longest (at least
  2 min), else error `te-veel-spellen`.

## Seats and the lobby

`players` seats (`0..players-1`). The lobby starts with only the
creator seated (and the bots of the game's `Opening`, "Rooms without a
lobby" below); nobody places bots by option. The host can put a bot (chosen
or random) on any empty seat and remove bots. Humans may move to any empty
seat. At start, empty seats get random distinct bots. Changing `players` in
the lobby keeps everyone whose seat stays; a human on a seat that goes moves
to the first free seat (a bot makes way if needed), a bot on it leaves; with
more humans seated than the new number, error `ongeldig` ("Er zitten al 3
mensen aan tafel.").

An ordinary room that waits in its lobby seats its creator at a random
seat of the table, and each joiner at a random empty one; who wants
another seat moves there. Every other room has a fixed seat for its
creator: seat 0 after `create` with `start` (quick play), after `create`
with a seed (the cards go with the seats, so the same seed gives the
creator the same hand again) and in
klaverjas's training, and the `Seat` of a game's `Opening` that names a seat other than 0, bots,
`Start` or `Locked`. The seat is drawn from the room's own generator, as the bots'
faces are; the deals have their own stream ("The seed" below), which a
seat does not touch.

## Joining

- Joining a lobby: a random empty seat ("Seats and the lobby" above); with
  none → error `vol`, whose text says
  what to ask the host: one bot less when bots fill a seat, else a seat more
  under *Spelers* (with as many people seated as the game allows, nothing
  can be done).
- Joining a running game, or one that is over: allowed only to take over a
  seat a human left, still waiting or played by the AI the others let in,
  else error `gestart` (after game over its text asks the host to set the
  table up again). A joiner with the name of a player who left gets that
  seat (their team, their cards), else the waiting seat whose turn it is
  goes first. The line is "Kees neemt de plaats van Anna over." (or "… van
  Opa Dirk (AI) over."), and "Anna neemt de plaats weer in." for the same
  name again (anyone with the code may type it, so the line claims no
  more).
- A fixed table (klaverjas's training, a game's
  `Opening.Locked`) refuses every joiner with `vol`, whose text is the
  game's; only its own player gets back in after a lost connection, by
  the seat token or by name, and not after `leave` ("Reconnect, dropping
  out and leaving" below).
- A join refused from a full lobby or after game over is told to the table:
  the system line "… wilde aanschuiven, maar de tafel is vol." and, for the
  host only, a `refused` message
  ([protocol.md, "Server → client"](protocol.md#server--client)), at most
  once per 30 s per room whatever the name (names are free text; a code
  guesser must not flood the host).

## Rematch and back to the lobby

After game over the host chooses: `rematch` starts a new match at once with
the same seats and options; `lobby` takes the room back to phase `lobby`
under the same code and options. There the humans keep their seats (except
those disconnected for longer than the 30 s host grace), bots placed in the
lobby stay, and the seats humans left, or that bots filled at the start or
took over from a human who left, are empty again, so a late friend can join
and the host can change seats, bots and options before starting. Scores
and the previous hand are cleared.
The system line says "Wie wil, kan nu aanschuiven." only when a seat is
free. A game may have rooms without a lobby (klaverjas's training, and a
game's fixed tables: "Rooms without a lobby" below);
there `lobby` is refused.

## Rooms without a lobby

A game that implements `Opener` says how each new room opens
(`Opening`): mostly a table of its own that starts at once and that
nobody else joins (a training table), though a fixed table may keep its
lobby. The zero `Opening` is an ordinary room, and so is every room of a
game without `Opener`: its creator sits at a random seat when it waits in
its lobby ("Seats and the lobby" above). The table calls `Open` once, on `create`, after
the room's options are set, with the game's own options and the create
message. The table's options (`players`, `ai`, `tempo`, `seed`) are not
passed: a game that needs them, say for `Seat` or `Bots` on a table of
several sizes, reads them from `m.Raw`, unchecked, as `create` asked
for them.

- `Seat`: the creator's seat, and the host's (a seat off the table is
  logged, and the creator sits at 0).
- `Bots`: a persona ID per seat, "" for none. These bots sit down at once
  and stay, also on `rematch`, as bots placed in the lobby do; the seats
  left empty get random bots at the start as usual. A bot the table cannot
  seat (on the creator's seat or off the table, an unknown persona, one at
  the table already) is logged and left out.
- `Start`: the match starts at once, as with `create`'s `start` (the
  creator gets the lobby state first, as one update).
- `Locked`: when not empty, the table is fixed. A joiner who would take a
  seat, in the lobby, in a match or after it, gets `vol` with this text
  (a seat its player left is no exception, and nobody is told: the host
  cannot make room). In the lobby `sit`, `bot`, `unbot` and an `opts`
  that changes `players` get `ongeldig` "Deze tafel ligt vast.", and so
  does `lobby` after game over; the other options and `start` work in a
  fixed lobby, and `rematch` after game over. The room's own player gets
  back in after a lost connection: with the seat token, and without it by
  the same name once the seat has been disconnected for 3 min; one who
  left (`leave`) does not ("Reconnect, dropping out and leaving" below).

`o` is the room's own game options: `Open` may change them (a lesson that
fixes its form), and the state shows them from the first update. The
table's options (`players`, `ai`, `tempo`, `seed`) it sets through
`Opening.Opts`, a func the table calls with them after create's: a
training table of four at tempo rustig, say; a value the table would
refuse is logged and left as it was. It cannot change the texts of the
refused lobby commands. In `Bots`, `RandomBot` asks for a persona the
table picks, one not at the table, seated after the named ones. A game
that wants its bots at one strength on such a table, whatever `ai` says,
keeps brains of its own for them and decides with those in
`Play.Decision` instead of the table's.

Klaverjas's training is a room of this kind
([games/klaverjas/README.md, "Training mode"](../games/klaverjas/README.md#training-mode)).

## Reconnect, dropping out and leaving

- Reconnect: `join` with the room's code and the seat token returns you to
  your seat, mid-game included. Without the token (another device, cleared
  storage), a `join` with exactly the same name takes back a human seat that
  has been disconnected for at least 3 min (a locked phone keeps its seat):
  the seat gets a new token, the old one then gets `onbekend`, and a system
  line says "… speelt verder op een ander apparaat".
- A human who disconnects keeps the seat (event `away`: the connection is
  lost, `connected: false`) and plays it again on return (`back`). A second
  connection that joins with the same token takes the seat over; the old one
  gets `onbekend`.
- An explicit `leave` in the lobby empties the seat; in a match or at game
  over it makes a *left* seat: no connection, no token, the name stays for
  display (`left: true`), event `leave`, system line "Anna is vertrokken."
  Nobody plays a left seat until a joiner takes it or the others let an AI
  take it; a rematch fills it with a random bot like an empty seat, and
  `lobby` frees it.

## Takeover consent

**No AI plays a human's seat without the consent of every other connected
human.** (Bots placed in the lobby or filling seats at the start, and games
of one person with bots, are not affected.) On the turn of a player who
dropped out or left (in a phase where the game waits for a player's
decision, each game's own; no pause pending) the game waits for them. The
others are asked whether an AI may play that seat
(state `takeover`, `{seat, left}`) at once for a left seat, and for a
player who dropped out once they have been gone 10 s (`askAfter`, scaled
by `-fast` like every delay), counted from the later of the turn opening
and the drop-out; as long as someone is connected to answer. Every
connected human answers with `vote` (`players[i].vote`), naming the
question (`seat`, `left`), and may change the answer while the question is
open. When all of them said yes, an AI takes over (event `takeover`): for
a player who dropped out the substitute (a neutral bot, level normaal,
`away: true`) plays until they return ("Iedereen is akkoord: een AI-speler
speelt zolang voor Anna."); a left seat goes to a random persona at the
room's level ("Iedereen is akkoord: Opa Dirk (AI) neemt de plaats van Anna
in."), which a joiner may still take over. A no keeps the game waiting.

Unanimity is checked after every vote and whenever the voters change: who
leaves takes their vote along, and so does who drops out, except that a no
holds for `askAfter` after its voter dropped out (a reload or a phone
switching apps must not let the AI in against it; back sooner, they still
have it); who connects or joins has not voted yet. The question closes,
every vote cleared, when the player returns, an AI takes over, or a joiner
or a reclaim by name takes the seat. While nobody else is connected it
rests (`takeover` null, nobody is asked, the game pauses) but keeps a no
that still holds: whoever is back first cannot let the AI in against it
before that no has run out (a blip that drops the whole table). Consent
lasts until the player returns, and for this match only: a later drop-out
asks again, and so does a rematch for a player still gone. With one human
(alone with bots) nobody can be asked: the game waits for the player.

## Background decisions

A bot (or substitute) decides once per turn, in the background: a strong
search may use all cores for a moment. Reconnects, window switches and a
seat changing hands during the turn reuse that decision; it is played when
the think time is up (counted from the turn, or from the takeover).

## Pauses

During a pause nobody may act (`turn` is -1). Humans have no time limit.
Which events start and end a pause is each game's (klaverjas:
[games/klaverjas/README.md, "Pauses"](../games/klaverjas/README.md#pauses)).
A game may end a pause sooner, or hold it until a player has read
something (`Table.SetPauseEnd`, the zero time to hold): a held pause ends
only when the game moves its end again or ends it.

If no human is connected, the game pauses (bots do not play, the hand
summary waits, nobody is asked); when someone returns, bots think again and
the summary countdown restarts. If the game waits for an absent player, the
question is back at once when it had been asked or that player has been
gone 10 s by then (counted as above: the pause does not reset that clock),
else once they have.

## Bot chat

What a bot says is its game's (klaverjas:
[games/klaverjas/README.md, "Bot chat"](../games/klaverjas/README.md#bot-chat);
toepen: `toepbot.Chat`). The server allows a bot at most one line per trick
and one per 8 s, scaled by Chattiness (the gap is 8 s / max(Chattiness,
0.2)); per event at most one bot speaks (two for the greeting and game
end), and about 60% of human lines get a reply attempt. A game's coach
lines (`Table.CoachChat`: a lesson step) are outside these limits; the
game says them and decides how many. A game's `Play` that implements
`Chatter` says which bots greet (a coach who opens with a lesson does
not) and what event a bot answers a human's line with (klaverjas: whether
the bot is the speaker's partner, and whether its side plays); without
it every bot greets and a reply's event has the line and whether a hand
is in play. A bot does not
repeat one of its last two lines for the same kind of event (numbers aside:
"20 roem" and "50 roem" are one line); it asks for another line a few times
and otherwise stays silent.

## The seed

Every deal of a match follows from its seed alone (`dealRNG`). Whoever
knows the seed while the match runs can start a game of their own with it,
with open cards (klaverjas's Oefenen), and see every hand of
this one. So no message to any client names a seed the server drew
before the match is over: not the chat, not the state (`opts.seed` is the
option, 0 then), not an event or another message. The game log
keeps it (`match`), on the server only. At game over, right after the
event `gameOver`, the table names it in the chat for every game: "De seed
van dit spel was 482913." Klaverjas's Spelanalyse, sent only at game over,
has it as well. What uses the seed afterwards starts from there: the
Spelanalyse, a new game with the seed typed in. A rematch
without a chosen seed draws a new one, named at its own end.

A seed chosen in the options is the table's own choice and stays visible
to it: `opts.seed` carries it from the lobby on (the lobby shows it), and
a rematch deals from it again. A seed deals each seat its cards: a room
made with a seed keeps its creator at seat 0, so the same seed gives the
same hand again, and a joiner, who sits at random, moves to the seat they
had if they want theirs. The start line names no seed, chosen or
drawn, and game over names a chosen one too.

Keeping the seed out of the messages takes away the easy way, not every
way: a seed has at most nine digits, and with the source at hand someone
can search the seeds for the one that deals the cards they hold. Nothing
that needs deals nobody can know in advance (a ranking, a daily challenge)
can rest on the seed alone.

## System chat lines

System chat lines (`sys`, seat -1) from the table: joining, a join refused
because the table is full, leaving, an AI taking a seat with everyone's
consent, a player back from a substitute ("… is terug."), a seat taken back
on another device, host changes, a tempo changed in a match ("Table
options" above), rematch, back to the lobby (and a gone
player's seat freed), and the seed of the match at game over ("The seed"
above). Each game writes the start of every match, rematches included,
without the seed (klaverjas:
[games/klaverjas/README.md, "Chat at the start of a match"](../games/klaverjas/README.md#chat-at-the-start-of-a-match);
toepen: [games/toepen/README.md, "Server"](../games/toepen/README.md#server)).

## Calls

The people at a table may call each other with sound and video (`call.go`).
The media go directly between their browsers (WebRTC, a connection for
every two of them in the call); the server only keeps who is in the call
and passes the session descriptions on, and it logs nothing of a call. A
connected human joins with `call`, naming a session the browser makes up
(8–32 letters and digits, none another seat's), with `mic` and `cam` on or
off, and changes them with the same message; `call` with `id` "" hangs up.
Every change is an update without event (`players[i].call`; in the lobby a
`lobby` event). The call belongs to the connection: it ends when the
connection goes (`away`), when another connection takes the seat (a second
window, a reconnect, a reclaim by name) and when the seat is left or taken
over; a seat moved in the lobby keeps it, and so do a rematch and the way
back to the lobby. `rtc` passes a description (an offer or an answer, with
every address found, at most 12000 bytes) from a seat in the call to the
session it names (`to`), as `rtc` with the sender's session and seat; a
description for a session that is no longer in the call, or from a seat
that is not in it, is dropped, and so is one between two people of a
block ("Blocking" below). `call` and `rtc` share a bucket per seat:
10, then 2 a second (more: error `limiet`). The page's side is in
[frontend.md, "Calling"](frontend.md#calling).

## Blocking

A person at the table blocks another with `block` (`seat`, `name`,
`on: true`, and `ts` from a chat line) and lifts the block with
`on: false` (`block.go`). `name` is the name the page showed. Without
`ts` (a tap on a seat or a row of *Spelers aan tafel*) the block is about
the person at `seat` called `name`, else the last person of that name to
leave from that seat; when neither is there, as when someone else sat
down while the sheet was open, it gets `ongeldig` "Die speler zit daar
niet meer.", so a sheet left open never blocks the wrong person. With
`ts`, the `ts` of the line tapped, the server finds the line of that
seat, name and `ts` in the room's chat log and takes its writer, kept
with the line and never sent: wherever they sit now (they may have moved
in the lobby), or among the last people to leave ("Reporting" below); by
the person first, else by the device key, back under another name. A
line no longer in the log falls back to `seat` and `name`, and then to
the one other person of that name at the table (the writer moved
since), unless someone of that name is among the last to leave.
Oneself, a bot and someone not found get `ongeldig`. A block or its end
takes a token of a bucket of its own, 5 at once, then 1 a second (more:
`limiet`); the same again changes nothing and costs nothing, and gets
the `chatlog` alone. The blocker gets the `update` and then a
`chatlog`, the room's chat log as they get it now, after every block
and every end of one, so the page shows exactly what the server sends
them. Until the block is lifted or the room goes:

- Neither gets the other's chat lines, live or in the chat log of a
  join or reconnect; everyone else gets them, and the table's and the
  bots' lines reach everyone. In a room without a block a line is
  encoded once and sent to all, as ever.
- The blocker's state has the person blocked with `blocked: true`, and
  each has the other with `call` null, so their pages close the
  connection between them (call.js's reconcile) and open it again once
  the block is lifted; to the person blocked the blocker looks as if
  they hung up. Every other state shows both as before. An `rtc` from
  one to the other is dropped.
- Every block and every end of one is a `block` record in the game log
  ("Game log" below). A report blocks too ("Reporting" below).

The page sends the device's key with every `create` and `join`: 16
random bytes in lowercase hex, kept in `kj.device`
([frontend.md, "Storage"](frontend.md#storage)), and never in the
address of `/ws`, which proxies log. The server takes 32 lowercase hex
digits and nothing else (another value counts as none), and the seat
keeps it: a reconnect by seat token without one (an old app build) keeps
the seat's, a reconnect with another brings that one, and a seat taken
back by name, or taken by a joiner, has the joiner's. The room keeps a
block by the key and the person (`Table.Person`) of each side, so it
holds when the person blocked comes back under another name on the same
device, and for a page without a key while the person keeps the seat.
Two seats on one device are told apart by their person alone.

## Reporting

A person at the table reports another to the site's owner with `report`
(`seat`, `name`, `reason`, `text`, and `ts` from a chat line;
`report.go`). The person is found as for a block ("Blocking" above): by
the chat line of `ts`, or the person at `seat` called `name`, or, when
nobody of that name sits there now, the last person of that name to
leave from that seat. The room keeps the last 8 people to leave it
(by `leave`, or freed from their seat on the way back to the lobby), each
with the seat they had, their name, the address and device of their last
connection, their key and their last lines, so someone who abuses the
chat and leaves at once, in the lobby too, where no match record names
them, can still be reported while the room lasts. Oneself, a bot, an
empty seat and a name not found get `ongeldig`, and so does a `reason`
that is none of the codes `grof`, `seksueel`, `bedreigend` and `anders`
([protocol.md, "Client → server"](protocol.md#client--server)). `text` is
cleaned as a chat line ("Limits" below) and cut at 300 characters. A seat
may report 3 times at once, then once every 20 seconds (more: `limiet`);
a refused report does not count.

A report:

- is a `report` record in the game log ("Game log" below), with the last
  10 lines the person reported typed in the room, from the room's chat
  log of 50 lines (or, for someone who left, those kept when they left);
- blocks the person reported for the reporter ("Blocking" above), unless
  the reporter blocked them already: a `block` record of its own and an
  `update`. For someone who left, the block holds their key, and so holds
  when they come back on the same device;
- is answered with a `chatlog`, the chat log as the reporter gets it now,
  and then `reported`, once the record is queued;
- may ban the person reported, or the reporter: the admin reads the
  report records within seconds, applies its ban rule and writes each ban
  in the ban file ("The ban file" below, [admin.md, "Bans"](admin.md#bans)).
  The server keeps no count of reports and removes nobody from a table: a
  ban holds from the person's next `create` or `join`, and whoever no
  longer wants to play with someone blocks them or leaves.

## The ban file

`bans.txt` in the game log's directory (`/data/bans.txt` in the game's
volume; without `-games` there is none) turns people away (`bans.go`):
one entry a line, `key:` and a device key ("Blocking" above), an address
(`198.51.100.7`, `2001:db8::7`) or a range of them (`198.51.100.0/24`,
`2001:db8::/64`); `#` starts a comment, blank lines are left out, and a
line that is none of these is said in the server log, by its number. The
server reads the file when it first needs it and again when its time or
size changed, looking at most once every 10 seconds; a file that is not
there bans nothing. An address the file names gets `error` `geweerd`,
"Je kunt hier niet meer aan tafel.", when its websocket opens, and the
connection is closed (as for `app-oud`, "Apps and versions" below); a
device key it names gets the same error at `create` and `join`, a join by
seat token included. Someone at a table already plays on until they
reconnect or join again. The page goes home with the message, and
connects again only when its player tries again, as for `app-oud`
([frontend.md, "Connection"](frontend.md#connection)). A key is the way to ban: many people share an
address (a club's wifi, a mobile carrier's CGNAT). How the owner adds a
line is in [deployment.md, "The ban file"](deployment.md#the-ban-file).

The server only reads the file. The admin writes it, for the bans its
rule makes of the reports and those the owner makes or lifts on its page
([admin.md, "Bans"](admin.md#bans)), and so may the owner by hand. Its
lines, times in UTC as RFC 3339:

- `key:<key>  # automatisch <time>: <name>, gemeld door <names>`, or
  `…: <name>, meer dan 10 meldingen op een dag`: a ban of the rule, at the
  time of the report that made it;
- `key:<key>  # met de hand <time>: <name>`: a ban with *Weren*;
- `# opgeheven key:<key> <time>: <the lifted line's comment>`: a lift with
  *Opheffen*, which took the key's line out. A comment to the server; the
  admin reads it as the moment the key's count starts again.

The admin replaces the file whole, a temporary file renamed over it, so
the server never reads half of it.

## Apps and versions

A game's app carries the page of its build, and an installed app keeps it
until it is updated through its store, which takes days for some players
and never for others; the server is always the newest. The app's page
names its build when it connects, `/ws?app=7` (`APP_BUILD`,
[app.md, "The page in the app"](app.md#the-page-in-the-app)); a browser
names none. The game's `serve.Site.MinAppBuild` (`Config.MinAppBuild`) is
the oldest build the server still speaks with: an older one, or a build
that is no number, gets `error` `app-oud`, "Werk de app bij om met anderen
te spelen.", and its connection is closed. Its page goes home, where the
games on the engine still play. 0 refuses none. A build from before this
rule names none, as a browser does, and is never turned away: Toepjannie's
builds 1 and 2. Score bijhouden's own connection (`/api/score`) names no
build.

A connection that names a build is an app's: while it holds a seat, the
state has `app: true` for that seat
([protocol.md, "The shared state"](protocol.md#the-shared-state)). An
app sends and shows only the game's reactions, and the website tells its
player who at the table reads no typed lines
([app.md, "Chat in the app"](app.md#chat-in-the-app)). The server sends
every page the same lines; the app leaves out the typed ones.

The rule: a change to what the server sends or reads keeps the page of
the newest build in each store working, the build every player can
update to. A change an older page cannot follow (a field it reads goes or
changes its meaning) keeps sending what that page reads until the build
that reads the new form is in every store, F-Droid's included; then
`MinAppBuild` becomes that build. Toepen's is 1, which turns none of its
builds away yet (`cmd/toepen`).

## Game log

With the flag `-games DIR` (each pod keeps it in the volume `<game>-games`,
[deployment.md, "The game log"](deployment.md#the-game-log)), the server
writes one JSON line per event, appended to `games-YYYY-MM.jsonl` (UTC
month) by one writer goroutine behind a queue of 4096 lines (a full queue
drops a line and says so in the server log; so does a directory that
cannot be written). Used for statistics and to improve the game, and kept
for at most 12 months: the writer removes the month files older than the
current month and the eleven before it, at its start and every hour
(`gameLogMonths`).

Records, each with `t`, the `match` id and `at` (UTC):

- `match`: `version` (the commit the server was built from, as in
  `/api/health`, "dev" from source), `room`, `seed`, `game` (the game's
  name), `opts` (`GameOptions.Wire`), and `players`: `{seat, name, ip,
  device}` for people, the browser's User-Agent cut at 300 bytes, or
  `{seat, name, bot, level}`. A game's `Play` that implements `Recorder`
  writes its own shape of it from these fields. Klaverjas's has no
  `game`, and always has `training`
  ([games/klaverjas/README.md, "Game log records"](../games/klaverjas/README.md#game-log-records)).
  A person's entry, here and in `seat` and `block`, has `key`, the
  device's key, when the page sent one ([Blocking](#blocking)).
- `seat`: a seat that changed hands mid-match (`hand`, `player`). When an
  AI takes over for an absent player ([Takeover consent](#takeover-consent)),
  `player` has `bot` `invaller`, `level` `normaal` and that player's name;
  when the player comes back, no record is written.
- `end`: `total`, `winner`.
- `close`: a room removed before game over (`hand`, `reason`); a match cut
  short by a server restart has neither `end` nor `close`.
- `block`: a person blocked another (`on` true) or lifted the block
  ([Blocking](#blocking)): `room`, and `by` and `of`, each `{seat, name,
  ip, device, key}` (address and device while connected); `match` is ""
  in the lobby.
- `report`: a person reported another ([Reporting](#reporting)): `room`,
  `reason` (the code), `text`, `by` and `of` as in `block` but with the
  address and device of their last connection, `left: true` when the
  person reported had left the room, and `lines`, `[{at, text}]`, the
  last lines they typed there, oldest first; `match` is "" in the lobby.
  These lines are the only chat text the server writes down.

A game on the Game API adds its own records with `Table.Log` (toepen:
`round`); klaverjas writes `hand`, `review` and `feedback`
([games/klaverjas/README.md, "Game log records"](../games/klaverjas/README.md#game-log-records)).

The admin reads these files as this section describes them, so a change
to a record's shape is one to what it shows
([admin.md, "The data"](admin.md#the-data)).

## Pacing

The table's pace of a tempo (`Table.Pace`), in ms, scaled by tempo;
`-fast` multiplies everything by 0.05. Klaverjas plays by it; a game may
have pauses of its own (toepen:
[games/toepen/README.md, "Server"](../games/toepen/README.md#server)).

| | rustig | normaal | snel |
|---|---|---|---|
| bot think time (× persona Speed, ± 30%) | 1500 | 900 | 450 |
| deal animation before first action | 2000 | 1500 | 900 |
| trump/bid announcement pause | 1200 | 900 | 500 |
| completed trick on table before collect | 2200 | 1500 | 800 |
| hand summary before auto-continue (unless all humans `ready`) | 15000 | 12000 | 8000 |

Klaverjas with roem melden lets a completed trick with roem lie 3.4 s,
0.4 s for its last card's flight and 3 s for its call, at every tempo
(`-fast` cuts it too), or until 800 ms after a call, but at least the
tempo's trick pause
([games/klaverjas/README.md, "Roem melden"](../games/klaverjas/README.md#roem-melden)).

The hand summary also ends as soon as every human still connected is
`ready`, including when the last one not ready leaves or drops. A game on
the Game API says how long its summary waits (`Table.Summary`), and with
`Table.SummaryTogether` that it counts down only while more than one
person sits at the table (a join or a leave during the summary starts or
stops it); klaverjas's waits for `ready` when one person is at the table
([games/klaverjas/README.md, "Pauses"](../games/klaverjas/README.md#pauses)).

A game on the Game API may play on faster (`Speeder`): the table divides
the game's delays by the `Speed()` of the match, asked whenever a delay
starts (a pause, the summary, a bot's think time, `Table.Later`), so a
change holds from the next delay on and a delay that runs keeps its
length. Only the game's own pace goes faster: the delays about people
(the takeover question's 10 s, the host's 30 s) and the gaps of bot chat
keep theirs. Toepen plays the rest of a match out ten times as fast once
only AI players are left and everyone at the table chose it
([games/toepen/README.md, "Only AI players left"](../games/toepen/README.md#only-ai-players-left)).

## Limits

WebSocket messages ≤ 16 KiB (a call's session description takes several);
per connection ≤ 20 messages/s (excess:
disconnect) and ≤ 1 `join` per second (burst 3; more: error `limiet`); chat
≤ 200 characters, 1 per second with burst 5, which a change of the tempo
counts against too; a `block` or its end 5 at once per seat, then 1 a
second; a `report` 3 at once per seat, then 1 every 20 seconds; names
1–20 characters (nothing
visible → "Speler") and never with "(AI)" in them, in any spelling (case, full
width, accents, look-alike letters or brackets, spaces or invisible
characters in between): only bots carry it. A name with a word of
[platform/words](#platformwords)'s list gets error `naam`, "Kies een
andere naam.", at `create`, before a room is made, and at `join`, before
the name is shown anywhere (no system line, no `refused`); it counts as no
failed join, and a `join` with a valid seat token is not checked again.
Names and chat lose control and format
characters (bidi controls, zero-width spaces, soft hyphens, tag characters; a
zero-width joiner stays between visible characters, as in 👩‍🏫), blank fillers
(Hangul fillers, the empty Braille pattern) count as spaces, runs of whitespace
become one space, trimmed, and a character keeps at most 3 combining marks; a
chat line with nothing visible is dropped. Room creation ≤ 60 per 10 minutes
and ≤ 60 live rooms per client IP (`X-Real-IP` from nginx, else remote address;
over a limit, or `MaxRooms` reached with no idle room to replace: error
`te-veel-spellen`); ≤ 150 websocket connections per IP (more: HTTP 429 before
the upgrade). Failed joins (`onbekend`, `vol`, `gestart`) ≤ 200 per minute per
IP; then joins from that IP get `limiet` for 5 minutes, except a `join` with a
valid seat token (guessing room codes stays slow). These limits leave room for
a club on one wifi: 25 tables of four, sockets of phones that dropped out, the
old tables during a new round, a failed join per phone. Chat over the limit: error
`limiet`; over the message rate: error `limiet`, then the server closes the
connection (status 1008). WebSocket `Origin` must match
the Host (coder/websocket default) or an `-origin` pattern. The server pings a
connection that it has heard nothing from, or sent nothing to, for 25 s
(checked every 5 s; nginx and reverse proxies commonly time out idle
proxied connections at 60 s), and closes it when the pong does not come
within 20 s. The browser pings every
20 s itself and gets a `pong`, so a page that runs gets no server pings, and a
phone's radio wakes for one keepalive rather than two on clocks of their own.
