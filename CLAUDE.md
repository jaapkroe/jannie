# CLAUDE.md

Notes for coding agents in this repository. README.md has the overview and
the layout; `docs/` and `games/<game>/README.md` are the design.

## Conventions

- Code, comments and docs in English; every string a player sees is Dutch
  (server error messages included). Match the surrounding code's style and
  comment density: short, plain comments in full sentences.
- The docs are the design, and the contract for behaviour: what the table
  and a game do, the rules, the protocol, the options, and the decisions
  behind them. A change to any of those updates the doc that describes it
  in the same commit.
- Names are documented in the code, once: an exported identifier by its
  doc comment, a module's export by the comment above it, a test by the
  comment above it (what it proves, its sizes). The docs do not list a
  package's API, a module's exports or what each test proves; a doc names
  an identifier only where the design needs it, and points to the package
  or file for the rest. A new exported name or test gets its comment, not
  a line in a doc.
- Code cites a doc by its path and a section by its heading anchor:
  `docs/<file>.md#<anchor>` or `games/<game>/README.md#<anchor>`
  (`extra/<game>/README.md#<anchor>` in the overlay;
  `docs/server.md#pacing`, `games/klaverjas/README.md#seinen-signals`).
  `test/docs.test.mjs` checks every relative link and anchor in the
  markdown and every such reference in the code, so a renamed heading needs
  its citations changed with it.
- Feedback on a player's play (Spelanalyse, hints, tips, the explanation
  after a trick) is plain and factual: facts, card names and numbers, with
  no praise, consolation, exclamation marks or emoji. The one exception:
  Juf Jannie's lessons may give short praise tied to a fact (the first
  trick won, a hand won); a lost hand gets no comment.
- A hint gives the reason of what chose the card: the policy rule that
  picked it, or the part of the search value where the search's card gains.
  Never a reason guessed separately in a text layer; add or change a reason
  where the decision is made.
- Frontend: vanilla ES modules, no framework, no build step, nothing loaded
  from another origin. The CSP allows no inline `<script>` or `<style>` and
  no `style` attributes (setting `el.style.x` from JS is fine). Build DOM
  with `createElement`/`textContent`, never `innerHTML` with user or server
  text. Use `store` from `platform/web/js/util.js` for localStorage: it
  adds the prefix and survives storage that throws. The admin's page,
  `admin/web`, keeps these rules but is no game's site: it imports nothing
  of `platform/web` (no `store`), and the request budget below is not
  its.

## Constraints

- **17 requests per page load**, the websocket included.
  `test/sites.test.mjs` counts them from index.html and the static imports.
  Klaverjas's and toepen's sites are at the limit, so a new module is
  loaded lazily (dynamic `import()`) or replaces one.
