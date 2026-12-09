# Protocol

One websocket at `/ws` (same origin, `wss:` in production). All messages are
JSON objects with a type field `t`. Seats are absolute (`0..players-1`); the
client rotates so `you` is at the bottom.

This file has the table's part, which every game shares: the messages of
rooms, seats, the lobby, chat, calls, blocks, reports and the takeover
question, the error codes, how updates work, the table's events and the
shared keys of the state. Each game adds its own moves, events and state keys
([games/klaverjas/README.md, "Protocol"](../games/klaverjas/README.md#protocol);
[games/toepen/README.md, "Protocol"](../games/toepen/README.md#protocol)).
A game's messages are unknown on another's server: they are answered with
`ongeldig`, "Dat bericht ken ik niet.". What the server does with the
table's messages is in [server.md](server.md).

## Client → server

| `t` | Fields | When |
|---|---|---|
| `create` | `name`, `opts` (partial ok), `start` bool, `key`; a game may read more (klaverjas: `training`) | Home. `start:true` starts at once (quick play vs bots), with you at seat 0; without it the room waits in its lobby and you sit at a random seat, or at seat 0 when `opts` has a seed ([server.md, "Seats and the lobby"](server.md#seats-and-the-lobby)); a game may open the room otherwise ([server.md, "Rooms without a lobby"](server.md#rooms-without-a-lobby)). `joined` names the seat |
| `join` | `code`, `name`, `token` (optional), `key` | Join link, code entry, reconnect. A newcomer to a lobby gets a random empty seat. `key`, in `create` too: the device's key, 32 lowercase hex digits; another value counts as none ([server.md, "Blocking"](server.md#blocking)) |
| `sit` | `seat` | Lobby: move to an empty seat |
| `bot` | `seat`, `id` ("" = random) | Host, lobby: put a bot on an empty seat (or replace a bot) |
| `unbot` | `seat` | Host, lobby: remove a bot |
| `opts` | `opts` (partial) | Host, lobby; `tempo` alone: anyone at the table, any time ([server.md, "Table options"](server.md#table-options)) |
| `start` | | Host, lobby |
| `ready` | | Phase `handEnd`: continue now (ignored once the next hand is dealt: a late tap on the summary) |
| `vote` | `seat`, `ai` bool, `left` bool (optional) | While state `takeover` is set, every connected human: may an AI play that seat (`true`), or wait (`false`)? `seat`, and `left` when sent, as in `takeover`: the question it answers (the client sends `left`, so a yes for a stand-in never counts for a seat given away). Can change while the question is open ([server.md, "Takeover consent"](server.md#takeover-consent)); the same answer again changes nothing, so no `update` follows |
| `chat` | `text` | Any time |
| `call` | `id` (8–32 letters and digits; "" hangs up), `mic` bool, `cam` bool | Any time: join the call, switch the microphone or camera, hang up ([server.md, "Calls"](server.md#calls)). The same again changes nothing |
| `rtc` | `to` (a session in the call), `desc`: `{type: "offer"\|"answer", sdp}` | In the call: a session description for that session, passed on as `rtc` ([server.md, "Calls"](server.md#calls)) |
| `block` | `seat`, `name`, `on` bool, `ts` (optional) | Any time: block a person (`true`) or lift your block (`false`) ([server.md, "Blocking"](server.md#blocking)). `name` is the name the page showed: the person at `seat` called `name`, else the last person of that name to leave from that seat; someone else there now: `ongeldig`, "Die speler zit daar niet meer.". `ts`, from a tap on a chat line: the `ts` of that line, whose writer the server finds wherever they sit now or among those who left (the line's `seat` and `name` go with it); a line gone from the server's log finds them as without `ts`, and then as the one other person of that name at the table, unless someone of that name left a moment ago. Answered by the `update` and a `chatlog`; oneself, a bot or someone not found: `ongeldig`; past 5 at once, then 1 a second: `limiet`. The same again changes nothing and is answered by the `chatlog` alone |
| `report` | `seat`, `name`, `reason`, `text` (optional), `ts` (optional) | Any time: report a person to the site's owner, and block them ([server.md, "Reporting"](server.md#reporting)). `seat`, `name` and `ts` find the person as for `block`. `reason`, a code; the page has the labels: `grof` (Grof of beledigend), `seksueel` (Seksueel of naakt), `bedreigend` (Bedreigend of pesten), `anders` (Iets anders). `text`: what happened, at most 300 characters. Answered by the `update` of the block it makes (none when the person was blocked already), a `chatlog` and `reported`; oneself, a bot, an empty seat, a name not found or another `reason`: `ongeldig`; past 3 at once, then 1 every 20 s: `limiet` |
| `rematch` | | Host, phase `gameOver`: new match, same seats and options |
| `lobby` | | Host, phase `gameOver`: back to the lobby, same code and options ([server.md, "Rematch and back to the lobby"](server.md#rematch-and-back-to-the-lobby)); refused in a room without a lobby |
| `leave` | | Leave the room |
| `ping` | | Keepalive (server answers `pong`); the page also sends one as each connection opens |

A fixed table (klaverjas's training, a game's locked
room) refuses a new joiner with `vol` (its own player still gets back in
by the seat token, or by name after 3 min); in its lobby `sit`, `bot`,
`unbot` and an `opts` that changes `players` get `ongeldig`, and so does
`lobby` after game over
([server.md, "Rooms without a lobby"](server.md#rooms-without-a-lobby)).

The shell's feedback form (`panels.feedbackForm`,
[frontend.md](frontend.md)) sends `feedback` and waits for `saved`; those
are a game's messages, klaverjas's
([games/klaverjas/README.md, "Client → server"](../games/klaverjas/README.md#client--server)),
and toepen refuses them.

## Server → client

| `t` | Fields |
|---|---|
| `joined` | `code`, `seat`, `token` (store in localStorage under `kj.token.<code>`) |
| `update` | `seq`, `ev` (event or null), `s` (full state for you) |
| `chat` | `msg`: `{seat, name, text, ts, bot, sys}` (`sys`: system line, seat -1), and `coach: true` on a line of the game's coach (the bot at `seat`; a lesson step, klaverjas's Juf Jannie), which the client shows as the coach's, not as a speech bubble; other lines have no `coach` |
| `chatlog` | `msgs`: last 50, sent after `joined`, and to the blocker after every `block` (also one that changes nothing) and every `report`; it replaces the lines shown. Neither it nor `chat` carries a person's line to someone on the other side of a block with them ([server.md, "Blocking"](server.md#blocking)) |
| `refused` | `name`: to the host only, someone could not join because the table is full ([server.md, "Joining"](server.md#joining)); no state change, so no `update` |
| `rtc` | `from` (the sender's session), `seat` (the sender's), `desc` as sent: to the session named only ([server.md, "Calls"](server.md#calls)) |
| `reported` | (none): to the reporter, the report is taken ([server.md, "Reporting"](server.md#reporting)), after the `update` of a block it makes and the `chatlog` |
| `error` | `code`, `msg` (Dutch, ready to show) |
| `pong` | `v`: the server's version (`/api/health`'s), so a page sees when a new server has taken over ([frontend.md, "Connection"](frontend.md#connection)) |

A game may send a message of its own to one seat (`Table.Send`,
[server.md, "Table"](server.md#table)): an answer for that player alone,
such as the review of one hand, with a `t` that is none of the above.
Such a message does not count as the answer to a move in the game
module's `ACKED`, which only `update` and `error` give
([frontend.md, "Connection"](frontend.md#connection)), so a move the
server answers only this way stays out of `ACKED`.

## Error codes

`onbekend` (no such room, or no longer in it: room removed, seat
taken over by another window, or taken back by name on another device), `vol`
(a full table, or a fixed one: then `msg` is the game's text),
`gestart`, `geen-host`, `niet-jouw-beurt`, `ongeldig` (bad card/suit/fields;
`msg` is the game's Dutch explanation, for a card why it may not be played;
a `vote` with no open question about
that seat, or another one (`left` sent and different), also one that comes too late:
"Die vraag staat niet (meer) open."), `limiet` (rate limit, also for joins after too many failed ones),
`te-veel-spellen`, `herstart` (server restarting; client reconnects after a
delay), `app-oud` (an app's build older than the server speaks with, sent
once on its connection before the server closes it:
[server.md, "Apps and versions"](server.md#apps-and-versions)), `naam`
(`create` or `join` with a name the table refuses, "Kies een andere
naam.": [server.md, "Limits"](server.md#limits)), `geweerd`
("Je kunt hier niet meer aan tafel.": the owner's ban file names the
device's key, at `create` or `join`, or the address, sent once when the
connection opens before the server closes it:
[server.md, "The ban file"](server.md#the-ban-file)).
An error that refuses a `block` or a `report` has `for`, the refused
message's type (`block`, `report`): the page undoes the block it showed
at once, and no other error does.

## Updates and seq

Every state change is one `update`: the client queues updates, animates `ev`
from its previous state to `s`, then renders `s`. A resync (join, reconnect)
is an `update` with `ev: null`; so is a change without animation (a pause ends
and a turn opens, `ready` flags, a host change, the takeover question opening
after 10 s, a vote). `seq` increases per room with
every event; a resync carries the current `seq` (the joiner gets `ev: null`
where the others get `join`/`back` with the same `seq`). A game may send two
updates for one move, each with its event (klaverjas:
[games/klaverjas/README.md, "Events"](../games/klaverjas/README.md#events)).

## Events

The table's events (`ev.type`); each game adds its own.

| type | fields | client animation |
|---|---|---|
| `lobby` | | none (seat/option changes) |
| `gameOver` | `total` [per scorer], `winner` (scorer, or -1 when the top is shared); a system line in the chat with the match's seed follows ([server.md, "The seed"](server.md#the-seed)) | celebration |
| `join` / `leave` / `away` / `back` / `takeover` | `seat` | small toast |

`away`: the connection is lost; `back`: the player is at their seat again;
`leave`: they left (in a match the seat waits, `left`); `takeover`: an AI plays
the seat now, with everyone's consent (the substitute, `away: true`, or a
persona on a seat its player left). `away` comes once per lost connection.

## The shared state

Every game's state `s` starts with the keys the table owns (`server.Shared`);
the game's own keys follow:

```jsonc
{
  "code": "KQXB", "phase": "lobby|…|handEnd|gameOver",   // the game names the phases in between
  "opts": { "players":4, "ai":"normaal", "tempo":"normaal", "seed":0, … },   // the table's and the game's options
  "you": 0, "host": 0,
  "roster": [ {"id":"dirk","name":"Opa Dirk","emoji":"👴","color":"#8a5a2b","bio":"…"} ],  // lobby only: bot picker
  "players": [ // opts.players entries; null = empty seat
    { "name":"Piet", "bot":false, "botId":"", "emoji":"", "color":"",
      "connected":true, "away":false, "left":false, "vote":null,
      "call":{"id":"9f2c41d07a3b88e1","mic":true,"cam":false,"person":1}, "cards":8, "ready":false, "app":true },
    { "name":"Anna", "bot":false, "botId":"", "emoji":"", "color":"",
      "connected":false, "away":false, "left":false, "vote":null, "call":null, "cards":8, "ready":false },
    { "name":"Opa Dirk (AI)", "bot":true, "botId":"dirk", "emoji":"👴", "color":"#8a5a2b",
      "connected":true, "away":false, "left":false, "vote":null, "call":null, "cards":8, "ready":false }, null ],
  "turn": 0,                       // -1 while paused or nobody's turn
  "takeover": null,                // {"seat":1,"left":false}: the game waits for that absent seat; may an AI play it?
  "nextAt": 0                      // handEnd: unix ms of auto-continue (0: waits for ready); a game may use it for a countdown of its own
}
```

Every key above is always present, except `roster` (lobby only) and
`app` (a seat an app holds). Further:

- `opts.seed` is the option: the seed chosen for the table, 0 when the
  server draws one per match. A drawn seed is in no message before game
  over ([server.md, "The seed"](server.md#the-seed)).
- `players[i].cards` is the number of cards the seat holds (0 outside a
  hand); `ready` only counts in `handEnd`.
- `takeover` is set while the game waits for seat `seat` (it is its turn:
  `turn` = `seat`) and someone else is connected: `left` false for a player
  who dropped out (asked after 10 s), true for a seat its player left (asked
  at once). Everyone connected is asked; the absent player is not connected,
  so never sees it. Else null ([server.md, "Takeover consent"](server.md#takeover-consent)).
- `players[i].left`: a seat its player left in a match or at game over
  (`connected` false, the name kept, nobody plays it). `players[i].vote`: a
  connected human's answer to the question, `true` (an AI may play) or
  `false` (wait); null before answering and whenever `takeover` is null, and
  always for bots and absent players, except a no that still holds for a
  moment after its voter dropped out. `away`: the substitute plays for a
  player who dropped out, with everyone's consent, until they return (or the
  match ends).
- `players[i].call`: `{id, mic, cam, person}` while that human is in the
  call ([server.md, "Calls"](server.md#calls)), else null; always null for
  bots and for seats nobody is connected to, and for the person on the
  other side of a block with you. `person` is a number for the person,
  counted per room from 1 (`Table.Person`): the same while they hold the
  seat (reconnects, a move in the lobby), new for someone else in it. The
  page keeps by it whom it gives its microphone and camera and whose
  picture and sound it leaves out ([frontend.md, "Calling"](frontend.md#calling)).
- `players[i].blocked`: `true` for a person you blocked, and absent
  otherwise: the person blocked does not see it, and sees you as out of
  the call ([server.md, "Blocking"](server.md#blocking)).
- `players[i].app`: `true` while the connection that holds the seat is an
  app's (its websocket's address names a build, `/ws?app=7`), and absent
  otherwise: an app sends and shows only the game's reactions, and the
  website says so over its chat's field
  ([app.md, "Chat in the app"](app.md#chat-in-the-app)).
