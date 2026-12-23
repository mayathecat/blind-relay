# Relay

A small WebSocket relay that lets two paired devices talk to each other from anywhere: no open ports, no VPN, no account. Both connect out to the relay; it matches them by channel and forwards their frames. The frames are end-to-end encrypted by the devices, so the relay forwards bytes it can't read.

The relay knows two roles, not device types:

- The **host** opens a channel. It needs a relay pass, and it has to stay connected: when it leaves, the channel closes.
- The **client** joins its host's channel. It needs no pass, but it can join only while the host is connected.

The intended use is a Mac as the host, which stays online, and a phone as the client, which connects when it's in use and may drop off when it sleeps. Any device can take either role, though: two phones can pair, but they can only talk while the host phone keeps its app open, because the relay never stores frames for an absent peer.

```
phone (client)  ──wss──▶  relay  ◀──wss──  Mac (host)
                encrypted frames, opaque to the relay
```

It runs as a single Go binary behind Caddy on a $5/month AWS Lightsail instance. In a load test, 1,000 connected peers sending 10 frames per second each lost no frames, with a 99th-percentile latency of 43 ms and about 50 KB of memory per peer ([results](docs/load-test.md#results)).

## How it works

- **Pairing.** The devices share a 32-byte key once, by QR code or link. Each derives the same **channel ID** from it, so they find each other on the relay without the relay ever seeing the key.
- **Admission.** Only hosts with a relay pass open channels, and clients join only while their host is there, so the relay isn't a free meeting point for strangers.
- **Forwarding.** Binary frames are forwarded unchanged to the other side, or dropped if it isn't there: nothing is queued or stored. Text frames are control messages, sent by the relay only: `ready`, and the other side going online or offline.
- **Close codes** tell peers what happened: `4401` invalid pass, `4404` host offline, `4409` replaced by a newer connection, `4429` rate limited, and more ([spec](docs/specs/relay-service-spec.md#close-codes)).

## Privacy and security

- The relay never parses, logs or stores frames. Logs carry metadata only: role, close code, duration, bytes, and an 8-character hash of the channel ID. No passes, invite codes, full channel IDs or IP addresses.
- **Invites instead of shared passwords.** The admin creates a short one-time invite code; the host app redeems it for a relay pass. Nobody, including the admin, ever sees a pass, and the relay stores only hashes. Revoking a name disconnects its hosts at once.
- Rate limits per channel and per source IP, a frame size limit, and a cap on open channels, all configurable.
- TLS from Caddy with Let's Encrypt (the only CA its CAA records allow), automatic security updates, and SSH opened only to the admin's IP while deploying.

## Running it

- **Usage:** `relay admin list` shows each pass's connections and data this month and last month; `relay admin stats` shows what's open right now.
- **Alerts:** email when the instance is down, traffic is on pace to use up the monthly transfer, the CPU is about to be throttled, or Lightsail costs more than budgeted.
- **Backups:** a daily snapshot of the instance, which holds the passes and invites.

## Try it

Needs Go, and Node for the tests. Start a relay locally, then the sample chat in a second terminal:

```sh
make run                         # relay on ws://127.0.0.1:8080/v1/connect
RELAY_PASS=dev-pass make chat    # prints a pairing link: open it in a browser
```

The [sample chat](examples/chat) is a starting point for building on the relay: a Go host in the terminal and a browser client, end-to-end encrypted with AES-GCM, in a few hundred lines. `make check` runs every test, linter and type check.

## Deploy your own

Needs an AWS account, a domain whose DNS is in Route 53, and about $5 a month. The CDK app creates the Lightsail instance, its DNS record, the alarms and a budget; one script then installs the relay and Caddy on the instance. Invite yourself and point the sample chat at `wss://relay.<your domain>/v1/connect`. Steps: [deploying](docs/deploying.md), then [trying the relay](docs/trying-the-relay.md#live-relay).

## Repository

| Path | What |
|---|---|
| `relay/` | The relay: Go, one dependency (`github.com/coder/websocket`). Protocol rules are plain functions, tested without sockets |
| `examples/chat/` | The sample app: Go host and browser client |
| `infra/` | AWS CDK app (Python): Lightsail instance, static IP, DNS, alarms, budget |
| `deploy/`, `scripts/` | What goes on the instance (Caddy, systemd, logrotate) and the scripts that deploy it |
| `docs/` | [Spec](docs/specs/relay-service-spec.md), [architecture decisions](docs/adr), [deploying](docs/deploying.md), [load test](docs/load-test.md) |

Changes start from a written spec in `docs/specs/`, and decisions that shape the architecture are recorded as ADRs in `docs/adr/`.

## How it was built

I designed it and wrote the specs; most of the code was written with [Claude Code](https://claude.com/claude-code), working from those specs and from the conventions in [AGENTS.md](AGENTS.md), and reviewed and tested by me.

## License

[MIT](LICENSE)
