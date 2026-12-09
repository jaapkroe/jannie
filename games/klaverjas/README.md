# Klaverjas

The site **klaverjas.kroes.dev**: klaverjas for two to four players, with
friends and bots, with lessons by Juf Jannie, the Spelanalyse after a match
and the reasoning of the AI for a player alone with bots. It is played at
the table of
[docs/server.md](../../docs/server.md), with the protocol of
[docs/protocol.md](../../docs/protocol.md), from the shell of
[docs/frontend.md](../../docs/frontend.md); this file has what is klaverjas's
own: its rules, options, Go APIs, bots, signals, protocol messages and
screens. Its packages are `games/klaverjas/game` (the rules),
`games/klaverjas/bot` (the bots) and `games/klaverjas/klaverjasserver`
(the game at the table, on the Game API of
[docs/server.md, "The Game API"](../../docs/server.md#the-game-api)), and its
site `games/klaverjas/web`.

## Rules as implemented

Source: <https://nl.wikipedia.org/wiki/Klaverjassen>. Four players, two pairs;
partners sit opposite. 32 cards (7–A in four suits), 8 cards each, dealt 3-2-3.
Tables of three and two players follow the same rules with the changes in
"Three players" and "Two players" at the end of this section.

### Cards

| Code | Suit | Dutch | Symbol |
|---|---|---|---|
| `C` | clubs | klaveren | ♣ |
| `D` | diamonds | ruiten | ♦ |
| `H` | hearts | harten | ♥ |
| `S` | spades | schoppen | ♠ |

Rank codes `7 8 9 T J Q K A`; Dutch names 7, 8, 9, 10, boer (B), vrouw (V),
heer (H), aas (A). A card code is rank then suit: `JH` = harten boer, `TS` =
schoppen 10. This is the wire format everywhere.

| | Trump order (high→low) and points | Non-trump order and points |
|---|---|---|
| | B 20 · 9 (nel) 14 · A 11 · 10 10 · H 4 · V 3 · 8 0 · 7 0 | A 11 · 10 10 · H 4 · V 3 · B 2 · 9 0 · 8 0 · 7 0 |

Card points total 152; the last trick adds 10: **162** per hand.

### Seats, dealer, voorhand

Seats `0..3` clockwise; play passes to `(s+1)%4`. Team of a seat is `s % 2`
(team 0 = seats 0 and 2). The first dealer of a match is random; the dealer
moves one seat clockwise every hand. **Voorhand** = `(dealer+1)%4`; voorhand **always leads the first trick**.
The winner of a trick leads the next.

### Choosing trump (`trumpMode`)

- `utrechts` (default, "verplicht spelen"): voorhand must choose one of the four
  suits. Voorhand's team is the playing team (`spelende partij`).
- `gedraaid` ("vrij"): a random suit is turned (`turnedSuit`). Starting with
  voorhand, each player in turn says *spelen* or *passen*. The first *spelen*
  makes that suit trump and that player's team the playing team (the rest are
  skipped). If all four pass, voorhand **must** choose one of the **other three**
  suits (`forced`).

### Following suit (`rules`)

Let `led` be the suit of the first card in the trick.

1. **Trump led**: if you have trump you must play it; if you can beat the
   highest trump in the trick you must (*overtroeven*); otherwise any trump
   (*ondertroeven* is then compulsory). No trump: any card.
2. **Other suit led, you have that suit**: play any card of that suit
   (no obligation to go higher).
3. **Other suit led, you don't have it, no trumps**: any card.
4. **Other suit led, you don't have it, you have trumps**:
   - `rotterdams`: you must trump, always (also when your partner is winning).
     Must overtrump if you can beat the highest trump in the trick; if you cannot,
     you must still trump: any trump, so *ondertroeven* is then compulsory. A
     non-trump card only when you hold no trump at all. (Wikipedia's
     "Schematisch overzicht" for Rotterdams: 1 kleur bekennen, 2 in-/overtroeven,
     3 ondertroeven, 4 anders spelen; pagat.com agrees. Wikipedia's general
     sentence "Ondertroeven mag alléén als men geen andere kleur kaarten dan
     lagere troeven in handen heeft" is the Amsterdams rule below.)
   - `amsterdams` (default):
     - partner currently winning the trick: free choice among non-trump cards and
       trumps that beat the highest trump in the trick; *ondertroeven* (a trump
       that does not beat the trick's highest trump) only if nothing else is
       allowed.
     - otherwise: must play a trump that beats the trick's highest trump (any
       trump if none in the trick); if you can't, play a non-trump card; only if
       you hold nothing but lower trumps, undertrump.

The winner is the highest trump in the trick, else the highest card of `led`.
Illegal moves are impossible (no *verzaken*); the server rejects them.

### Roem (bonus points, "roem op tafel")

Counted per trick from the four cards in it, for the team that wins the trick,
automatically unless the table chose to call it ([Roem melden](#roem-melden)):

| Roem | Points |
|---|---|
| Driekaart: 3 consecutive in one suit | 20 |
| Vierkaart: 4 consecutive in one suit | 50 |
| Stuk: heer + vrouw of trump in the trick | 20 (adds to a sequence) |
| Vier gelijke: four aces, tens, kings or queens | 100 |
| Vier boeren | 200 |

Sequences use the natural order 7-8-9-10-B-V-H-A (not trump order). Four 7s, 8s
or 9s are worth nothing. Roem items are reported per kind:
`drie` (20), `vier` (50), `stuk` (20), `vierGelijk` (100), `vierBoeren` (200).

### Roem melden

With option `roem` `iedereen` or `eigen` roem is called, as the bond's
rules have it ("Roem dient men te melden voordat de slag waarin deze is
gevallen gedekt is. Ook de tegenpartij is bevoegd roem te melden."): the
roem of a trick is written only once someone calls it (`roem`,
[Client → server](#client--server)) while the complete trick lies on the
table. A trick with roem lies 3.4 s: 0.4 s for its last card's flight
on the client, before the button shows (`roemLead`), then 3 s for the
call (`roemWindow`), at every tempo (`-fast` cuts it as every pause),
the last trick too before the
hand's result; `nextAt` says when the window ends, and the state's
`callRoem` is true for whoever may call: anyone at the table with
`iedereen`, the other side's roem too, and with `eigen` only the side that
took the trick (the team; with three players the soloist or the other
two; with two the player). The owner chose that the button shows only at
a trick with roem, so `callRoem` tells there is roem; what roem it is
shows once it is called. A trick without roem goes at the tempo's pause
and has no call. One call is enough: the roem is written, with the event
`roem` and the system line "Opa Dirk (AI) meldt 40 roem (driekaart en
stuk).", a bot may comment on it, and the trick goes 800 ms later
(`roemLinger`), but not before the tempo's pause from when it was
complete. A call after the roem was called changes nothing; one without
an open call (no roem, or too late) is refused with "Dat kan nu niet.".

Roem nobody called is not written: it is not in the hand's `roem`, its
score or the nat rule, nor in the score sheet, `handRoem`, the `roem` of
`trick`, `lastTrick`, `prevHand` and the replay, and the event `trick`
carries none. Pit stays automatic, and with two players so does the roem
of the open cards.

The AI players call roem only for a side without people: when no person
plays for the side that took the trick (a person away with a substitute
counts as a bot, a seat its player left as nobody), the first seat a bot
plays from the winner on calls, after a quarter to a half of the window,
and should a timer run late, as the trick is collected (`dueCall`). Who calls is decided then, not when the
trick completes, so a person who came back calls their own. A side with a
person calls its own roem, also alone with AI players; what it does not
call counts in *Roem niet gemeld* (the Spelanalyse, at a table of four).
The AI players never call the other side's roem, also with `iedereen`.
The reasoning of the AI (`why`, alone with bots) counts all roem, as the
engine does, also roem nobody called yet: it is the engine's view, which
the player asks for themselves.

The engine counts all roem as before: hints, the bots' search and the
grades of the review see every trick's roem (`TestIdentity` holds). Only
the table's score follows the calls (`Deal.ResultRoem`), and the review
adds *Roem niet gemeld* ([Spelanalyse on the server](#spelanalyse-on-the-server)).
Training and the lessons always write roem automatically (`roomOpts.fix`).

### Scoring a hand

- `points[t]`: card points of tricks won + 10 for the last trick.
- `roem[t]`: roem of tricks won, with [Roem melden](#roem-melden) only
  what was called. A team that wins all 8 tricks gets **pit**
  (also *doormars*): +100 roem.
- Playing team `P`, defenders `D`. `P` must score **strictly more than half** of
  `points[P]+points[D]+roem[P]+roem[D]`, i.e. `points[P]+roem[P] > total/2`.
  A tie is nat.
- **Nat**: `P` scores 0; `D` scores 162 + all roem of both teams (+100 pit if `D`
  took every trick, already in `roem[D]`).
- Otherwise each team scores its own `points + roem`.

A match is `hands` hands (default 16, *een boom*); highest total wins; a tie
is a draw ("gelijkspel").

### Three players (Wikipedia "Klaverjassen met drie personen")

- Seats `0..2` clockwise; every player has a score of their own. Each gets
  10 cards (dealt 3, then 2 to the **talon**, 4, 3); the talon's two cards
  lie closed on the table.
- **Auction** (phase `auction`), starting with voorhand, clockwise: a bid is
  the points (card points plus roem) one promises to make playing alone:
  at least `MinBid` 80, then each bid at least `BidStep` 10 higher, at most
  `MaxBid` 300; or pass. Who passed is out. Once two players passed, the
  third plays alone (the **soloist**) at its highest bid; when nobody bid,
  the last one left plays for 80 (`forced`). Trump mode does not apply.
- **Discards** (phase `discard`): the soloist takes the talon (12 cards) and
  lays two cards away face down; their card points count for the soloist at
  the end of the hand (roem in them does not). Then the soloist chooses
  trump (phase `trump`, any suit). Voorhand leads the first trick.
- Tricks of three cards; roem per trick as with four (driekaart and stuk can
  occur). The soloist's two opponents are partners for the hand: the
  Amsterdams partner rule applies between them.
- Sides: the soloist is side 0, the other two side 1 (`Deal.Side`).
  `points`, `roem` and `score` of a hand are per side; card points of both
  sides add up to 162 with the discards.
- **Scoring**: the soloist makes it when its points plus roem are at least
  the bid (`ScoreSolo`). Made: each side scores its own points plus roem.
  Nat: the soloist scores 0 and side 1 scores 162 plus all roem. Side 1's
  two players each get half of side 1's score, rounded up (`gains`). Pit
  (all 10 tricks): +100 roem for that side.
- Choices made where Wikipedia leaves room: the discards count for the
  soloist (one of its variants; the total stays 162), the minimum bid is 80
  in steps of 10, a forced soloist plays for 80, and nat gives the other two
  everything, as with four.

### Two players (Wikipedia "Klaverjassen met twee personen")

- Seats `0` and `1`, opposite. Each gets 16 cards laid out as **eight piles
  of two** in two rows of four: pile `i` (0..7) is cards `i` (on top) and
  `8+i` (under it) of the dealt 16; piles 0..3 are the front row, nearest
  the player. The top cards of the front rows are face up from the deal.
- Trump as `trumpMode` says (utrechts: voorhand chooses; gedraaid: a turned
  suit, voorhand then dealer say spelen or passen, both pass → voorhand
  chooses another suit). Then the top cards of the back rows turn face up.
- **Roem in the open cards**: the moment trump is known, the roem in each
  player's eight face-up cards counts for that player (`SetRoem`: every run
  of three (20) or four or more (50) in a suit, all four of a rank (100,
  boeren 200), stuk). In a two-card trick only stuk can still occur.
- Only face-up cards can be played; following suit and trumping apply to
  the face-up cards (no partner: Amsterdams and Rotterdams agree). When a
  trick is complete, the cards under the ones played turn face up.
- 16 tricks; last trick +10, pit (all 16) +100 roem. Scoring as with four:
  the player who made trump must make more than half, else nat. Sides are
  the seats.

## Options

Set by the host in the lobby; JSON keys on the wire. The table's own
options (`players`, `ai`, `tempo`, `seed`) mean what
[docs/server.md, "Table options"](../../docs/server.md#table-options) says;
these are klaverjas's values and what is particular to it:

| Key | Values | Default | Meaning |
|---|---|---|---|
| `players` | 2, 3, 4 | 4 | The game of [Rules as implemented](#rules-as-implemented) for four, three or two players. Training is always 4 |
| `hands` | 4, 8, 12, 16, 20, 24 | 16 | Hands in the match; a lesson has its own, 8 (`lessonLength`, [Lessons](#lessons)) |
| `trumpMode` | `utrechts`, `gedraaid` | `utrechts` | [Choosing trump](#choosing-trump-trumpmode) |
| `rules` | `amsterdams`, `rotterdams` | `amsterdams` | [Following suit](#following-suit-rules) |
| `roem` | `automatisch`, `iedereen`, `eigen` | `automatisch` | Roem written by itself, or called by anyone or by the side that took the trick ([Roem melden](#roem-melden)). Training is always `automatisch`. The state's and the log's `opts` leave `automatisch` out (no bytes for the default), so an old log line reads the same |
| `ai` | `makkelijk`, `normaal`, `sterk` | `normaal` | The lesson on signals raises `makkelijk` to `normaal` |
| `tempo` | `rustig`, `normaal`, `snel` | `normaal` | The table's pacing ([docs/server.md, "Pacing"](../../docs/server.md#pacing)); anyone at the table changes it, also in a match ([docs/server.md, "Table options"](../../docs/server.md#table-options)). The site sets it in *Instellingen*, not in the sheets of a new game ([docs/frontend.md, "Settings"](../../docs/frontend.md#settings)) |
| `open` | bool | false | Training only (else false): show all hands face up |
| `lesson` | `basis`, `roem`, `seinen`, "" | "" | Training only (else ""): the lesson Juf Jannie gives, a match of its own ([Lessons](#lessons); the rows of the Oefenen sheet, [Home](#home)); "": *vrij spelen*, no lesson |
| `tips` | bool | true | Training only (else false): a hint on every turn and an explanation after every trick (`tipsOn`; *Tips* in the Oefenen sheet) |
| `signals` | `{"aas","kleintjeBoer","hoogLaag","boerOverBoer"}`, bools | all true but `boerOverBoer` | The table's agreements on signals ([Seinen](#seinen-signals)), for four players; keys left out keep their default. The lesson on signals plays the defaults when all are off |
| `seed` | 1..999999999, or 0 / null | 0 | The same seed deals the same first dealer, hands, talon and turned suit. The chat names the seed of the match at game over, as does the Spelanalyse, and no message before ([docs/server.md, "The seed"](../../docs/server.md#the-seed)). The Oefenen sheet keeps it in `kj.train` |

The UI label for the variant is "Utrechts/Amsterdams" etc.: `trumpMode` +
`rules`; with three players "Met z'n drieën, Amsterdams" (no trump mode: they
bid), with two "Met z'n tweeën, Utrechts" (no rules: nobody has a partner).

### Training mode

`training: true` at create makes a solo room (a room of its own kind,
[docs/server.md, "Rooms without a lobby"](../../docs/server.md#rooms-without-a-lobby)):
1 human at seat 0, partner bot **Juf Jannie** at seat 2, two random
opponents, tempo `rustig` when create asks none (the site always asks
the player's), nobody else can join, and the
lobby commands that would change the table get "Deze tafel ligt vast.". With option `tips`, on by default, the player
gets hints and an explanatory tip after every trick (the last trick of a
hand waits for its tip, [Training: the last trick waits for its tip](#training-the-last-trick-waits-for-its-tip); each tip is a line of Juf Jannie in the chat too).
With option `lesson` Juf Jannie gives one of her lessons, a match each
([Lessons](#lessons)); without it the match is *vrij spelen*, with those hints and tips
alone. The table has four players; at `create` the lesson on signals
plays `normaal` bots for `makkelijk`, so it has something to teach, and
on every change of the options (`roomOpts.fix`) a lesson keeps its length
and the lesson on signals the default agreements when none are chosen.
A training table with `makkelijk` bots plays without signals (`noSignals`):
they neither give nor read one, Juf Jannie included, so no hint counts on
one. As anyone alone with bots, the player asks the engine's reasoning
for their own decisions (`why`, the robot in the top bar, on by default at
a practice table: [Redenering van de AI](#redenering-van-de-ai)) and
comments on them while the match runs.

## Go APIs

### Package game

`games/klaverjas/game`, the rules engine. The seats and the 32-card deck
(`Seat`, `Card` and what a card is made of) are `platform/cards`'s, shared
with toepen; this package re-exports them. Its exported names, with what
each does, are in the package's doc comments
(`scripts/go doc -all ./games/klaverjas/game`). The design behind them:

- Errors carry Dutch texts that are safe to show; `Play` returns
  `*IllegalError{Card, Reason}`, whose reason is `ExplainIllegal`'s text.
- A `Deal` holds no slices or maps, so `*dst = *src` (or `d.Clone()`) is a
  full independent copy, for every table size: every seat's cards sit at
  the places they were dealt (16 places per seat), with masks for played
  and face-up cards. It also keeps each seat's playable cards as a mask
  (with the place of each), and the current trick's winning card and
  highest trump as cards are played, so the rules need no loop over the
  hand, and `Play` judges only a card that neither leads nor follows a side
  suit led (those are always allowed). Its tricks are compact (seats as
  int8, roem as indexes), so a Deal is about 700 bytes: every playout
  starts from a copy.
- The paths a simulation uses allocate nothing: the `Append…` functions
  fill the caller's slice, and card sets also come as bitmasks (`uint32`,
  bit `Card.Index` per card: `HandMask`, `LegalMask`, `LegalReply`).
  `NewDeal`/`NewDealFor` are small enough to be inlined, so a deal that
  does not outlive its caller stays off the heap.
- `Resume` rebuilds a deal in phase play from a view plus every seat's
  remaining cards (sampled hidden hands, say); `ResumeInto` does so into an
  existing Deal, so a search reuses one Deal per worker.
- `View.Current` is the trick the next card goes into: once a trick is
  complete it is already the next, empty trick led by the winner.
  `Deal.Current()` keeps the complete trick until the next `Play` (for
  display).

The tests are table-driven and exhaustive for the rules of both rule sets,
roem and scoring, and play random deals of every table size against
reference rules, which also checks the bitmask paths and `ResumeInto`
against `Resume`.

### Package bot

`games/klaverjas/bot`, the bots, the hints and the review. Its exported
names are in the package's doc comments
(`scripts/go doc -all ./games/klaverjas/bot`); the design follows.

#### Strength levels

- **makkelijk**: legal moves with simple heuristics and deliberate mistakes
  (~30% random legal card), naive trump choice (longest suit) and bidding (on
  the boer or on length; Aggression moves the bar, e.g. cautious personas want
  the boer with another trump, bold ones also play on the nel with two more).
- **normaal**: rule-based play: win tricks with the cheapest winning card (a
  cheap side-suit trick is ruffed with the lowest trump that wins, not with
  the boer or nel), give points (*spekken*, also *smeren*: a 10 or ace) when
  the partner is winning, discard low otherwise, pull trumps when playing
  team, keep the nel/boer guarded, count trumps played, sensible trump choice
  (boer/nel/aas/length). Gives and reads kleintje boer ([Seinen](#seinen-signals)) and never leads a
  small side card that would falsely promise the boer when it has another
  lead. Holding the ace and the 10 of a side suit it leads the 10 first: it
  wins just as surely, can still bring roem (the ace only with heer and
  vrouw), and leaves the ace on top (in self-play +1.2 points per hand over
  ace first). It never leads under its own ace, gives the ace with its 10
  to the partner's trick (met de aas seinen, [Seinen](#seinen-signals)) but avoids an ace without
  it, avoids a low discard that would falsely claim the highest card of its
  suit (opseinen), and leads into a suit whose highest card the
  partner signalled. Leading, it weighs roem: every side card is a
  candidate, and each run of three through it whose two other cards are
  still out with two other players counts 8 points for the team that
  probably takes the trick: the mover's with the highest card of the suit
  or in the suit of the partner's signalled highest card (when nobody is
  known to ruff it), else the opponents'. So it leads ♦H from ♦H ♦V
  rather than ♠8 with ♠7 ♠9 ♠10 out. In duplicate self-play against the
  lead without roem this gains normaal 3.3 points per hand. Sterk already
  weighs roem at its own lead through the search's score; that its
  playouts now lead the same way changes it by −0.2 ± 0.65 points per
  hand (24,000 deals), nothing measurable.
- **sterk**: card tracking with inference (voids from not following suit,
  trump obligations), determinised Monte Carlo: sample hidden hands consistent
  with everything known, evaluate each legal move by playouts with the normaal
  policy, ~150–400 samples within ~150 ms; trump choice by simulation; reads the
  signals of [Seinen](#seinen-signals) (met de aas seinen, opseinen, kleintje boer) as soft
  evidence. It gives kleintje boer when that costs at most a few points, and
  fakes it (a small side card without the boer) only when that gains clearly
  (≥ 10 points), a false opseinen or met de aas seinen only for ≥ 20
  points, since partners and humans read the signals as promises. Between
  cards that win and lose alike (no card still out lies between them, as
  ♥A and ♥10 in one hand), it plays the normaal card unless the search
  rates the other higher by more than the hints' tolerance (5 points, or
  two paired standard errors); the hints and the Spelanalyse do the same. Exactly equal search
  results go to the rule-based card, then to the cheaper card.

#### Arena, benchmarks and identity

Each persona modulates its level's choices (Aggression shifts thresholds) and
chat. `games/klaverjas/bot` has an arena test (skipped with `-short`) that plays many
hands between levels and asserts sterk > normaal > makkelijk in average points.
Its benchmarks (`bench_test.go`) time the sterk decisions: with four players
the first lead (also on one core), a card mid-hand, the trump choice and the
bid; at the smaller tables a card, the trump choice, the bid with two, the
auction and the discard with three; a training hint, the grades of one
player's hand and the same with a hint before each, `HandLuck`; and a whole
hand of sterk bots at four, three and two players on one core each, the CPU
a table of bots costs per hand. `TestIdentity`, skipped without
`-identity.out=FILE`, writes for 384 seeded deals every decision of every
level, the hints, grades and explanations and the raw search statistics to
FILE: a change that must keep every decision (a speed-up) leaves it byte for
byte the same.

#### Measured strength

Measured strength (2026-10-28; the harness was kept out of the
repo): duplicate deals, sterk choosing trump for both teams, signals off,
Utrechts. Sterk beat seven klaverjas engines with public source code by 6 to
34 points per hand (400 to 1,000 duplicate deals per engine and setting),
normaal by 27 and makkelijk by 57; 3,200 deals per card did not measurably
beat 400. With the default signals at all seats, sterk's margin against each
engine moved by about 2 points per hand at most, and sterk with signals did
not beat sterk without (+0.7 ± 0.9 over 3,000 deals). The manual's
*Juf Jannie* page quotes these numbers.

#### Tables of three and two

At a table of three or two (`games/klaverjas/bot/small.go`, `smallsearch.go`) the
levels keep their meaning with their own policy; the signals of [Seinen](#seinen-signals) play no
part. Normaal plays by rules of thumb: the side that made trump draws trumps
while it holds the strongest, everyone cashes cards that win for sure (with
two players the opponent's answers are known from its face-up cards), the
soloist's opponents give points to each other's sure tricks, otherwise win
cheaply or throw the least useful card. Sterk samples the hidden cards
(three players: the others' hands and, for the opponents, the soloist's
discards, within the voids play has shown; two players: the face-down cards)
and plays every legal card out with that policy, three times as many deals
as with four (the playouts are short). In the auction every level plays out
deals in which it plays alone with the talon (soloPlan lays away a bare 10
or a short side suit and picks trump) and bids while playing alone is worth
more than defending (fitted in self-play); makkelijk with few deals and too
boldly. The arena test also checks sterk > normaal > makkelijk at both
smaller tables.

### The AI seam

Klaverjas's server side sees its bots and analysis through the interface
`AI` of package `klaverjasserver`; `cmd/klaverjas/ai.go` adapts package
`bot` to it, and `klaverjasserver.New(ai)` makes the game for
`server.Config.Game`
([docs/server.md, "Config and New"](../../docs/server.md#config-and-new)).
The interface's methods are in its doc comment
(`games/klaverjas/klaverjasserver/ai.go`).

## Bots

The personas' identities are the table's
([docs/server.md, "Personas"](../../docs/server.md#personas)); their characters
at klaverjas:

| ID | Character |
|---|---|
| `dirk` | Speelt al zestig jaar in café De Klaver. Voorzichtig en degelijk; spreekwoorden. |
| `truus` | Kletst honderduit en is dol op roem; optimistisch. |
| `sjaak` | Gokker: speelt op dunne handen en gaat voor de pit. |
| `fatima` | Wiskundestudent die elke kaart telt; kort van stof. |
| `kees` | Mopperkont, maar eerlijk; moppert als hij nat gaat. |
| `jannie` | Geduldige juf die graag uitlegt; partner in de oefenmodus. |
| `bram` | Jong en snel, speelt op gevoel, chat met emoji. |
| `vera` | Staat om vijf uur op, speelt scherp en vriendelijk. |

### Bot chat

Chat lines are Dutch, short, in character, varied (≥ 4 lines per event kind
per persona where it fits), never revealing a bot's hidden cards. `ChatEvent`
carries no time of day and no trump mode, so lines fit any hour (no
"goedenavond") and both modes (no passing outside "pass" lines: utrechts has
none). Bots greet on game start, react to roem, nat, pit and game end, and
occasionally reply to human chat ("hoi", "goed gespeeld", "gg", "haha"…). For
a trump choice or a big trick the bot that made it speaks (`Mine`); if it says
nothing, or a human made it, a bot of the other team may (`Mine: false`, the
"/opp" lines; for these sided kinds a voice without "/opp" lines stays
silent). A reply knows whether the bot is the speaker's partner and, while
tricks are played, whether its team made trump: "Nat!" is answered only then,
by the partner agreeing ("nat/maat") or by a bot of the playing team
protesting; after the hand, or from a player whose own team plays, it gets no
answer. The server limits how often bots speak
([docs/server.md, "Bot chat"](../../docs/server.md#bot-chat)).

## On the table

What klaverjas does at the table beyond [docs/server.md](../../docs/server.md).
The takeover question ([docs/server.md, "Takeover consent"](../../docs/server.md#takeover-consent))
is asked in phases `auction`, `discard`, `trump`, `bid` and `play`.

### Spelanalyse on the server

Spelanalyse ([the screen](#spelanalyse)), at a table of four only (three and two players get no
review: `review` stays null, and `handReview` is refused): every decision
a connected human makes with a
choice (a card when more than one is legal, a trump choice, a bid) is
graded in the background with `AI.Grade` on the view it was made on, and
each human's cards with `AI.HandLuck` at the deal. A substitute's decisions are not
graded. At most GOMAXPROCS/4 analyses (at least 1) run at once over all
rooms, each on one core; one whose match is over, or whose room is gone,
is skipped when its turn comes. The roem a human's card adds to the
cards on the table, beyond the least that one of their legal cards would
add, counts as given away when the opponents take the trick (called or
not, as the grades count it). With [Roem melden](#roem-melden) the roem in a
trick of the player's team that nobody called counts as *Roem niet
gemeld* once the call closes. Every
decision of a connected human (also a lone legal card) is timed, from the
turn opening (after the pause before it) to the decision, if they were
connected all along: a turn that opened while they were away, or in which
their connection dropped, is not. A match starts
every review afresh; a seat that changes hands starts a new one.
The engine gives every grade its kind (`Kind`, made in one function of
package bot, so that the rule can change in one place), from the figures
of the same search: expected values, nat and pit included. A decision
that left points (`Lost > 0`) is a **fout** when the rule-based option
(the card of the hint's rule, `bestTrumpNormal`, the bid threshold) beat
the choice too, by at least 10 points and two paired standard errors;
then the review names that option and gives the reason of its rule.
Otherwise it is a **verbeterpunt**. A **strong move** (`Gain > 0`) is
the better option where the rule-based one did at least 10 points worse.
The review lists a decision only with a reason it can show on its own
pair of options (the owner, 30 November 2026): the hand's points differ
by at least 5, clearly (two paired standard errors); a chance of nat
moves by at least 10 percentage points in the stronger option's favour;
or, for a card's verbeterpunt or strong move with no clear difference in
the hand and no chance of nat named, the playing team goes nat either
way and the roem that comes with it differs (the toch-nat reason below).
A fout without such a reason on the rule's pair is a verbeterpunt when
the better option's pair has one. One that is
not listed has no moment, no mark in the replay and is not counted, but
its `Lost` counts in the percentage as before: the percentage also holds
the smaller differences and the chance of nat that the list does not
show. The 10 points of a fout are the owner's choice after a
measurement: the 851 decisions of people in the five matches of October
and November 2026 with at least two people held 144 that left points, 41
of them fouten.

Each listed decision has a reason in layers and the figures under it,
about the same two options: a fout's rule-based option against the
choice, with the reason of the rule; a verbeterpunt's better option
against the choice; a strong move's choice against the rule-based option
(a trump choice or bid: the reason of its hint). The first layer, which
the list shows ([the screen](#spelanalyse)), is one key sentence without
numbers (`Why`) and the facts of the position that explain it (`Fact`),
never a percentage; the replay adds the other details (`More`: how
often, who had the trick, the chance of nat, a signal) and the figures. A
reason of the search without such a fact is not listed, a key alone
included (the owner, 30 November 2026); a rule's or hint's reason is. The
ⓘ says so: only a decision of which Juf Jannie can say why with the
cards. The
reason of a rule or of a trump or bid hint has its first sentence as the
key, its second as the fact and the rest as details, with each named
chance of nat after them. The reason of the search says, in short
sentences with card names, what happens differently at the table in the
same deals. Its key is the event of the playouts that brings the most,
when there is one: a card of the player's that goes to the opponents
(*Met ♦A gaat je ♠10 vaker naar de tegenstanders.*; one of the two
compared in its own words: *Je ♣A gaat vaker naar de tegenstanders als
je hem houdt.*), who takes this trick or the last (*Houd je ♦V, dan
halen jullie vaker de laatste slag.*, about the card the better choice
keeps), or roem of
either team in this trick or later. Its fact is one that decides, not one
that always holds, and that the player can check at the table: the
higher cards still out, once something of the suit has been played (*♠A
is nog niet gespeeld.*); that the card goes over the opponents' card on
the table and the other does not; that the card kept for the last trick
is the highest of its suit still out, unless it always is (a side ace,
the trump boer), with *Alle troeven zijn al gespeeld.* when that is why a
side card wins; the run of three the card kept can still make roem in,
for the opponents' roem only a run with a card that beats it, as advice
for the card the better choice keeps (*Houd je ♦V, dan kan later …*) and
as a fact about the choice for the card the weaker one keeps, the
player's (*♦H en ♦B zijn nog niet gespeeld. Je hield ♦V. Daarmee kan later
♦B ♦V ♦H in één slag vallen.*, a run low to high, the cards still out
highest first) or the rule's (*Met ♠B had je ♣V gehouden. …*); the roem
the card makes in this trick, with the table or with the cards still out,
every run named (*Met ♥9 erbij kan in deze slag nog driekaart vallen,
met ♥8 ♥9 ♥10 of ♥9 ♥10 ♥B.*), and the player's own card that keeps the
other card from it (*♥7 past niet in zo'n rij, want ♥8 heb je zelf.*).
Beside any event come the cards' own facts the player could count: the
card the better choice keeps is the highest trump still out (*♠9 is de
hoogste troef die er nog is.*), or the highest of its side suit with no
trump out elsewhere, when it is about that card winning later (*♣A
blijft de hoogste klaveren, en niemand anders heeft nog troef.*, or
*Na ♣A is ♣10 …* when the higher card is the one the better choice
plays); a higher card in the player's own hand rules both out; and,
for who takes this trick, the weaker option's card, led, is the last of
its suit (*♣H is de laatste klaveren die er nog is.*). Without any, the
fact is who had the
trick before the card, when neither card changes that (*Je maat had de
slag al.*; *Je maat had de slag al. Toch is ♦V houden hier beter dan
spekken.* when the card that went on the partner's trick gave up a later
one). The details say how often, a sentence of its own (*Jullie
halen de laatste slag in 93% van de gevallen als je ♦V houdt, tegen 81%
als je hem nu speelt.*), then each chance of nat that moves by at least
10 percentage points either way, as the two whole percentages are
written, with the chance itself and what nat means: *De tegenstanders
gaan nat in 45% van de gevallen met ♦V, tegen 34% met ♦7. Gaan zij nat,
dan krijgen jullie alle punten en roem van het potje.* (the same when it
goes against the better option). Nat in the better option's favour is the
key (*Met ♦B gaan jullie minder vaak nat.*) when it is the only fact, or
when its part of the value (the value less the hand's points) is at least
twice what the event brings (the owner, 30 November 2026): the fact is
then the event's key with its facts, or the cards' own facts, never nat's
chance, which stays a detail.
When the hand's points do not differ clearly and the playing team goes
nat with both options in at least 95% of the deals, the key is what then
goes to the other team (*De tegenstanders gaan toch nat, dus alle punten
en roem zijn voor jullie.*), the roem that differs its fact (*Met ♠9 valt
er later in het potje vaker roem.*); with nothing clear there is no key.
What the better card signals and the other does not closes the details,
a false signal with *Dat klopt niet, maar ♦7 levert toch meer op dan
♣B.* The figures (`Line`) are by how many points and roem the stronger
option makes the difference with the opponents better for the player's
team, before nat, when clear (by at least 3 and two paired standard
errors), and for a card the part of them in its own trick, rounded so
that the parts add up as written. Both sides count: a trick of 20 points
that goes to the player's team instead of the opponents makes the
difference 40 better; the replay's line says it before nat (*… beter voor
jullie (zonder nat).*). A rule's reason that names a trick's points says
what the trick is worth, not a difference (*De slag is dan 14 punten
waard.*), and for a fout where the trick changes hands between the two
cards (the rule's takes it in 90% of the deals, the card played loses it
in 90%) where its points go, among the replay's details (*Met ♦A gaat
deze slag met 15 punten naar jullie. Met ♦9 gaat hij met 4 punten naar
de tegenstanders.*, with *minstens* before the points while players are
still to come); a cash rule says what is still out of the suit when its
card is an ace (*♣9 is de enige klaveren die nog buiten is.*), and only
what is true of the trumps (*Hoe later je ♣A speelt, hoe meer spelers
kunnen troeven.* when an opponent may already have none). The training
hint gives the key with the fact, else the first detail, for sterk's
card against the rule's; without a key, how much better the difference
with the opponents gets and in which tricks, or that the option brings
more with the chance of nat and pit counted. When the player chose a
third card, the hint and the review word the same decision differently.
A rule's reason names its card and tells it apart from another legal
card that would do the same: a higher card that wins too stays in hand
(*♠H houd je voor later.*), another card would add roem.
Every graded decision is also kept with its hand, by hand number, with
what its grade says (`choices` of the hand in `replay`, [The review](#the-review)): in trick
order, within trick 0 a bid before a trump choice (gedraaid: the pass,
then the forced trump choice). A grade that did not run (skipped as
above, or a panic) or came out with stake 0 (a failed search, or options
that all came out the same) is left out there; the review's sums are as
before. Each hand also counts its grades still out. A player asks for a
finished hand of the match (not the hand in play) with `handReview`, in
any phase but the lobby, and alone gets that hand as the replay shows
it, with their own graded decisions and the number of that hand's grades
still out (`pending`). Each graded decision keeps what the grade's search
found every option worth (`AI.Grade`'s `Options`: no search of its own);
a `handReview` carries those figures at game over, and while the match
runs only to a player alone with bots at the table
([The reasoning on the server](#the-reasoning-on-the-server)), as the
replay's robot shows only then ([Terugkijken](#terugkijken)). The
review's `replay` in the state never carries them: they go with one hand
at a time, the one looked back at. The review remembers the hand asked last: every
grade of that hand that comes in later, kept or not, sends that player a
fresh `handReview` while they are connected, so an open replay fills in
as the grades arrive, and coming back after a dropped connection sends
it once more, with what came in meanwhile. A new match forgets it. A player without a review
gets the hand with no decisions. The state carries none of this. At game
over each human's state carries their own review and nobody else's
(`review`, [The review](#the-review)); while grades are still out it is `{"pending": true, …}`,
and the player gets an update without event once the last one is in.

### The reasoning on the server

`klaverjasserver/why.go`: a player alone with bots (nobody else at the table is
a person; a seat its player left counts as nobody) at a table of four,
the engine reasoning for four, may ask `why` about their own decisions and
give `feedback` about one of them, while the match runs and after it
(`play.reasoning`); training or not, with option `tips` on or off, and
Snel spelen with three bots too. With other people at the table, or at a
table of three or two, `why` is refused (`ongeldig`: "De redenering van
de AI vraag je op aan een tafel van vier, zonder andere mensen."), so the
reasoning is no help that nobody else has, and a `feedback` is kept as
one about the game, without its hand and trick. The
robot that asks it shows only with *Analyse van de AI* on
([docs/frontend.md, "Settings"](../../docs/frontend.md#settings)), a
switch of the device the server does not know.

A `why` names one of the player's own decisions by hand and trick (1–8;
0: the bid or trump choice before the first card): one made, or the one
awaited now in the hand in play. Trick 0 is the player's last bid or trump
choice before the first card, except while the hand in play is in its bid
or trump phase and it is the player's turn: then it is the decision
awaited now (in gedraaid, after everyone passed, voorhand's trump choice,
not their pass before it, which can no longer be asked about then). The
server rebuilds that moment of the hand from the cards as dealt and the
decisions (`acts`, as in the game log) up to it, and works out the `why`:
`AI.Explain` on the player's view then, match fields filled in as for the
bots, and the signals the table plays with by then (`r.signals`: none in
the lessons on the basic game and on roem, nor in training with
`makkelijk` bots). It runs in the background, one
at a time per room (another meanwhile: error `limiet`) and one at a time
over all rooms (the search takes every core; others wait their turn),
and the answer goes to the asker alone. The `feedback` about the game or
about one of the player's own decisions (hand and trick) is at most 200
lines per match.

### Chat at the start of a match

The system line at the start of every match, rematches included,
without the seed, which the table names at game over
([docs/server.md, "The seed"](../../docs/server.md#the-seed))
("Het spel begint: 16 potjes, Utrechts/Amsterdams. Veel plezier!");
right after it, with four players,
the table's signals ([Seinen](#seinen-signals)): "Seinen aan deze tafel:" and a line for each
agreement with what it says, the texts of Juf Jannie's lesson on signals
(`signalRules`), or "Aan deze tafel spreken we geen seinen af.", which
is also what training with `makkelijk` bots says; a lesson has neither, as
Juf Jannie gives them herself in the lesson on signals and the other
lessons play without. With [Roem melden](#roem-melden) a line says so,
for `iedereen` "Roem melden: ligt er roem in een slag, tik dan op Roem
voordat de tijd om is. Iedereen mag de roem van een slag melden. Roem die
niemand meldt, telt niet.", for `eigen` "Eigen roem melden: alleen de kant
die de slag haalt, meldt de roem. Ligt er roem in de slag, tik dan op Roem
…" (the trump info has the same line).

### Game log records

Klaverjas's `match` record has no `game`; it always has `training`, and
its `opts` are klaverjas's options. Its own records
([docs/server.md, "Game log"](../../docs/server.md#game-log) has the rest):
`hand` (`hand`, `dealer`, `turned`, `cards` per seat as one
string "7SAS9H…", `talon` with three players, `acts`, `called`: with
[Roem melden](#roem-melden) the tricks, 1–16, whose roem was called, left
out when none, `result`: the HandResult, its roem as written), `review`
(`seat`, `name`, `review`: the review state of
[the protocol](#the-review) without `replay`, once every grade is in) and `feedback` (`seat`,
`name`, `ip`, `device`, `text`; from a player alone with bots also
`hand`, `trick` and `by`, the player's own seat, when about one of their
decisions, [The reasoning on the server](#the-reasoning-on-the-server)). `acts` lists the hand's decisions in order,
space-separated: the seat, then a card ("2AS"), or `b1`/`b0` (spelen,
passen), `tH` (trump), `a90` (auction bid; `a0` pass), `dJS7H` (laid away).

### Pauses

Pauses start with `deal`, `trump` (and a `bid` with `play: true`), `contract`
(three players: the announcement pause, then the soloist lays away), `trick`
and `handEnd`. A pause ends with the event that follows it (`turned` opens the
bidding in gedraaid, `collect` gives the lead to the winner, `deal` or
`gameOver` after the summary), or else with an update whose `ev` is null that
opens the turn (utrechts and the auction after the deal; the soloist's
discards after the contract; voorhand's first lead after trump).
With [Roem melden](#roem-melden) the pause after a `trick` with roem is
the call's window of 3.4 s (`trickPause`: the last card's flight and 3 s
to call; `nextAt` set in phase `play`), at
every tempo; a call (event `roem`) ends it 800 ms later, but not before
the tempo's pause from the trick. A trick without roem keeps the tempo's
pause.

Alone at the table (training, or one person with bots) the hand summary
does not auto-continue at all: the
player looks back at the hand and goes on with `ready` (`nextAt` is 0). That
can change during the summary (`timeSummary`): when a leave leaves one person,
the countdown stops; when a joiner makes two, it starts in full.

### Training: the last trick waits for its tip

In training with option `tips` the last trick of a hand, which comes with a
tip, stays on the table until the tip is read: the trick pause, or longer for a longer tip
(`readTime`: 2 s plus 250 ms a word of the longest tip, at most 20 s, not by
tempo), or until `tipRead`. `nextAt` says when it goes; the summary would
otherwise cover the tip at once.

### Lessons

Training with option `lesson`. Juf Jannie gives three lessons, chosen in the Oefenen sheet ([Home](#home)): option
`lesson` is `basis`, `roem` or `seinen`, or "" for *vrij spelen*, the game
without a lesson. Each lesson is one match of `lessonLength` hands (8;
`roomOpts.fix` forces option `hands`), taught a step at a time (`klaverjasserver/lesson.go`).
A step is the state's `lesson`,
`{n, text, spot, card, manual}`, for the learner alone; `spot` names the
part of the screen it is about ([Lessons on screen](#lessons-on-screen)), `card` the card in the hand for spot
`card`, `manual` a section of the manual ([manual.js](#manualjs)) the step links to. The game waits for it without a timer: the pause
it comes in (`turn` -1, `nextAt` 0) ends only when the learner has read every
step of it, each with `tipRead` and its `n` (a `tipRead` for another `n`,
or with an `n` when no step is on screen, came late and changes nothing).
On the learner's own turn a step needs no pause: the turn is open, the hint
follows once it is read, and playing a card reads it too. Every step is a
line of Juf Jannie in the chat (`coach`), after the first update that shows
it. What is taught, per match, its hands counted from the first (`taught`;
a rematch repeats the lesson from the start, as every match has a play of its own):

| Lesson | Hand | What | Constant |
|---|---|---|---|
| `basis` | 1 | the intro, trump, which cards may be played, every trick waits for its explanation, the score | |
| `basis` | 3 | the card points, then the last trick's 10 | `pointsHand`, `lastShows` |
| `roem` | 1 | roem, then the first tricks with roem | `lessonShows` |
| `roem` | 5 | counting the trumps, with a counter in this hand only | `countHand` |
| `seinen` | 1 | the table's signals, then the first chances and bot signals | `lessonShows` |
| all three | the last | a closing step after its last trick | `closingText` |
| vrij spelen | | no steps: the hints and tips of option `tips` alone | |

- **Intro**, in `basis` after the deal of the first hand, before the first
  turn: six steps: Juf Jannie is your partner, opposite (`partner`; how to go
  on), 32 cards, 8 each (`hand`), a trick and who leads the next (`trick`),
  trump and who chooses it in this hand, or in gedraaid that a suit will be
  turned up (`trump`), points and Wij/Zij (`score`), tips, explanations, that
  the hint is free to ignore, and the chat (`chat`; with option `tips` off
  only the chat: no step promises tips that do not come).
- **Trump**, in `basis` when the first trump announcement ends: the boer and
  the 9 are the highest trumps, the ace the highest in the other suits, and
  the whole order is in the manual (`trump`, manual `punten`).
- **The learner's turn** in play, in `basis`, the first time they lead
  (`lead`), must follow suit (`follow`), trump was led and they hold trump
  (`trumpLed`), may play anything (`free`: no card of the suit led and no
  trump, or trump led and none held), must trump (`trump`, with overtroeven
  when a trump lies), or need not trump on the partner's trick (`partner`);
  spot `rule`. Other situations are left to the rule above the hand.
- **The first hand** of `basis`: every trick waits for its explanation (the
  tip as a step, spot `trick`; no `tip` message), and the last one also for
  the score: points and roem per side, who made trump and had to get more,
  gehaald or nat (`score`). With option `tips` off a trick has no explanation
  to wait for: it waits only for a step of its own, and the last one for the
  score.
- **Points**, in `basis` from the third hand (`pointsHand`): at its deal,
  before the first turn, that the cards in the tricks are worth points, which
  the most, with the manual for the rest (manual `punten`), then 152 + 10 for
  the last trick = 162, and that the side that made trump must get more, or
  goes nat (`score`, two steps; roem is left out, as it has its own lesson).
  Then the last trick of the first two hands (`lastShows`): its 10 extra
  points, and which side gets the trick's points (spot `trick`).
- **Roem**, in `roem` at the first deal, before the first turn: what roem is,
  who gets it, and what each kind is worth (two steps); then the first three
  tricks with roem (`lessonShows`): the cards it is made of ("♠9, ♠10 en ♠B
  op een rij (driekaart, 20)", "♥V en ♥H van troef (stuk, 20)") and which
  side gets it (spot `trick`). In `basis` the first trick with roem says what
  roem is in a sentence, that the lesson on roem teaches it, and that it can
  be ignored until then (spot `trick`). Roem counts in the score in every
  lesson.
- **Counting the trumps**, in `roem` in the fifth hand (`countHand`): when
  its trump announcement ends, how many trumps the learner holds and so the
  others, and that each trump another plays counts down; then the counter,
  for this hand only (`trump`, two steps). During its play the state's
  `trumpsLeft` is how many trumps the others still hold, from the learner's
  hand and the cards played (null otherwise). The first trick after which it
  is 0, while the hand goes on, says so: nobody can trump a side suit the
  learner plays (spot `trump`).
- **Signals**, in `seinen` at the first deal: what a signal is, then each
  agreement of the table in a step of its own. The lesson always has some:
  its `create` raises `makkelijk` to `normaal`, and empty `signals` become
  the defaults. Then the first three chances the learner has to signal
  truthfully (`SignalChance`, the hint's card first, if any): on their turn, before
  the hint, what the card would say and what Juf Jannie does with it, and
  "Mijn tip is een andere kaart." when the hint is another, never with option
  `tips` off (spot `card`, the card lit up in the hand); and the first three
  signals by a bot (`TrickSignals`, the learner's own left out): who gave it,
  what it says at this table, and when Juf Jannie gave it what follows for
  the learner (spot `trick`). Juf Jannie's own signal is pointed out only when
  it is true; an opponent's, true or not, says how the table reads the card.
  The lessons `basis` and `roem` play without signals: every view (bots,
  hints, the review) has no agreements (`room.signals`), so nobody gives or
  reads a signal and no hint mentions one.
- **Along the way**: in `basis` the learner's first trick won gets "Je eerste
  slag is binnen. Mooi zo." (spot `trick`). In all three the last trick of a
  hand our side won (made the contract, or the opponents went nat) gets a
  compliment: "We hebben het gehaald. Goed gespeeld.", "Zij gaan nat. Goed
  verdedigd.", with pit "Pit: alle acht slagen voor ons. Heel goed gespeeld."
  (spot `score`), at most once per two hands (`praise1` … `praise4`). In the
  first hand of `basis` the compliment follows the result in the score step. A
  hand lost gets no comment. The play analysis ([Spelanalyse](#spelanalyse)), the hints and
  the tips stay factual.
- **Closing**: the last trick of the last hand ends, after any other step,
  with what the lesson was and what comes next (`closingText`, spot `score`):
  the next lesson, chosen in Oefenen, and after `seinen` vrij spelen.

A trick with a step (the first trick won, roem, a signal, the last trick's
10, no trump left, a compliment, the closing step) waits for its explanation
first, then for the step. With option `tips` off the hints and explanations
are gone and the steps stay, but for what is named above. Juf Jannie does not greet in chat in `basis`, where she introduces herself
at once (`greets`).

## Protocol

Klaverjas's own messages, events and state, besides the table's of
[docs/protocol.md](../../docs/protocol.md). Error `ongeldig` for a card
carries `ExplainIllegal`'s text.

### Client → server

`create` also takes `training` bool ([Training mode](#training-mode)).
`lobby` is refused in training.

| `t` | Fields | When |
|---|---|---|
| `trump` | `suit` | Your turn, phase `trump` |
| `bid` | `play` bool | Your turn, phase `bid` |
| `auction` | `bid` (points; 0 = pass) | Three players: your turn, phase `auction` |
| `discard` | `cards` [2] | Three players: you play alone, phase `discard` |
| `play` | `card` | Your turn, phase `play` |
| `roem` | | [Roem melden](#roem-melden), `callRoem` true: call the roem of the last trick, before `nextAt`. When you may not call (`callRoem` false: no roem, too late, or with `eigen` not your side's trick) error `ongeldig` ("Dat kan nu niet."); after someone called it, nothing |
| `tipRead` | `n` (optional) | Training, a lesson step on screen (`lesson`, [Lessons](#lessons)): read, on to the next (ignored when `n` is another step's, or no step is on screen: a late tap); else, without `n`, the last trick of a hand waiting for its tip (`nextAt` set in phase `play`): on to the summary now (ignored once it is up: a late tap) |
| `handReview` | `hand` | A table of four, any phase but the lobby: a finished hand of the match (not the hand in play) as the replay shows it, with your own graded decisions in it; answered with `handReview` to you alone, and again each time a grade of that hand comes in, until you ask for another hand or a new match starts ([Spelanalyse on the server](#spelanalyse-on-the-server)). With three or two players error `ongeldig` ("Terugkijken kan alleen met z'n vieren."); in the lobby, or a hand not finished: `ongeldig` ("Dat potje is er (nog) niet.") |
| `why` | `hand`, `trick` (1–8, or 0: your bid or trump choice before the first card; on your turn to bid or choose trump, the one awaited now) | Alone with bots at a table of four, once the match started (also at game over): the engine's reasoning for one of your own decisions, made or awaited now in the hand in play; answered with `why` to you alone, one at a time per room (another meanwhile: `limiet`, [The reasoning on the server](#the-reasoning-on-the-server)). With other people at the table, at a table of three or two, or no such decision (yet): error `ongeldig`. |
| `feedback` | `text` (at most 2000 characters, cleaned per line); alone with bots also `hand` and `trick` (optional, as in `why`: about that decision of their own; the log keeps them when the match has that hand) | Any human at the table, in the match and at game over (in the lobby: `ongeldig`, "Een opmerking geef je tijdens of na het spel."): free text for the game log ([Game log records](#game-log-records)), about the game. Answered with `saved`. At most 20 per player and match, 200 alone with bots at a table of four |

### Server → client

`chat`'s `msg` has `coach` too: in training, a line of Juf Jannie that the
coach bubble shows, a lesson step or a trick's tip, not a speech bubble.

| `t` | Fields |
|---|---|
| `tip` | `text` (training with option `tips`: explanation after a trick, Dutch, also a `coach` chat line; not while the trick waits for it as a lesson step ([Lessons](#lessons)); when you played another card than the hint, it ends with the advised card and why: "Juf Jannie had ♣9 aangeraden: …"; the first trick's tip of a hand also says so of a trump choice or bid against the hint, before any card: "Juf Jannie had ♥ als troef aangeraden: …", "Juf Jannie had aangeraden om te passen: …") |
| `saved` | `what`: `"feedback"`: kept in the game log |
| `handReview` | `hand`, `pending` (that hand's grades still out), `replay`: the hand as in `review.replay` (below), with your graded decisions in `choices`, each with its `options` and `worlds` at game over and, while the match runs, alone with bots ([Spelanalyse on the server](#spelanalyse-on-the-server)); to you alone (client `handReview` above) |
| `why` | Alone with bots: `hand`, `trick` (as asked), `seat` (yours), `played` (the choice made, null: awaited now), `normaal`, `rule`, `sterk`, `sterkWhy`, `hint`, `hintText`, `hintWhy` (both "" but for a card, see [Redenering van de AI](#redenering-van-de-ai)), `worlds`, `options`: `[{card\|suit\|play, value, se, us, them, natUs, natThem, parts, why}]` — `Explanation` ([Package bot](#package-bot)) with points rounded to tenths and nat as shares of the deals (to thousandths); `parts` for cards only, `why` for a card below the best |

### Events

Besides the table's events ([docs/protocol.md, "Events"](../../docs/protocol.md#events)).
A choice by `bid` with `play: true` sends `bid`, then `trump`; the bid that
ends an auction sends `auction`, then `contract`.

| type | fields | client animation |
|---|---|---|
| `deal` | `handNo`, `dealer` | cards fly from the dealer to each seat, 3-2-3 (three players: 3, the talon, 4, 3; two: to the piles, then the front rows turn) |
| `turned` | `suit` | gedraaid: show the turned suit |
| `bid` | `seat`, `play` | speech bubble "Spelen!"/"Pas" at the seat |
| `auction` | `seat`, `bid` (0 = pass) | three players: speech bubble "90"/"Pas" at the seat |
| `contract` | `seat`, `bid`, `forced` | three players: banner "Opa Dirk (AI) speelt alleen" with the bid; the talon flies to the soloist |
| `discard` | `seat` | three players: two closed cards leave the soloist |
| `trump` | `seat`, `suit`, `forced` | banner "Opa Dirk (AI) kiest ♥ als troef"; two players: the back rows turn, then the roem of each side's open cards bursts |
| `play` | `seat`, `card` | card flies from the seat to its trick slot |
| `trick` | `winner`, `points`, `roem` [], `last` bool | highlight winning card; roem burst "+20 Stuk!" (with [Roem melden](#roem-melden) `roem` is always []) |
| `roem` | `seat` (who called), `winner` (who took the trick), `roem` [] | [Roem melden](#roem-melden): the last trick's roem was called (the trick goes soon after, `nextAt` 0); roem burst with "Gemeld door Opa Dirk (AI)" |
| `collect` | `winner` | trick slides to the winner and fades |
| `handEnd` | `result` (HandResult as JSON, below) | summary overlay: gehaald/nat/pit, seen from the viewer's team ([Review](#review)) |

### State `s`

After the shared keys ([docs/protocol.md, "The shared state"](../../docs/protocol.md#the-shared-state)):

```jsonc
{
  "phase": "lobby|auction|discard|trump|bid|play|handEnd|gameOver",
  "opts": { "players":4, "hands":16, "trumpMode":"utrechts", "rules":"amsterdams",
            "ai":"normaal", "tempo":"normaal", "open":false, "lesson":"", "tips":false,
            "signals":{"aas":true,"kleintjeBoer":true,"hoogLaag":true,"boerOverBoer":false},
            "seed":0 },                    // "roem":"iedereen" or "eigen" when roem is called
  "training": false,
  "handNo": 3, "hands": 16, "dealer": 1, "voorhand": 2,
  "turned": null, "bids": [-1,-1,-1,-1], "forced": false,   // bids: one per seat
  "bid": 0, "bidder": -1, "soloist": -1,   // three players: highest bid and bidder; the soloist once the auction is over
  "talon": [], "discards": [],             // three players, the soloist only: the talon it took, what it laid away
  "piles": null, "openRoem": null,         // two players: [[8 × {"n":2,"card":"JH"|null}], [...]], [[roem items], [...]]
  "trump": "H", "trumpBy": 2, "playingTeam": 0,
  "hand": ["AH","9H","JH","KS","TS","8C","7D","AD"],   // yours, display-sorted
  "legal": ["9H","JH"],            // only on your turn in phase play
  "rule": "Troef gevraagd: overtroeven",   // ExplainConstraint, on your turn
  "callRoem": true,                // only while you may call the last trick's roem: it holds roem, and nextAt ends the time (Roem melden)
  "trick": { "leader":3, "cards":[{"seat":3,"card":"QH"}], "winner":-1 },
  "lastTrick": { "leader":2, "cards":[...4], "winner":3, "points":21, "roem":[] },   // or null
  "tricksWon": [2,1], "handPoints": [43,21], "handRoem": [20,0],
  "scores": [ { "hand":1, "dealer":0, "trump":"S", "trumpBy":1, "playingTeam":1, "bid":0,
                "points":[70,92], "roem":[0,20], "score":[70,112], "gains":[70,112], "nat":false, "pit":false } ],
  "total": [ 418, 391 ],           // per scorer: two teams, or one per player with three or two
  "prevHand": { "tricks":[ /* 8 completed tricks */ ], "result": { /* HandResult */ } }, // after a hand ends, until the next hand ends
  "nextAt": 0,                     // handEnd: unix ms of auto-continue (0 alone at the table: waits for ready); training, play: when the last trick, waiting for its tip, goes (Training: the last trick waits for its tip); play with Roem melden: when a trick with roem goes, the end of its call
  "hint": null,                    // training with option tips, your turn: {"card":"AH"} | {"suit":"H"} | {"play":true}, plus "text"
  "lesson": null,                  // a lesson: the step on screen, {"n":3,"text":"…","spot":"trick"}, spot "card" with "card":"8D", a manual section with "manual":"punten" (Lessons)
  "trumpsLeft": null,              // the lesson on roem, play in the counting hand: trumps the others still hold (Lessons)
  "hands4": null,                  // training with open: all four hands [[...],...]
  "winner": -1,                    // gameOver
  "review": null                   // gameOver: your own review (Spelanalyse), below
}
```

The shared keys (`code`, `you`, `host`, `roster`, `players`, `turn`,
`takeover`) are left out above; `phase`, `opts` and `nextAt` are shown with
klaverjas's values.

#### The review

`review` (null before game over, at a table of three or two, and for a
player without a graded decision, or one on its way):
`{"id":"9f2c…","pending":false,"pct":87,"hands":16,"choices":118,"luck":-6,
"lost":41,"lostN":3,"strongN":2,"faults":1,"improvements":2,"leads":[9,11],"trumps":[4,5],"roem":[40,2],"uncalled":[20,1],
"risky":[2,1],"strong":[moment…],"missed":[moment…],"speed":{…},"replay":[hand…]}`: `id` names the match
(for the history on the device), `pct` is 100 × (1 − Σ lost / Σ stake),
rounded, `luck` the mean HandLuck per hand, `lost` the points of every
decision with `Lost > 0` (as the percentage counts them), `lostN` the
decisions listed as fouten and verbeterpunten, `strongN` the strong moves,
`faults` and `improvements` how many of those `lostN` are of each kind
([Spelanalyse on the server](#spelanalyse-on-the-server)), `leads` and
`trumps` [graded without loss, graded] for leads and for trump choices and
bids, `roem` [points, times] given away, `uncalled` [points, tricks] of the
player's team's roem nobody called ([Roem melden](#roem-melden); [0,0] when
roem is written automatically), `risky` [bids to play with more than
40% chance of nat, of which nat]. `strong` and `missed` list at most three
moments each, those with the most points of expected value, in the order
played: `{"hand":2,"trick":3,"played":{"card":"7D"},"better":{"card":"QD"},"why":"Met ♦7 maken de
tegenstanders later vaker roem.","fact":"♦H en ♦B zijn nog niet gespeeld. …","more":["De tegenstanders maken later roem in 65% …",
"De tegenstanders gaan nat in 45% …"],"inHand":9,"inTrick":-3,"table":Trick}`
— `trick` 0 and `cards` (the player's hand, display-sorted) instead of
`table` for a trump choice or bid; `played` and `better` hold one of `card`,
`suit` or `play`; `better` only in `missed`, and `alt` (the normaal option it
beat, same form) only in `strong`; `"fault":true` marks a fout in `missed`
(left out for a verbeterpunt), whose `better` is the rule-based option
([Spelanalyse on the server](#spelanalyse-on-the-server)). `why` is the
grade's key sentence, `fact` the one fact of the position that the list
shows with it, and `more` the other
details, the chance of nat among them; the rest are the figures under
them, of the same two options: `inHand` by how many points and roem of
the hand, before nat, the stronger option (`better`, or the strong move)
makes the difference with the opponents better for the player's team,
rounded, and for a card `inTrick` the part of it in the card's own trick,
rounded so that `inHand` − `inTrick` is the later tricks' part; each left
out when empty (`why` without a key, `inHand` and `inTrick` when the
difference is under 3 or two paired standard errors). A listed decision
has a `fact`, or the `why` of a rule's or hint's reason. While `pending` is
true only `id` and `pending` mean anything. `hands` is 0 for a player who
took a seat over during a hand and saw no deal: no *Jouw kaarten* then.
`speed` (null when none of the player's decisions was timed, [Spelanalyse on the server](#spelanalyse-on-the-server)), times in
ms: `{"n":118,"median":2400,"total":372000,"slowest":{"hand":4,"trick":2,"ms":48000},
"others":{"n":230,"median":2100,"total":612000}}` — the player's decisions,
the median and summed think time, the slowest one (`trick` 0: a trump choice
or bid), and the same sums over the other humans of the match (null without
one). `replay` lists every finished hand of the match:
`{"hand":4,"cards":[[8 cards]×4],"tricks":[8 Tricks],"choices":[choice…]}`,
its number, the cards dealt to each seat (display-sorted under that hand's
trump), its tricks and the player's graded decisions in it
([Spelanalyse on the server](#spelanalyse-on-the-server); always an array, `[]` when none); the hand's result is the
score sheet's row (`hand`). A choice is a moment without `hand`, `cards`
and `table`, in trick order, within trick 0 a bid before a trump choice:
`{"trick":3,"played":{"card":"7D"},"better":{"card":"QD"},"why":"…","fact":"…","more":["…"],"inHand":9,"inTrick":-3}`.
`trick` and `played` are always there; a decision listed as a fout or a
verbeterpunt has `better` (and `fault` for a fout), a strong move `alt`,
both with `why`, `fact`, `more`, `inHand` and `inTrick` as in a moment; a decision
the review does not list (no points lost or gained, or no reason to show) has only
`trick` and `played`. In a `handReview`, where it applies, a choice also
has `options`, what the grade's search found every option worth,
`[{card|suit|play, value, se, natUs, natThem}]` as in `why` (points to
tenths, nat as shares of the deals to thousandths), and `worlds`, the
deals behind them: `"options":[{"card":"TS","value":-4.2,"se":1.9,"natUs":0.31,"natThem":0},…],"worlds":400`.
Every field but `trick` and `played` is left out when zero or
empty. `seed` is the match's seed ([Options](#options)).

#### HandResult

`HandResult` JSON: `{"players":4,"playingTeam":0,"trumpBy":2,"trump":"H","dealer":1,
"points":[104,58],"roem":[20,0],"score":[124,58],"nat":false,"pit":false,"pitTeam":-1,
"bid":0,"discards":[],"gains":[124,58]}`; `points`, `roem` and `score` are per
side ([Rules as implemented](#rules-as-implemented)), `gains` per scorer, `discards` the soloist's two cards with three
players.

#### Further

Every key above is always present, except `legal` and `rule` (only on your
turn in phase `play`), `callRoem` (only when true) and `opts.roem` (only
when roem is called). Further:

- `turned`: the turned suit in gedraaid from the deal on (the `turned` event
  opens the bidding), else null.
- `trick`: null outside a hand (`auction` to `play`); a complete trick stays until
  `collect`, then it is the empty next trick led by the winner (`turn` = winner).
  Tricks carry `points` and `roem` too (0 and `[]` while in progress).
- `lastTrick`: the latest completed trick of this hand (null after a new deal;
  kept through `handEnd` and `gameOver`).
- `hand` is `[]` and `turn` -1 outside a hand; during `handEnd`/`gameOver`,
  `dealer`, `voorhand`, `trump`, `trumpBy`, `playingTeam`, `tricksWon`,
  `handPoints` and `handRoem` still describe the finished hand.
- With two players `players[i].cards` counts the face-down cards too;
  `hand` is then the face-up ones.
- With three players `playingTeam` is 0 (the soloist's side) once trump is
  known; `tricksWon`, `handPoints` and `handRoem` are per side.
- `hint` and `hands4` are null unless they apply; `hint.text` is always set.
- With [Roem melden](#roem-melden) `trick`, `lastTrick`, `prevHand`,
  `handRoem`, `scores` and the HandResults show the roem as written.

## Seinen (signals)

Used by normaal and sterk bots and explained in the manual.
The manual's section is titled *Seinen*; its text and the glossary also give
the other name, *voorkaarten*.

Which signals hold is agreed per table (option `signals`, [Options](#options)): met de
aas seinen, op- en afseinen and kleintje boer are on by default, boer over
boer is off. The manual, the options, the lessons and the chat at the
start of a match name them in this order: met de aas seinen, op- en
afseinen, kleintje boer, boer over boer. The server puts the table's
agreements in every view (`game.View.Signals`; a view without them means
the defaults), and the bots, the hints, the search's playouts and the
Spelanalyse give, read and explain only the signals agreed. Tegenkleur is
described in the manual, which says plainly that it is not used here: no
option, and the bots and the hints do nothing with it.

- **Met de aas seinen** (`aas`): on the **partner's trick**, discarding the ace
  of a side suit that nobody has led yet says "ik heb ook de 10 van deze
  kleur". The ace's 11 points go to the partner's trick, and after the ace
  that 10 is the highest card of the suit, so it can still win a trick: the
  partner leads the suit to it. An ace given without the 10 breaks the
  promise. Leading an ace says nothing: with the ace and the 10 one leads
  the 10 first ([Strength levels](#strength-levels), normaal). Bots read it while the 10 is out, in the first
  six tricks, and lead the suit with a low card; they give the ace with its
  10 rather than keep it, and avoid an ace without it (sterk only for ≥ 20
  points).
- **Op- en afseinen** (`hoogLaag`): on the **partner's trick** (the
  partner holds it when the card is played), discarding a small card (7, 8
  or 9: cards without points) says "speel deze kleur, daar heb ik de
  hoogste van" (**opseinen**); discarding a middle card (10, boer, vrouw or
  heer) says the opposite, "de hoogste van deze kleur heb ik niet"
  (**afseinen**). Bots give and read opseinen in the first six tricks (the
  discarder holds the highest card of that suit still out; sterk fakes it
  only for ≥ 20 points), not afseinen; a hint names afseinen for a discard
  that tells the truth and leaves at most one other card of the suit in
  hand (that card is not the highest still out). A discard into a trick
  the opponents hold says nothing: there the cheapest card goes.
- **Kleintje boer** (`kleintjeBoer`): leading a small card (7, 8, 9) of a side suit signals "ik heb de
  troefboer"; partner wins and returns trump. It is given by the trump maker
  on its first lead (in utrechts the opening lead of the hand; bots as maker
  give it only then, with the boer and at most one other trump, no nel), or by
  the maker's partner on its first lead, while the boer is still out. Bots of
  the playing team do not lead such a card without the boer when they have
  another sensible lead, so they read it as a promise.
- **Boer over boer** (`boerOverBoer`, off by default): leading a side-suit
  boer while holding the trump boer, on the same first lead as kleintje
  boer. When agreed, bots read it like kleintje boer, avoid it without the
  boer, and hints name it (and warn when a side-boer lead could be read as
  one). Not agreed, a side boer says nothing.
- **Tegenkleur seinen** (not used here: no option, bots and hints ignore
  it): discarding a suit to ask for the suit of the other colour of the
  same shade (harten ↔ ruiten, klaveren ↔ schoppen).
- **Spekken (ook wel smeren)**: give points (10, aas) to a trick your partner
  is sure to win (*je maat spekken*).
- **Maat heeft de slag** (Amsterdams): no need to trump; give points
  (spekken) instead.

## The site

`games/klaverjas/web`, on the shell of [docs/frontend.md](../../docs/frontend.md).

### Page load

17 requests: html, 3 css (app.css, klaverjas.css, cards.css, in that
order), favicon, manifest, one PNG icon, the shell's 6 modules, the game's
3 (game, table, rules), the websocket. The modules in `js/`:

- `game.js`, the game module
  ([docs/frontend.md, "The game module"](../../docs/frontend.md#the-game-module));
- `table.js`, the table and its overlays;
- `rules.js`, klaverjas's helpers without the DOM ([rules.js](#rulesjs));
- `manual.js`, the handleiding ([manual.js](#manualjs)), imported when
  the manual is first opened;
- the shell's `chart.js`, imported when the *Scorebord* first shows its
  chart ([Score sheet](#score-sheet)), or with the card of *Deel uitslag*
  when the game-over screen opens;
- `why.js`, the sheet *Redenering van de AI* and its table for a graded
  decision of the replay (*Analyse van de AI*), imported when one of them
  is first opened (a robot: in the top bar, or in the replay).

When `manual.js` or `why.js` cannot be loaded, a toast says "Laden
lukte niet" and nothing opens.

`css/klaverjas.css` holds the table, the overlays of the game, the lessons
and, as its last section, the manual's styles (classes `man-…`). It comes
after the shell's `app.css` and before `cards.css`, so a card's state there
(`.card.selected`, `.card.disabled`) keeps winning its ties with
`.hand > .card` and `.pile > .card`
([docs/frontend.md, "Stylesheets"](../../docs/frontend.md#stylesheets)).

### rules.js

Klaverjas's helpers without the DOM (the module imports the shell's
`util.js` and `cards.js`): the places at a table of 2, 3 or 4, sides and
scorers, roem in words, the hand summary's headline, the score chart's
spec, the lines of the Spelanalyse (below) and the manual's section
titles. Each export has its comment in the module.

Node tests: `test/ui/klaverjas.test.mjs`, which loads the shell's modules
as the site does (`siteImports` in `test/ui/site.mjs`).

### manual.js

The in-game handleiding: its Dutch content and `renderManual`, which
builds a section with `cards.js` for the illustrations. Its styles are the
last section of `css/klaverjas.css` (classes `man-…`).

`table.js` imports it when the manual is first opened (`openManual`), as
a modal or, on a wide screen at a table, in the side column beside it
([docs/frontend.md, "The side column"](../../docs/frontend.md#the-side-column)). A
lesson step's link takes its section's title from `MANUAL_SECTIONS` in
rules.js, as manual.js may not be loaded yet; `test/ui/klaverjas.test.mjs`
keeps the two lists the same.

### Home

On the home screen of [docs/frontend.md, "Home"](../../docs/frontend.md#home),
klaverjas has the tile *Oefenen* (training) and the help *Handleiding en
spelregels*, which opens the manual ([manual.js](#manualjs)). In the
*Nieuw spel* sheet *Roem* offers *Automatisch*, *Iedereen meldt* and
*Eigen roem* ([Roem melden](#roem-melden); not in the sheet *Oefenen*),
*Troef* hides with three players, *Regels* with two, and
*Seinen* (four toggles, two per line: *Met de aas seinen*, *Op- en
afseinen*, *Kleintje boer*, *Boer over boer*) with three or two.

The sheet *Oefenen met Juf Jannie* (`openTraining`): her avatar with "Je speelt samen met Juf
Jannie tegen twee AI-spelers. Kies een les.", then four rows, one selected
(a radio group, at least 44 px high, `train-lesson-<x>`), each with a line
of text: *Basisspel* ("Kaarten, troef, bekennen en punten"), *Roem en
tellen* ("Extra punten herkennen en troeven tellen"), *Seinen* ("Je maat
iets vertellen met je kaart") and *Vrij spelen* ("Een heel spel met een
tip bij elke beurt"). Then the fold *Spelopties* (`details.train-opts`,
its summary a line 44 px high), shut unless *Tips* is off,
*Open kaarten* on or a seed set, so those are never hidden when
remembered. In it the switches *Tips* ("Een tip bij elke beurt en uitleg
na elke slag") and *Open kaarten* ("Je ziet de kaarten van alle spelers"), and
the rows *Potjes*, *Troef*, *Regels*, *AI-sterkte* (its ⓘ adds here "In
de les over seinen spelen ze minstens op Normaal."), *Seinen* (its
ⓘ adds here "In Vrij spelen op AI-sterkte Makkelijk speelt niemand met
seinen.") and *Seed*. *Potjes* shows only for Vrij spelen, as a lesson has
its own length, and *Seinen* only for Seinen and Vrij spelen; they follow
the row selected at once. At the foot *Start les*, or *Start oefenspel* for
Vrij spelen: `create` with `training` and `start`, `lesson` "" for Vrij
spelen, without asking for a name. Every choice stays on the device in
`kj.train`, the seed included, read value by value: what is corrupt or stale
gets its default. The defaults: *Basisspel*, or *Vrij spelen* when there is
no readable `kj.train` and `kj.lessons`, the old switch *Speluitleg*, is
off; 8 hands, tips on, open cards off, no seed, and for the rest those
of Nieuw spel. The tempo is the player's, from *Instellingen*, as at every
table.

### Lobby

The mini table shows the seats where they are, the same for everyone who
looks: seat 0 at the bottom and the others clockwise, each place named by
its wind direction, *Zuid* (seat 0, bottom), *West* (left), *Noord* (top)
and *Oost* (right). With four the teams are visible, partners opposite;
with three the places are *Zuid*, *West* and *Oost*, the last two raised a
little; with two *Zuid* and *Noord*. Your own seat is marked (*jij*, a
gold ring), wherever it is, and the colours and the words *maat* and
*tegenstander* are yours: your side is yours on every page. The server
seats the creator and every joiner at a random place
([server.md, "Seats and the lobby"](../../docs/server.md#seats-and-the-lobby));
a tap on an empty place moves you there. At the table you sit at the
bottom, whatever your place.

### Table

You at the bottom with your hand as a fan; partner on top, opponents
left/right with card backs and names; dealer chip; turn glow; trump indicator;
score pill *Wij – Zij* with names (with three or two players one part per
player: *Jij* and the others' faces, emoji or initial as on their seats);
potje n/16 (not in a bar of 420 px or narrower while it holds a call
button: the pill needs the room, and the hand summary has the number);
the call buttons
([docs/frontend.md, "Calling"](../../docs/frontend.md#calling)); buttons
for the last trick (under 600 px wide beside the hand), chat (with unread
badge), help and settings (under 600 px wide in the ⋯ menu, with
*Scorebord*); first of them, alone with bots at a table of four and with
*Analyse van de AI* on
([docs/frontend.md, "Settings"](../../docs/frontend.md#settings)), a robot
for the reasoning of the AI ([Redenering van de AI](#redenering-van-de-ai)),
and after it *Feedback* ([Feedback geven](#feedback-geven)). There
is no sound button: the sound goes on and off in the settings. The trump badge's details show
what the badge shows, also during the trump banner, and the variant, with
a line on how roem is called when it must be ([Roem melden](#roem-melden)).
With roem melden the button *Roem* (`btn-roem`) stands in the free
corner between the bottom and right cards of a trick with roem while
`callRoem` is true, with a countdown ring (`countdownRing`, to `nextAt`)
that runs out with the time to call; a tap sends `roem` and hides it for
that trick, whatever the answer (a refusal is a toast). A call shows a roem burst with "Gemeld door
…" (event `roem`). The lobby's summary of the options and the
Snel spelen line name *iedereen meldt roem* or *eigen roem melden*.
Whatever the order of
play, every card in the trick keeps one corner index in view, also under a
winner scaled up with its ring: the top and left cards their top-left one,
the bottom and right cards their bottom-right one (the left card sits a
little low, the right card a little high). Open hands and your own hand
show each card's whole index (`app-checks.mjs --only corners` measures
the trick and the hands). A card flying from a hand to the trick takes
off with that hand's index and grows or shrinks it to the trick's on the
way.

The score pill shows the hand in play, not the match: per scorer the
tricks taken and the points so far, card points plus roem ("Wij · 3
slagen" and the number; under 600 px wide the label, "3 slagen" on a line
of its own, and the number; `handNow` in rules.js). Its tooltip has both,
with the roem, and what a tap does: "Dit potje: Wij 3 slagen, 45 punten
(20 roem) · Zij 1 slag, 12 punten. Tik voor het scorebord: alle potjes en
de stand." (`handNowTitle`). With three players every part is zeros until
the soloist is known; after that the two who play together both show what
they have together. The pill is the button to the score sheet
([Score sheet](#score-sheet)); the top bar has no other. The match's
stand is there and in the hand summary.

Playing: on fine pointers one click plays a legal card, and on touch one
tap (the default). With *Twee tikken* (Instellingen) the first tap on touch
lifts the card and a second tap (or swipe up) plays it; the prompt then
says so ("Tik nog eens om ♠A te spelen"), and the only legal card plays on
the first tap. A tap beside the hand (the felt, a
seat, the trick; not a button) puts a lifted card down again, as does
lifting another card. With no card lifted, the prompt on the player's
turn is the state's `rule` ("Troef gevraagd: overtroeven"), or "Jouw
beurt: speel een kaart" with *Uitleg van de regels* off
([docs/frontend.md, "Settings"](../../docs/frontend.md#settings); at a
table of lessons the rule shows whatever that setting, as a step may
point at it). Illegal cards are dimmed; tapping one
shows `ExplainIllegal`-style text (the client may derive it from `rule`),
whatever that setting; a
tap during a pause (`turn` -1) says to wait. Keyboard: ←/→ select, Enter
plays; the trump/bid panel, the takeover question and the hand summary
focus their main button on fine pointers, and dialogs keep Tab inside.
Trump choice: four big suit buttons (forced: turned suit disabled).
Bidding: *Spelen* / *Passen*.

### Table of three

The others sit left and right, raised towards the top
(their speech bubbles open downwards); the trick is a triangle. During the
auction the talon lies closed in the middle, every seat shows its bid
("bod 90", "pas") under its name, and on our turn a panel shows the
highest bid, a bid to offer with − and + (from the lowest allowed, steps
of 10, at most 300), *Bied 90* and *Passen*. The contract banner shows the
bid; the soloist's seat says "alleen voor 100" for the rest of the hand.
Playing alone, the talon's two cards come into the hand with a gold edge;
tapping two cards chooses them (lifted), *Wegleggen* sends them, then the
trump panel ("Jij speelt alleen en moet minstens 100 punten halen, roem
telt mee.").

### Table of two

Our eight piles take the hand's place, two rows of four,
the front row nearest us, each pile showing the closed card under its top
card; the opponent's piles mirror ours in the top seat, beside its name.
Face-up cards of ours play like hand cards (tap or click, keyboard). After
the trump choice the back rows turn over and each side's open-card roem
bursts with whose it is. A freed card shows face up once its trick is
complete.

### Connection

When the connection opens again ([docs/frontend.md, "Connection"](../../docs/frontend.md#connection)),
a question to the AI is asked again (at once when the sheet is open), and
a hand asked with `handReview` is asked again while the view with its
button is open (the hand summary, the score sheet).

### Game over

Final score with the team names (with three or two players one score per
player, the top one marked); the host's *Spelers of regels wijzigen* is
missing in training; everyone also gets *Scorebord* and *Deel uitslag*
([docs/frontend.md, "Game over"](../../docs/frontend.md#game-over)). The
shared card has the trophy (🤝 for a draw), who won by name ("Anna en
Kees winnen", "Kees wint", *Gelijkspel*), the number of hands and the
variant, and a box per score as on the screen, in seat order and the
chart's colours: the names, the total and the match's roem and pits
("140 roem · 1 pit"). On a phone under 680 px high with the review line,
the line under the title gives way and the buttons under *Nog een partij*
are 44 px high, which brings *Deel uitslag* into view (on a phone 548 px
high it takes a scroll); in short landscape it sits beside *Spelers of
regels wijzigen*.

### Feedback

Card fly-in animations, winner highlight, trick collection
toward the winner, roem burst, trump banner, speech bubbles for bids and bot
chat, nat/pit splash, animated score count-up, confetti on winning; short
waits so every move can be followed; `prefers-reduced-motion` shortens all.

### Feedback geven

The top bar's *Feedback* (a speech bubble with a pen, after the robot)
opens the sheet *Feedback* in every match, at every table and at game
over; under 600 px wide, beside the robot or a call's button, the score
would be cut, so there *Feedback* is an item of the ⋯ menu instead. The sheet: "Een opmerking over het spel, de AI-spelers of de spelanalyse.",
a text field (*Wat viel je op? Wat klopt er volgens jou niet, of wat kan
beter?*) with *Versturen*, and the line *Je opmerking wordt met je naam
bewaard, net als de partij zelf: hooguit 12 maanden, voor statistieken
en om het spel te verbeteren.* At game over the Spelanalyse opens it too
(*Feedback geven*). It sends `feedback` without a hand or trick; on
`saved` the text stays, its edge and a check with *Bewaard.* in the team
colour, and *Versturen* waits for a change; text typed while it was
being sent stays unsaved; one feedback is out at a time. The form is one
for the page: text not sent stays when the sheet closes, and a sheet
opened after a remark was kept starts empty. A game on an app's engine
has no *Feedback*, in none of these places nor in the reasoning sheet:
the engine keeps no game log ([docs/app.md](../../docs/app.md)).

### Score sheet

*Scorebord*: a tap on the score pill opens it ([Table](#table)), as do
the ⋯ menu's *Scorebord* under 600 px wide and the button at game over.
Per hand: trump suit, who played (marker; with three
players the bid too), points+roem per team (with three or two players a
column per player, the gains; roem under the soloist only, as the other
two share theirs), nat (red) / pit (gold), running totals ("stand" under
each hand).
Team names keep "(AI)", one name per line.

Under the table, from the first hand on, **Verloop**: the shell's score
chart ([docs/frontend.md, "The score chart"](../../docs/frontend.md#the-score-chart);
data from `chartSpec` in `rules.js`). A line per scorer of the stand after
every hand: Wij and Zij with four players, in `--wij` and `--zij` as in
the table; with three or two players a line per player, ours first (with
three the third in `#9085e9`). No limit. An open ring where a side went
nat. The tooltip has the hand's trump and who played (with three players
the bid), and per scorer what the hand brought (+n, nat, pit, roem) and
the stand, the highest first.

### Review

*Laatste slag* shows the previous trick at the seats with winner,
points and roem; the hand summary (and the score sheet for the previous hand,
which stays open while updates arrive) shows all 8 tricks of the finished
hand in play order, each card underlined in its team's colour; tapping a
trick shows it at the seats like *Laatste slag*. The summary's headline
speaks from the viewer's team (`handHeadline` in rules.js): we played and
made it *Gehaald!*, went nat *Nat!*; they made it *Zij halen het*, went nat
*Zij gaan nat!*; our pit *Pit!* (gold, also when they went nat), theirs
*Zij halen pit*; good news for us in our colour, bad news in red. With two
players the sides are *Jij* and the other's name ("Opa Dirk (AI) haalt
het"); with three the headline names the soloist, the bid and what it made
("Kees speelde alleen voor 100 en haalde 110. Jullie delen de rest."), the
table has a column per player (faces as in the score pill; points and roem
of the two who played together, marked "samen"; then each one's gains and
stand) and a line shows the discards and their points. The
whole summary fits without scrolling: on phones (< 600 px wide) the tricks
are a 4 × 2 grid of small tiles (number and points over the cards; 5 × 2
with three players, 8 × 2 with two), in short landscape they sit beside
the score; the ready chips show only with another person at the table
(who left no longer counts), and alone at the table there is no
countdown ring either (`nextAt` 0).

The review per hand starts where a finished hand's tricks are shown: at
a table of four *Dit potje terugkijken* (history icon) stands on the hand
summary, above *Volgend potje* (the hand of `handNo`), and in the score
sheet's view of the last potje, under its tricks (`prevHand`'s hand,
during the next hand and at game over). The view of one trick and
*Laatste slag* have no such button (in short landscape they put the cross
beside its line). A tap sends `handReview` with
that hand and shows *Laden…* on the
button, disabled, until the answer (an error gives the button back; a
reconnect asks again, [Connection](#connection)); the answer opens
the replay of that hand (owner 'hand', [Terugkijken](#terugkijken)) before
its first card. The summary still fits without scrolling: on a short
phone (under 600 px wide and at most 640 px high) and in short landscape
(at most 520 px high) the button stands beside *Volgend potje*, with the
label *Terugkijken*. Tables of three or two have no such button, like
the Spelanalyse: the engine analyses four players, and the
replay is built for four seats.

### Training

The robot in the top bar (*Analyse van de AI* at a practice table, on by
default) opens *Redenering van de AI*
([Redenering van de AI](#redenering-van-de-ai)), with option `tips` on or
off; with it on, a
tip bubble with the hint text and a glow on the advised card;
for the trump or bid choice the hint is inside the panel (in short landscape
the bubble sits beside it) and the advised suit or *Spelen*/*Passen*
glows; ✕ closes a hint until the next one; tips after
each trick (`tip`), shown until you play your next card; while the last
trick of a hand waits for its tip (`nextAt` in phase `play`) the bubble
has *Verder* with a countdown ring, and *Verder*, ✕ or Enter sends
`tipRead`. Optional open cards; Juf Jannie as partner; the hand summary has
no countdown ring (`nextAt` 0) and waits for *Volgend potje*. In short
landscape the bubble sits in the top-left corner and never covers the left
seat (who plays after you): a long text shows the lines that fit and *Lees
verder* (then *Minder*); the tip of a hand's last trick shows in full, as
nobody plays after it. Every tip is also a line of Juf Jannie in the chat
(`coach`: tinted, no sound, no speech bubble at her seat). These lines
always show; what the AI players say besides is off at a training table
until the player switches it on (Instellingen, *Chat van AI-spelers*;
[docs/frontend.md, "Chat"](../../docs/frontend.md#chat)).

### Lessons on screen

Chosen in the Oefenen sheet ([Home](#home)). The step on screen (`lesson`) is in the coach
bubble, 👩‍🏫 without a label, with *Verder* without a ring; *Verder*, ✕,
Enter or Space, or a tap anywhere on the table that is no button and no
seat that opens the player sheet (also on a card while the game waits
for the step) sends `tipRead` with its `n`,
once per step and not in its first 450 ms (the second tap of a double tap,
or a tap meant for the card that completed the trick, would skip it). A
tap beside the hand with a card lifted puts the card down first. On the
learner's turn the step comes before the hint: the advised card glows once
it is read. The part of the screen a step is about lights up (`.spot`, a
pulsing gold outline, steady with reduced motion): `partner` Juf Jannie's
seat, `hand` the cards in the hand (their hint glow), `card` one card in
the hand (the same glow; the hint's glow waits), `trick` a box round
the trick, `trump` the trump badge, `score` the score pill, `rule` the
rule above the hand, `chat` the chat button, or where the side column
shows the chat
beside the table (its tab *Chat* while the manual has the column). A step with `manual` has a link under its text,
*Handleiding: Kaartwaarden* (the book icon and the section's title), that opens the manual
at that section; it is a button, so tapping it reads nothing. In the
counting hand the trump badge has the number `trumpsLeft` on its corner
(also in its title: "De anderen hebben nog 3 troeven."). Input handlers
read the step on screen (`app.view`): the
trick animation shows a trick's explanation before it becomes `app.s`.

### Spelanalyse

Four players only; the same for everyone. Under the final score, a line for the
player alone: *Jouw spel volgens Juf Jannie: 87% (goed
gespeeld) · 2 fouten · 9 verbeterpunten ›* (the decisions of `faults`
and `improvements`, a kind of none left out; *Jouw spelanalyse wordt
berekend…*, disabled, while grades are out; hidden without a review). Juf Jannie stands for the engine of the
hints, so the numbers read as hers, not as a fact. The verdict is
*sterk gespeeld* from 95%, *goed gespeeld* from 82%, else *kan beter*
(`reviewVerdict`; the bounds fit the bots' averages in `TestGradeLevels`:
sterk ≈ 99, normaal ≈ 87, makkelijk ≈ 76). It opens *Jouw spelanalyse*:
*Volgens Juf Jannie* over the percentage with ⓘ (who Juf Jannie is, how she
plays every option out over deals of the unseen cards, what a point is:
the difference between the two teams' scores, so a point that goes to
the opponents counts twice and a higher chance of nat costs much, that it
stays an estimate, and how the percentage, *Laten liggen*, its two kinds,
*Sterke zet*, the list and what the replay adds follow: *Laten
liggen*, the decisions where a better option would have brought more on
average, the chance of nat counted, differences under 5 points or within
the calculation's uncertainty not counted; *Fout (rood)*, what a simple
rule of thumb chose would have brought at least 10 points more, the
chance of nat counted, explained by that rule; *Verbeterpunt (geel)*,
the other times points were left: a better option the calculation found;
*Sterke zet (wit)*, the
best choice where the rule's option brought at least 10 points less; the
list and the counts, only the decisions that made at least 5 points of
difference in the hand, clearly lowered the player's team's chance of
nat or raised the opponents', or came in a hand where a team went nat
either way and the roem differed, and only those of which Juf Jannie can
say why with the cards (what lay on the table, what was still out, or a
rule of thumb), while the percentage also counts the
smaller differences and the chance of nat;
what the replay adds under a moment: how often, the chance of nat when
it changes clearly, with both percentages and what nat means, and how
much better the difference in points and roem with the opponents gets
for the player's team in this hand, without nat, for a card with its
part in this trick and in the later ones, and that the difference counts
both sides (a trick of 20 points that changes sides moves it by 40)),
potjes and keuzes, then
*Jouw kaarten* (*Boven gemiddeld (+8)*, *Gemiddeld (+1)* within ±4,
*Onder gemiddeld (−6)*: points per potje, ⓘ), *Sterke zetten*, *Laten
liggen* (a line per kind with a dot in its colour, *2 fouten* and *9
verbeterpunten*, counts only, a kind of none left out, else *0*; ⓘ with
*Laten liggen*, the two kinds, the list and what the replay adds), *Uitkomen* (*9 van 11 keer de beste kaart*),
*Troefkeuze* (*4 van 5 keer de beste keuze*), *Roem weggegeven* (ⓘ),
*Roem niet gemeld* (*20 (1 keer)*, ⓘ; only when there was some, so never
with roem written automatically), and
in gedraaid when it happened *Gespeeld met meer dan 40% kans op nat: 2
keer, 1 keer nat*. Then *Snelheid* (`speed`): *Bedenktijd per zet* (the
median, ⓘ), *Langste bedenktijd 48 s (potje 4, slag 2)*, *De tafel
wachtte op jou 6 min 10 s*, and with other people at the table *Anderen
per zet* and *Jij wachtte op de anderen* (`timeText`: "0,8 s", "48 s",
"6 min 10 s"). Below, the listed moments, each with a bar in the colour
of its kind (red a fout, yellow a verbeterpunt, white a strong move) and
its kind after the place, then the reason's first layer, all in one
style (`missedLine`, 16 px in this list): the choice, the better option
without a number, the key sentence and the fact. *Potje 2, slag 3 ·
verbeterpunt* over *♦7 gespeeld, ♦V was beter geweest. Met ♦7 maken de
tegenstanders later vaker roem. ♦H en ♦B zijn nog niet gespeeld. Houd je
♦V, dan kan later ♦B ♦V ♦H in één slag vallen.* The list is the summary:
no percentages, no chance of nat, no line of figures.
The replay shows the rest ([Terugkijken](#terugkijken)). *♥ als troef
gekozen, ♣ was beter geweest. …*, *Gepast, spelen was beter geweest. …*;
a fout names the rule's option and gives its rule; a strong move *Potje
2, slag 7 · sterke zet* over ***♠8 gespeeld**. Dat was beter dan ♠10, de
kaart die een vuistregel kiest.* and its key (*♣ als troef gekozen. Dat
was beter dan ♥, de kleur die een vuistregel kiest.*, *Gespeeld. Dat was
beter dan passen, wat een vuistregel kiest.*). A screen reader hears a
card by its name as on the table (`cardName`, *♦V*: ruiten vrouw) and a
suit alone by its name. A tap
opens the replay (owner 'review', every hand of `replay`) at that moment;
*Potjes terugkijken* opens it at the first hand. A moment is disabled
when its hand is not in `replay` (looked up by number). The header line
under the percentage ends
with the seed: *16 potjes · 118 keuzes · seed 482913*. Then
*Vorige partijen 79% · 83%* (the percentages of up to five earlier matches
on this device, `kj.reviews`, the last 20 kept) and the line *Disclaimer:
dit is slechts de mening van Juf Jannie.*. Under the header line,
*Feedback geven* opens the feedback sheet over the review
([Feedback geven](#feedback-geven)). Apart from the verdict, the wording is plain and factual:
numbers, cards and the engine's reasons, no praise or consolation. The game-over buttons stay in view with
the line: on a short phone it takes the place of the emoji (portrait up to
760 px high) and of *Laatste potje* and the sub-line (up to 680 px, with
*Deel uitslag*, above); in short landscape the sub-line goes and the
title and score shrink.

### Terugkijken

The replay (`openReplay`): a finished hand card by card
with all four hands open, the same for everyone. It has an owner: 'hand'
(one finished hand, from a `handReview` answer, [Review](#review)) or 'review'
(game over, every hand of `review.replay`, from the Spelanalyse). On top
*Potje 4 van 16* with ‹ › for the other hands and "♥ troef · Kees
speelt", and under it one line for the hand (`.rp-sum`, in the head):
*Volgens Juf Jannie: 7 keuzes · 1 sterke zet · 1 fout · 2
verbeterpunten* (the hand's `choices`; a part that is 0 left out, no line without
choices and nothing pending), ending in *· nog 2 keuzes in berekening*
(*· nog 1 keuze …*) while the hand's `pending` is above 0 (owner
'hand'), with an ⓘ on *Laten liggen*, its two kinds, *Sterke zet*, the
list and what the replay adds, as in the Spelanalyse.
The trick lies at the seats with every name, whose turn it is marked,
then "Kees is aan de beurt" or, with the trick complete, the winner's name
in gold (the card gets no ring, which would look like a verbeterpunt's
yellow) and "Kees neemt de slag · 21 punten · roem: …", and *Stand in dit potje: Wij 34 – Zij 12*
(card points and roem of the tricks taken), after the last card
*Uitslag: Wij 0 – Zij 182 · Wij nat*. Below the table, a box
(`.rp-moment`) with Juf Jannie's view of the player's own decisions of
what is on the table: the player's graded card of the trick shown, at
every step of that trick, and before the first card the bid and the
trump choice. A step shows no choice of another trick: no box where the
trick shown has none. A choice the review lists reads as in the
Spelanalyse (*Potje 5, slag 3 · fout*, *♠10 gespeeld, ♠A was beter
geweest. …*; *Potje 2, slag 7 · sterke zet*, *♠8 gespeeld. Dat was beter
dan ♠10, de kaart die een vuistregel kiest. …*), then all the rest: the
other details, smaller and lighter (`.rv-more`, in `--ink-2`), and last
the line of figures (`outcomeLine`, in `--ink-2`), *Met ♦V wordt het
verschil in dit potje 9 punten beter voor jullie (zonder nat). In deze
slag 3 punten slechter, in de latere slagen 12 beter.* (*…, allemaal in
deze slag.* or *…, allemaal in de latere slagen.* when a part is 0; a
trump choice or bid without the parts, *Met ♣ als troef wordt het
verschil in dit potje 12 punten beter voor jullie (zonder nat).*; no line
when the hand's points are not clear). The box has its
own size, smaller than the list's, so that the hands and the bar stay in
view on a phone; a choice the review does not list has no text.
Every graded decision has the robot on the right of its box (*Analyse
van de AI*), where it shows: always at game over, in the 'review' replay
and in a 'hand' replay from the score sheet, and in the 'hand' replay
while the match runs only alone with bots and with *Analyse van de AI* on
for that kind of table
([docs/frontend.md, "Settings"](../../docs/frontend.md#settings)). A
decision that did neither has a box only with the robot: its place and
the robot. The robot needs the figures of every option, which come with a
`handReview` ([Spelanalyse on the server](#spelanalyse-on-the-server)): the
'hand' replay has them from the answer that opened it, and the 'review'
replay asks a `handReview` for each hand it shows (again after a
reconnect), its robots showing once the answer is in. A tap opens the
sheet *Analyse van de AI* (`openGrade` in why.js, loaded when first
needed): *Potje 5, slag 3 · Jij speelde ♠10* (*Potje 5 · Jij: ♥ als
troef*), then the table of *Redenering van de AI* with the grade's own
figures, no new search: per option *Waarde*, *±*, *Nat wij*, *Nat zij*,
the option played marked *gespeeld* or *gekozen*, the best value in gold,
and *Over 400 verdelingen van de kaarten die jij niet kon zien.* with an
ⓘ, which also says why the best value need not be the card the review
names (the percentage's 5 points and 2 × ±, within which the rule's card
stays, the list, and a fout, which names the rule's option); without the lines of Normaal, Sterk and the tip, a card's parts and
reasons, and the comment. Below, the hands left, the player's first. For a card choice of the trick shown
that the review lists, the card played and the better (or obvious)
one are marked, with a key: the card played in the hand until it is
played and then on the table, the other in the hand. The colours say
which is which: white the stronger card (the better one, a fout's
rule-based one, or the card played in a strong move), a card played that
lost points in its kind's colour (red a fout, yellow a verbeterpunt), grey
the rule-based option a strong move beat (*♣A volgens de vuistregel*, as a
fout's rule-based card; *♦7 beter volgens Juf Jannie* for a verbeterpunt).
The box has a bar in the
colour of its kind: red a fout, yellow a verbeterpunt, white a strong
move, grey for neither.
A bar under the scrolling body keeps ‹ *Slag 4 · 2 van 4
kaarten* › (also ←/→) and the eight tricks in view: each in its taker's
colour, with a small dot for the player's card in it that the review
lists (red: a fout, yellow: a verbeterpunt, white: a strong move, also
said in its title; a trump choice or bid has no dot), and a tap shows it complete. The sheet
has the screen's height, at most 900 px, whatever a step shows, so the bar stays in
place while stepping, and what changes under the table scrolls. It opens before the first card
of its hand (*Dit potje terugkijken*; *Potjes terugkijken*: of the first
hand), or at a moment of the Spelanalyse: the step with the player's card
of that trick just played (a trump choice or bid: before the first
card). In short landscape
the table sits beside the box and the hands, the hand's line stays in
the head, and the bar is one line. The 'review' replay follows
`review.replay` at game over and closes outside it. The 'hand' replay
stays open as the phase moves on (its hand is finished; a
`handReview` for the hand on screen refreshes it, at the same step) and
closes in the lobby and when a new match starts (a `deal` with no score
rows yet). While it is open and the player is to play at the table, a
line on top says *Aan tafel ben je aan de beurt.* with *Naar tafel*,
which closes it and then the score sheet, when that led to it. The replay has no feedback per decision: *Feedback*
is about the game as a whole ([Feedback geven](#feedback-geven); a player
alone with bots comments on their decisions while playing,
[Redenering van de AI](#redenering-van-de-ai)).

### Redenering van de AI

The sheet behind the robot (`why.js`, loaded when first needed): the top
bar's robot (*Redenering van de AI*, "Redenering van de AI bij jouw
zetten, en commentaar"; only alone with bots at a table of four, with
*Analyse van de AI* on for that kind of table:
[docs/frontend.md, "Settings"](../../docs/frontend.md#settings);
[The reasoning on the server](#the-reasoning-on-the-server)) opens the sheet
*Redenering van de AI* about the player's own decisions in the hand in
play, or just played (`handNo`). Those come from the state, so a reload
keeps them: trick 0 when the player bid or chose trump before the first
card (`bids`, `trumpBy`), tricks 1 to k for the cards they played (k = 8
− the cards in `hand` during play, 8 at `handEnd` and `gameOver`), and on
their turn in a playing phase the decision awaited now (trick 0 for a bid
or trump choice, else k + 1; in training with option `tips` on only with
a `hint` in the state, which every such turn has unless the engine gave
none; with it off, and outside training, always). It opens on the awaited one on their turn,
else on the latest; never on trick 8 (one card left, no choice: the one
before it instead, also when trick 8 is awaited). With none, a toast
"Nog geen zet van jou in dit potje.". In the head ‹ › step through them (disabled at the ends), with
the decision in bold: awaited, *Slag 3 · Jij bent aan de beurt* or *Voor
de eerste kaart · Jij bent aan de beurt*; made, *Slag 3* or *Voor de
eerste kaart* until the answer names the choice (*Slag 3 · Jij speelde
♠8*, *Jij: ♥ als troef*, *Jij: passen*, *Jij: spelen*; its `played`).
The reasoning (`why`) of the decision shown is asked by itself, when
the sheet opens and after every step, unless already known; *De AI denkt
na…* while it is out. One request is out at a time (why.js keeps it):
a step meanwhile shows *De AI denkt na…*, and the decision shown is asked
once the answer is in. An answer counts only when its hand and trick are
the request's. An error gives the request up, sheet open or not (main.js
passes every server error on, to `table.whyError` through the game's
`onError`, once why.js is loaded), and its
decision shows *De AI gaf hier geen antwoord.* with *Opnieuw* (a step
back to it asks again too). A reconnect asks again when the request went
out over the old connection ([Connection](#connection)). Answers
are kept per decision for the life of the page
(`hand/trick/kind/nu|gedaan`, kind: card, bid or suit, so in gedraaid a
pass and the forced trump choice after it are apart), an awaited one
shown only while it is still awaited; a `deal` forgets them and the
request, so a rematch on the same seed never shows an old answer. An
answer shows *Normaal:* the normaal choice with its rule's reason,
*Sterk:* sterk's choice and, when that is not a card the search values
most, why (`sterkWhy`: a false signal sterk does not give for less than
its gain, *♦9 is volgens de berekening 14,2 punten beter dan ♣10, maar
je maat zou ♦9 lezen als “speel ruiten, daar heb ik de hoogste van”
(opseinen), en die heb je niet. Een vals sein speelt Sterk pas als het
minstens 20 punten meer oplevert.*, or the normaal card kept: within a
point, as kleintje boer or boer over boer, as a card that wins and loses
alike, or valued above the best honest card that took a false signal's
place; a difference is written rounded down and a tolerance rounded up,
so a text never contradicts its threshold), *Tip:*
the hint, with `hintWhy` when it keeps the normaal card while sterk plays
another (*De kaart van Sterk is volgens de berekening 3,0 punten beter
dan de kaart van Normaal, minder dan 5 punten: dan blijft de tip bij die
kaart.*), a table of
every option (*Waarde*, *±*, for a card *Punten slag*, *Punten later*,
*Roem slag*, *Roem later*, *Nat*, *Pit*, and *Nat wij*, *Nat zij*; the
option played marked *gespeeld* or *gekozen*, the best value in gold; on
a phone the table scrolls sideways) and *Over 400 verdelingen van de
kaarten die jij niet kon zien.* (`worlds`) with an ⓘ on what the numbers
mean. With a card's `why`, every card's row is a touch target (44 px
high, its card a button): tapped, it is framed and the line under the
table says why the best brings more (its `why`: how much more, the
chance of nat counted as in the table, *♣10 brengt gemiddeld 12,6 punten
meer dan ♣9, met de kans op nat meegerekend.*, then the reason of the
search for the two, as in the review, with the chances of nat in
numbers; the best itself *♣8 heeft de hoogste waarde.*). The card played starts picked, else normaal's
card, when it has a `why`; else the line says *Tik op een kaart in de
tabel: …*. The pick stays with the answer. Between the header and the
reasoning, open, *Commentaar bij deze zet*: one feedback form for the
sheet (*Wat klopt er volgens jou niet, of wat is beter?*, with the line
*Je opmerking wordt met je naam bewaard, …* under it), sent with the
hand and trick of the decision shown when sending. Each decision keeps
its own text while the hand lasts (a step shows the text of the decision
stepped to): typed, or saved and marked so (*Bewaard.*, as in every
feedback form). The sheet closes on a
`deal` and when the phase becomes `handEnd` or `gameOver` (the summary or
the game-over screen comes up; the robot opens the sheet again over
it); otherwise it stays as it is while play goes on. Values read as
numbers, plainly. A finished hand is looked back at in the replay
([Review](#review), [Terugkijken](#terugkijken)), whose robot opens the
sheet's table for a graded decision (*Analyse van de AI*).

### Look

Green felt table with vignette, wooden rim, gold accents, team colours
(Wij teal/blue, Zij coral/red), dark UI chrome; four-colour deck option.
