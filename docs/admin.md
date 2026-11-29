# The admin

One page for the owner over every game's log: statistics, the matches,
one match's records and the feedback. It is a program of its own in
`admin/`, and no game. Live tables and removal come later
([What comes next](#what-comes-next)).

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
  writer's types: [server.md, "Game log"](server.md#game-log) is the
  contract between the two.
- **No state.** No volume, no copy, no index: each request scans the month
  files it needs. A month of one game is about 0.5 MB, a year of three
  games about 16 MB; a game's own records are read only as far as their
  first fields.

## The data

- Every game's volume, `<game>-games`, is mounted read-only at
  `/games/<game>`. The games are the directories under `-games` with a
  game's name.
- The admin reads only the regular files `games-YYYY-MM.jsonl` directly in
  a game's directory: no subdirectory (toepen's `scores/` holds the hosts'
  tokens) and no link.
- A line holds at most 1 MiB: a longer one is skipped, and so is a last
  line without a newline, which the writer may be appending. A line that
  is no JSON is skipped. A field of another type than expected, an old
  shape, is left out rather than the line, and a record of an unknown `t`
  is shown as it is.
- The table's records carry the statistics: `match`, `seat`, `end` and
  `close`. A game's own shape of the match record is read the same way;
  its fields beyond the table's (klaverjas's `training`, an old `expert`)
  count as "Overige velden". `feedback` (`name`, `text`, `hand`, `trick`)
  is the Feedback screen. Every other record shows in its match's
  timeline only.
- A period selects matches by the `at` of their match record. The files
  read run from that month to the month after the period ends, since a
  match's last records can come after its month.
- How a match ended: with `end` it is *uitgespeeld*, with `close`
  *verlaten*, with neither *afgebroken of bezig*: cut short by a restart,
  or still in play, which the log alone cannot tell.
- Its duration runs to `end`, else to its latest record before `close` and
  feedback, which come after a wait.
- Its people are the players without `bot` in the match record and the
  seat records, each name once, case aside. The page counts *namen* and
  *adressen*, never users: a name is typed at will, and an address is
  shared by a club's wifi or changes on a phone.
- `ADMIN_EXCLUDE`, the owner's own names: a match whose people all have
  one of them is left out of Overzicht (its feedback included) and of the
  match list, and the page says how many; a search and the Feedback
  screen show it all the same.
- A device is its browser and system, from the User-Agent ("Safari ·
  iPhone"; iPadOS says Macintosh, hence "Mac/iPad").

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
- **Requests that change nothing.** No GET changes anything (nothing
  does yet). A POST must come from the page itself
  (`http.CrossOriginProtection`) with a JSON body (`415` otherwise), which
  a form of another site cannot send, of at most 64 KiB (`400` beyond).
- **No names or addresses in URLs**, which the proxy logs. The API's URLs
  take only `game`, `from`, `to` and `offset` in their query, each once
  (`400` otherwise); a search for a name or an address is a POST, and the
  page keeps it in the URL's fragment, which the browser never sends. Game
  names, months and match ids in a URL are fine.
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
  records), never in a list or a URL. The admin's own log holds its start and failures, never a
  request's body, a search or a name.

## Screens

Dutch, for a phone and a desktop, light or dark as the system is, with
the games' felt green as the one accent. The bar on top: *Overzicht*,
*Partijen*, *Feedback*; under it the filters, a game (*Alle spellen* or
one) and a period (*vandaag*, *7 d*, *30 d*, *12 mnd* or a month). The
page keeps its state in the URL's fragment,
`#partijen?spel=toepen&p=2026-11&q=Anna`, across screens: Back works, and
a bookmark opens the same view. A period's days are Amsterdam's: the
server counts matches per UTC hour, and the page puts the hours in
Amsterdam's days (the offset is whole hours, so the image needs no time
zone data). Each screen is a module, loaded on its first visit; a game
whose log cannot be read shows that in its own block.

### Overzicht

Per game: the matches, the share *uitgespeeld*, the median duration of
those, the names, the addresses and the feedback on those matches; the
matches per hour
(*vandaag*), day or month (*12 mnd*) as stacked bars, *uitgespeeld*,
*verlaten* and *afgebroken of bezig*; then tables of counts: *Afloop*,
*Mensen aan tafel*, *Verlaten in potje* (`close`'s hand), *Apparaten*,
*Versies* (`version`), *Overige velden* and *Opties*, the options by their
own keys, nested ones as `signals.aas`.

### Partijen

The matches, newest first, a hundred at a time (*Meer laden*; it pages
by position, so a match that starts between two pages repeats one row):
start, game, room, players (the people by name, those who took a seat
later included, and the match record's AIs counted with their level, an
AI that stood in for someone left out), hands, duration and outcome,
tagged when it has feedback. A search for a name (exact, case aside) or
an address (an IP address in any notation) lists that person's matches
in the chosen game and period, with a summary line that names the
period: the matches per game, the first and last start, the share
*uitgespeeld*, and the addresses of that name or the names of that
address.

### Partij

One match: start, duration, version, seed (to deal the same cards again,
[server.md, "The seed"](server.md#the-seed)), outcome and id; the
players, with seat, name, person or bot and level, full address, device
with its raw User-Agent folded away, and the hand a seat changed hands;
the options and the match record's other fields; then every record as a
timeline, with its time since the start, its type and its fields in
short. Cards show as suit glyphs under the keys that hold cards (`cards`,
`talon`, `discards`, `card`, `turned`, `trump`, and in `acts` per
decision), everything else as text. A record opens to its JSON, and
*Ruwe regels* shows the lines as written.

### Feedback

What players wrote, newest first, in full: date, game, name, the hand and
trick it is about if any, and a link to its match.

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
`Environment=`, and `Volume=<game>-games:/games/<game>:ro` for every game
of the `Makefile`, the overlay's included. Quadlet turns `Environment=`
into `--env` arguments of `podman run`, which local users can see while
it starts the container: hence the token's hash there, never the token.
The admin runs as uid 65532, the games' servers'
user, so it reads what they write; it never writes there.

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
`make admin-dev`.

## What comes next

- **Live tables** (*Nu*, a block on top of Overzicht): each game's
  tables in play, from each game server over a Unix socket in its own
  volume, `/data/admin.sock`, derived from `-games`, so that the games'
  units stay the same. Its API only grows, so the admin can talk to a
  server that is not yet redeployed.
- **Removal** (*Opschonen*): every match where a name or an address sat,
  removed whole by the game's own server on its log writer, after a
  preview, confirmed by typing the number of matches.
- **Each server's log** in a capped file in its volume, read like the
  game log.
