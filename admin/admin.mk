# The admin's settings (docs/admin.md#deployment), read by the Makefile's admin-*
# targets. Not a game's: the admin is no game, and no game target reads this file.
# After a change: make admin-install.

# Where the admin listens, on loopback only: the reverse proxy forwards its host here
# (with an access list), and local users reach it too, so the admin asks its own
# token. The port rule of the games holds here as well: an odd port P, DEV_PORT
# 10000+P, and no game takes either (scripts/deploy-test checks it).
ADDR = 127.0.0.1:8099
# The admin from source over admin/testdata, for `make admin-dev`.
DEV_PORT = 18099
