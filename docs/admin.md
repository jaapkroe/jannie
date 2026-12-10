# The admin

One page for the owner over every game's log: per game what runs and the
commands to update it, the statistics, a Klassement of the players, the
matches, one match's records, the feedback and the reports, and the
machine as the admin sees it. It is a program of its own in `admin/`, and
no game. It bans by the reports, in each game's ban file, and tells the
owner of every report through their ntfy server ([Bans](#bans)); beyond
that it only reads: it touches no running game and changes no log
([What it does not do](#what-it-does-not-do)).

## Shape

- **`admin/`, a top-level folder**: a Go program with the standard library
  only, its page in `admin/web/` embedded with `go:embed`, its settings
  `admin/admin.mk`, its image `admin/Containerfile`, its unit template
  `admin/admin.container.in`, synthetic logs in `admin/testdata/` and its
  JS tests in `admin/test/`.
  - Not under `platform/`: that is part of every game's server code, so
    an admin change would restart every game's pod at deploy.
  - Not under `games/` or `extra/`: an `.mk` there makes a game. Its main
    package is not in `cmd/` either, where every package is a game's
    server.
  - Not in the root `Containerfile`, which is game server code too, and
    where a failing admin test would stop a game's image.
- **It imports nothing of the module, and nothing imports it**
  (`test/layout.test.mjs`). It reads the documented log format, not the
  writer's types: [server.md, "Game log"](server.md#game-log) and the
  games' own records named below are the contract between the two.
- **No state.** No volume of its own, no copy, no index: each request
  scans the month files it needs. A month of one game is about 0.5 MB, a
  year of three games about 20 MB; a game's own records are read only as
  far as their first fields, except the rounds the Klassement counts. The
  one thing it keeps is the reports in memory ([Bans](#bans)), read again
  from the logs at its start.
- **Unreadable.** A game whose log cannot be read says so once, in Dutch,
  with a short reason (no permission, not found); the system's own words
  go to the admin's log, never to the page.

## The data

- Every game's volume, `<game>-games`, is mounted at `/games/<game>`,
  writable for the ban file alone. The games are the directories under
  `-games` with a game's name; a link is none.
- The admin reads only the regular files `games-YYYY-MM.jsonl` directly in
  a game's directory, and the ban file `bans.txt`
  ([server.md, "The ban file"](server.md#the-ban-file)): no subdirectory
  (toepen's `scores/` holds the hosts' tokens) and no link.
- A line holds at most 1 MiB: a longer one is skipped, and so is a last
  line without a newline, which the writer may be appending. A line that
  is no JSON is skipped. A field of another type than expected, an old
  shape, is left out rather than the line, and a record of an unknown `t`
  is shown as it is.
- The table's records carry the statistics: `match`, `seat`, `end` and
  `close`. `feedback` (`name`, `text`, `hand`, `trick`), `block` (`room`,
  `on`, and the names of `by` and `of`) and `report` (`room`, `reason`,
  `text`, and the names of `by` and `of`) are the Feedback screen, a
  block or report without a match (one in the lobby) too; in a match
  they show in its timeline. A `report` with the keys of `by` and `of`,
  `left` and `lines` is also *Meldingen* and the ban rule's
  ([Bans](#bans)). Every other record is a game's own and
  shows in its match's timeline; the Klassement also reads klaverjas's `hand` and toepen's
  `round` in full ([Klassement](#klassement)).
- **Rounds.** A match's rounds are its records of the game's own type
  that occurs most in it, the first type on a tie: klaverjas's `hand`,
  toepen's `round`, and likewise for a game that writes one record per
  round. The table's records, `feedback`, `block` and `report` are not a
  game's own.
- A period selects matches by the `at` of their match record. The files
  read run from that month to the month after the period ends, since a
  match's last records can come after its month.
- How a match ended: with `end` it is *uitgespeeld*, with `close`
  *verlaten*, with neither *afgebroken of bezig*: cut short by a restart,
  or still in play, which the log alone cannot tell.
- Its duration runs to `end`, else to its latest record but `close`,
  feedback, blocks and reports, which come after a wait.
- Its people are the players without `bot` in the match record and the
  seat records, each name once, case and surrounding space aside. The
  page counts names, never users: a name is typed at will.
- **Seats.** Who held the seats at the end is the match record's players
  with its seat records applied in order; who held them in a round, the
  same with the seat records written before that round's record. A seat
  record of a stand-in (`bot` `invaller`, the AI that plays for a person
  who dropped out, under that person's name) leaves the seat with that
  person: the log writes no record when they come back, so the person
  keeps the seat's results, the match's and every round's from then on,
  whether they came back or not.
- **Totals and winners.** `end` has a `total` per scorer and the `winner`
  among them, -1 for a shared top: then the scorers on the top total drew,
  and any below it lost. A seat plays for its own total when
  there is one per seat, and four seats with two totals play in pairs,
  seat % 2: klaverjas's teams, and the pairs of a four-handed game whose
  seats 0 and 2 sit opposite. A match of another shape, or whose winner
  names no total, counts for no score and no result.
- **`ADMIN_EXCLUDE`**, the owner's own names: a match whose people all
  have one of them is left out of Start's matches of today, the
  statistics, the Klassement and the match list (which says how many);
  a person with one of them is left out of every count of people
  (*Spelers*, devices, the Klassement). A search and the Feedback screen
  show them all the same.
- A device is its kind, from the User-Agent: iPhone, iPad, Android, Mac,
  Windows, Linux or overig. iPadOS's Safari says Macintosh, so most iPads
  count as Mac. A match's detail adds the browser ("Safari · iPhone").

## Protection

The admin is reached through a host of the reverse proxy with an access
list (the proxy's, outside the repository), and by anyone on the machine
on its loopback port. The access list alone does not keep out a local
user, nor a device on a network it admits, so the admin asks for a token
itself.

- **A token on every request** but `/api/health`: HTTP Basic, with the
  token as the password and any user name. The admin keeps only the
  token's SHA-256 (`ADMIN_AUTH`, hex), compares hashes in constant time
  and answers `401` with `WWW-Authenticate: Basic`, so the browser asks
  once. The token is random, 128 bits or more, so SHA-256 suffices.
  Without a valid `ADMIN_AUTH` the admin does not start.
- **`/api/health`** answers `{"ok":true}` and nothing else, for the
  health check.
- **Requests that change little.** No GET changes anything but a ban file,
  where it holds a ban the rule makes. The POSTs are the search, *Weren*
  (`/api/ban`) and *Opheffen* (`/api/lift`), the last two a game and a
  device key; each must come from the page itself
  (`http.CrossOriginProtection`) with a JSON body (`415` otherwise), which
  a form of another site cannot send, of at most 64 KiB (`400` beyond).
- **No names or addresses in URLs**, which the proxy logs. The API's URLs
  take only `game`, `from`, `to`, `offset` and `against` (`people` or `ai`)
  in their query, each once (`400` otherwise); a search for a name or an
  address is a POST, and the page keeps it in the URL's fragment, which
  the browser never sends. Game names, match ids and periods in a URL are
  fine.
- **Headers**: `Content-Security-Policy: default-src 'none'; script-src
  'self'; style-src 'self'; img-src 'self'; connect-src 'self';
  frame-ancestors 'none'; base-uri 'none'; form-action 'self'`, `nosniff`,
  `Referrer-Policy: no-referrer`, same-origin opener and resource
  policies, `Cache-Control: no-store` on `/api/` (`no-cache` on the page),
  and no CORS header.
- **Text as text.** Names, feedback and User-Agents are typed by players
  (the User-Agent is not cleaned): the page builds its DOM with
  `createElement` and `textContent` only (`admin/test/web.test.mjs`).
- **Full addresses** show in a match's detail only (its players and its
  records), never in a list or a URL. The admin's own log holds its start
  and failures, never a request's body, a search or a name.
- **The machine's numbers** come from what the container already sees:
  `/proc` and the file systems of the mounted logs. No mount, socket or
  privilege is added for them.

## Screens

Dutch, for a phone and a desktop, light or dark as the system is: soft
pastel surfaces, round cards and controls, an illustration per game and
per screen. Each game keeps one hue everywhere, in chips, tabs, charts
and pictures: klaverjas mint, toepen peach, bridge periwinkle, a fourth
game butter and any later one slate, given over every game the admin
finds, so that a filter never changes a game's colour. The charts draw
lines and small marks in a saturated step of each hue, checked for
contrast and for colour blindness in both modes, and fill with its
pastel tint.

On a desktop a sidebar, on a phone a tab bar: *Start*, *Statistieken*,
*Klassement*, *Partijen*, *Feedback*, and in the sidebar *Meldingen*,
which a phone reaches from Feedback (five tabs fit its width; Feedback's
stays lit there). Above the content of Statistieken to Feedback,
one row of filters: a period (*Vandaag*, *7 dagen*, *30 dagen*, *12 maanden*,
*Alles*, or *Aangepast* with two dates; the Klassement also a month) and
the games as chips (*Alle spellen* or one), wrapping on a narrow screen
so that nothing is cut off. The page keeps its state in
the URL's fragment, `#partijen?spel=toepen&p=2026-11-01..2026-11-14&q=Anna`,
across screens: Back works, and a bookmark opens the same view. A
period's days are Amsterdam's: the server counts matches per UTC hour,
and the page puts the hours in Amsterdam's days and weeks (the offset is
whole hours, so the image needs no time zone data). Each screen is a
module, loaded on its first visit; a game whose log cannot be read says
so, in a card of its own or, in a list, on a line of its own, and an
empty period says so too.

### Start

Practical: per game a card, and above them the number of games, of
matches in play and of today's, with *Alle spellen bijwerken*, `git pull
&& make deploy GAME=all`, to copy. What *Bezig*, the version and
*Laatste* mean is said once, under the cards. A version shows each
commit in it by its first 7 characters, as git shortens them (`5b5dc66`,
a game of the overlay `5b5dc66.da4fba9`), the whole version in its
tooltip; so does the admin's own at the foot of every screen. *Partij*
shows a match's version short too, and the whole one in its raw lines. A
game's card:

- its version: the `version` of its newest match record, which is what
  the server ran when it started that match, beside *Laatste*, that
  match's start;
- *Bezig*, an estimate from the log: the matches
  with a match record, a person among its players or seat records, no
  `end` or `close`, and a line in the 30 minutes up to now. It reads the
  month file of now, and the month before in the first 30 minutes of a
  month or when a recent line belongs to a match that started then. A
  server that stopped leaves its open matches counted for up to 30
  minutes, and a match idle for 30 minutes drops out; the owner's own
  matches count, as `make playing` counts them;
- *Vandaag*: the matches started since Amsterdam's midnight, the owner's
  own left out;
- the size of its month files together, and when the newest was last
  written;
- the commands to copy, as small buttons *playing*, *status*, *deploy*,
  *logs* and *herstart*: `make playing`, `make status`, `make deploy`,
  `make logs` with `GAME=<game>`, and `systemctl --user restart
  <game>-pod.service`. A button shows its command as its title and copies
  it; a line at the foot of the screen, also read out by a screen reader,
  says what was copied, or shows the command selected where the browser
  allows no clipboard.

Then *Machine*, the machine's numbers as the admin sees them from inside
its container, said so on the card: how long it has been up
(`/proc/uptime`), its load over 1 and 15 minutes against the processors
the admin may use (`/proc/loadavg`), memory available of the total
(`MemAvailable` and `MemTotal` of `/proc/meminfo`), and per file system
of the logs its free space of its size (`statfs` on each game's
directory; games that share one file system share its line). A bar turns
amber over 80% in use and red over 95%.

### Statistieken

Over the period and the chosen games:

- five figures: *Partijen*, *Spelers* (the different names of people),
  *Uitgespeeld* (the share with `end`), *Mediaan duur* (of those) and
  *Feedback* (what was written in the period, as the Feedback screen
  lists it, the owner's too), each with its change against the period
  before of the same length: yesterday, the 7 or 30 days before, the 12
  months before, the month before a month (one reached from the
  Klassement), as many days before a span; none for *Alles*. A period
  that runs to now is set against the one before up to the same moment,
  its span moved back by its length, so that today until 9:41 meets
  yesterday until 9:41 ("t.o.v. gisteren tot 9:41", "tot hetzelfde
  moment"); a span of days keeps the whole period before. A count
  changes in percent ("nieuw" from nothing), the share in points;
- the matches over time, a line per game over a wash of its tint, with a
  legend, the games' names at the lines' ends where they do not run into
  each other, a crosshair with every game's count and their sum, and a
  table instead (*Tabel*). Per hour for a period of up to two days, per
  day up to 45 days, per week (Monday to Sunday) beyond; nothing after
  now, and a bucket the period or now cuts short is marked *deels*;
- *Partijen per spel*, a donut, when more than one game has matches;
- *Apparaten*, a donut of people per match by device type: the largest
  five of at least 4%, the rest *Overig*. It takes one lilac in steps,
  largest darkest, since the games' hues belong to the games;
- *Klassement*, per game the top five of the [Klassement](#klassement)
  with at least five matches: the most wins, then the share won, then the
  most matches; with a link to the full table;
- *Hoogste scores*, per game the ten highest totals of a winning side at
  the end, highest first, each with who held its seats then, its rounds
  and date, and a link to the match. Toepen's totals are penalty points
  and its winner has the fewest, so its list is the lowest first, and
  says so. A draw is left out, and so is a side on which no person sat at
  the end: a side of bots is no player's result.

### Klassement

The people's results per game over a period, from the log alone, for one
game at a time: by default the month of today, a month back and forth
with ‹ and ›, or any period of the filters. *Tegen*: *Alle*, *Met andere
mensen* (a match with more than one person at the table, the owner's
names counted as people) or *Alleen AI* (the player was the only
person). *Minimaal N partijen*, 5 by default, hides the names with fewer
finished matches. Every column sorts; by default *Gewonnen*, then
*Winst %*, then *Partijen*. The first 25 names show, then *Toon alle N*.
On a phone the table keeps *Naam*, *Partijen*, *Gewonnen* and *Winst %*;
a tap on a row opens the rest of it under the row.

A finished match counts for whoever held a seat at its end, a round for
whoever held the seat in it, a person replaced by a stand-in included
([The data](#the-data)). Only people, by
name, case and surrounding space aside, shown in the spelling they used
most; the owner's names are left out. The API sends the 500 names with
the most matches; the page applies the minimum.

- *Partijen*: their finished matches; *Gewonnen*, *Verloren* and, when
  someone in the list drew, *Gelijk*: by the total their seat played for
  against `winner`; with `winner` -1 the seats on the top total drew and
  any below it lost. *Winst %* is *Gewonnen* of *Partijen*.
- *Hoogste score*: their own seat's total at the end, the highest; for
  toepen *Laagste score*, the fewest penalty points.
- Klaverjas (`hand`'s `result`,
  [games/klaverjas/README.md, "HandResult"](../games/klaverjas/README.md#handresult)):
  a seat's side in a hand is its team, seat % 2, with four players; the
  seat itself with two; with three, side 0 for the soloist, the seat of
  `trumpBy`, and side 1 for the other two.
  - *Pitten*: hands with `pit` whose `pitTeam` is their side.
  - *Hoogste roem*: the most `roem` of their side in one hand, without
    the 100 a pit adds to it.
  - *Troef gekozen*: hands whose `trumpBy` is their seat, with the share
    of them not `nat` as *gehaald*.
- Toepen (`round`'s `acts` and `result`, as
  [games/toepen/README.md](../games/toepen/README.md) gives them):
  - *Zonder strafpunt*: matches won with their total 0.
  - *Geslaagde toepen*: rounds they won (`result.winner`) in which they
    toeped, the act `t` of their seat; an overtoep, `o`, is no toep.
  - *Was niet gecontroleerd*: their claims of a vuile was, the act `w`,
    that nobody checked. The claims of a time for a was are settled one
    by one from voorhand, whatever the order they were made in. A claim
    on armoede (a seat on limit − 1 at the round's start, by the round
    before's `result.points`, with the option `armoede` on) is shown
    without asking anyone, and does not count. Any other claim is put to
    the others still in, in turn from the claimant's left, each checking
    (`c1`) or not (`c0`) until one checks; a claim all of them let pass
    counts. A claimant that went out meanwhile is skipped, which only a
    seat can whose points at the start and checks since reach the limit
    (checking a real one costs the checker a point). An asking runs
    clockwise from its claimant and never reaches it, so the next asking
    starts at a seat no further from the claimant than the last one
    asked. Its claimant is the first claim still to settle that cannot
    have gone out, or, before that, one with no seat between it and the
    first seat asked that acts later in the round; the claims before it
    were skipped. `admin/testdata/claims.jsonl` holds rounds the toepen
    engine played, with its own answers, as the check.
- Any other game: the columns above the games' own.

### Partijen

The matches, newest first, a hundred at a time (*Meer laden*; it pages
by position, so a match that starts between two pages repeats one row):
start, game, players (the people by name, those who took a seat later
included, and the match record's AIs counted with their level, an AI
that stood in for someone left out), room, rounds, duration and outcome,
tagged when it has feedback; on a phone each match is a card. A search
for a name (exact, case aside) or an address (an IP address in any
notation) lists that person's matches in the chosen game and period,
with a summary line that names the period: the matches per game, the
first and last start, the share *uitgespeeld*, and how many addresses
that name used or how many names that address.

### Partij

One match: start, duration, outcome (the totals, and who held the
winning seats at the end, or *gelijkspel*), version, seed (to deal the same
cards again, [server.md, "The seed"](server.md#the-seed)) and id; the
players, with seat, name (an AI by the name the log gives it, a stand-in
as *Invaller*), person or AI and its level (and for whom a stand-in
played), full address, device
with its raw User-Agent folded away, and the round a seat changed hands;
the options and the match record's other fields; then every record as a
timeline, with its time since the start, its type and its plain fields
in short: what nests is left to the record opened. Klaverjas's `hand`
leads with its outcome, *gehaald*, *nat* or *pit* and the score
("gehaald 124–58"), toepen's `round` with its winner and stake
("gewonnen door Anna, inzet 2"). Cards show as suit glyphs under the keys
that hold cards (`cards`, `talon`, `discards`, `card`, `turned`, `trump`,
and in `acts` per decision), everything else as text. A record opens to
its JSON, and *Ruwe regels* shows the lines as written: the first 10,000
of a match, said so when it has more.

### Feedback

What players wrote, newest first, in full: name, game, date, the round
and trick it is about if any, and a link to its match; the newest 1,000,
said so when there is more. Blocks and reports are among them: who
blocked whom, or lifted the block, and who reported whom, with the
reason's words and the text, each with the link to the match, or the
table's code for one in the lobby (the server's side:
[server.md, "Blocking"](server.md#blocking) and
[server.md, "Reporting"](server.md#reporting)). A line above them leads
to *Meldingen*.

### Meldingen

Who is banned, and every report with what became of it, for the chosen
games (no period):

- *Geweerd*: each game's ban file as it is, the lines written by hand
  included: the comment (the name and why, without the kind and time the
  admin writes before them), the key's first 8 digits or
  the address, since when, and *automatisch* or *met de hand*. A key's
  line has *Opheffen*, which asks first ([Bans](#bans)).
- The reports, newest first, the newest 1,000: reporter and person
  reported, each with the name and the key's first 8 digits (the whole
  key as its tooltip), the reason's words, the game, the time, the link
  to the match or the table's code, the text, and the last lines the
  person reported typed, folded away. Then what became of it: *Geweerd,
  automatisch* or *met de hand*, *Opgeheven* (a ban of the person was
  lifted after it), *Geen sleutel* (the person has no key, an old app),
  or *Open* with the reporters of the person's open reports and, apart,
  those of them who wait now ("Open: 2 melders, 1 wacht", [The ban
  rule](#the-ban-rule)); and why it did not count, when it did not. A
  person reported with a key who is not banned has *Weren*, which asks
  first.

## Bans

The admin bans by the reports, per game, in the game's ban file, which
the game's server reads ([server.md, "The ban file"](server.md#the-ban-file)).
It looks at every game's log every 10 seconds (`-poll`), reading only what
the month files gained since, so a ban is in the file within seconds of
the report, automatically, and refuses the person at their next `create`
or `join`, the `join` of a reconnect included (the server reads the file
again within 10 seconds of a change). The admin and the owner's hand are
the only writers of the file.

### The ban rule

Over a game's reports in the order of time, by device key
([server.md, "Blocking"](server.md#blocking)):

- A report is open, toward a ban of the person reported, when both
  people have a key and the keys differ, the reporter is not banned at
  the time and the person reported is not banned already. A report of a
  person without a key (an app from before the keys) cannot ban.
- A ban is decided only when a report comes: it bans the person reported
  when, with it, two different reporters, two keys, have an open report
  of that person, and neither waits. One reporter twice is one.
- A reporter who helped make a ban waits for 24 hours from the report
  that made it. Their open reports of others wait with them, those from
  before that ban as well as those made during the 24 hours, and count
  again at a later report of the same person once the 24 hours are over,
  not at the moment they end: between reports nothing is decided. The
  owner hears of every report ([Notifications](#notifications)) and can
  ban by hand with *Weren*.
- A reporter who is banned, for too many reports, by hand or by the
  rule, helps make no ban: their open reports are dropped, and stay
  dropped after a lift.
- More than 10 reports by one key within 24 hours ban that reporter
  (10 do not). The report that makes it counts toward no ban of its
  person.
- Only reports after a key's last lift count, for a ban of that key and
  for that key's own reports: a lift starts its count again. A ban by
  hand holds from the time in its comment, else from the key's last lift,
  else from the start.
- The rule reads the report records and the ban file only, so it decides
  the same every time, after a restart too. A ban of the rule that the
  file lacks, a line an edit by hand lost, it writes again: to undo one,
  lift it.

### Weren and Opheffen

*Weren* bans a key that a report of the game names, by hand: a line `met
de hand` with the name the newest such report gives (`409` "Al geweerd."
for a key banned already). *Opheffen* takes the key's line out and adds
the lift line at the end. One look or change at a time: the
admin reads the file, changes it and replaces it whole, a temporary file
in the same directory (`.bans-*`) renamed over it, so the server never
reads half a file; such a file left by an admin that died while writing
goes at a look once it is a minute old. A file
it cannot write says so, in Dutch, and in the admin's log. While the admin
runs, its page is the way to change the file: an edit by hand at the
same moment as a look may be lost under the admin's rename
([deployment.md, "The ban file"](deployment.md#the-ban-file)).

### Notifications

With the owner's ntfy server the admin sends one notification per new
report, in Dutch: titled *Melding bij Klaverjas*, or *Geweerd bij
Klaverjas* when the report banned, with the tags `warning` or `no_entry`;
its text says who reported whom and why ("Bram meldde Kees: grof of
beledigend."), the reporter's text up to 140 characters, and what became
of it: "Kees is geweerd, gemeld door Anna en Bram.", "Nog niet geweerd:
één melder.", with the reporters who wait apart ("Nog niet geweerd: 2
melders, van wie 1 de afgelopen 24 uur al iemand liet weren."), or why
it does not count. A reporter banned for too many reports gets one of
its own: "Anna is geweerd: meer dan 10 meldingen op een dag." The
reports from before the admin's first look are not told, also when that
look fails: the first look at a game that succeeds tells only of those
that came after it. Each report is told once, known by its time, table
and people, also when a look fails or the server's prune makes the
admin read the log again. A notification has no link: the page is behind
the proxy's access list anyway.

The settings are two podman secrets, mounted at `/run/secrets/ntfy-url`,
the topic's whole address, https only (`https://ntfy.example/<topic>`:
the topic's name is a secret too), and
`/run/secrets/ntfy-token`, an access token (left out: none), each trimmed
of white space (`-secrets` names another directory). Without `ntfy-url`
there are no notifications, and the admin's log says so once. Each goes
as a POST with the token as a bearer token, one at a time; one that
fails is said in the admin's log, without the address, and past 100
waiting the next is dropped, said too. The image holds the CA roots, for
https.

An ntfy server on the same machine, behind the same reverse proxy, has a
name that resolves to the machine's own address, and a rootless container
has that address as its own: the admin's connection would reach the
container itself and be refused. `ADMIN_NTFY_HOST`, the server's host name,
maps that name to the host in the unit (`AddHost=<host>:host-gateway`), so
the connection reaches the proxy, with the name and certificate unchanged.

## Deployment

The admin's names are production names, as the games' are: the unit
`jannie-admin.container` (service `jannie-admin`), the container
`jannie-admin`, the image `localhost/jannie-admin` (`:current` is what the
unit runs, each build also `<commit>-<time>`) and the port `8099` on
loopback. `admin/admin.mk` holds `ADDR` and `DEV_PORT` under the games'
port rule ([deployment.md, "Settings"](deployment.md#settings));
`scripts/deploy-test` checks it.

`make admin-install` renders `admin/admin.container.in`:
`PublishPort=127.0.0.1:8099:8080`, `ReadOnly`, `NoNewPrivileges`,
`DropCapability=ALL`, `Pull=never`, the health check
(`/admin -healthcheck`), `ADMIN_AUTH` and `ADMIN_EXCLUDE` as
`Environment=`, `Volume=<game>-games:/games/<game>` for every game
of the `Makefile`, the overlay's included, and with `ADMIN_NTFY_URL` and
`ADMIN_NTFY_TOKEN`, the names of two podman secrets (in `local.mk` or on
make's command line, never from the environment; a name podman takes,
else `admin-install` and `admin-quadlet` refuse, and no game's target
minds), `Secret=<name>,type=mount,target=ntfy-url` and
`…,target=ntfy-token`, and with `ADMIN_NTFY_HOST`, a host name (from
the same places; letters, digits, `.` and `-`, starting with a letter or
digit, else they refuse it too), `AddHost=<host>:host-gateway`
([Notifications](#notifications)). Quadlet turns
`Environment=` into `--env` arguments of `podman run`, which local users
can see while it starts the container: hence the token's hash there,
never the token, and the ntfy token in a secret. The admin runs as uid
65532, the games' servers' user, so it reads what they write and may
replace their ban file; it writes nothing else there.

| Target | Does |
|---|---|
| `admin-install` | writes the unit, when its text changed, and reloads systemd; refuses without `ADMIN_AUTH`, warns without a game of `extra/` |
| `admin-deploy` | builds the image, points `:current` at it, restarts the admin and waits for its health; a committed tree only, as `make deploy` |
| `admin-image` | builds the image alone; `go vet` and the admin's tests run inside the build |
| `admin-quadlet` | shows the rendered unit |
| `admin-status` | the service, the image's revision, the health check and `/api/health` |
| `admin-uninstall` | stops the admin and removes its unit; keeps its images |
| `admin-dev` | the admin from source, below |

No `GAME` and no game target touches the admin, and an admin change
restarts no game. Install from the checkout with `extra/`, the overlay:
the unit lists the volumes of the games that checkout has, and
`make admin-install` warns when it finds no game of `extra/`. After a new
game, run `make admin-install` again and restart the admin:
`systemctl --user restart jannie-admin`.

The first time:

```sh
token=$(head -c 24 /dev/urandom | base64)   # keep it in a password manager
printf %s "$token" | sha256sum | cut -d' ' -f1   # its hash
# in local.mk:  ADMIN_AUTH = <the hash>   and, if wanted, ADMIN_EXCLUDE = <your names, comma-separated>
make admin-install && make admin-deploy
```

The notifications, once (the secrets of the user who runs the admin):

```sh
printf %s 'https://ntfy.example/<topic>' | podman secret create yannie-ntfy-url -
printf %s '<access token>' | podman secret create yannie-ntfy-token -
# in local.mk:  ADMIN_NTFY_URL = yannie-ntfy-url   and   ADMIN_NTFY_TOKEN = yannie-ntfy-token
# and, for an ntfy server on this machine:  ADMIN_NTFY_HOST = <its host name>
make admin-install && systemctl --user restart jannie-admin
journalctl --user -u jannie-admin -n 5     # "ntfy: settings read"
```

Then a host in the reverse proxy for the admin, forwarding to
`http://127.0.0.1:8099`, with an access list that admits only your own
networks, and TLS. The browser asks for the password once; any user name
will do.

## Development

`make admin-dev` runs the admin from source on `127.0.0.1:18099` over
`admin/testdata`, serving the page from `admin/web/` as it is on disk,
with the password `dev` and "Eigenaar" as the owner's name. The test data
are synthetic: made-up names, documentation addresses (192.0.2.x,
198.51.100.x, 2001:db8::) and generic User-Agents; never real log lines,
in the repository, a pull request or a screenshot. The tests:
`scripts/go test ./admin/`, `node --test admin/test/*.test.mjs` (both in
`make test`) and the screenshots of `test/ui/admin-screens.mjs` against
`make admin-dev`, every screen at phone and desktop size, light and dark.
The ban files of `admin/testdata` hold every ban the rule makes of its
reports (a test checks), so `make admin-dev` writes nothing there until
*Weren* or *Opheffen* is pressed, which changes `admin/testdata`; the
screenshots dismiss *Weren*'s question.

## What it does not do

The admin is a window on the game logs and the machine, and the keeper
of the ban files, nothing more, so that it keeps working however the
games are run.

- It does not touch running games: no socket or API of a game server and
  no button that restarts or deploys; Start gives the commands to copy.
- It removes nothing and writes nowhere but the ban files: it never
  writes a log, and removing a person's matches or names is not offered
  (the owner's choice).
- It sends no mail: the owner hears of reports through their own ntfy
  server.
- It reads no server log or journal, only the game logs.
- *Bezig* is an estimate from the log, not a server's state.
