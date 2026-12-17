# Trying the relay

Two test peers send plain text through the relay: a CLI (`relay/cmd/peer`) and a browser page (`tools/testpage.html`). They don't encrypt: use them to test the relay, never for real data.

Each side shows what happens: `relay: ready, peer online`, `peer: <message>`, and on close the code and its meaning, e.g. `closed: 4404 host offline`.

## Live relay: CLI host, browser client

1. In a terminal, start a host with one of your relay passes (from `~/.config/relay/passes`, the pass itself, not its hash):

   ```sh
   read -rs RELAY_PASS && export RELAY_PASS   # paste the pass, then Enter
   make peer ARGS="-role host -url wss://relay.203-0-113-10.sslip.io/v1/connect"
   ```

   It prints `channel: <ID>`. Type a line and press Enter to send it; Ctrl-D disconnects.

2. Open `tools/testpage.html` in a browser (double-click it). Choose `client`, paste the channel ID, Connect, and send messages.

Swap roles to try the page as host: it takes the relay pass in its own field and makes a channel ID with New (or on Connect).

## Local relay

`make run` in one terminal, then the same steps without `-url` (the CLI defaults to `ws://127.0.0.1:8080/v1/connect`) and with `RELAY_PASS=dev-pass`. On the page, change the relay URL to `ws://127.0.0.1:8080/v1/connect`.

## Things to try

- Close the host: the client gets `4404 host offline`.
- Connect a second client on the same channel: the first gets `4409 replaced`; the host sees the peer go offline, then online.
- A wrong relay pass: `4401`. A client on a channel without a host: `4404`.
- A line over 1 MiB from the CLI: `4413 frame too large`.
