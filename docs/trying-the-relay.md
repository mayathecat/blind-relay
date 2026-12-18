# Trying the relay

Two test peers send plain text through the relay: a CLI (`relay/cmd/peer`) and a browser page (`tools/testpage.html`). They don't encrypt: use them to test the relay, never for real data.

Each side shows what happens: `relay: ready, peer online`, `peer: <message>`, and on close the code and its meaning, e.g. `closed: 4404 host offline`.

## Live relay: CLI host, browser client

1. Get a relay pass for testing: invite yourself, then redeem the code in the terminal you'll start the host from. The pass stays in `$RELAY_PASS` and is never shown (needs `jq`):

   ```sh
   scripts/ssh.sh <profile> sudo relay admin invite -name test-cli -expires 1d
   read -r code   # type or paste the invite code, then Enter
   RELAY_PASS=$(curl -fsS -X POST -H 'Content-Type: application/json' -d "{\"code\":\"$code\"}" https://relay.example.com/v1/redeem | jq -r .pass)
   export RELAY_PASS
   ```

   When you're done testing: `scripts/ssh.sh <profile> sudo relay admin revoke test-cli`.

2. In that terminal, start a host:

   ```sh
   make peer ARGS="-role host -url wss://relay.example.com/v1/connect"
   ```

   It prints `channel: <ID>`. Type a line and press Enter to send it; Ctrl-D disconnects.

3. Open `tools/testpage.html` in a browser (double-click it). Choose `client`, paste the channel ID, Connect, and send messages.

Swap roles to try the page as host: it takes the relay pass in its own field (`printf %s "$RELAY_PASS" | pbcopy` copies it without showing it) and makes a channel ID with New (or on Connect).

## Local relay

`make run` in one terminal, then the same steps without `-url` (the CLI defaults to `ws://127.0.0.1:8080/v1/connect`) and with `RELAY_PASS=dev-pass` instead of an invite. To try invites locally: `cd relay && go run ./cmd/relay admin -config config.dev.json invite -name me`, then redeem at `http://127.0.0.1:8080/v1/redeem`. On the page, change the relay URL to `ws://127.0.0.1:8080/v1/connect`.

## Things to try

- Close the host: the client gets `4404 host offline`.
- Connect a second client on the same channel: the first gets `4409 replaced`; the host sees the peer go offline, then online.
- A wrong or revoked relay pass: `4401` (revoking also closes a connected host with `4401`). A client on a channel without a host: `4404`.
- A line over 1 MiB from the CLI: `4413 frame too large`.
