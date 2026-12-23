# Spec: Sample App, an End-to-End Encrypted Chat

## Goal

A small, readable example of how to build on the relay, for people who want a starting point: a **Go host** (terminal) and a **browser client** (one HTML page) that pair through a link, find each other through the relay and chat with end-to-end encryption. The relay sees only ciphertext.

It shows everything a real app needs from the relay: a pairing key shared out of band, the channel ID derived from it, the host's relay pass, encrypted binary frames, peer status, close codes and reconnecting.

It **replaces the test peers** (`relay/cmd/peer`, `tools/testpage.html`): one set of peers to keep, and they show the intended use. The load generator stays.

## Layout

```
examples/chat/
  README.md        how to run it, and the design below in short
  host/            Go module of its own (copyable): main.go, crypto.go, *_test.go
  web/
    index.html     the client: UI, WebSocket, reconnecting
    chat.js        pairing, channel ID, encryption: no UI, no network
    chat.test.js   node --test, against the shared test vectors
  testdata/
    vectors.json   test vectors both sides check
```

- The host is a separate Go module so it can be copied out without the relay's code. Its dependencies are `github.com/coder/websocket` (already approved) and `rsc.io/qr` (QR codes; no dependencies of its own; `mdp/qrterminal` was considered, but pulls in four more modules); crypto is Go's standard library (`crypto/hkdf`, `crypto/aes`, `crypto/cipher`).
- `chat.js` is a classic script (not a module), so `index.html` works opened straight from disk (`file://`) and from any static host; it also exports for Node, so `node --test` runs its tests without dependencies (Node is already needed for the CDK CLI).

## Pairing

- The host makes a **pairing key** (32 random bytes) on first run and keeps it in `~/.config/relay-chat/key` (mode `600`). `-new-key` makes a new one, which unpairs the old browser.
- It prints a **pairing link**: `<page>#k=<key, base64url>&r=<relay URL>`. The fragment never reaches a server. `<page>` is `-page` (default: the local `web/index.html` as a `file://` URL; for a phone, the copy on GitHub Pages).
- With an `https://` page, the host also prints the link as a QR code (black on white, half blocks, 4-module quiet zone), so a phone's camera opens it. A `file://` link gets no QR code: a phone can't open it.
- **Hosting:** `.github/workflows/pages.yml` publishes `web/` to GitHub Pages on every push to `main` that changes it.
- The page reads the fragment, stores key and relay URL in `localStorage`, and removes the fragment from the address bar (`history.replaceState`). A "Forget" button deletes them.

## Crypto

All keys come from the pairing key with HKDF-SHA256, empty salt, 32 bytes:

| Key | `info` |
|---|---|
| Channel ID (base64url, no padding) | `relay-channel-v1` (as in `relay-service-spec.md`) |
| Host → client | `chat-host-to-client-v1` |
| Client → host | `chat-client-to-host-v1` |

Each message is one binary frame: `nonce (12 random bytes) ‖ AES-256-GCM(key of the direction, nonce, plaintext)`, where `plaintext = sequence (8 bytes, big-endian) ‖ message (UTF-8)`.

- **Random nonces**, so a restarted peer can never reuse one.
- **Sequence:** the sender starts at the current time in microseconds and counts up (`max(last + 1, now)`), so it keeps rising across restarts. The receiver drops a frame whose sequence isn't higher than the highest it has seen since it started, and any frame that doesn't decrypt. It shows `dropped a frame` and goes on.
- AES-GCM, not XChaCha20-Poly1305 (`relay-service-spec.md`, "Requirements on peers"): Web Crypto has AES-GCM built in, XChaCha needs a library.
- **Known limit, stated in the README:** a peer that restarts forgets the highest sequence, so the relay could replay an old frame to it once. A real app would agree on fresh session keys at every connection. Kept out to keep the sample short.
- Messages up to 64 KiB, so a frame stays far below the relay's 1 MiB limit; no chunking.

**Test vectors** (`testdata/vectors.json`), checked by both Go and Node:

- channel ID: key `000102…1f` → `i52BZFYP-wbAnnEYLgpTJfBWSd46IZl2ZueO2F5ZFpA` (from the iPhone PWA spike)
- both direction keys for the same key
- one frame: key, direction, nonce, sequence, message → frame bytes (hex)

## Host (`examples/chat/host`)

```
RELAY_PASS=... go run . [-url wss://relay.example.com/v1/connect] [-page URL] [-new-key]
```

- `-url` defaults to the local relay, `ws://127.0.0.1:8080/v1/connect`. `RELAY_PASS` is required and never printed.
- Prints the pairing link, then status lines (`relay: connected, waiting for the browser`, `peer: online`, `peer: offline`), received messages (`< text`) and close codes with their meaning.
- Each stdin line is sent as a message (if the browser is online; otherwise `not sent: the browser is offline`, since the relay drops frames to an absent peer). Ctrl-D quits.
- Reconnects with exponential backoff, 1 s up to 60 s, with jitter. Stops on `4401` (invalid relay pass), `4400` (a bug) and `4409` (another host with the same key took over), which retrying can't fix.

## Client (`examples/chat/web/index.html`)

- One page, plain HTML, CSS and JavaScript, no build step, no external resources.
- Shows the status (`not paired`, `connecting`, `waiting for the host`, `connected`), the messages both ways, and close codes with their meaning.
- Reconnects like the host. `4404` (host offline) is normal: it keeps retrying with backoff, and at once when the page becomes visible again (a phone unlocked). It stops on `4400` and `4409` (another tab took over, which would otherwise take turns forever) and shows a Reconnect button.
- Same crypto as the host, from `chat.js`.

## Repo changes

- Remove `relay/cmd/peer` and `tools/testpage.html`; the `peer` target in the `Makefile` becomes `chat` (`make chat ARGS="-url …"`).
- `make check`: format, vet and test the host module (`gofmt`, `go vet`, `go test -race`) and `node --test examples/chat/web`.
- `docs/trying-the-relay.md`: rewritten around the chat (live relay and local relay, and the "things to try" with close codes).
- `AGENTS.md`: layout, commands, and that the sample is browser JavaScript and Go (approved).

## Not in scope

- Redeeming an invite in the host: it takes a relay pass from `RELAY_PASS`, as the test peers did; `docs/trying-the-relay.md` shows how to get one.
- More than text: files, history, several browsers per host.

## Tests

- Go and Node: the test vectors; a round trip; a changed byte, the wrong direction key and a replayed or older sequence are rejected; sequences keep rising when the clock goes back.
- Go: the host against an in-process fake relay (an `httptest` WebSocket server): hello with the pass and channel ID, a frame sent and one received, reconnect after a close, stop on `4401`.
- Manual (in the report): local relay with host and page; live relay with the page on a phone, if it's hosted by then.
