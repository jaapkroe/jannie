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
   and the web image has the privacy, support and rules pages
   ([docs/app.md, "The site's pages"](../../../docs/app.md#the-sites-pages)),
   with `APP_CONTACT` in `local.mk` so that they name an address.
2. `https://SITE/privacy.html`, `https://SITE/support.html` and
   `https://SITE/tafelregels.html` answer.
3. The admin runs with its notifications, `ADMIN_NTFY_URL` and
   `ADMIN_NTFY_TOKEN` in `local.mk` (and `ADMIN_NTFY_HOST` for an ntfy
   server on this machine) and `make admin-install`
   ([docs/admin.md, "Notifications"](../../../docs/admin.md#notifications)):
   it bans by the reports and tells the owner of each one
   ([docs/admin.md, "Bans"](../../../docs/admin.md#bans)).
4. A build uploaded with the GitHub run (*Run workflow*, *testflight*
   `toepen`, [docs/app.md, "iOS"](../../../docs/app.md#ios)), with
   `APP_BUILD` raised for each upload.
5. Trader status (EU Digital Services Act), in App Store Connect under
   Business > Agreements > Compliance, for the whole account: not a
   trader. Toepjannie earns nothing: no price, no ads, no purchases, no
   support button. A paid app needs trader status first, for which Apple
   verifies an address, phone number and email, shown on the EU product
   page, and a business record of the name and address.
6. Availability: the Netherlands and Belgium (Pricing and Availability;
   in Google Play, Countries/regions), with new countries not added
   automatically. Other countries of the European Union can be added
   later without a new build. Outside the Union, several US states and
   other countries require an age check through the store (Apple's
   Declared Age Range, Google's Play Age Signals), which the app does not
   do.

## App information

| Field | Value |
|---|---|
| Name | Toepjannie |
| Subtitle | Toepen met AI en vrienden |
| Primary language | Dutch |
| Bundle ID | the app's ID, `APP_ID_toepen` in `local.mk` ([deployment.md](../../../docs/deployment.md#the-apps-ids)) |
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

- iPhone with Dynamic Island, medium display (6.3"): 1206 × 2622
- iPad 13": 2064 × 2752

## App Review information

Sign-in required: no. Notes for the reviewer:

> No account is needed. "Snel spelen" starts a game against AI players at once; it plays on the device, also without a connection. "Nieuw spel" > "Met vrienden spelen" makes a table on our server with a four-letter code; a second device, or the website https://SITE/ in any browser, joins it with "Meedoen" and that code. "Score bijhouden" keeps the score of a game played with real cards. A table is found only by its code: there is no list of tables and no matchmaking. At a table with other people the app sends and shows only fixed reactions (such as 👍 or "Goed gespeeld"), never typed text; names pass a word filter; and the players may call each other with sound and video, directly between the devices. Before the first table with others, the player accepts the rules of the table (https://SITE/tafelregels.html): no abusive, offensive or sexual behaviour, in words or images, and whoever does it is kept out. To test blocking and reporting: open a table on this device, join it from the website on a second device or browser, then tap the other player's name on their seat, in a reaction, or under ⋯ > "Spelers aan tafel" (on a wide screen, the "Spelers aan tafel" button by the reactions). "Blokkeren" hides that player at once: their reactions, their sound and picture, both ways. "Melden…" sends a report to the developer, with the last lines that player sent, and blocks them too; the developer gets a notification of every report. A player reported by two different players is banned automatically by their device key: they can no longer create or join a table, nor come back to one after a lost connection. The developer can also ban a player, or lift a ban, by hand. The app is in Dutch: toepen is a Dutch card game.

The contact person, phone number and email are the owner's.

## Age rating

Every question is answered None or No but Messaging and Chat, which
Apple's table lists at 4+ (take the rating App Store Connect computes):

- No violence, horror, sexual content, profanity, drugs, alcohol or
  tobacco, medical information, contests or real-money gambling.
- Simulated gambling: none. Toepen is a trick-taking game in which the
  stake is penalty points; nothing of value is won or lost, and nothing is
  bought.
- Unrestricted web access: no; a link elsewhere opens in Safari.
- Messaging and Chat: yes. Apple counts voice and video chat, and the
  players at a table call each other with sound and video, directly
  between their devices. They send each other only fixed reactions, no
  typed text
  ([docs/app.md, "Chat in the app"](../../../docs/app.md#chat-in-the-app)).
- User-Generated Content: no; nothing players make is distributed beyond
  the table they share by its code. What others at the table see of a
  player is the name chosen there, at most 20 characters, which passes a
  word filter (`platform/words`), the reactions, and in a call their sound
  and picture. A tap on a name blocks or reports a player, as Guideline
  1.2 asks ([docs/frontend.md, "The player sheet"](../../../docs/frontend.md#the-player-sheet)).
- Advertising: no.
- Parental controls and age assurance: none in the app.

## App privacy

From the privacy page, `web/privacy.html`. Tracking: no. Data collected,
none of it used for tracking, and all of it linked to the player: there is
no account, but the game log keeps the name and the IP address with each
game, and the admin's page finds a player's games by them
([docs/admin.md](../../../docs/admin.md)):

| Apple's data type | What it is | Purposes |
|---|---|---|
| User Content: Gameplay Content | The course of a game on the server: cards, moves, result | App Functionality, Analytics |
| User Content: Other User Content | The name at a table; the reactions at a table, kept while the table lasts; the names and scores of a score sheet; a report's reason, text and the last lines the person reported sent | App Functionality |
| Identifiers: Device ID | The device key: a random number the app makes, sent at a table and kept with each game, by which a block or a ban holds | App Functionality |
| Diagnostics: Other Diagnostic Data | The kind of device and browser (user-agent) of a game on the server | Analytics |

The IP address is in the game log too, for finding faults and abuse, and
in the web server's access log, with the time, the page and the browser,
kept for at most twelve months; Apple asks about it only as a source of
location, which it is not here. A report reaches the owner on the
admin's page and as a notification through the owner's own ntfy server,
no third party. Games against the AI in the app send nothing. Sound and picture of a call
go directly between the devices, encrypted by WebRTC: not collected.

## Google Play

The same listing texts; the Play Console's App content questions:

- Target audience: 13 and older (13–15, 16–17, 18+). Under 13 would bring
  the Families policy.
- Content rating (IARC): no violence, sexuality, language, controlled
  substances or gambling; Users Interact: yes (reactions, calls); Shares
  Location: no; Digital Purchases: no.
- Ads: no. App access: everything without an account.
- Data safety: data is encrypted in transit, nothing is shared with third
  parties, and a player may ask the contact address to delete their data.
  Collected, not shared:

| Play's data type | What it is | Purposes |
|---|---|---|
| Personal info: Name | The name at a table (a nickname) and on a score sheet | App functionality |
| Messages: Other in-app messages | The reactions at a table, kept while the table lasts; a report's text and the reported player's last lines | App functionality; Fraud prevention, security, and compliance |
| App activity: Other actions | The course of a game on the server | App functionality, Analytics |
| App info and performance: Diagnostics | The kind of device and browser (user-agent) | Analytics |
| Device or other IDs | The device key, and the IP address, kept with each game; a block or ban holds by them | Fraud prevention, security, and compliance |

  Camera and microphone (the permissions `CAMERA` and `RECORD_AUDIO`, for
  calls): their sound and picture go directly between the devices and are
  not collected.

## Export compliance

The app uses only the encryption of HTTPS: its Info.plist says
`ITSAppUsesNonExemptEncryption` false (`platform/app/ios/project.yml`),
so App Store Connect asks nothing per build.
