# Toepen, https://toepen.kroes.dev/: the settings of `make … GAME=toepen`.
# Plain `=`: a variable of the same name in the shell's environment does not change
# a build, one on make's command line does (`make quadlet GAME=toepen ADDR=…`).
# After a change: make install GAME=toepen && make deploy GAME=toepen.

# The game's name, in the unit descriptions and the 404 page's title ("Niet gevonden
# - Toepen"); scripts/pod-check expects it as the <title> and the manifest's name
# of games/toepen/web/.
TITLE = Toepen
# The 404 page's way back: "Terug naar toepen".
VERB = toepen
# Public host name. The reverse proxy terminates TLS for it and forwards to ADDR.
SITE = toepen.kroes.dev
# Where the pod listens. Loopback, because the proxy runs on the same machine; see
# docs/deployment.md#reverse-proxy before changing it. The port rule of every game:
# an odd port P here, DEV_PORT 10000+P and E2E_PORT 10001+P (scripts/deploy-test
# checks it).
ADDR = 127.0.0.1:8095
# The server from source, for `make dev` and `make e2e`; clear of the installed pods.
DEV_PORT = 18095
E2E_PORT = 18096
# What `make e2e` plays against it, given the server's http://127.0.0.1:E2E_PORT.
E2E_SIM = test/e2e/toepen.mjs
# The app (docs/app.md): its name under the icon and in the stores, and its ID on
# Android and iOS, which can never change after the first upload to a store.
APP_NAME = Toepjannie
APP_ID = dev.kroes.toepen
# Its release: the version people see, and the build number, which each upload to a
# store raises by one (Android's versionCode, iOS's build).
APP_VERSION = 0.1.0
APP_BUILD = 3
# Free on every store: no subscription and no limits (docs/app.md#a-free-app).
APP_FREE = yes
# No chat in the iOS app (docs/app.md#chat-in-the-app).
APP_NO_CHAT = ios
