# ADR 0001: Invite codes, a state file and an admin socket

Status: Accepted
Date: 2026-12-18
Spec: `docs/specs/relay-invites-spec.md`

## Context

Relay passes are made by the admin, hashed into a file and deployed with `scripts/deploy.sh`. The admin sees every pass and has to hand it over, and a leaked pass works until it's revoked (the test pass `jhqg…` had to be retired after it was pasted into a chat). AGENTS.md also rules out persistence, other shared state than the channel table, and HTTP endpoints besides `/v1/connect` and `/healthz`.

## Decision

- **Invite codes.** The admin creates a short one-time code, the Mac app redeems it at `POST /v1/redeem` and gets a relay pass it keeps in the Keychain. The admin never sees a pass.
- **State file.** Passes and invites, stored as SHA-256 hashes, live in `/var/lib/relay/state.json` (systemd `StateDirectory`). The relay process is its only writer. Each change is written atomically (temporary file, `fsync`, rename) before it takes effect, so a redemption is never answered with a pass that isn't on disk. `last_used` is kept in memory and saved at most once an hour, or with the next change.
- **Second shared state.** The pass and invite store is shared mutable state next to the channel table, behind one small type. Its rules (issue, redeem, revoke, prune) are plain functions on a value, unit tested without files or sockets.
- **Admin interface.** `relay admin <command>` (a subcommand of the relay binary) talks to the running relay over a Unix socket (`/run/relay/admin.sock`, systemd `RuntimeDirectory`, owned by `relay`, mode `600`); on Linux the relay also checks the peer's UID (root or `relay`). The admin runs it over SSH with `sudo`.
- **No migration.** The hashes file and the `<passes file>` argument of `deploy.sh` go away. After the first deploy the admin invites themselves.
- **Backups.** Lightsail's automatic daily snapshot of the instance (CDK add-on), since `state.json` is the only record of who may use the relay.
- **Client IP.** Rate limits use the last `X-Forwarded-For` value, trusted only on connections from `127.0.0.1` (Caddy). Caddy is configured without `trusted_proxies`, so it replaces any client-sent `X-Forwarded-For` with the real address.

## Consequences

- AGENTS.md changes: the relay has three endpoints, persistent state and two pieces of shared state.
- Losing `state.json` (and its snapshots) means re-inviting every user.
- A redemption whose response is lost in transit uses up the code; the user needs a new invite. Accepted for the beta.
- Redemption is rate-limited on failures only (per IP and overall), so junk requests can block onboarding for at most an hour.
- Snapshots add a small storage cost.
