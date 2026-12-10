# The apps

A game can be an app as well as a site: klaverjas is the app
**Klaverjannie** and toepen the app **Toepjannie**, for Android and iOS.
The app is the game itself, not a window on the website. Its screens are
the site's own files inside the app, and its game is the game's server
built for WebAssembly, running on the device. A game against bots plays
without a connection; a table with other people plays on the game's
server, shared with the website.

| Part | Where it runs |
|---|---|
| The screens: `platform/web` and the game's `web/` | Inside the app ([The bundle](#the-bundle)). Nothing is loaded from the web when it starts. |
| A game against bots that starts at once: Snel spelen, Oefenen, a lesson, *Spelen tegen de AI* in *Nieuw spel* | On the device: the game's server, in a worker or natively ([The engine](#the-engine), [The native engine](#the-native-engine)) |
| A table with other people: *Met vrienden spelen* in *Nieuw spel*, *Meedoen*, an invite link | On the game's server, over the websocket ([The page in the app](#the-page-in-the-app)) |

The app needs Android's WebView 111 or later (the shell checks it) or
iOS 16 or later (WebAssembly under the app's CSP, `'wasm-unsafe-eval'`).

A game has an app when its `<game>.mk` sets `APP_NAME`, its
name under the icon and in the stores, `APP_VERSION`, the version people
see, and `APP_BUILD`, the build number each upload to a store raises by
one; `APP_ENGINE = native` gives its Android app the native engine
([The native engine](#the-native-engine)), and `APP_FREE = yes` makes the
app free on every store ([A free app](#a-free-app)). The app's ID on both
platforms, permanent after the first upload to a store, is the
deployment's: `APP_ID_<game>` in `local.mk`
([docs/deployment.md](deployment.md#the-apps-ids)). The shells take
everything else of the game from its folder: the icon and colours from its
`web/`, the screens and engine from its bundle.

## The engine

The engine is the game's server binary, `cmd/<game>` (or
`<folder>/cmd/<game>`), built with `GOOS=js GOARCH=wasm`: the same rooms,
bots, lessons, hints and Spelanalyse as on the server, from the same code.
Built for js/wasm, `serve.Main` serves no HTTP. It makes the server and
offers its connections to JavaScript as `globalThis.engine`, `{version,
connect(recv, closed)}`. `connect` opens a connection like a websocket's,
`server.Server.Connect` (`platform/server/local.go`): the client
reads and writes the protocol as over a websocket, and pings are answered
at once. Each such connection counts as an address of its own, so the
limits per address, made for a public server, do not add up on one
device. The engine keeps no game log; it logs warnings to the console.
So a game on the engine offers no feedback (klaverjas:
[games/klaverjas/README.md, "Feedback geven"](../games/klaverjas/README.md#feedback-geven)).

The engine runs in a worker. The page fetches Go's `wasm_exec.js`, the
worker's script (`platform/app/web/engine-worker.js`) and the engine, and
starts the worker from a blob of the two scripts, handing it the engine's
bytes: the worker loads nothing itself, which a shell's custom scheme
(iOS) need not support. The page opens connections to it with messages
`{op, id, data}` (`open`, `send`, `close`); it answers `open` (with
whether it opened), `msg` and `close`. Everything the engine computes runs
there, so the page never waits for it. A worker that fails, or an engine
that stops, ends every connection on it; the next game starts a new one,
unless no game ever opened on the failed one: then the device cannot run
the engine, and the page stops trying, goes home and says "Spelen tegen de
AI lukt niet op dit toestel."
`KJ_APP.fast` runs the engine at the test pace (`-fast`).

Measured on the development machine in November 2026, the engine is about 2.7 times slower
than the server natively: sterk takes 30 ms for the first lead of a hand.
The file is 9.4 MB, 2.6 MB compressed in the app's package.

## The native engine

A game whose searches take too long as WebAssembly, 2.5 to 3 times
native on a single thread, sets `APP_ENGINE = native` in its `<game>.mk`.
Its Android app then runs the game's server built for the phone, on all
its cores. `scripts/app-bundle` builds it beside the WebAssembly engine,
as `build/engine/<game>/<abi>/libengine.so`: a static Linux program for
`arm64-v8a` (phones) and `x86_64` (emulators, Chromebooks), which
Android's kernel runs as it is, without Android's own loader or libraries
(Go builds a complete Android program only with cgo and the NDK). The
Android build packs them as the app's native libraries, which the
installer unpacks with the app's code, the one place from which an app
may run a program, and leaves the
WebAssembly engine out of the package. There is no 32-bit ARM engine: a
phone whose Android is 32-bit cannot install the app.

- **The process.** With `-engine` the server serves no HTTP and keeps no
  game log: it reads the worker's messages ([The engine](#the-engine))
  from its input and writes its own to its output, one JSON object a line
  (`serve.RunEngine`). Its warnings go to its error output, which the
  shell writes to Android's log. It ends with its input, so it never
  outlives the app.
- **The shell** (`Engine.java`) answers `hello` with `engine` when the app
  has one, and the page sends the engine's messages to the shell as
  `{op: 'engine', m}` instead of to a worker, and gets the engine's back
  the same way. `boot` starts the process anew, as a new page starts a
  new worker, so a game on the engine still ends with its page; `end`
  stops it; a process that could not start or has ended is `stopped`.
- **In the background** Android freezes the app, the process with it.
  Android 12 and later may end a program of an app that uses much CPU in
  the background; the page then finds its game gone, as after the app was
  closed.
- **iOS** runs no program beside the app: there the engine stays
  WebAssembly until the server is built into the app as a library, which
  needs a Mac.

## The page in the app

The bundle's `app-config.js`, loaded before the page's module, sets
`globalThis.KJ_APP`: `server`, the origin of the game's server, and the
bundle's `version`; values set before it (`fast`, for the browser checks)
stay. With it, `main.js` imports `mobile.js`; the website never loads it
(`KJ_APP` is not set there), so the site's request budget holds
([docs/frontend.md, "Request budget"](frontend.md#request-budget)).

- **Which game plays where.** A game created to start at once
  (`create` with `start`) has only bots: it plays on the engine. Every
  other `create` and every `join` goes to the server. *Nieuw spel* in an
  app offers both: *Spelen tegen de AI* plays its options on the engine,
  offline too, and *Met vrienden spelen* makes a table on the server (the
  website's *Maak spel*). The connection
  moves between the two (`net.use`); a room on the other one is left
  behind. The page remembers the code of its game on the engine
  (`kj.engine`, until it leaves it or the engine has it no more), so a
  reload sends that code to the engine and never to the server, where the
  same four letters may be a stranger's table. For the same reason a
  room on the engine has no code to pass on: its lobby (*Spelers of
  regels wijzigen* after a match) shows no code card.
- **A game on the engine ends with the app.** A reload (the app was
  closed, or its webview restarted) starts a new engine, which answers
  the old code with `onbekend`: the page goes home and says "Dit spel is
  gestopt omdat de app was afgesloten."
- **No connection before it is needed.** The website connects when the
  page loads; the app connects to the server only for the first message
  to it, so a game against bots never contacts the server.
- **Offline**, the home screen stays free for a game against the AI. A
  table on the server is neither opened nor made without a network (a
  room's address the shell reopens at start goes home, with "Geen
  internet: tafel ABCD is niet geopend."; *Met vrienden spelen* says "Geen
  internet: met vrienden spelen kan nu niet."), and a join the server
  leaves unanswered for 12 s goes home and stops connecting until the
  next message.
- **Versions.** The engine and the server each have a version. The page
  reloads only when the one it is talking to changes
  ([docs/frontend.md, "Connection"](frontend.md#connection)). A reload
  brings no new page in an app, so the app names its build to the server
  (`KJ_APP.build`, `/ws?app=7`), which turns away a build older than it
  still speaks with: "Werk de app bij om met anderen te spelen.", and the
  page goes home, where the games on the engine still play
  ([server.md, "Apps and versions"](server.md#apps-and-versions)).
- **Invite links** are the server's address with the code
  (`KJ_APP.server`/`ABCD`): the website opens them for someone without
  the app.
- **No support button**: the bundle leaves `SUPPORT_URL` out. An app takes
  no payment outside its store.
- **Privacy** and **Tafelregels**, under the home screen's footer: the
  site's privacy page (`KJ_APP.privacy`) and rules of the table, in the
  browser ([The site's pages](#the-sites-pages)).

## Chat in the app

In every app nobody types: the chat is *Reacties*, the log and the game's
reactions (`chatQuick`; klaverjas: 👍 😂 😱 😭 "Mooi!" "Nat!" "Goed
gespeeld!"; toepen: [games/toepen/README.md, "The
site"](../games/toepen/README.md#the-site)), in rows that wrap, and no
field to type in. Of the lines of people the page shows only those whose
text is one of the reactions, in the log and as a speech bubble; the
table's lines, the AI players' (as Instellingen has them) and a lesson's
coach show as on the website (`chatShown` in `panels.js`). A typed line
of someone on the website still comes from the server, and the page
drops it. Apple asks an app in which players write to each other to
filter what they write, to let a player report and block another and to
answer reports in time (App Review Guideline 1.2): with fixed reactions
nothing typed reaches the app, and a tap on a name blocks or reports a
person in the app as on the website
([frontend.md, "The player sheet"](frontend.md#the-player-sheet)).

The page knows it is an app by `KJ_APP` (`app.typing` in `util.js` is
false). It names its build in the websocket's address (`/ws?app=7`), and
the server marks the seat of that connection `players[i].app`
([protocol.md, "The shared state"](protocol.md#the-shared-state)), by
which the website tells, over its chat's field, who reads no typed lines
([frontend.md, "Chat"](frontend.md#chat)).

Calls are in every app as on the website, with the microphone and camera
the shell lets the page use; the first *Meebellen?* in an app has the
camera off ([frontend.md, "Calling"](frontend.md#calling)).

## The site's pages

A game may have two plain pages in its `web/`, beside the game:
`privacy.html`, what is kept of whom and for how long, and `support.html`,
where to ask a question or report a fault. The stores want both addresses
in an app's listing, and Apple a link to the privacy page in the app
itself. Klaverjas and toepen have them, and name the support page in
their `index.html`, `<meta name="help" content="/support.html">`, which
the page links when a ban turns its player away
([frontend.md, "Connection"](frontend.md#connection)).

Every site has a third, `tafelregels.html`, the rules of the table: what
does not belong at a table, what happens to who does it, how to block or
report someone, what a report passes on and how long it is kept, and that
a call goes directly between the devices. It is one template for every
game, `platform/web/tafelregels.html`, with the game's name filled in.

- **Filled in by the web image** (the `Containerfile`): the site's host
  name, the game's title, and `CONTACT`, the deployment's address for
  questions (`APP_CONTACT` in `local.mk`,
  [deployment.md](deployment.md#the-apps-server-and-contact)). Without one,
  each line that names it is left out: the support page still points to
  the public repository's issues. A server from source serves them as
  they are.
- **Their style** is `platform/web/css/page.css`: text in a column, in
  the device's light or dark scheme, nothing of the game's.
- **Linked** under the home screen's footer, *Privacy*: on the website
  from `<meta name="privacy">` in the game's `index.html`; in the app the
  site's own address, `KJ_APP.privacy` (`APP_PRIVACY`, by default
  `https://` and the game's `SITE` and `/privacy.html`). *Tafelregels*
  beside it, in the rules sheet and under *Spelers aan tafel* is the
  site's `tafelregels.html`, in an app the site's own, in the browser
  ([frontend.md, "The rules sheet"](frontend.md#the-rules-sheet)). The
  bundle leaves the three pages out.

## The free tier

An app from Google Play or the App Store is free with limits, or unlimited
with the subscription *Onbeperkt spelen* (€1 a month, the first month
free for a new subscriber); the F-Droid build, a free app
([A free app](#a-free-app)) and the website have no limits. Without the
subscription a player plays one game a day of any kind (the device's
clock): a match against the AI or with people, an Oefenen match or a
lesson. AI-sterkte Sterk,
*Analyse van de AI* (the robot at the table and in the replay) and the
choices a game locks (`freeLocks` of the game module: klaverjas's matches
of more than 8 potjes, a game of the overlay's its own) need the
subscription; the Spelanalyse after a match and Terugkijken stay. The
texts that name what is played free each day are the game's own where its
words differ (`freeTexts`; both in
[docs/frontend.md](frontend.md#the-game-module)).

- **Counting** (`plan.js`, kept in `kj.free`): a game counts when it starts,
  seen to begin (from the lobby or the end of the last one) or found
  running in a room other than the last one counted, so a rejoin counts
  nothing. A new game against bots (`create` with `start`) and a new match
  (`start`, `rematch`) wait for today's game to be unplayed; else the
  sheet *Onbeperkt spelen* opens and says so, and a refused start frees
  its button. A match someone else begins at the table of today's game (a
  host's next one) the page leaves, and the sheet says why. Clearing the app's data resets the count, and a shell that
  does not answer at the start leaves that page load without limits; the
  website has no limits anyway.
- **Tables with other people** (`create` without `start`, a table joined
  by its code or an invite) are made or joined while today's game is
  left, and the table it was played at is joined again (`app.online`);
  else the sheet opens and says so, before a question for a name. Their
  match counts as today's game when it starts, as any. A room's address
  reopened at the start and refused leaves the home screen at `/`. Before
  the store's first answer of the page load a refusal asks it again, and
  the sheet follows the answer, so a subscriber on a new phone is let in.
- **Locked choices** show a lock: Sterk and the game's locked values in
  the options, *Analyse van de AI* in Instellingen. A new game plays a
  remembered or default locked value as allowed (Sterk as Normaal, the
  game's own as its rule's fallback: klaverjas's 16 potjes as 8). A tap
  on a lock opens the sheet with its reason; once bought there, the lock
  goes from the options on screen, and the choice tapped is chosen.
  Instellingen opens with a line saying whether today's game is left, or
  that the player has the subscription, and opens the sheet, as does
  *Onbeperkt spelen* on the home screen, where the website has *Support
  deze app*.
- **The sheet** names the price the store gives and, while the store offers
  this player a free trial, its length; it buys, restores a purchase and
  says how the subscription renews and is cancelled; it links to the
  privacy policy (`APP_PRIVACY`) and, in the App Store, to Apple's
  standard terms of use, which Apple wants for a subscription; with
  `APP_CONTACT` set, it names the address for questions.
- **The stores.** The page asks the shell (`plan`, `buy`, `restore`, each
  answered `{full, price, trial}`); the shell asks its store for the product
  `<APP_ID>.onbeperkt`, a subscription of one month. Google Play: Play
  Billing in the `play` flavor (`Store.java`, the `fdroid` flavor has a
  `Store` that is never asked); the App Store: StoreKit 2 (`Store.swift`).
  The store signs its purchases and the app asks it at every start, and
  shows the plan it last gave until the store answers (`kj.plan`); a
  store that cannot be asked (Google Play updating, no network) gives no
  answer, so the last plan stays. No server of ours sees a purchase.
- **The free month** is set up in each store, not in the app: in the Play
  Console an offer on the subscription's base plan with a free phase of
  one month, for new customers; in App Store Connect an introductory
  offer, free, one month. Each store offers it only to an account that
  never had it, and the shell passes its length on as `trial` (ISO 8601,
  `P1M`), empty when there is none; a purchase takes it.
- **Testing without paying.** A debug build of the `play` flavor has no
  Google Play to ask: it plays with a test store, in which buying is a tap
  and nothing is paid (`hello` answers `test`); it offers the free month
  until the first purchase. An iOS build run from Xcode buys from Xcode's
  local test store (`Store.storekit`, made by `scripts/app-ios`, with the
  free month), with a free Apple ID; TestFlight uses Apple's sandbox,
  which needs the Developer Program.

## A free app

A game whose `<game>.mk` says `APP_FREE = yes` has an app that is free on
every store: no subscription, no limits and no locks, and tables with
other people for everyone, as on the website. Toepen's Toepjannie is one.

- **The page.** The bundle's `app-config.js` sets `KJ_APP.free`, and
  `mobile.js` then loads no free tier, whatever store the shell names: no
  sheet *Onbeperkt spelen*, no line about it in Instellingen and no button
  for it on the home screen.
- **Android.** The `play` flavor takes the `fdroid` flavor's `Store` and
  leaves out Play Billing: the Google Play build has no store's code and
  asks for no billing permission. The two flavors differ only in their
  name, which `hello` reports.
- **iOS.** The shell keeps its StoreKit code, which the page never asks,
  and `scripts/app-ios` still writes Xcode's local test store; the app has
  no subscription in App Store Connect.

## Tables from the app

A table with other people is on the game's server, which every app talks
to over `wss://` like the website. Besides its own host and `-origin`,
every server allows the apps' origins (`serve.AppOrigins`):
`appassets.androidplatform.net`, Android's asset loader, and the game's
name, the host of the iOS shell's scheme (`jannie://klaverjas`). The
origin check guards a browser's cookies against other sites; the protocol
uses none, and a native app could open a websocket without any origin, so
allowing these adds nothing. A service of the site besides the table gets
the same origins (`serve.Site.Extras`): toepen's score sheets
([games/toepen/README.md, "The app"](../games/toepen/README.md#the-app)).

## The bundle

`scripts/app-bundle GAME [OUT]` (`make app-bundle GAME=…`) puts into
`build/app/GAME/www`: `platform/web`, the game's `web/`,
`platform/app/web`, the engine as `engine.wasm`, the toolchain's
`wasm_exec.js` and `app-config.js` (`KJ_APP`: the server, the bundle's
version, the build (`APP_BUILD`), the contact and privacy addresses,
and `free` for a free app),
and, for `APP_ENGINE = native`, the native engine into `build/engine/GAME`
(`APP_ENGINE` in the environment overrides the game's, for a check). It
fills in `index.html` as the web image does, with no support link, and
adds the site's CSP as a `meta` tag, the app's files coming from the
device, which sends no headers; besides the site's, it allows the engine's
worker (`worker-src blob:`, and `'wasm-unsafe-eval'` for its WebAssembly)
and the game's server in `connect-src`: an origin, `APP_SERVER` in the
environment (in CI the repository's secret `APP_SERVER_<GAME>`), else
`local.mk`'s `APP_SERVER_<game>`
([docs/deployment.md](deployment.md#the-apps-server-and-contact)), else
`https://` and its `SITE_<game>`; without one it stops. The app's ID goes
to `build/app/GAME/app-id` ([docs/deployment.md](deployment.md#the-apps-ids)).
The script uses Go from the `PATH` when
there is one (a store's build machine), `scripts/go` otherwise.

## Android

`platform/app/android` is one Gradle project for every game's app, the game
chosen with `-Pgame=<game>`. The shell is one activity
(`MainActivity.java`): a WebView whose `WebViewAssetLoader` serves the
bundle from the app's assets at `https://appassets.androidplatform.net/`,
an https origin, so the page is a secure context with workers and
WebAssembly. A room's address (`/ABCD`) is the page too. Links elsewhere
open in the browser.

- **Flavors.** `fdroid` is the full app without any store's code;
  `play` is the one for Google Play, with Play Billing and the free tier
  ([The free tier](#the-free-tier)), or, for a free app, the same as
  `fdroid` ([A free app](#a-free-app)). Both are built from the same source.
- **The bridge.** `KJNative`, a web message listener for the app's origin
  alone, takes `{op}` messages from `mobile.js`: `share` (the WebView has
  no Web Share, so `navigator.share` goes to Android's share sheet; the
  picture of *Deel uitslag* comes along as base64, which the shell writes
  to its cache and shares through a `FileProvider`),
  `awake` (the screen stays on while the page is at a table), `hello`
  (the shell's platform, flavor and version, and whether it has the
  native engine), the store's `plan`, `buy` and `restore` ([The free
  tier](#the-free-tier)) and the native engine's messages, `engine`
  ([The native engine](#the-native-engine)). A question carries an id,
  which its answer carries back.
- **Bars and keyboard.** The window is edge to edge (Android 15 and later);
  the system bars, the display cutout and the keyboard are padding of the
  frame around the WebView (padding on a WebView does not move its page),
  showing the window's background, the game's `background_color`.
- **The page's address is kept.** When the page starts anew (Android ended
  the app in the background, the page's process ended, a setting changed),
  the shell opens the address it last had: at a table the page rejoins
  with its seat token, and a game on the engine says it is gone. A page
  whose process ends again within 10 s ends the app instead.
- **Calls.** The page asks for the microphone and the camera only after a
  tap (*Meebellen*, the camera's switch;
  [docs/frontend.md, "Calling"](frontend.md#calling)). The shell grants
  the request (`onPermissionRequest` of its `WebChromeClient`) to the app's
  own origin alone, for those two alone, once the app has their
  permissions, `RECORD_AUDIO` and `CAMERA` (with `MODIFY_AUDIO_SETTINGS`
  for the call's sound). A permission it lacks, Android asks the person
  for then, one question at a time (a request meanwhile is refused);
  refused, the page's request is refused too, and Android asks again at
  the page's next request until it stops asking after a second refusal
  (then only the app's settings give it). A request for both while a
  permission is missing is refused at once: the page then asks for each
  on its own, so the person may allow the microphone and not the camera,
  which one request for both cannot give. A phone without a camera or
  microphone still gets the app: neither is a required feature.
- **Back** closes what the page has open (its sheets are history entries)
  and else sends the app to the background, as Home does, so a game goes
  on.
- **A WebView older than 111** (by its user agent) gets a message to update
  Android System WebView instead of the page.
- **Builds.** `scripts/gradle` runs Gradle with the JDK and the Android SDK
  of the project's `Containerfile` in podman, as `scripts/go` does Go:
  `scripts/app-bundle klaverjas`, then `scripts/gradle -Pgame=klaverjas
  assembleFdroidDebug`. A release build is shrunk by R8. A debug build
  allows plain `ws://` to the development machine as the emulator sees it
  (`10.0.2.2`), for the checks against a server from source; a release
  build allows no cleartext at all, and refuses a bundle whose server is
  not https.
- **CI.** `.github/workflows/android.yml` on the public mirror builds both
  flavors of every game with an app when the shell, the site or a game's
  settings change, by hand, and on a release tag `<game>-app-v<version>`.

## F-Droid

F-Droid builds the `fdroid` flavor itself, from the source at a release
tag: the game's recipe (`<folder>/app/fdroid.yml`, klaverjas's and
toepen's, which goes into F-Droid's `fdroiddata`) installs Go from go.dev,
checked by its checksum, runs `scripts/app-bundle`, then Gradle. F-Droid
allows Go and Gradle's Maven repositories in a build. The app has no
tracking, no ads and no proprietary library. Tables with other people need
the game's server, which is free software but run by the developer:
F-Droid may mark that as *Tethered Network Services*, which it does not
when the app lets its user choose another server; the app has no such
setting yet. F-Droid signs the app with its own key.

## iOS

`platform/app/ios` is one project for every game's app, written as
`project.yml` for XcodeGen. `scripts/app-ios GAME`, on a Mac, makes the
bundle and the game's asset catalog (its icon, `<folder>/app/icon-1024.png`,
opaque as the App Store wants it, and its `background_color` for the launch
screen) in `build/app/GAME/ios`, and `platform/app/ios/Shell.xcodeproj`
for that game, with its settings in the Info.plist. The project lies next
to its spec so that XcodeGen and Xcode resolve its paths alike; git
ignores it. The development machine cannot build iOS: the builds run
on GitHub's macOS runners, on the image with Xcode 27 (`xcode-27`): from
April 2027 App Store Connect takes only builds made with the iOS 27 SDK.
The owner's iPhone and iPad test them.

- **The shell** (`Shell/`, SwiftUI with one scene) is a `WKWebView` whose
  scheme handler serves the bundle as `jannie://<game>/`; a room's address
  (`/ABCD`) is the page too. Links elsewhere open in Safari. The page
  reaches under the notch and the home indicator and keeps clear of them
  with its CSS (`viewport-fit=cover`), as on an iPhone's home screen. When
  iOS ends the page's process, the shell loads its address again, as a
  reload, and when iOS ended the app in the background, it opens the
  page's last address, as on Android; a page whose process ends again
  within 10 s gets a message to close and open the app instead (an iOS app
  does not quit itself).
- **Calls.** The page asks for the microphone and the camera only after a
  tap, as on Android. The shell's `WKUIDelegate`
  (`requestMediaCapturePermissionFor`) grants it to the app's own page
  (`jannie://<game>`, its main frame) and refuses anything else, so WebKit
  asks no question of its own: iOS asks the person once for the app, for
  the microphone and for the camera each the first time the page wants
  it, with the purposes in the Info.plist ("Zodat de anderen aan tafel je
  horen als je meebelt.", "Zodat de anderen aan tafel je zien als je je
  camera aanzet."). Refused there, or later in Settings, the page's
  request fails and the call goes on without it. The page under the
  app's scheme is a secure context, as `getUserMedia` needs; the probe
  checks it.
- **iOS 16.0 to 16.3** lack two CSS features the site uses (`color-mix`,
  `@property`): some colours and transitions look plainer there.
- **The bridge** is the message handler `kj`: the same `share`, `awake`,
  `hello`, `plan`, `buy` and `restore` as on Android, its answers the
  promise of `postMessage`. Its `share` takes text and a link, no picture:
  where the WebView has no Web Share of its own, *Deel uitslag* shares
  the invitation and the address without the picture.
- **The probe** (`UITests/`) runs on a simulator: the page comes up from the
  bundle, and Snel spelen deals a hand, which takes the engine in its
  worker; and the page is a secure context with `getUserMedia`, which the
  shell, launched with the probe's argument (`-probeMedia`), shows on top
  of the page.
- **CI.** `.github/workflows/ios.yml` on the public mirror makes the
  project, builds it and runs the probe on a simulator, and archives it
  unsigned for a device, when the shell, the site, the engine or a game's
  settings change, by hand, and on a release tag. Errors become the run's
  annotations, readable without signing in.
- **TestFlight.** A run by hand that names the game, or a release tag
  `<game>-app-v*` once the mirror carries it, also sends that game's
  build to App Store Connect, where TestFlight offers it once Apple has
  processed it. The archive is built unsigned, as above: signing it with
  the key would have Apple issue a new development certificate on every
  run. An ad hoc signature gives the app its entitlements (its
  `application-identifier` and team), and the export signs it with the
  team's cloud-managed distribution certificate and uploads it. The
  mirror's secrets hold the App Store Connect API key, a team key with the
  Admin role, which cloud signing needs: `APP_STORE_CONNECT_API` (the
  `.p8` file's text), `ASC_KEY_ID`, `ASC_ISSUER_ID` and `APPLE_TEAM_ID`.
  The game's app ID ([docs/deployment.md](deployment.md#the-apps-ids)) is
  registered as an App ID and has its app in App
  Store Connect, and its `APP_BUILD` is raised for each upload: App Store
  Connect refuses a build number it has.
- **The privacy manifest**, `Shell/PrivacyInfo.xcprivacy`, which App
  Store Connect asks of every app: no tracking, and the reason for the
  one API Apple asks one for, `UserDefaults`, where the shell keeps the
  page's last address. What the app collects is answered in App Store
  Connect, not here.

## Checks

- `TestLocalConn` (`platform/server`): a connection in the same process
  speaks the protocol and ends cleanly from either side.
- `TestRunEngine` (`platform/serve`): the native engine's messages over a
  pipe.
- `make e2e`, for a game with an app: after the games against its server,
  `test/e2e/engine.mjs` plays the same suite against its engine in Node,
  through the page's own `EngineSocket`; for a game with the native engine,
  on a Linux x86_64 machine, against its x86_64 program run over its input
  and output as the shell runs it (`--native`).
- `TestAppOrigins` (`platform/serve`): the apps' origins a server allows.
- The iOS probe on a simulator, in CI ([iOS](#ios)).
- `test/ui/app-android.mjs`: the debug build of the `fdroid` flavor in an
  Android emulator (`scripts/android-emulator`: API 36 with Google's
  WebView and the system bars, a silent microphone and the emulator's
  front camera), over the WebView's DevTools, with
  screenshots. The page has `KJ_APP` and the bridge and stays clear of the
  bars; in flight mode Snel spelen plays a whole match, and *Deel
  uitslag* opens the share sheet with the picture (with a bundle made
  with `APP_ENGINE=native`, on the native engine, whose process it
  checks); Back closes a
  sheet; with the network back, *Nieuw spel* makes a table on the server
  that a guest on the website joins; after Home and the end of the app's
  process, the app comes back at that table.
- `test/ui/app-mobile.mjs`: the bundle in Chromium with `KJ_APP` set as a
  shell sets it. Snel spelen plays a match with no connection to the
  server and its lobby shows no code, Oefenen and a lesson start on the
  engine, a reload comes home with the toast above, and *Nieuw spel*
  makes a table on the server that a guest on the website joins. With the
  test store, the free tier: one game a day, of any kind, the locks
  (Sterk, *Analyse van de AI*, more than 8 potjes) each with its reason, a
  table with friends and a code after today's game, the free month,
  buying from a lock and stopping. Offline, a table on the server is
  neither opened nor made, and an engine that cannot run goes home saying
  so.
- `test/ui/toepen-app.mjs` and `test/ui/toepen-android.mjs`: Toepjannie,
  in Chromium as `app-mobile.mjs` does and in the emulator (the `play`
  flavor's debug build). The app is free although a store is named, a
  round plays on the engine without the server, and *Score bijhouden* and
  *Met vrienden spelen* reach the server: in the emulator, both of its
  websockets let the app's origin in. In the emulator, the page's
  `getUserMedia` brings up Android's question: refused, it fails and the
  page runs on; asked again and allowed, the page has the microphone; a
  request for both is refused at once while the camera's permission is
  missing, and the camera on its own is asked for and then given. In
  Chromium the app's first table with others asks for the rules of the
  table, its chat has the reactions and no field, and a typed line of a
  guest on the website does not show while a reaction does; with a build
  the server no longer speaks with, *Met vrienden spelen* goes home saying
  so, and Snel spelen still plays.
- `test/ui/app-icons.test.mjs`: a game with an app has its App Store icon,
  1024 px without an alpha channel.
