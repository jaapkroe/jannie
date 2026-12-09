# The web shell

`platform/web` is the shell every game's site is built from: routing, the
websocket and the update queue, the home screen and the lobby, panels,
settings, chat, calling, sounds and card faces. A game brings its page,
icons, table and styles in the `web/` of its folder (`games/<game>/web`,
or `extra/<game>/web` in the overlay;
[adding-a-game.md, "The folder"](adding-a-game.md#the-folder)) and plugs
in through its `game.js` ("One site per game" below). What the table sends is in
[protocol.md](protocol.md).

## Rules

Vanilla ES modules, no framework, no build step, no inline `<script>`/`<style>`
and no `style="…"` attributes or `setAttribute('style')` (CSP `style-src
'self'`; setting `el.style.x` from JS is fine). Build DOM with
`document.createElement`/`textContent`; never `innerHTML` with user or server
text. The site is the union of `platform/web` (the shell every game's site
uses) and the game's `web/` (the game's page, icons, modules and styles); a
path in both is an error (see "One site per game" below).
No service worker. System font stack.

## Request budget

At most 17 requests per page load in total, the websocket included: 5
fixed (html, favicon, manifest, one PNG icon for Chrome's install check,
the websocket), the shell's 6 modules (main.js with the websocket, util,
panels, home, sound, cards) and 2 stylesheets (app.css, cards.css), and at
most 3 page-load modules and 1 stylesheet of the game. Every other module
is imported when first needed: the shell's `call.js` once another person
sits at the table, `safety.js` at the first tap on a name
([The player sheet](#the-player-sheet)) or with the rules sheet
([The rules sheet](#the-rules-sheet)), `chart.js` with the first score chart
([The score chart](#the-score-chart)), `resultcard.js` (and `chart.js`,
which it imports) when a game-over screen opens ([Game over](#game-over)),
and a game's own extras (klaverjas's handleiding
`manual.js` and `why.js`, toepen's score sheet), so a page load never
fetches them. `mobile.js` is imported only inside an app, which has no
budget: its files are on the device
([app.md, "The page in the app"](app.md#the-page-in-the-app)).
`test/sites.test.mjs` counts it from index.html and the static imports.
That is a first visit, or the first after a deploy that changed a
stylesheet or script. Later visits ask for the page and the websocket: a
web image's page links its stylesheets and scripts under `/v/<hash>/`,
which a browser keeps
([deployment.md, "Caching"](deployment.md#caching)). The build rewrites
the `/css/` and `/js/` links of `index.html` for that, so the page links
its stylesheets and scripts there and the modules import each other by
relative paths (the same test checks both).
Each game lists its own
([games/klaverjas/README.md, "Page load"](../games/klaverjas/README.md#page-load);
[games/toepen/README.md, "The site"](../games/toepen/README.md#the-site)).
The budget is what the reverse proxy's rate limit for the site must let
through ([deployment.md, "Reverse proxy"](deployment.md#reverse-proxy)).

## Stylesheets

Every site links the shell's two stylesheets and one of its own:
`app.css` (the tokens, layout, home, lobby, table chrome, seats, overlays
and chat), `cards.css` (the card faces, with `cards.js`) and the game's,
with its table and overlays. `app.css` also has what the games with
lessons share: Juf Jannie's coach bubble (`.coach…`; the game places it
and spaces its link and button) and the pulse of a lesson's spot
(`kj-spot`). The order in each `index.html`:

- klaverjas: `app.css`, `klaverjas.css`, `cards.css`. `klaverjas.css`
  comes before `cards.css`, so a card's state there (`.card.selected`,
  `.card.disabled`) keeps winning its ties with rules of the same weight in
  `klaverjas.css` (`.hand > .card`, `.pile > .card`). The manual's styles
  (classes `man-…`) are the last section of `klaverjas.css`.
- toepen: `app.css`, `cards.css`, `toepen.css`; what `toepen.css` sets on
  `:root` gives the site its own colours.

The shell's colour tokens (`--bg`, `--felt-1..3`, …) are klaverjas's green
felt; toepen's blue overrides them. What of klaverjas is still in `app.css`
is in [architecture.md, "What is not generic yet"](architecture.md#what-is-not-generic-yet).

## Storage

`localStorage` access wrapped in try/catch (keys prefixed `kj.`, on every
site). Without `localStorage` the name and seat tokens live in memory for
the life of the page. `kj.device` is the device's key, 16 random bytes in
hex, made at the first `create` or `join` and sent with every one: the
server keeps a block by it
([server.md, "Blocking"](server.md#blocking)).

## Icons

`favicon.svg` (tab; manifest `any`), `icon-192.png` and `icon-512.png`
(manifest `any`, rendered from favicon.svg), and from the full-bleed
`icon-full.svg` (felt to every edge, artwork inside the central 80% circle)
the opaque `apple-touch-icon.png` (180 px; iOS fills transparency black and
also asks for this path by itself) and `icon-maskable-512.png` (manifest
`maskable`). The PNGs are rendered once with `rsvg-convert` (commands in
icon-full.svg) and committed; `test/ui/app-icons.test.mjs` checks them.

## Link preview

`index.html` has Open Graph tags (`og:title`, `og:description`,
`og:image` and its size and alt text, `og:locale` `nl_NL`; no `og:url`, since
the same file serves `/` and every `/ABCD`). `og:image` must be absolute:
the file says `https://@SITE@/og.png` and the web image build fills in the
host name (the dev server keeps the placeholder). `og.png` is an opaque
1200×630 PNG under 300 KB (WhatsApp skips larger ones) of the felt, the
clover and a fan of real card faces, rendered by `test/ui/og-image.mjs` and
committed. Browsers never fetch it, so the request budget is unchanged.
WhatsApp and iMessage build the preview on the sender's phone; iMessage's
fetcher calls itself `facebookexternalhit`. Server-side previewers
(Telegram, Slack, Discord) fetch from datacenter addresses. A bot filter or
firewall in front of the site that refuses these leaves the bare link
([deployment.md, "Reverse proxy"](deployment.md#reverse-proxy)).

## One site per game

Every game has a site of its own (`klaverjas.kroes.dev`, `toepen.kroes.dev`;
[architecture.md, "One site per game"](architecture.md#one-site-per-game)),
built from the same shell:

- `platform/web/js`: `main.js` (routing, the websocket, the update queue),
  `util.js` (the app context, DOM building, icons, storage, preferences,
  toasts, motion, the on-screen keyboard, names, suits, avatars,
  whether a turn is the player's and the box of the score chart),
  `panels.js` (modals, back button, settings, bot picker, menu, feedback,
  chat, the side column), `home.js` (home, invite, lobby), `sound.js`, `cards.js`, `call.js`,
  `safety.js` (the player sheet), `chart.js` and `resultcard.js` (all four lazy);
  `platform/web/css`: `app.css`, `cards.css`.
- the game's `web/`: `index.html`, `manifest.webmanifest`, `favicon.svg`,
  `icon-full.svg`, the PNG icons, `og.png`, and `js/game.js`, the game
  module, with the game's other modules and its stylesheet. A game's own
  helpers are in its own modules (klaverjas's and toepen's `rules.js`),
  not in the shell's `util.js`, which every site loads.
- The shell reaches the game only through `main.js` importing `./game.js`;
  `home.js` and `panels.js` get it at boot (`home.init(game)`,
  `panels.useGame(game)`). `game.js` has no side effects on import.
- Nothing a player sees on one site names another game
  (`test/sites.test.mjs`, below). The look of a site comes from its
  stylesheet ("Stylesheets" above).

`test/sites.test.mjs` checks every site: the two trees share no path, the
budget holds and every module main.js imports is preloaded, a module those
import when first needed is on the site, the shell imports no game module,
and nothing a player sees names another game.

### The game module

```js
// js/game.js in the game's web/ — what the shell needs from the game of the site
export const name;          // 'Klaverjas': titles ("Klaverjas · ABCD"), the share title
export const maxPlayers;    // the largest table: the lobby's hints, the refused-join toast
export const PLAYING;       // Set of phases in which a turn may be the player's (sound and title cues, when
                            //   myTurn is absent)
export function myTurn(s);  // optional: whether the player is to act in state s (the turn sound and buzz, the tab
                            //   title; isMyTurn and turnOpens in util.js); without it, s.turn === s.you in a
                            //   PLAYING phase. The server's turn is the seat that decides, so playing for another
                            //   seat needs no hook; a game may use it to hold the cue while a lesson step is on screen
export const ACKED;         // Set of moves the server answers at once (silence: a dead socket)
export const table;         // the table module: init, render(s), animate(ev, prev, next), settle, welcomeBack,
                            //   bubble(s, seat, text), staleVote(m), resync, resetRoom, relayout, renderCall
export const TOOLS;         // the game's top-bar tools for panels.toolButtons, as the shell's:
                            //   name: [icon, label, title, fn, {hidden}?]
export const menuTitle, menu;  // the menu button's tooltip; menu(item) → the game's menu items, before the shell's
export const soundSub, chatQuick, chatCls;  // settings line under Geluidseffecten; quick chat lines; a sender's colour
export const ruleTips, onPrefs;  // optional: the settings line under Uitleg van de regels, a switch only a game with
                            //   this line has; called when that switch or Analyse van de AI changes at the table
                            //   ("Settings")
export const why;           // optional: true when the game has the robot, the analysis of the AI of the player's own
                            //   decisions; Instellingen then shows Analyse van de AI, and panels.whyOn(s) says
                            //   whether the robot shows ("Settings")
export const tempo;         // optional: true when Instellingen has the tempo, which create then sends, instead of
                            //   a row in the sheets of a new game ("Settings")
export const freeTexts;     // optional: in an app with a free tier, the game's words for what is played free each
                            //   day: used, left, leftNote, done, free (plan.js; docs/app.md#the-free-tier)
export const freeLocks;     // optional: the choices that free tier locks, each {key, values or test(value),
                            //   fallback?, why}: an option's key and values, the value a new game plays instead,
                            //   and the reason its sheet gives (plan.js)
export function practice(s);  // optional: whether s is a practice table, besides a table in training (s.training):
                            //   the chat of AI players is kept apart there ("Chat")
export const sync, onError, onReconnect;    // after every update; on a refusal; on a new connection (all optional)
export const messages, queued;  // the game's own server messages: handled at once, or after the animations before them
export const home;          // options (rows: key, label, choices, info, players?, input?, multi + value?), defaults,
                            //   quickOpts(), quickSub(), summary(o), remember(o), tiles()?,
                            //   help {label, open(quiet), tab?} (the manual: "The side column"),
                            //   footer, support, shareText(code), route(params)? (a link of its own)
export const lobby;         // seats(miniTable) → its seat slots; slot(s, seat) → {el, cls, role, free, wind?}
```

## Shared modules

The shell's modules a game builds on. What each exports and how to call
it is in the comments of the module (`platform/web/js/`); this is their
design.

**`cards.js`** (with `css/cards.css`) builds card faces and backs as
inline SVG. The 32-card games deal 7 to A; a 52-card game also 2 to 6,
with index glyphs in the style of the others (none wider than the 10's)
and the standard pips. A golden hash in `test/ui/cards-unit.test.mjs`
keeps the markup of the 32 faces 7 to A and of the backs as it was. Card
size scales with the CSS custom property `--card-w` on any ancestor
(height = 1.4 × width). Every face, at any size, shows its picture (pips,
ace medallion, court figure) and the index (rank over suit) in the
top-left and, turned, the bottom-right corner; the boer's B has a
square-cornered stem. Below 60, 40 and 30 px wide the index grows to 1.25,
1.4 and 1.6 times its regular size and the picture shrinks to keep clear
of it. `--card-index-max` on an ancestor caps that growth where cards
overlap at their corners or show only a strip (the trick: 1, the regular
index). The scale a face shows is `--_index` on its `.card-svg`, a
registered `<number>` that an animation may tween (a flight from a hand to
the trick does).

The deck has four colours when an ancestor has class `.four-color` (♣
green, ♦ blue/orange). In the two-colour deck the courts of ♣ and ♦ wear
those inks on a garment (tunic, bodice, doublet and beret), so the courts
of every suit look different; the spade (needle point over low, wide
lobes, broad foot) and the club (three wide-set round lobes, slim stem)
stay apart as small or distant blurs. A card's state is a class: `.legal`,
`.selected` (lifted), `.disabled`, `.hint` (pulsing glow), `.winner` (gold
ring), `.selectable` (hover and press only). They use the individual
`translate`/`scale` properties, so layout may use `transform`.

A suit symbol in running text (a hint, a rule, a chat line; `suitify` in
`util.js` wraps it in `.ss`) is drawn from the same shapes as the cards'
pips, as a CSS mask in the text's colour, not from a font: a device's
fonts often take ♥ from another face than ♣, ♦ and ♠, larger or lighter,
and so the four are one size and weight everywhere. The character stays
in the text for copying and for screen readers.

**`sound.js`** synthesises every sound with WebAudio, without audio
files: `card`, `knock`, `deal`, `shuffle`, `trick`, `trickWon`, `roem`,
`trump`, `turn`, `chat`, `nat`, `pit`, `handWon`, `handLost`, `win`,
`lose`, `click`, `error`, `join`. The first user gesture unlocks it; mute
and volume are kept in localStorage (`kj.sound`). The context sleeps 30 s
after the last sound, or 0.4 s after muting, so the device can stop its
audio output; the next sound wakes it without a gesture, a tap or a key
does not. It does not fall asleep while `call.js` holds the audio session
(on iOS 'play-and-record', else 'ambient'), which keeps the audio output
busy anyway.

The palette serves every game: `roem`, `nat` and `pit` are klaverjas's,
`knock` (a toep) toepen's.

### The score chart

The course of a match as a line chart: klaverjas's *Scorebord*, toepen's
*Stand* and game over, and toepen's *Score bijhouden*. The shell draws it
and knows no game; the game gives the data and every word, as a spec from
its pure module (klaverjas's `chartSpec` in `rules.js`, toepen's in
`rules.js` and, for Score bijhouden, `scorecalc.js`; unit tests check
them).

The spec is plain data: the lines' names and colours, every line's score
after each round, a limit, the rounds that get a ring and the tooltip per
round (the fields are in the comment above `chart` in `chart.js`).
`chartBox` in `util.js` makes the box that draws it at its width, and
again when that width changes; it compares a spec with the one drawn as
JSON, so an overlay may set it on every update, and imports `chart.js`
for the first box that gets one.

What it shows: a line per player or side, a dot at each line's end, the
names at the line ends for up to four lines (pushed apart where they
meet), the legend above, recessive grid and axes (the rounds along the
bottom). Under the pointer, or with the arrow keys once the chart has the
focus (Home and End to the first and last round, Escape hides), a
crosshair at the nearest round with a dot on every line and the tooltip in
the top corner away from it. The table of rounds beside it is its table
view. Inline SVG, no libraries; the shapes' colours are set from JS (the
CSP allows no `style` attribute), the rest is in `app.css` (`.chart…`).
The card of *Deel uitslag* draws toepen's on its canvas
([Game over](#game-over)), on the same scale (`scale` in `chart.js`) and
with the same colours: toepen gives a line the slot of its player's seat,
on the screen and on the card.

Colours: the eight categorical slots of `COLORS` in fixed order, checked
for colour-blind separation, the normal-vision floor and 3:1 contrast on
both sites' chart surface (`--panel-solid`: toepen `#0f2433`, klaverjas
`#10261f`). Toepen gives player k slot k; klaverjas uses `--wij` and
`--zij`, the colours of its score sheet, and with three players `#9085e9`
for the third, a set checked the same way on its surface.

## Shared screens

These screens are the shell's, the same on every site, built for as few
clicks as possible; what a game adds to them is in its README.

### Home

Name field (remembered), and big buttons: *Snel spelen*
(one tap: solo vs bots, starts immediately, straight from home to the table
without showing the lobby; it uses the options last chosen for a new game,
the number of players included, named under the button when they differ
from the defaults: "Twee AI-spelers · 8 potjes"; "AI-spelers" never breaks
at its hyphen), *Nieuw spel*
(options sheet with defaults → *Maak spel*; rows that do not apply to the
number of players hide), *Meedoen* (4-letter code field;
joins as soon as 4 letters are typed), the game's own tiles (klaverjas:
*Oefenen*; toepen: *Score bijhouden*) and its help (*Handleiding en
spelregels*, *Spelregels en bediening*). Snel spelen and a game's tiles for play with
bots only never ask for a name: without one the
player is "Speler", which is not stored as their name. Under the footer,
small: "Versie a05a087", the commit the web image was built from (the
Containerfile fills in index.html's `<meta name="version">`; `versionText`
shortens it, both commits of a game of the overlay, "dev" when run from source; `pod-check` compares it with
the web image's revision). The server's own commit, in `/api/health`, is older when a deploy left the
server as it was ([deployment.md, "Make targets"](deployment.md#make-targets)). Beside it, *Privacy* links to the site's privacy page where the game has one, and *Tafelregels* to the rules of the table ([app.md, "The site's pages"](app.md#the-sites-pages)). The commit is a link to the source, `SOURCE_URL` in
`home.js` (the public repository), in a new tab: a site that runs a
modified version must offer its players that version's source (section 13
of the AGPL), so a fork points it at its own (in short landscape the
footer, and so the line, is hidden). Beside it, *Support
deze app* with a hand: a short sheet on why (free and without ads, a
contribution pays for the server and the development) and the button
*Bijdragen met iDEAL*, the site's payment link in a new tab. The link is
the deployment's `SUPPORT_URL`
([deployment.md, "SUPPORT_URL"](deployment.md#support_url)), which the
Containerfile fills into index.html's `<meta name="support">`; `supportURL`
(util.js) takes it only as an `https://` URL. Without one there is no
button: a server from source has none, nor a fork that sets none, nor an
app sold through an app store, which may not point to a payment outside
the store.

*Nieuw spel* and
*Meedoen*, where others see the name, ask for it first, gently (in an
app *Nieuw spel* asks at *Met vrienden spelen*, its options also playing
against AI players: [docs/app.md](app.md#the-page-in-the-app)). The first
time on a device the rules sheet asks for it, with the rules of the table
([The rules sheet](#the-rules-sheet)); after that the name
field takes the focus with a soft glow and a toast "Hoe heet je?" says why.
A name the server refuses (error `naam`,
[server.md, "Limits"](server.md#limits)) brings the page back home to the
field the same way, the name selected and the toast "Kies een andere
naam.", with a join's code kept in the code field for one tap on
*Meedoen*.
Opening a join link `/ABCD` goes straight to joining (asks only for a name if
none is stored and the browser holds no seat token for that room, so a
reload in a game without a name goes back to the seat; before the device
accepted the rules of the table the rules sheet opens at once). Enter (the keyboard's go key) in the name field joins that
invite, or the code typed before the name was asked for.

### The rules sheet

The first time a name would reach other people on a device (a table for
friends, *Meedoen* with a code, a join link; on every site and in every
app, not Snel spelen nor a game's tiles with bots only), one sheet asks
for the name and shows the rules of the table in its place: "Met anderen
aan tafel", the field "Je naam aan tafel" (the stored name filled in),
then three lines:

- "Een tafel vind je alleen met de code: speel met mensen die je kent."
- "Grof, kwetsend of seksueel gedrag, in woord of beeld, hoort hier niet:
  wie dat doet, wordt geweerd."
- "Last van iemand? Tik op de naam: Blokkeren of Melden."

At its foot *Tafelregels lezen*, the site's rules page in a new tab (in
an app the site's, in the browser: [app.md, "The site's
pages"](app.md#the-sites-pages)), *Terug* and *Akkoord*. *Akkoord* (or
Enter in the field) with a name stores the name and the version of the
rules accepted (`rules` in `kj.prefs`, `RULES` in `util.js`) and goes on
with what was tapped; without a name it says "Vul je naam in, dan weten
de anderen aan tafel wie je bent." under the field. *Terug*, Escape and
back cancel. The sheet comes once per device and version: a new version
of the text asks again. A name the server then refuses brings the page
back to the name field, as above. The sheet is in `safety.js`, imported
when it opens ([Request budget](#request-budget)).

The rules page is linked under the home screen's footer, *Tafelregels*
beside *Privacy*, and at the foot of *Spelers aan tafel*
([The player sheet](#the-player-sheet)).

### Lobby

Big code + *Kopieer link* + *Delen* (`navigator.share` where
available; when copying fails the link is shown in a field to copy by hand);
a mini table with the seats of `players` around it, placed by the game
(`game.lobby.seats`), "2 van de 4 plaatsen bezet"; tap an empty seat to
sit there; host taps an empty seat to add a bot (choose a character or random),
✕ to remove one; host edits options; *Start* (ignores taps for 0.8 s after
the lobby first shows, so a double tap on *Maak spel* cannot start the game
before friends can join). The hint under the code says when every seat is
taken, and how the host makes room (a bot away, or "Zet Spelers hoger als
er nog iemand mee wil doen."). A `refused` gives the host a toast "… wil
meedoen, maar de tafel is vol" with what to do (a bot away, *Zet Spelers
op 3*; after game over *Spelers of regels wijzigen*). A joiner turned away with `vol` or `gestart` lands on home with
the code back in the *Meedoen* field, so trying again is one tap.
Another person's seat opens their sheet ([The player sheet](#the-player-sheet)),
and so does an AI player's for whoever cannot swap it (not the host).

The server seats everyone at a random seat
([server.md, "Seats and the lobby"](server.md#seats-and-the-lobby)); where
the picture puts a seat is the game's (`game.lobby.slot`). A game that
keeps every seat at its place, whoever looks, names the places: `wind`, a
small label over the seat, for taken and empty seats alike (klaverjas's
*Zuid*, *West*, *Noord* and *Oost*). A game that turns the picture so the
viewer sits at the bottom, as at the table, gives none (toepen). The
viewer's own seat is marked either way (*jij*).

### Player names

Where a name must shorten (lobby seat, score bar, *Laatste slag*), only the
name does: its "(AI)" stays readable ("Kees de Vi… (AI)"). A person the
player blocked shows as *Geblokkeerd* on the seats, in the score bar and
in the lobby ([Blocking](#blocking)).

### Someone gone

The takeover question of [server.md, "Takeover consent"](server.md#takeover-consent),
as every game's table shows it (klaverjas's `table.js`; toepen's follows
it, with the same messages).

A seat says *verbinding weg* while its player is
disconnected, *vertrokken* once they left (the name stays until a joiner
or an AI takes the seat) and *AI speelt even mee* while an AI plays for
them (`away`); on a narrow side seat the status wraps inside its plate.
While `takeover` is set, everyone asked (connected, so never the one it
is about) sees the question in the centre stage, instead of the waiting
text, in a panel like the trump and bid panels: "Anna is weg" with "Het
spel wacht op Anna. Mag een AI-speler zolang voor Anna spelen?", or for a
seat left "Anna is vertrokken" with "Mag een AI-speler de plaats van Anna
innemen? Jullie kunnen ook wachten tot iemand anders met de code
aanschuift." ("Je kunt ook wachten …" when you are the only one asked);
then "Iedereen moet akkoord zijn:" with a chip for everyone asked (you
first, then anyone whose no still holds after a drop-out): *akkoord*,
*wil wachten*, or three thinking dots ("nog niet gekozen" for screen
readers) for no answer yet; with you the only one asked, rule and chips
are left out. Last *AI laten spelen* and *Wachten* (`vote`, with the
question's `seat` and `left`), the answer given marked (tick, a dark ring
inside the button, `aria-pressed`; the other one duller but readable)
and open to change. Once you answered, the question text steps out of
sight (still read with the buttons), so the panel covers less of the
table while the others think. The panel is a `group` named by its title
and described by the question; a polite live region says the question
when it opens. It opens with the turn sound and buzz, and on fine
pointers focuses *AI laten spelen*; answers change in place, so the focus
stays. While it is open the stage also takes the prompt row, whose "…
is aan de beurt" steps aside (the panel says it), and the panel sits as
low as it goes, just above the hand, so the trick and the side seats
stay in view (on phones your own seat and the last-trick button are
under it meanwhile). The answers come last, so they stay put when what
is above them changes (the question stepping aside, chips getting longer
as people answer). On phones upright it is compact; in short landscape
title, question and chips go beside the answers. `app-checks.mjs --only
takeover` checks what stays in view at each size.
A vote refused as too late (the question closed as you answered) passes
without the error sound and toast. Toasts: "Anna is even weg" (`away`),
"Anna is vertrokken" (mid-game with "Een AI-speler neemt de plaats pas in
als iedereen akkoord is."), "Anna is terug", "Anna doet weer mee" (a
joiner with the name of who left that seat), and for `takeover` "Een
AI-speler speelt nu voor Anna" or "Opa Dirk (AI) neemt het over". Back
after an AI played for you (a decision for your seat you did not send),
you get "Een AI-speler speelde even voor je". *Spel verlaten?* says
mid-game "De anderen beslissen samen of een AI-speler je plaats inneemt."
("Je verlaat de tafel." with nobody else to ask). `app-checks.mjs --only
takeover` plays it through.

### Back button

Every closable overlay (dialog, chat drawer) has a history
entry, so back (the Android gesture) closes the top one; at a table one more
entry makes back ask *Spel verlaten?* instead of leaving the page. An
update still animating when the page leaves the room (or goes to another)
is dropped after its animation, so no hand summary of the table left
opens over the home screen or the next table (`app-checks.mjs --only
queue` leaves during the hand end).

### On-screen keyboard

`index.html` sets `interactive-widget=resizes-content`,
so an open keyboard shrinks the viewport, and an upright phone turns short
and wide. The keyboard counts as open while a text field (not read-only)
has the focus on a touch screen (`pointer: coarse`) that is not turned
sideways (`screen.orientation`), and the viewport is at least 120 px
shorter than its height without a field focused; after a blur the state
holds until the viewport grows back (at most 0.9 s), so nothing moves under
the finger. Then `html.kb` is set (`watchKeyboard` in util.js): every rule
for `(orientation: landscape)` phones starts with `:where(html:not(.kb))`,
so the upright layout stays (home, the table behind the chat drawer),
the home screen hides its banner and footer, and the focused field is
scrolled into view when the keyboard covers it. A phone on its side keeps
its landscape layout. `app-checks.mjs --only keyboard` emulates it.

### Connection

A move the game lists in `ACKED` (klaverjas: `play`, `trump`, `bid`,
`auction`, `discard`) or a `vote` (sent only when it changes the answer) without any answer within 4 s means
a dead socket: the client reconnects. So does the client's keepalive
`ping` (every 20 s) with nothing at all received by the next one; that
counts from the ping, not the clock, since Chrome may fire the timers of a
tab hidden for 5 minutes or more only once a minute. Every rejoin drops the
moves and votes sent but unanswered and renders purely from the resync.
As the connection opens again, right after the `join` and before what
was queued while offline goes out, requests sent over the old connection
are settled: a feedback form's *Versturen* comes back (its `saved` went
to the old connection), and the game settles its own (`game.onReconnect`;
klaverjas's: [games/klaverjas/README.md, "Connection"](../games/klaverjas/README.md#connection));
queued ones go out and are answered (the queue keeps the last 8 and
every block and report, whose answer the page waits for). A tab in the
background still sounds
the turn (and the takeover question) and shows "● Jouw beurt" in its
title on your turn, and "● Vraag aan tafel" while the question waits for
your answer. Leaving while offline sends `join` (with the seat
token) + `leave` over a short-lived connection of its own once the network
is back. A rejoin of a page in the call joins it again
with a new session (the server ended the old one with its connection).
In an app the connection moves between the engine and the server, and
opens only for the first message
([app.md, "The page in the app"](app.md#the-page-in-the-app)). An
`app-oud` (an app too old for the server) or a `geweerd` (the ban file:
[server.md, "The ban file"](server.md#the-ban-file)) brings the page
home, and the connection rests until the next message the page sends, so
the page does not knock again and again. `app-oud` says its message in a
toast; `geweerd` in a sheet titled *Geweerd*, which stays until closed,
with "Klopt dat niet? Kijk op de supportpagina." linking the site's
support page (`<meta name="help">` in the game's `index.html`, at the
site's address in an app too,
[app.md, "The site's pages"](app.md#the-sites-pages)), or, on a site
without one, "Kijk bij de tafelregels".

As each connection opens, before the rejoin, the page sends a `ping`; every
`pong` names the server's version. A page whose server has changed since its
first `pong` (a deploy with a new server, or going back to an older one)
loads itself anew: its room went with the old server, and its code may not
fit the new one. The reload brings the site's code as it is now, and the
room in the address answers as at any reload: with `onbekend`, so the page
goes home and says the game is gone. A deploy that renews
only the site restarts nginx and keeps the server: the pages reconnect, the
games go on, and a page keeps running the modules it has loaded. A module it
loads later (the score chart, the call, the manual) is the browser's copy
from the old site if it has one, and else comes from the new site
and links to those loaded modules, so a change it makes to what it needs from
them works only after a reload.

### Game over

The host gets *Nog een partij* (`rematch`) and, where the room has a lobby,
*Spelers of regels wijzigen* (`lobby`: back to *Klaarzetten* under the same
code, where the start guard runs again); everyone gets *Deel uitslag* and
*Naar start*. What the screen shows of the scores is the game's.

*Deel uitslag* shares the result as a picture, for an app group: a PNG of
1080 × 1080 drawn on a canvas in the browser (`resultcard.js`, imported
when the game-over screen opens, so the tap does not wait for it: a share
sheet needs the tap's activation); nothing goes to the server. Square, as a chat shows it
whole. It looks like the game-over screen without its buttons, in the
site's colours and font (its stylesheet's tokens, drawn once
`document.fonts` is ready): above the panel the site's icon and the
game's name in gold; in the panel the game's title (who won, in gold, or
*Gelijkspel*), the line under it, the scores (klaverjas's boxes as on the
screen; toepen's players with their points over the chart of the
screen's *Verloop*, drawn on the canvas: every toepen player but the
winner ends at or past the limit, so the course says more than the end), and small
and muted the date and the seed of the match (from the table's line at
game over in the chat, [server.md, "The seed"](server.md#the-seed));
under it the game's invitation and the site's address (*Zelf
klaverjassen? klaverjas.kroes.dev*). The card is the same for everyone at
the table: names, not *Wij*, *Zij* or *Jij*. The game gives the title,
the line, the scores and the invitation (`shareCard` in its `rules.js`);
the shell adds the game's name, the address and the seed
(`panels.shareResult`), and `resultcard.js` the date. A name too long for its place shortens with its
"(AI)" kept, and a long title takes two lines.

The picture goes to `navigator.share` with the invitation and the address
as text and link. Where the browser cannot share a file (desktop Firefox)
the picture is saved (`klaverjas-uitslag.png`). The address is the
site's, also in an app: its game's server (`KJ_APP.server`), whose site
plays in the browser, as an invite does, while there are no store links
yet. Android's shell shares the picture through its own share sheet
([app.md, "Android"](app.md#android)); an iOS shell whose WebView has no
Web Share shares the text and the link ([app.md, "iOS"](app.md#ios)).

### Motion and glows

A glow that pulses until the player acts (the turn, the advice on a trump
or bid choice, a hinted card) animates only `opacity`, which the
compositor runs: a `box-shadow` animation would restyle and repaint the
page every frame (`test/ui/app-perf.mjs` measures it). The turn and the
advice keep the two ends of their pulse on two layers (`::before`,
`::after`) that crossfade. With `prefers-reduced-motion` or *Minder
animaties* (`body.reduced`) these glows, and the lesson spot, are steady.
A countdown ring's stroke is drawn on the main thread, so it empties in
160 steps (half a pixel each at most), not at every frame: a summary of
12 s redraws it 13 times a second. It stops once it is hidden or its
dialog is gone. A lesson spot's outline is drawn there too: its pulse of
1.1 s holds 15 values (0.6 px apart at most, slower near both ends), which
redraws it 13 times a second. On a phone
(up to 600 × 932 px) the manual is an opaque sheet over all but a strip of
the top bar: the pulses and glows, the home logo and the waiting dots under
it hold still while it is open (not a lesson spot in the top bar). The
sheet is at most 900 px high, so in a taller window the table shows above
it and they keep moving.

A game's felt, the empty element under its table (klaverjas's `.felt`,
toepen's `.tp-felt`), is a layer of its own (`will-change: transform`):
its gradients and wide shadows are rastered once, not again with every
repaint near them (a card, a seat, the score). For klaverjas in the app
on a Fairphone 6 that took the late frames in play from 5.4% to 1.1%.

### Settings

*Instellingen*, from the gear in the lobby bar and the tables' top bars
(under 600 px wide in the ⋯ menu): one sheet on every site, every choice
kept on the device. Its groups:

- *Geluid*: *Geluidseffecten* (under it the game's `soundSub`) and
  *Volume* (`kj.sound`). This is where the sound goes on and off: the
  lobby bar, the tables' top bars and the ⋯ menu have no sound button.
- *Kaarten*: *Vierkleurenspel*, and *Kaart spelen op een touchscreen*
  (*Eén tik*, the default, / *Twee tikken*; `tap` in `kj.prefs`), which
  every game with a hand of cards follows. Until
  version 2 of `kj.prefs` (`v`) a touchscreen saved *Twee tikken*, then
  its default, with every setting; such a save plays with one tap again,
  once.
- *Spel*, in a game that sets `game.tempo` (klaverjas): *Tempo*
  (*Rustig* / *Normaal* / *Snel*, [server.md, "Pacing"](server.md#pacing)),
  instead of a row in the sheets of a new game. Away from a table it is
  the device's (`tempo` in `kj.prefs`, *Normaal* by default), which
  `create` sends for every table the player opens (version 2 of
  `kj.prefs` took the tempo last chosen for a new game, `kj.opts`, once);
  at a table it shows
  the table's, and a choice there is the device's too and goes to the
  table for everyone (`opts` with `tempo` alone, which anyone at the table
  may send at any time, [server.md, "Table options"](server.md#table-options)).
- *Bellen*: *Bellen voorstellen* and *Automatisch meebellen*
  ([Calling](#calling)).
- *Chat*: *Chat van AI-spelers* ([Chat](#chat)).
- *Weergave*: *Uitleg van de regels* and *Analyse van de AI* (below), and
  *Minder animaties* ([Motion and glows](#motion-and-glows)).
- *Jij*: the name; at a table also *Spel verlaten*.

*Uitleg van de regels* is there only in a game with such texts
(`game.ruleTips`, the line under the switch: klaverjas and toepen), and
is on by default (`ruleTips` in `kj.prefs`). Off, the line under the table
no longer explains the rule for the player's card on their turn (the
state's `rule`: "Je kunt niet bekennen: je moet troeven (♦)") and only
says that it is their turn (klaverjas: "Jouw beurt: speel een kaart";
toepen: "Jij bent aan de beurt"). Everything else on that line stays: the
card lifted ("Tik nog eens om ♠A te spelen"), whose turn it is. The game
draws its table again when the switch changes at the table
(`game.onPrefs`); changed in the lobby, the next table reads it.

*Analyse van de AI* is there only in a game with the robot (`game.why`:
klaverjas, toepen and a game of the overlay that sets it): the robot in the top bar, which opens the AI's
analysis of the player's own decisions (klaverjas's
[Redenering van de AI](../games/klaverjas/README.md#redenering-van-de-ai),
toepen's [Redenering van de AI](../games/toepen/README.md#redenering-van-de-ai)).
It shows only when the player is alone with bots: nobody else at the table
is a person (a seat its player left counts as nobody); with other people
at the table it never shows, and the server refuses the question. The
switch is kept per kind of table in `kj.prefs`, as *Chat van AI-spelers*
([Chat](#chat)): `why` for an ordinary table, off by default, and
`whyPractice` for a practice table, on by default. The sheet shows the
switch of the kind of table the player is at ("De robot bovenin legt je
eigen keuzes uit aan een oefentafel."), and anywhere else the ordinary one
("De robot bovenin legt je eigen keuzes uit, alleen als je zonder andere
mensen speelt. Aan een oefentafel stel je dit apart in."). `panels.whyOn(s)`
answers for a table whether the robot shows; the game draws its table
again when the switch changes there (`game.onPrefs`).

### Chat

Drawer (on wide screens the side column, below), quick reactions (the game's
`chatQuick`; klaverjas: 👍 😂 😱 😭 "Mooi!" "Nat!" "Goed gespeeld!"; a
screen reader says an emoji's word: "duim omhoog", "lachen", "schrikken",
"huilen", "hartje"; on a phone at most two rows and a half over the field,
the rest scrolls), bot lines, system lines, unread badge (counts what
people write; system lines and bot chatter, shown as speech bubbles, do not).
Where the ⋯ menu is not (600 px wide and more), the drawer's head and the
column's tabs have a button *Spelers aan tafel* at a table with another
person, as the menu has ([The player sheet](#the-player-sheet)).
Speech bubbles stay behind the cards of the trick and never overlap each
other: a chat line in the way of another bubble waits for room (dropped
after 6 s; it is in the chat log), while a bid (*Ik speel!*, *Pas*) shows at
once and ends a chat bubble in its way. The others' lines wait in the
update queue behind the table's animations, so a line and its bubble come
with the move they are about; a line you typed shows as soon as the
server echoes it (a bot line at your seat waits like the others). The
`chatlog` after `joined` takes its turn in the queue as well, so a line
still queued from before a reconnect is not shown twice, and your own
line waits behind a chat log still queued, which was sent before it.
`app-checks.mjs --only queue` sends lines during the trump banner and
drops the socket there.

What the AI players say can be switched off: Instellingen, *Chat*, the
one switch *Chat van AI-spelers*. It is kept per kind of table in
`kj.prefs`: `botChat` for an ordinary table, on by default, and
`botChatPractice` for a practice table, off by default. A practice table
is one in training (`s.training`) or one the game calls practice
(`game.practice(s)`: a table of lessons). The sheet shows the switch of
the kind of table the player is at ("Wat AI-spelers zeggen aan een
oefentafel. De uitleg van een les blijft."), and anywhere else the
ordinary one ("Wat AI-spelers zeggen aan tafel. Aan een oefentafel stel
je dit apart in."). Off, a line of an AI player is
not in the chat list and gives no speech bubble and no chat sound; it
stays in the log, and shows when the switch goes on. A lesson's coach
lines (`coach`: Juf Jannie's explanation), system lines and what people
write always show (`chatShown` in `panels.js`).

Another's name on a line (a person's or an AI player's, not one's own)
is a button that opens their sheet ([The player sheet](#the-player-sheet)),
also of someone who left the table since. The lines of a person the
player blocked do not show ([Blocking](#blocking)).

In an app nobody types: the drawer is *Reacties*, with the log and the
reactions and no field, and of people it shows only the lines that are
one of the game's reactions ([app.md, "Chat in the
app"](app.md#chat-in-the-app)). On the website, over the field, a line
names who at the table plays in an app (`players[i].app`): "Kees speelt
in de app en ziet geen getypte berichten, alleen reacties." ("Kees en
Anna spelen in de app en zien …" for more).

### Calling

The call with the others at the table ([server.md, "Calls"](server.md#calls)
has the server's side; `call.js`, loaded once another person is
at the table, in a browser with WebRTC, also one that offers a page no
microphone or camera): at the start of a game with another person (the
first update of a match, or the first at a table joined mid-game, once
per room and page, not in a room where the page was in the call
already; again after leaving the room and coming back) a
dialog *Meebellen?* proposes the call: "Gast zit ook aan tafel. Bel mee
met geluid, en met beeld als je wilt." (or who already calls), switches
*Microfoon* and *Camera* as last chosen (before the first choice the
microphone on, and the camera on, but off in an app), a
line that sound and picture go from device to device, not through the
server (when the game is on screen also how to switch them during the
game), and
*Niet nu* / *Meebellen*. Not in the lobby, where the call is offered but
not proposed, and not in training or alone with bots. Instellingen
*Bellen voorstellen* ("Bij een spel met andere spelers vragen of je
meebelt, als je niet automatisch meebelt"; `kj.call` `ask`) turns the
proposal off. Not in the call, the
*Bellen* button opens the same dialog, with *Annuleren*. Until the
player has called once (`auto` unset), the dialog also asks *Automatisch
meebellen* ("Voortaan zit je bij een spel met andere spelers meteen in
het gesprek. Wie erbij komt, hoort en ziet jou na één tik."), switched off; *Meebellen* keeps the answer,
*Niet nu* and *Annuleren* keep nothing, so the next dialog asks again.
With *Automatisch meebellen* on (also under Instellingen: "Bij een spel
met andere spelers zit je meteen in het gesprek. Wie erbij komt, hoort en
ziet jou na één tik."; off by default), a
page comes into the call by itself at a table with another person, once
per room and page, already in the lobby, with its microphone and camera
as last chosen (`mic`, `cam`), which go to nobody yet (below), and is not
proposed the call. A page that
has been in the call in a room, however it came in, is neither proposed
it nor put in it again there: hung up, it stays out until the *Bellen*
button (a reload, or leaving the room and coming back, starts afresh).
Never chosen yet, a dialog *Microfoon en camera*
asks for them: "Je zit in het gesprek: je hoort en ziet wie de microfoon
of camera aan heeft. Met die van jou aan horen en zien de anderen jou
ook.", with the two switches (on), the line (with "Automatisch meebellen
zet je uit bij Instellingen.") and *Niet nu* / *Aanzetten* (*Uit laten*
with both switches off). Both dialogs
remember the switches as set. *Meebellen* joins at once: the page hears
and sees the others while its own devices are still asked for, or with
both off. A browser that offers a page no microphone or camera joins to
listen: *Meebellen?* says so ("Deze browser deelt geen microfoon of
camera: je kunt wel meeluisteren en meekijken."), without their
switches, and in the call there are no buttons for them. On iOS
(`navigator.audioSession`) sound.js plays the game's sounds in an
`ambient` session, mixed with the user's own music; as that records
nothing and goes quiet with the silent switch, the session is
`play-and-record` from the first time the page records or asks for the
microphone (set before it is asked) or someone else in the call has the
microphone on, until it hangs up or leaves the room (given back once the
microphone has stopped; devices that come after are stopped), also for a
sound context made meanwhile: switching back and forth as someone mutes
would break into the sound and move a headset between its modes. A page
that only listens to a call where nobody has talked yet stays `ambient`.
Switching on asks the browser for microphone and camera together;
refused at once (a setting blocks one of them), for each on its own, so
the microphone may still come when the camera is blocked; refused after
0.8 s (someone answered the browser's question; Safari asks for both
together) only one the browser already allows this page
(`navigator.permissions`) is asked for again. What cannot be had is a
toast while still in the call ("Geen toegang tot de camera" with "Sta het
toe in de instellingen van je browser.", in an app "… van je telefoon.",
"Geen microfoon gevonden", "De
camera is in gebruik"; for another error "Geen toegang tot …" with its
name: "Fout: OverconstrainedError."), and the call goes on without it.
A device that could not be had is remembered as off, but for one in use
(it may be free next time), also when the page hung up meanwhile, so the
next table does not ask for it by itself (its button still does). While
the devices are asked for, their two buttons wait.
A microphone or camera that ends by itself later (unplugged, taken by
another app, its permission withdrawn), or already while the other was
still being asked for, is switched off as with its button, but not
remembered; a tap asks for it again. The page sends `call` as it joins
and at every switch; every two pages in the call connect, also two that
only listen, the lower session
id offering, with one audio and one video transceiver from the start, so
switching later only swaps tracks (the camera's track is stopped, its
light goes off; the microphone's is muted and taken off the connections,
so nothing is sent until it is on again). Video goes at most 300 kbit/s
to each other page (the browser would send 600 for 320x240; the circle
shows it at most about 160 device pixels wide): the offerer sets it on
its transceiver, the answerer once the answer is made, and it holds as
the camera's track changes. One description each way,
with the addresses found within 2.5 s (no trickling, for the message
limit); STUN from Nextcloud (Germany) and Linphone (France), no TURN.
A connection not up within 20 s, or lost for 8 s, failed: the offerer
tries again three times, then the seat is marked. The others' sound
and pictures play in
one `<audio>` and one `<video>` for each other seat, made when call.js
loads and started empty at the first taps (pointerup, touchend, click,
keydown; a touch's pointerdown is no gesture to Safari): Safari then
plays them without a tap, also on a page that records nothing, where it
would otherwise refuse the sound; a priming refused (a swipe is no
gesture) waits for the next tap. A browser that still refuses gets "Tik
ergens om de anderen te horen" once someone in the call has the
microphone on, and the next tap plays everything. The call buttons sit
in the table's top bar, before the tools: not in the call one button
*Bellen*, which opens the dialog; in the call *Microfoon* and *Camera*
toggles (`aria-pressed`, coral while off) and a red *Ophangen*. Under
600 px wide the bar has no room for the toggles and keeps *Bellen* or
*Ophangen*; the ⋯ menu there has the two toggles as items while the page
is in the call on a device with a microphone and camera (*Microfoon
uitzetten* / *aanzetten*, *Camera uitzetten* / *aanzetten*, with the
button's icon). The ⋯ menu has no *Bellen* or *Ophangen*. In the lobby
the same buttons sit under the table, *Bellen* and *Ophangen* with their
label. The question whether to call by itself sits just above the
answers. In short landscape the dialog puts the microphone's and
camera's switches side by side, and only what lies above the question
and the answers scrolls (at least 56 px of it; on a still shorter screen
the whole body scrolls), so those stay in view, under a line. A seat in the call shows that
person's video in place of the face (in the ring, and in the lobby's
avatar), ours mirrored, while the camera is on and pictures arrive:
another's video waits in the ring out of sight until its first picture
(Safari plays a video in the page, not one outside it, and unmutes a
track before its pictures come). In the call with the microphone off (so
also a page that only listens) the ring has a mark in its circle, at the
bottom left (the dealer's chip is at the bottom right), 30% of the
ring's width (12 to 22 px): a microphone crossed out, coral; when no
connection could be made a warning sign; with the microphone on none. A toast says "Kees
belt mee". Leaving the room hangs up. `app-checks.mjs --only call` plays
it through with the fake devices of `scripts/chrome`: a host with
Automatisch meebellen on comes into the call in the lobby and is asked
for the devices; the guest is offered the call there, not proposed it,
calls with *Bellen*, is asked the first time whether to call by itself,
says yes with both devices off and hears the host, hangs up and stays
out, also when the game starts; it calls again, asked only for the
devices, and sees and hears the host. Then a camera refused and allowed,
a camera and a microphone whose permission is withdrawn and given back,
a hang-up and a join with the camera slow to be refused and the
microphone's permission withdrawn meanwhile, the marks of muted
microphones in their circles, the dealer's and trump's marks outside the
videos, the video ceiling on both sides, a muted microphone off the
connection and back on it with one tap, a host that came into the call
by itself and stays out after hanging up, a reload with Automatisch
meebellen that comes back into the call with the devices as last chosen
(a refused camera then remembered as off), a reload never answered that
is proposed the call with the question (it and the answers in reach
at 568x320 and 740x300) and keeps nothing after *Niet nu*, and a refusal at the
question (slow) that asks again only for the microphone the browser
allows and remembers the camera as off; and, with a fake
`navigator.audioSession` on the host, that the microphone is asked for
under `play-and-record` and that hanging up and leaving while the
devices are asked for give `ambient` back once the tracks have stopped.

Who hears and sees the player: their microphone and camera go only to
the people they chose to call with, by person (`players[i].call.person`,
which a reconnect keeps, while the call's session changes). *Meebellen* in
*Meebellen?* chooses the people the dialog names, those at the table as
it opened (one not in the call yet by seat and name, which becomes their
person once they join); *Aanzetten* or *Uit laten* in *Microfoon en camera* those at
the table then. *Automatisch meebellen* puts the page in the call with
nobody chosen: it hears and sees the others, and they do not hear or see
it. Someone who comes into the call later is not chosen either. While
the microphone or camera is on and someone in the call does not get them,
a line (`role="status"`) says so, at the table under the top bar (the
toasts make room for it) and in the lobby under the call buttons: "Ellen
belt mee en hoort en ziet jou nog niet." with *Niet nu* and *Bel ook met
Ellen*; for several "Ellen en Kees bellen mee en horen en zien jou nog
niet." with *Bel ook met hen*; after *Automatisch meebellen*, with nobody
chosen yet, "Je belt mee. De anderen horen en zien jou nog niet." with
*Laat je horen en zien*, which chooses everyone at the table then. The
tap puts the tracks on the connections that are already there (no new
offer); *Niet nu* puts the line away for those named, and it comes back
for the next newcomer. What was chosen holds for the room, across hanging
up and reconnects, and goes when the page leaves the room. A server that
names no persons gets the tracks to everyone, as before the rule.

Picture and sound per person: the player sheet of someone in the call
with the player has *Beeld van Kees* and *Geluid van Kees* (both on).
Off, this device shows the face in place of Kees's video, or plays Kees's
audio muted; the stream still comes, and Kees is not told. It holds for
the room, in memory.

### The player sheet

A tap on a person's name opens their sheet (`safety.js`, imported at the
first tap, for every game): a seat at the table (each game's table makes
the face and the name of a seat a button, "Kees, opties" for screen
readers, through `panels.seatTap`), a seat in the lobby, another's name
on a chat line, and a row of *Spelers aan tafel*. A bottom sheet on a
phone, as the other sheets; Escape and back close it, the focus stays
inside, and with large text its body scrolls with the answers at its foot
in view. With Twee tikken, a tap on a seat while a card is lifted puts
the card down, as a tap beside the hand does, and opens no sheet
(`game.table.lifted`).

- A person: face, name and what they are ("Belt mee", "Verbinding weg",
  "Vertrokken", "Geblokkeerd", else "Aan tafel"). In the call with the
  player also *Beeld van Kees* and *Geluid van Kees* ([Calling](#calling)),
  "Alleen op dit toestel, zolang je aan deze tafel zit. Kees merkt er
  niets van."; then what *Blokkeren* does, and *Blokkeren* (*Opheffen*
  for someone blocked) and *Melden…*.
- A chat line opens the sheet of its writer: where they sit now when
  someone else sits at the line's seat, or nobody, or an AI player, and
  one other person of that name (not oneself) sits at another seat
  (they moved in the lobby). Someone who wrote in the chat and is at no
  seat now, or whose seat shows them gone, or whose name two others
  share: name, "Niet meer aan tafel" and *Melden…* alone. An
  AI player no longer at its seat opens nothing; a person's line never
  opens the sheet of the AI player who holds the seat now.
- From a line, *Blokkeren* and *Melden* send the line's `seat` and `ts`
  with the name, by which the server finds the line's writer
  ([protocol.md, "Client → server"](protocol.md#client--server));
  otherwise `seat` and the name, which the server refuses when someone
  else sits there by then. At the tap of *Blokkeren* or *Melden…* the
  page checks that the seat still holds that person; if not, the sheet
  closes with the toast "Die speler zit daar niet meer.".
- An AI player: "AI-speler" and *Chat van AI-spelers* ([Chat](#chat)).
- Oneself (a row of *Spelers aan tafel*): "Jij", and in the call the
  switches *Microfoon* and *Camera*.

*Spelers aan tafel* is in the ⋯ menu above *Instellingen*, and where
there is no ⋯ menu a button in the chat's head ([Chat](#chat)), at a table
with another person (one who left counts): a row for everyone at the
table, oneself first, with face, name and what they are; a tap opens the
sheet. At its foot, *Tafelregels lezen*, the site's rules page
([The rules sheet](#the-rules-sheet)). (*Spelers* alone is the option of
the number of players.)

*Melden…* opens "Kees melden": one radio group, *Grof of beledigend*
(`grof`), *Seksueel of naakt* (`seksueel`), *Bedreigend of pesten*
(`bedreigend`) and *Iets anders* (`anders`); a text field "Wat gebeurde
er? (niet verplicht)" of at most 300 characters; "Kees wordt ook
geblokkeerd."; and *Melden*, which waits for a reason. It sends `report`
with the seat and the name shown (and a line's `ts`), and hides Kees at
once as *Blokkeren* does, until the server answers (the server blocks
with the report). The server's `reported` gives the toast "De melding is
ontvangen." with "Je ziet en hoort Kees niet meer."; a refusal
(`ongeldig`, `limiet`) shows Kees again, with the server's message as
the error toast.

### Blocking

*Blokkeren* sends `block` (`seat`, `name`, `on: true`, and a line's
`ts`) and acts at once, without a question and before the server
answers: Kees's lines leave the chat list, the bubble at Kees's seat
ends, and Kees's picture and sound are off on this device. The server
leaves out of what it sends the lines of a person blocked, and answers
the blocker with the state and then a `chatlog`, its chat log as the
blocker gets it now ([server.md, "Blocking"](server.md#blocking)), which
replaces the lines shown: the chat on the page is the server's, also for
a person who moved seats or came back under another name. Until that
answer the page hides the lines of Kees's seat and name, those of the
line tapped and of the seat Kees holds now (`panels.blocking`, the
blocks and reports waiting in `panels.pending`), so a line that arrives
before the server drops Kees hides too; once the answer shows, the
hiding ends, the toast says "Kees is geblokkeerd." with "Opheffen kan
via de naam.", and Kees's picture and sound go back to what this device
chose for Kees (the call's person, `players[i].call.person`), as the
server has Kees out of the call from then on: after *Opheffen* Kees is
seen and heard as before. A refusal (`ongeldig`, `limiet`, with `for`
naming the block or report) ends the hiding at once and shows the
server's message instead; a block sent over a connection that dropped
is let go without a toast, as the state and the chat log of the rejoin
say whether it holds. While the state has
`blocked: true` for a seat, its seat, the score bar and the lobby show
*Geblokkeerd* in place of the name, with a grey ring; the cards and
moves show as ever. *Opheffen* sends `on: false`; the server's chat log
brings the lines back, and the toast says "Kees is niet meer
geblokkeerd.". After a reconnect or a reload the server's chat log
leaves the blocked person's lines out as well.

`app-checks.mjs --only safety` checks it with two pages at one table:
the rules sheet before the host's first table, and not at the next; the
sheet from a lobby seat and a table seat; a page in the call by
*Automatisch meebellen* whose line comes when the other joins later, and
whose microphone goes to them only after the tap, while the other's, who
named it, comes at once; *Beeld van …* and *Geluid van …*; *Spelers aan
tafel* on a narrow screen and beside the column's tabs; *Blokkeren* (the other's line and bubble gone
at once, before the server's answer, then *Geblokkeerd* on the seat, and
their next line never comes); the report sheet; *Opheffen*, the name
and the line back; and a person who moves seats in the lobby, blocked
from an earlier line: their sheet where they sit now, the line gone at
once and still gone in the server's chat log, then *Opheffen*; and a
report the server refuses (`limiet`), after which the line shows again
with the server's message.

### The side column

From 1200 px wide, in a room (lobby and table), the chat is a column of
340 px beside the table instead of a drawer; the hand summary and game
over stop at its edge, so it stays in use (`--side-w` in `app.css` is the
width of both). The column has two tabs at its top (`role="tablist"`, the
arrow keys change tab): *Chat*, and *Handleiding*, the game's manual in the
chat's place, with its own section tabs and scrolling pane, as a reference
beside the cards. The second tab has the game's word for its manual
(`game.home.help.tab`; toepen: *Spelregels*).

Beside the tabs are two buttons for the column's size. *Groter maken*
makes it large, `clamp(480px, 40vw, 760px)` wide instead of 340 px, for
more room to read; the table keeps the rest, and the button is then
*Kleiner maken*, back to 340 px. *Sluiten* closes the column: the table
has the whole width, the hand summary and game over too, and the top
bar's chat button shows again as on a narrower screen. The chat button
or the help button brings the column back, 340 px wide, at that tab. The
size stays on the device (`kj.sideSize`: nothing, `large` or `closed`;
the body has class `side-large` or `side-closed`). A chat drawer left
open on a narrower screen is shut once the screen is wide, so closing
the column never brings it out.

A game opens its manual with `panels.openManual({ id, title, cls, body })`
wherever it opened a modal for it. With a column that puts `body` in it and
selects the tab, without a modal or a backdrop: the table stays in use,
keys included. Without one (a narrower window, the home screen) it is
`openModal` with the same arguments. So the help button, the menu and a
lesson's link to a section all end in the column on a wide screen, the last
at its section. The tab itself, with nothing in the column yet, asks the
game: `game.home.help.open(true)`, `true` for quiet: no click sound, as
the tab made its own, and the game passes it on as `openManual`'s second
argument. A quiet manual comes for the column, not at a tap: it takes the
column's pane without choosing its tab (the tab that asked is chosen
already; a game that writes its docked manual again leaves the chat up),
and where the column is gone meanwhile (the room was left, or the window
narrowed, while the manual's module loaded) it opens nothing.

The tab chosen stays on the device (`kj.side`) and comes back when a room
next shows on a wide screen: the manual is then asked from the game, once
per room, so a manual module that is loaded when first needed is loaded
then, not with the page. While *Handleiding* shows, the chat is not in
sight: what people write counts on the unread badge, which sits on the tab
*Chat* and clears when that tab shows. While the column is closed the
manual is not asked from the game by itself, only when the column comes
back, and the unread badge counts on the top bar's chat button.

When the window gets narrower than 1200 px the column goes, and the manual
with it: the chat is the drawer again and the manual a modal, from the
help button. Wider again, the tab chosen last comes back (a manual open
as a modal stays one unless that tab was the manual's). A manual in the column belongs to
its room: another room asks for its own. A game whose manual depends on
the table writes it again when that changes (toepen's follows the lobby's
options).

`app-checks.mjs --only side` goes through this on klaverjas's site.

### Help

The game's help (klaverjas's handleiding, toepen's rules sheet): a modal,
or on a wide screen in a room the side column's second tab (above); plus
`title` tooltips and small ⓘ explanations on UI elements.

### Responsive layout

Phones portrait (360×640 up, and an iPhone SE in Safari:
375×548) and landscape (≥ 640×360), tablets and desktop; touch targets
≥ 44 px; no horizontal scroll.
