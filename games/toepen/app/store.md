# Toepjannie in the App Store

What goes into App Store Connect for Toepjannie
([games/toepen/README.md, "The app"](../README.md#the-app)), to copy as it
stands: the listing in Dutch, the answers to Apple's questions, and the
screenshots. Google Play asks much the same; its short description is
below the App Store's texts. The addresses are those of the site in
`toepen.mk`, `SITE`.

## Before the first submission

1. The toepen server and web image of this commit, or later, run at
   `SITE`: the server allows the app's origin and knows its build
   ([docs/server.md, "Apps and versions"](../../../docs/server.md#apps-and-versions)),
   and the web image has the privacy and support pages
   ([docs/app.md, "The site's pages"](../../../docs/app.md#the-sites-pages)),
   with `APP_CONTACT` in `local.mk` so that they name an address.
2. `https://SITE/privacy.html` and `https://SITE/support.html` answer.
3. A build uploaded with the GitHub run (*Run workflow*, *testflight*
   `toepen`, [docs/app.md, "iOS"](../../../docs/app.md#ios)), with
   `APP_BUILD` raised for each upload.
4. Trader status (EU Digital Services Act), in App Store Connect under
   Business: a trader's address, phone number and email are shown on the
   EU product page.

## App information

| Field | Value |
|---|---|
| Name | Toepjannie |
| Subtitle | Toepen met AI en vrienden |
| Primary language | Dutch |
| Bundle ID | `dev.kroes.toepen` (`APP_ID`) |
| Category | Games; subcategories Card and Board |
| Content rights | No third-party content |
| Privacy Policy URL | `https://SITE/privacy.html` |
| Price | Free |

## Version 0.1.0

| Field | Value |
|---|---|
| Support URL | `https://SITE/support.html` |
| Marketing URL | `https://SITE/` |
| Copyright | 2026 Jaap Kroes |

Promotional text (at most 170 characters):

> Speel toepen wanneer je wilt: tegen AI-spelers op je telefoon, ook zonder internet, of met vrienden aan één tafel. Gratis, zonder reclame en zonder account.

Description:

> Toepen zoals aan de keukentafel, op je telefoon of tablet.
>
> SNEL SPELEN
> Eén tik en je zit aan tafel met AI-spelers. Dat speelt op je toestel zelf, dus ook in het vliegtuig of op de camping zonder bereik.
>
> MET VRIENDEN
> Maak een tafel en deel de code van vier letters of de link. Je vrienden schuiven aan met de app of gewoon in hun browser, met twee tot zes spelers. Lege plaatsen vullen AI-spelers op.
>
> JOUW HUISREGELS
> Speel tot 10 of 15 strafpunten, met of zonder vuile was, armoede, het koningsspel, de boer van de laatste slag en anti-lijntoep. Kies hoe sterk de AI-spelers zijn: makkelijk, normaal of sterk.
>
> LEER VAN DE AI
> Speel je alleen met AI-spelers, dan legt de robot desgewenst je eigen keuzes uit: met welke kaart je de laatste slag het vaakst haalt, of meegaan loont en of een vuile was een bluf is.
>
> SCORE BIJHOUDEN
> Speel je met echte kaarten? De app houdt de strafpunten bij. Iedereen aan tafel kijkt mee op zijn eigen telefoon.
>
> Gratis, zonder reclame en zonder account. De spelregels en de bediening staan in de app.

Keywords (at most 100 characters, comma-separated):

> toepen,kaartspel,kaarten,toep,vuile was,armoede,strafpunten,kaartspellen,offline,vrienden

Google Play's short description (at most 80 characters):

> Toepen tegen AI-spelers, ook offline, of met vrienden. Gratis en zonder reclame.

## Screenshots

`test/ui/toepen-store.mjs` makes them from the app's bundle in Chromium,
into `test/ui/out/store/`: the home screen, a round at the table, the
settings of *Nieuw spel* and a score sheet, each at the two sizes App
Store Connect asks of an app for iPhone and iPad:

- iPhone 6.9": 1320 × 2868
- iPad 13": 2064 × 2752

## App Review information

Sign-in required: no. Notes for the reviewer:

> No account is needed. "Snel spelen" starts a game against AI players at once; it plays on the device, also without a connection. "Nieuw spel" > "Met vrienden spelen" makes a table on our server with a four-letter code; a second device, or the website https://SITE/ in any browser, joins it with "Meedoen" and that code. "Score bijhouden" keeps the score of a game played with real cards. At a table with other people the app sends and shows only fixed reactions (such as 👍 or "Goed gespeeld"), never typed text, and the players may call each other with sound and video, directly between the devices. A tap on a player's name blocks or reports them; the rules of the table are at https://SITE/tafelregels.html. The app is in Dutch: toepen is a Dutch card game.

The contact person, phone number and email are the owner's.

## Age rating

Every question is answered None or No, which gives 4+:

- No violence, horror, sexual content, profanity, drugs, alcohol or
  tobacco, medical information, contests or real-money gambling.
- Simulated gambling: none. Toepen is a trick-taking game in which the
  stake is penalty points; nothing of value is won or lost, and nothing is
  bought.
- Unrestricted web access: no; a link elsewhere opens in Safari.
- Messaging and chat: no; the app sends and shows only fixed reactions,
  no typed text
  ([docs/app.md, "Chat in the app"](../../../docs/app.md#chat-in-the-app)).
  Calls with sound and video go directly between the players' devices.
- User-generated content: what others see of a player is the name chosen
  at the table, at most 20 characters, which passes a word filter
  (`platform/words`), the reactions, and in a call their sound and
  picture. A tap on a name blocks or reports a player, as Guideline 1.2
  asks ([docs/frontend.md, "The player sheet"](../../../docs/frontend.md#the-player-sheet)).
- Advertising: no.

## App privacy

From the privacy page, `web/privacy.html`. Tracking: no. Data collected,
none of it used for tracking, and all of it linked to the player: there is
no account, but the game log keeps the name and the IP address with each
game, and the admin's page finds a player's games by them
([docs/admin.md](../../../docs/admin.md)):

| Apple's data type | What it is | Purposes |
|---|---|---|
| User Content: Gameplay Content | The course of a game on the server: cards, moves, result | App Functionality, Analytics |
| User Content: Other User Content | The name at a table; the names and scores of a score sheet; a report's reason, text and the last lines the person reported typed | App Functionality |
| Identifiers: Device ID | The device key: a random number the app makes, sent at a table and kept with each game, by which a block or a ban holds | App Functionality |
| Diagnostics: Other Diagnostic Data | The kind of device and browser (user-agent) of a game on the server | Analytics |

The IP address is in the game log too, for finding faults and abuse;
Apple asks about it only as a source of location, which it is not here.
Games against the AI in the app send nothing.

## Export compliance

The app uses only the encryption of HTTPS: its Info.plist says
`ITSAppUsesNonExemptEncryption` false (`platform/app/ios/project.yml`),
so App Store Connect asks nothing per build.
