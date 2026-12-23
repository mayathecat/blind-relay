# Trying the relay

The sample chat (`examples/chat`, see its README) is the way to try the relay: a host in the terminal and a client in the browser, end-to-end encrypted. Each side shows what happens: `relay: connected`, the other side going online and offline, messages, and on close the code and its meaning, e.g. `closed: 4404 host offline`.

## Local relay

1. In one terminal: `make run`. The dev relay pass is `dev-pass`.
2. In another: `RELAY_PASS=dev-pass make chat`. It prints a pairing link.
3. Open the link in a browser. The page opens from disk (`file://`), keeps the key in its local storage and removes it from the address bar.
4. Type on either side.

To try invites locally: `cd relay && go run ./cmd/relay admin -config config.dev.json invite -name me`, then redeem at `http://127.0.0.1:8080/v1/redeem` (as in step 1 below, with that URL).

## Live relay

1. Get a relay pass for testing: invite yourself, then redeem the code in the terminal you'll start the host from. The pass stays in `$RELAY_PASS` and is never shown (needs `jq`):

   ```sh
   scripts/ssh.sh <profile> sudo relay admin invite -name test-chat -expires 1d
   read -r code   # type or paste the invite code, then Enter
   RELAY_PASS=$(curl -fsS -X POST -H 'Content-Type: application/json' -d "{\"code\":\"$code\"}" https://relay.$RELAY_DOMAIN/v1/redeem | jq -r .pass)
   export RELAY_PASS
   ```

   When you're done testing: `scripts/ssh.sh <profile> sudo relay admin revoke test-chat`.

2. Start the host against the live relay, and open the link it prints:

   ```sh
   make chat ARGS="-url wss://relay.$RELAY_DOMAIN/v1/connect"
   ```

   On a phone, the page has to be served over HTTPS: pass its address with `-page https://…/index.html`.

## Things to try

- Stop the host (Ctrl-D): the page shows `closed: 4404 host offline` and retries until the host is back.
- Open the link in a second tab: the first tab gets `4409 replaced` and stops; the host sees the browser go offline, then online.
- A wrong or revoked relay pass: the host stops with `4401` (revoking also closes a connected host with `4401`).
- `relay admin stats` and `relay admin list` show the open channel and the pass's usage.
