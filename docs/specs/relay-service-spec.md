# Relay Service Spec (v0.1, beta)

## Overview

The relay lets a phone and a Mac that were paired with a QR code talk to each other from anywhere, without opening ports on the Mac and without a VPN. Both sides open an outbound WebSocket to the relay; the relay matches them by channel and forwards bytes.

The relay is **untrusted for confidentiality**. All payloads are end-to-end encrypted by the peers. The relay sees only ciphertext and metadata (who connects, when, how much).

### In scope

- The relay server (rendezvous + forwarding)
- Its infrastructure (CDK), TLS, deployment, logging, limits

### Out of scope (separate specs)

- Starter PWA hosting (S3 + CloudFront, wildcard subdomains)
- Pairing UX and QR code format
- End-to-end encryption, HTTP tunnel, "since X" sync (peers' job; see "Requirements on peers" for what the relay assumes)
- Mac host app

## Terms

| Term | Definition |
|---|---|
| **Peer** | A connected party: the **host** (Mac) or a **client** (phone) |
| **Pairing key** | 32-byte secret shared by the host and client via the QR code. Never sent to the relay |
| **Channel ID** | 32 bytes, derived by the peers from the pairing key: `HKDF-SHA256(key, info = "relay-channel-v1")`, base64url. Opaque to the relay |
| **Relay pass** | A per-user secret the Mac app gets by redeeming an invite code (`relay-invites-spec.md`); lets a host use the relay (open channels) |
| **Frame** | One WebSocket message |

## Protocol (v1)

### Endpoint

- `wss://relay.<domain>/v1/connect`
- No identifiers in the URL path or query string (they end up in access logs).

### Handshake

1. The peer opens the WebSocket.
2. Within **5 s**, the peer sends one text frame (JSON):

   ```json
   { "v": 1, "role": "host", "channel": "<channel id>", "pass": "<relay pass>" }
   { "v": 1, "role": "client", "channel": "<channel id>" }
   ```

3. The relay replies with a text frame and keeps the connection, or closes it with a close code:

   ```json
   { "type": "ready", "peer_online": true }
   ```

### Admission rules

- **Host:** accepted only with a valid relay pass. It opens (or re-opens) the channel.
- **Client:** accepted only if the channel's host is currently connected. Otherwise close with `4404 host offline`. This keeps the relay from becoming a free rendezvous for anyone.
- **One connection per role per channel.** A new connection with the same role replaces the old one (the old one is closed with `4409 replaced`). This handles half-dead sockets after a phone sleeps. Only peers can do this, since only they know the channel ID. The other peer stays connected and gets `peer online: false`, then `peer online: true`.
- When the host disconnects, all clients of its channel are closed with `4404 host offline`.

### Forwarding

- **Binary frames are data.** Each binary frame from one peer is forwarded unchanged to the other. The relay never parses or stores them.
- **Text frames are control,** from the relay only. After the handshake, a text frame from a peer closes the connection with `4400 protocol error`.
- If the other peer isn't connected, the frame is **dropped**. No queuing, no storage.
- A peer that doesn't accept a forwarded frame within **10 s** (write timeout) is disconnected, so a slow peer can't stall the sender.
- **Peer status:** when the other side connects or disconnects, the relay sends `{ "type": "peer", "online": true | false }`.

### Keep-alive

- The relay sends a WebSocket ping every **25 s**. No pong within **10 s** closes the connection.
- Peers reconnect with exponential backoff (1 s up to 60 s, with jitter).

### Close codes

| Code | Meaning |
|---|---|
| 4400 | Protocol error (bad hello, unknown version, text frame from a peer) |
| 4401 | Invalid relay pass |
| 4404 | Host offline |
| 4408 | Handshake timeout |
| 4409 | Replaced by a newer connection with the same role |
| 4413 | Frame too large |
| 4429 | Rate limit exceeded, or the relay is full (open channels) |

## Limits (initial values, configurable)

| Limit | Value |
|---|---|
| Max frame size | 1 MiB (peers chunk larger payloads) |
| Bytes per channel | 50 MiB/min, each direction |
| Frames per channel | 100/s, each direction |
| Handshakes per source IP | 30/min |
| Open connections per source IP | 20 |
| Open channels in total | 1,000 |
| Idle connection (no data) | none: keep-alive only; the phone decides when to disconnect |

- Going over a channel limit (bytes or frames) closes only the sending connection with `4429`. A client's host stays and gets `peer online: false`; a host's client is closed with `4404`, as whenever the host leaves.
- Going over a source IP limit, or a new channel when all are in use: the relay accepts the WebSocket, then closes it with `4429` (browsers can't see the HTTP status of a refused upgrade, but they see close codes).
- The source IP is the last address in `X-Forwarded-For` on connections from Caddy (`127.0.0.1`), otherwise the TCP peer address. Caddy has no `trusted_proxies`, so it replaces a client's own `X-Forwarded-For` with the client's address (`deploy/check-caddy-xff.sh` checks this).

## Requirements on peers (informative)

What the relay's design assumes; enforced by the peers, not the relay:

- Every binary frame is encrypted and authenticated (AEAD, e.g. XChaCha20-Poly1305), with a separate key per direction derived from the pairing key.
- Each frame carries a counter, so replayed or reordered frames are rejected.
- Payloads larger than 1 MiB are chunked.
- Dropped frames are expected: after reconnecting, the client asks the host for everything since its last known message.

## Security

- **TLS only.** Port 80 only redirects to 443 and serves ACME challenges.
- **Relay passes** are 32 random bytes, sent as base64url without padding. The admin never sees one: they create a one-time invite code (`sudo relay admin invite`), the Mac app redeems it at `POST /v1/redeem` and gets the pass. The relay stores only SHA-256 hashes of passes and codes, in its state file. Revoking (`sudo relay admin revoke <name>`) closes the name's hosts with `4401`. See `relay-invites-spec.md` and ADR 0001. Usage per pass (monthly totals) and the live view (`relay admin stats`): `relay-usage-spec.md` and ADR 0002.
- **No payload logging, ever.**
- **Logging minimal metadata:**
  - Per connection: time, role, close code, duration, bytes in/out, and the first 8 characters of `SHA-256(channel ID)`. No full channel IDs, no relay passes. A connection that drops without a close frame is logged with `1006`.
  - Per redemption and admin command: time, action, name, result. Never invite codes, relay passes or their hashes.
  - The relay writes JSON lines to stdout; systemd appends them to `/var/log/relay/relay.log`, and logrotate keeps them.
  - Source IPs only in rate-limiting state (in memory), not in logs.
  - Logs kept for **7 days**.
- The service runs as an unprivileged user that can write only its state directory (`/var/lib/relay`) and admin socket (`/run/relay`).
- The OS applies security updates automatically (`unattended-upgrades`) and reboots when one needs it, at 03:00 UTC. Peers reconnect after the reboot (1–2 minutes).
- SSH: key-only, no passwords. Closed, and opened to the admin's IP only while deploying.

## Implementation

- **Language:** Go. A single static binary, mature WebSocket support (e.g. `github.com/coder/websocket`), low memory per connection.
- **TLS:** Caddy in front of the relay, with automatic Let's Encrypt certificates. The relay listens on `127.0.0.1` only.
- **State:** the channel table, in memory only: a restart drops all connections; the peers reconnect. Relay passes (with their monthly usage) and invites, in `/var/lib/relay/state.json` (the relay is its only writer).
- **Config:** one JSON file (`/etc/relay/config.json`, read with Go's standard library): limits, timeouts, the state file and the admin socket.
- **Binary:** `relay serve` runs the relay, `relay admin` manages passes and invites over the admin socket, `relay help` shows the commands.
- **HTTP endpoints:** `GET /v1/connect`, `POST /v1/redeem`, and `GET /healthz`, which returns 200 (through Caddy). No others.

## Infrastructure

### Sizing: Lightsail

A **$5/month Lightsail Linux bundle with public IPv4** (0.5 GB memory, 2 vCPUs, 20 GB SSD, 1 TB transfer) is enough for the beta:

- The relay is I/O-bound and stateless. A Go process handling a few hundred idle WebSockets needs well under 100 MB.
- Transfer: both inbound and outbound count towards the allowance, and every forwarded byte is counted twice (in and out). So 1 TB allows about 500 GB of payload a month.
- **Not the IPv6-only bundles,** even though they're cheaper: many home and mobile networks still have no IPv6, so phones couldn't connect.
- **Upgrade path:** the $7 bundle (1 GB memory, 2 TB transfer) through a snapshot, if memory or transfer runs short.
- **Region:** the one closest to the users, from `RELAY_REGION` (default `us-east-1`). Note that some regions (e.g. Mumbai, Sydney, São Paulo) halve the transfer allowance.
- **Chosen:** bundle `nano_3_0` (full 1 TB transfer in the regions above, checked 2026-12-17).

Prices and bundles as listed on https://aws.amazon.com/lightsail/pricing/ on 2026-12-17.

### CDK

- **CDK app in Python** (`aws-cdk-lib`).
- Lightsail has only L1 constructs (`aws_lightsail.CfnInstance`, `CfnStaticIp`). That's sufficient here.
- Two stacks: `RelayBudget` in `us-east-1` holds only the monthly budget (see the alerts spec). `Relay`, in the region above, holds the rest:
  - `CfnInstance` `relay`: Ubuntu 24.04 LTS blueprint, the bundle above, the region's default key pair (never used: see deploying), firewall ports 80 and 443 open to all (IPv4 and IPv6). Port 22 is closed.
  - `CfnStaticIp` `relay-ip`, attached to the instance, so the address survives instance replacement. Kept when the stack is deleted (an unattached static IP is billed).
  - No user data: the deploy script sets up the instance.
  - A daily automatic snapshot at 02:00 UTC: the backup of `state.json`.
  - Email alerts (Lightsail alarms and a monthly budget) for cost, heavy traffic, outages and CPU throttling. See `docs/specs/relay-alerts-spec.md`.
- **DNS:** the relay is `relay.<domain>` for a domain with its DNS in Route 53 (`RELAY_DOMAIN`, see `.env.example`), or `relay.<static IP with dashes>.sslip.io` without one (`optional-domain-spec.md`). With a domain, the stack imports its hosted zone (`RELAY_ZONE_ID`; never creates one) and adds an `A` record to the static IP and the apex CAA records (`issue letsencrypt.org`, `issue amazon.com`, `issuewild amazon.com`). Caddy uses Let's Encrypt only.
- **CDK creates the infrastructure only.**

### Deploying

`scripts/deploy.sh <aws-profile>`, run by the admin. It's idempotent: every run brings the instance to the same state.

1. Cross-compiles the relay for Linux.
2. Opens port 22 to the admin's current IP only, and closes it again when it ends, also on failure.
3. Gets a short-lived SSH key from Lightsail (`get-instance-access-details`). No long-lived SSH key exists. Lightsail returns no host keys, so the first deploy records the instance's host key on the admin's machine (`~/.config/relay/known_hosts`) and later deploys refuse a different one.
4. Copies the binary, `config.json`, the Caddyfile, the systemd unit and the logrotate config, then runs `deploy/setup.sh` on the instance, which installs Caddy and `unattended-upgrades` if missing, creates the `relay` user, puts the files in place and restarts the services.
5. Checks `https://<host>/healthz`.

Relay passes and invites aren't deployed: they live in the relay's state file on the instance, managed with `sudo relay admin` (through `scripts/ssh.sh`).

On the instance:

- The relay runs as the `relay` user, with write access only to `/var/lib/relay` (its state) and `/run/relay` (its admin socket): systemd writes its stdout to `/var/log/relay/relay.log`; logrotate rotates it daily and keeps 7.
- Memory (about 400 MB usable): services the relay doesn't need are masked (`multipathd`, `snapd`, `networkd-dispatcher`, `fwupd`; the SSM agent snap is disabled), and a 1 GB swap file is a safety net (`vm.swappiness = 10`).
- Caddy proxies `/v1/connect`, `/v1/redeem` and `/healthz` to the relay and answers everything else with 404. It writes no access logs.

## Testing

- **Unit tests:** handshake validation, admission rules, replacement, limits, close codes.
- **Integration tests** with real WebSocket clients:
  - host + client exchange binary frames in both directions
  - a client without a host is refused (4404)
  - a host disconnecting closes its clients
  - a second host connection replaces the first (4409)
  - oversized frames (4413) and rate limits (4429)
  - frames to an absent peer are dropped, and a peer status message is sent
- **Load test:** 500 concurrent channels with small frames; record memory and CPU on the target bundle.
- **Log check:** run the integration tests and confirm the logs contain no payloads, relay passes, invite codes, their hashes, full channel IDs or source IPs.

## Milestones

1. Relay with handshake, forwarding and close codes, tested locally
2. Limits and logging
3. CDK stack, Caddy, deployment script, `relay.<domain>` live
4. Load test on the Lightsail bundle
5. A tiny test page (browser) and CLI peer to send frames through the deployed relay

## Open questions

- Domain name for the relay (and the starter PWA)
- More than one client per channel (e.g. phone and iPad)? v1 allows one.
- Should a client be allowed to wait for the host (instead of 4404), e.g. to wake it later? Not in v1.
