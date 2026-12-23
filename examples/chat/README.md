# Sample app: an end-to-end encrypted chat

A starting point for building on the relay: a **host** in the terminal (Go) and a **client** in the browser (one HTML page, plain JavaScript) chat through the relay. The relay matches them by channel and forwards their frames, but it only ever sees ciphertext.

```
terminal (host)  ──wss──▶  relay  ◀──wss──  browser (client)
                 encrypted frames, opaque to the relay
```

## Try it

From the repo root, with a relay running locally (`make run`; its dev relay pass is `dev-pass`):

```sh
RELAY_PASS=dev-pass make chat
```

The host prints a pairing link. Open it in a browser and type on either side. Against another relay: `make chat ARGS="-url wss://relay.example.com/v1/connect"`. For a phone, add `-page https://mayathecat.github.io/blind-relay/`, where GitHub Pages serves `web/` (`.github/workflows/pages.yml`): the host then also prints the link as a QR code for the phone's camera.

## How it works

1. **Pairing.** The host makes a 32-byte pairing key on first run (kept in `~/.config/relay-chat/key`; `-new-key` replaces it) and prints a link: `index.html#k=<key>&r=<relay URL>`. The key travels in the URL fragment, which browsers never send to a server. The page keeps it in local storage and removes it from the address bar.
2. **Channel.** Both sides derive the same channel ID from the key (HKDF-SHA256, info `relay-channel-v1`), so they find each other on the relay without telling it the key.
3. **Relay pass.** Only the host needs one (`RELAY_PASS`): it opens the channel. The client may join only while its host is connected.
4. **Encryption.** Each direction has its own AES-256-GCM key, also derived from the pairing key. A frame is `random nonce (12 bytes) ‖ AES-GCM(sequence number (8 bytes) ‖ message)`. The sequence number starts at the current time in microseconds and only rises; a receiver drops frames that don't decrypt or whose sequence isn't higher than the last one, so the relay can't change, reorder or replay messages unnoticed.
5. **Staying connected.** Both sides reconnect with exponential backoff (1 s to 60 s, with jitter) and show the relay's close codes. The page also reconnects at once when it becomes visible again (a phone unlocked).

The relay drops frames to an absent peer, so each side sends only while the other is online.

## Files

- `host/crypto.go` and `web/chat.js`: the same pairing, channel and frame code in Go and JavaScript. `testdata/vectors.json` makes sure they agree: `host/crypto_test.go` and `web/chat.test.js` (`node --test`) both check it.
- `host/main.go`: the terminal host. `host/main_test.go` runs it against a fake relay.
- `host/qr.go`: draws the pairing link as a QR code in the terminal, with `rsc.io/qr`.
- `web/index.html`: the page. No build step and no external resources; it works opened from disk.

## Limits

Kept out to keep the sample short; a real app would add them:

- **Session keys.** A peer that restarts forgets the last sequence number it saw, so the relay could replay one old frame to it. A real app agrees on fresh keys at every connection (for example with an X25519 exchange authenticated by the pairing key).
- **Several clients, history, files.** One browser per host, text only, nothing stored.
- A **Content Security Policy** for the hosted page.