- **One folder per game.** A game is a folder, `games/<game>/` or
  `extra/<game>/` (the overlay, a checkout of a repository of private
  games, which git ignores), with its settings in `<game>.mk`. The
  Makefile, `scripts/dev-server`, the Containerfile and the shared tests
  find it there, so adding a game touches its folder alone
  ([docs/adding-a-game.md, "The folder"](docs/adding-a-game.md#the-folder)).
  What a shared test needs to know of a game goes in the folder's
  `test/facts.mjs`, not into the shared test. `admin/` is a top-level
  folder that is no game: the owner's page over every game's log, with
  its own settings (`admin/admin.mk`), image, unit and `admin-*` targets,
  which nothing of a game touches ([docs/admin.md](docs/admin.md)).
- **One site per game.** A site is `platform/web` plus the `web/` of the
  game's folder; the two trees share no path, and nothing on a site names
  another game (`test/sites.test.mjs`).
- **Import boundaries**, checked by `test/layout.test.mjs` on the imports
  of every Go file, the overlay's included: nothing under `platform/`
  imports a package of a game, its tests included; no game imports
  another game's packages; a game's server, `cmd/<g>` or
  `<folder>/cmd/<g>`, imports only `platform/` and the game's folder;
  `platform/cards` imports no package of the module; `admin/` imports no
  package of the module, and nothing imports it; and a game with an
  import table in its `test/facts.mjs` keeps to it. A new import must pass
  it.
- **Production names never change**: per game the unit names
  (`<game>.pod`, `<game>-web.container`, `<game>-server.container`), the pod
  name, the images `localhost/<game>-server` and `localhost/<game>-web`, the
  `<game>-games` volume (the game log), the directory names of the
  servers' main packages, `cmd/klaverjas`, `cmd/toepen` and a later game's
  `<folder>/cmd/<game>` (they name the binary the health check runs), the
  rendered output of
  `deploy/*.in` (compare `make -s quadlet GAME=klaverjas` and `GAME=toepen`
  before and after touching anything near them; the comments render too),
  the `kj.` localStorage prefix (players' saved state), the constant in
  `dealRNG` (`platform/server`), which makes a seed deal the same cards,
  and the admin's unit `jannie-admin.container`, its container
  `jannie-admin`, its image `localhost/jannie-admin` and its port 8099.
- **Ports** come from each game's `<game>.mk`. The rule, checked by
  `scripts/deploy-test`: `ADDR` is an odd port P, `DEV_PORT` 10000+P,
  `E2E_PORT` 10001+P, and no two games share one. The admin's
  `admin/admin.mk` keeps to the rule too (8099, 18099), and no game takes
  its ports. A new game takes the next free odd port.
- `make install`, `deploy`, `uninstall` and `image` build, install or
  remove a game's production pod on this machine, and `admin-install`,
  `admin-deploy`, `admin-uninstall` and `admin-image` the admin's: run
  them only when asked.
- **No payment link in the repository.** `SUPPORT_URL`, the link behind
  the home page's *Support deze app*, comes from `local.mk` next to the
  `Makefile`, which git ignores, or from make's command line
  ([docs/deployment.md, "SUPPORT_URL"](docs/deployment.md#support_url)).
  Never commit one: `scripts/deploy-test` (in `make test`) fails on a
  payment link of the hosts it knows (ING payment requests, bunq.me,
  tikkie.me, paypal.me) in any file but `local.mk`, untracked files
  included. A server from source has no support button.

## Toolchain

- No Go on the host: `scripts/go` runs the Go toolchain in podman, in the
  Containerfile's `golang` build image, from anywhere in the repo, with the
  repo mounted at `/src`: `scripts/go test ./platform/...`,
  `scripts/go vet ./...`, `scripts/go fmt ./...`.
- It has no `-race` (no cgo in the Alpine image). Use the Debian image:
  `podman run --rm --network host -v $PWD:/src -w /src -e GOFLAGS=-buildvcs=false docker.io/library/golang:1.27 go test -race ./...`
- Node 22.15 or later (`module.registerHooks`; developed on 26) for
  `node --test`. The unit tests import no packages.
- `curl`: `make dev`, `make e2e` and `make deploy` poll `/api/health` with
  it, and `make playing` asks it for the games in progress.
- Go module `jannie`, Go 1.27, one dependency: `github.com/coder/websocket`.

## Speed, size and checks

- Speed is a requirement. Every PR reports, before and after, the
  benchmarks of what it changes (klaverjas's engine:
  `./games/klaverjas/bot` and `./games/klaverjas/game`; klaverjas at the
  table: `./games/klaverjas/klaverjasserver`, with `TestPerfWire` for what
  a connection receives; the table's own cost: `./platform/server`) and
  the time of `make test`. There is no cost test here:
  for klaverjas the benchmarks and `TestIdentity` are the guards, and a
  change that must keep every decision runs `TestIdentity` before and
  after.
- The size fits the idea. A change that grows past about 300 lines, or
  needs a new mechanism (a new message, work at start-up, a new kind of
  table), goes to the owner first, with the alternative. A new mechanism
  replaces an old one where it can.
- The full checks (`make test-all`, `make e2e`, the browser checks of
  what changed) run once, on the final commit. In between: `scripts/go
  vet ./...`, the `-short` tests of the packages touched and `node --test`
  of the files touched.
- A new test is deterministic (a fixed seed; no margin that chance can
  cross), states its time in its comment and keeps `make test` fast: what
  takes long is skipped under `-short`.

## Tests and benchmarks

```sh
make test       # go vet, go test -short, node --test, scripts/deploy-test; ~2 min cold, ~10 s warm
make test-all   # every Go test (-timeout 60m), including the bot arenas: sterk beats normaal beats makkelijk
make e2e        # full games over the websocket against each game's server, -fast (GAME=… for one), and against its app's engine
scripts/go test -run '^$' -bench . ./games/klaverjas/bot ./games/klaverjas/game  # CPU per decision, per hand
scripts/go test -run '^$' -bench . ./games/klaverjas/klaverjasserver ./platform/server  # a match's cost at the table
scripts/go test -run PerfWire -v ./games/klaverjas/klaverjasserver -args -perf.wire     # what one connection receives
scripts/go test -run '^TestIdentity$' ./games/klaverjas/bot -args -identity.out=/src/id-before.txt
scripts/go test -run '^TestTranscript$' ./games/klaverjas/klaverjasserver -args -transcript.out=/src/tr-before.txt
```

`TestIdentity` writes every decision, hint and grade of 384 seeded deals
(`/src` is the repo root in the container): a change that must keep every
decision (a speed-up) leaves the file byte for byte the same, so run it
before and after and compare. `TestTranscript` does the same for what a
klaverjas client receives: seeded matches with one person at each table,
every message of that connection, the bots' chat events and the game log,
with codes, tokens and clocks normalised. `make test`'s JS part runs
`test/*.test.mjs`, `test/ui/*.test.mjs`, every game's
`<folder>/test/*.test.mjs` and the admin's `admin/test/*.test.mjs`.
The server tests (`platform/server`'s and klaverjas's in
`games/klaverjas/klaverjasserver`) run in parallel: each builds its own
server (`newTestServer`, `servertest.Start`) and starts with
`t.Parallel()`. A new test there does the same and keeps nothing in a
package-level variable. A klaverjas test that looks inside a match uses
the play of its room through `Server.TestRun` (`run`, `heldPlay`). The
table's lobby, takeover and reconnect tests play klaverjas, so a change to
`platform/server` runs `./games/klaverjas/klaverjasserver`'s `-short`
tests too.
`scripts/deploy-test` puts every game's units through
podman's quadlet generator and checks how `make deploy` labels, tags and
refuses builds and what it rebuilds and restarts, with stubs for podman and
systemd.

## A server from source

- `make dev GAME=<game>` serves on `DEV_PORT` and follows the log; Ctrl-C
  or `make dev-stop` stops it.
- `GAME=<game> scripts/dev-server PORT [-fast]` runs it in the background
  as the container `kj-dev-PORT`, serving `platform/web` and the game's
  `web/`. Poll `/api/health` until it answers (the first compile
  takes about a minute). `podman restart kj-dev-PORT` recompiles after a Go
  change; `podman stop kj-dev-PORT` ends it. `-fast` cuts every pause to 5%.

## Browser checks (puppeteer)

Every game's browser checks run against its server from source with
`-fast`; there is no mock server. Klaverjas's:

```sh
(cd test/ui && npm ci)                     # puppeteer-core and ws, once
GAME=klaverjas scripts/dev-server 18300 -fast
scripts/chrome 9301                        # headless Chromium, CDP on 9301; podman stop kj-chrome-9301
cd test/ui
node app-screens.mjs [--only iphone,desktop] [--dpr 2]   # every screen at six sizes, into test/ui/out/
node app-perf.mjs                          # main-thread work and chat keystrokes on two emulated phones
node app-play.mjs [--gedraaid | --multi | --training | --players 2|3]   # full games by tapping
node app-checks.mjs [--only lessons,call]  # 39 checks, about 15 minutes for all
node og-image.mjs --site klaverjas         # rewrites the site's web/og.png (--out FILE elsewhere)
```

The scripts default to that server's 18300 and Chromium's 9301; `--url` and
`--cdp` choose others. `app-screens.mjs` gives its first game a seed, so the
first hand, with roem in its first trick, is the same on every run; it and
`app-perf.mjs` hold the server's messages where a shot or a measurement
needs a state to stay (`holdHook` in `app-lib.mjs`), and give the hand
summary by hand the countdown a table of more people has
(`countdownPatch`).

`app-mobile.mjs` checks klaverjas as in its app (docs/app.md#checks): the
bundle of `scripts/app-bundle` served on 18131, `KJ_APP` set as a native
shell sets it, games against bots on the engine, a table on the server:

```sh
APP_SERVER=http://127.0.0.1:18300 scripts/app-bundle klaverjas
GAME=klaverjas scripts/dev-server 18300 -fast -origin 127.0.0.1:18131
cd test/ui && node app-mobile.mjs
```

`app-android.mjs` checks klaverjas's Android app in an emulator
(docs/app.md#android); it needs `/dev/kvm`, about six minutes
(`APP_ENGINE=native` before `scripts/app-bundle` checks the native engine,
docs/app.md#the-native-engine):

```sh
APP_SERVER=http://10.0.2.2:18300 scripts/app-bundle klaverjas
scripts/gradle -Pgame=klaverjas assembleFdroidDebug   # Gradle and the Android SDK in podman
GAME=klaverjas scripts/dev-server 18300 -fast   # the apps' origins need no -origin
scripts/android-emulator                               # podman stop kj-android
cd test/ui && node app-android.mjs
```

iOS cannot be built here: `.github/workflows/ios.yml` builds it on the
public mirror and runs its probe on a simulator (docs/app.md#ios); the
run's errors are its annotations, readable without signing in.

`app-screens.mjs`, `app-play.mjs`, `app-checks.mjs`, `app-perf.mjs`,
`app-mobile.mjs` and `app-android.mjs` are klaverjas's. `app-lib.mjs` has the helpers every game's browser script
shares (pages and viewports, presses and waits, `holdHook`, screenshots,
a script's flows per viewport, an app's bundle in a browser, an app in the
Android emulator) and `site.mjs` a static server of one
game's site; a new script uses them and keeps only its own flows. The
unit tests in `test/ui` need no browser: `app-icons.test.mjs` checks every site's
icons and link preview, `app-util.test.mjs` tests the shell's `util.js`,
`cards-unit.test.mjs` its `cards.js`, `klaverjas.test.mjs` klaverjas's
`rules.js`, `toepen.test.mjs` toepen's, `score.test.mjs` toepen's
`scorecalc.js` and `resultcard.test.mjs` the card of *Deel uitslag*.

`toepen-screens.mjs` drives toepen's site through every screen at six
sizes, into `test/ui/out/`:

```sh
GAME=toepen scripts/dev-server 18400 -fast && scripts/chrome 9301
cd test/ui
node toepen-screens.mjs --url http://127.0.0.1:18400 [--only phone,desktop] [--flows main,pass,over,aiOnly,score] [--dpr 2]
```

`toepen-app.mjs` and `toepen-android.mjs` check toepen's app,
Toepjannie, as `app-mobile.mjs` and `app-android.mjs` do klaverjas's
(games/toepen/README.md#the-app):

```sh
APP_SERVER=http://127.0.0.1:18400 scripts/app-bundle toepen
GAME=toepen scripts/dev-server 18400 -fast -origin 127.0.0.1:18131
cd test/ui && node toepen-app.mjs --url http://127.0.0.1:18400   # about a minute and a half
APP_SERVER=http://10.0.2.2:18400 scripts/app-bundle toepen
scripts/gradle -Pgame=toepen assemblePlayDebug && scripts/android-emulator
cd test/ui && node toepen-android.mjs                            # about a minute
```

`toepen-store.mjs` makes Toepjannie's App Store screenshots, iPhone and
iPad, into `test/ui/out/store/`, with the bundle and server of
`toepen-app.mjs` (games/toepen/app/store.md#screenshots).

`admin-screens.mjs` drives the admin's page through every screen at phone
and desktop size, light and dark, into `test/ui/out/`, against the admin
from source over the synthetic logs of `admin/testdata` (password `dev`):

```sh
make admin-dev                             # 127.0.0.1:18099, in the foreground: Ctrl-C stops it
scripts/chrome 9301                        # in another terminal; podman stop kj-chrome-9301
cd test/ui && node admin-screens.mjs [--only phone]
```

`css-same.mjs` rides along with a browser check (its own flags, then the
check and the check's flags): at every screenshot it compares the computed
style and box of every element with those under the stylesheets the site's
`index.html` linked at `--base` (default `main`), and exits 1 on a
difference. A game of the overlay has its own stylesheets at that revision
of the overlay's repository, so name one both repositories have. Run it for
a change to the stylesheets that must not change what is on screen:

```sh
cd test/ui
node css-same.mjs --base main app-screens.mjs          # with the server and Chromium as above
node css-same.mjs --base main toepen-screens.mjs --url http://127.0.0.1:18400
node css-same.mjs --base main --waits app-checks.mjs --only lessons   # also at every condition waitFor sees
```

Other scripts serve the site themselves and start their own Chromium
when none listens on their port (`ownBrowser` in `app-lib.mjs`):
`manual-shot.mjs` (`HTTP_PORT` 18120, `CDP_PORT` 9321), `manual-app.mjs`
(`HTTP_PORT` 18121, `CDP_PORT` 9321) and `sound-render.mjs`
(`CHROME_PORT` 9331); `cards-shot.mjs` needs `scripts/chrome 9311` and a
static server on 18110.

- **In a git worktree**, link the main checkout's packages
  (`ln -s <main checkout>/test/ui/node_modules test/ui/node_modules`;
  `.gitignore`'s `node_modules` ignores the link) and start
  `scripts/dev-server` from the worktree, so it serves its sources.
  `scripts/chrome` serves nothing and may run from anywhere.
