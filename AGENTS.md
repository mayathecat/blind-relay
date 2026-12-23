# AGENTS.md

A WebSocket relay that lets a paired phone and Mac talk from anywhere. Both peers connect out to the relay; it matches them by channel and forwards encrypted binary frames it can't read. Spec: `docs/specs/relay-service-spec.md`.

## Conventions

Generic:
- I like minimalism: Keep things simple, aka KISS.
- A consequence of KISS is that whenever you make a change, try to simplify; do not just keep grow software by keep adding new things.
- I like functional programming paradigm: Minimize mutation.
- Use idempotency when needed.
- Be concise and to the point when talking to me: short answers, no filler.

Project:
- The relay is Go, the infrastructure is a Python CDK app, the sample chat is Go and browser JavaScript (no build step, no npm dependencies). Nothing else without asking.
- Keep protocol rules (handshake validation, admission, close codes, limits) as plain functions, separate from the WebSocket I/O, so they can be unit tested without sockets.
- Shared state is only the in-memory channel table (`hub`) and the pass and invite store (`store`, saved to the state file). Keep each behind its one small type; don't add other shared mutable state. State rules (redeem, revoke, prune) are plain functions on the `State` value.
- Timeouts, intervals and limits come from config, never hard-coded, so tests can use short values.

## Layout

- `relay/`: Go module for the relay: the `relay` package at its root (tests next to the code, in `*_test.go`), the binary in `cmd/relay` (`relay serve`, `relay admin`, `relay help`).
- `infra/`: CDK app, two stacks: `Relay` (in `RELAY_REGION`: Lightsail instance, static IP, DNS records in the imported zone of `RELAY_DOMAIN` if set, email alarms) and `RelayBudget` (the monthly budget, in `us-east-1`: CloudFormation lacks budgets in some regions).
- `deploy/`: what goes on the instance: `setup.sh`, the Caddyfile, the systemd unit, the logrotate config, `measure.sh` (load test).
- `scripts/`: `deploy.sh`, `ssh.sh` (run a command on the instance), `host.sh` (print the relay's host name), and `instance.sh`, the instance details and SSH access they share.
- `relay/cmd/loadtest`: the load generator.
- `examples/chat/`: the sample app, an end-to-end encrypted chat: a Go host (`host/`, its own module) and a browser client (`web/`, published to GitHub Pages by `.github/workflows/pages.yml`). Both check `testdata/vectors.json`. Spec: `docs/specs/sample-chat-spec.md`.
- `docs/`: spec, ADRs, definition of done.

## Commands

Root:
- Install the infra dependencies: `make install`
- Everything (relay and the chat host: format, vet, tests with the race detector; the chat page: `node --test`; infra: lint, types, tests, `cdk synth`; shell syntax): `make check`. Run this before declaring any task done and report the result, including failures.
- One part only: `make check-relay`, `make check-chat`, `make check-infra`.
- Run the relay locally on `ws://127.0.0.1:8080/v1/connect` (`relay/config.dev.json`; the dev relay pass is `dev-pass`; state in `relay/dev/`): `make run`. Admin commands against it: `cd relay && go run ./cmd/relay admin -config config.dev.json help`.
- Build the Linux binary for the instance (`relay/bin/relay`): `make build`.
- Deploy (humans only): `scripts/deploy.sh <aws-profile>`. Needs the AWS CLI and `jq`. Every `cdk` command needs `ALERT_EMAIL`; `RELAY_DOMAIN` and `RELAY_ZONE_ID` are optional together (without them the relay is `relay.<IP>.sslip.io`, no DNS records), and `RELAY_REGION` defaults to `us-east-1` (`.env.example`). The scripts use `RELAY_DOMAIN` and `RELAY_REGION`. `make check` sets placeholders.
- Manage relay passes (humans only): `scripts/ssh.sh <aws-profile> sudo relay admin help` (invite, list, revoke, stats).
- Check that Caddy hides forged `X-Forwarded-For` headers (needs Docker; run after changing the Caddyfile): `deploy/check-caddy-xff.sh`.
- Run a command on the instance (humans only): `scripts/ssh.sh <aws-profile> <command>`.
- The relay's host name, for the docs' commands: `export RELAY_HOST=$(scripts/host.sh <aws-profile>)`.
- Sample chat: `RELAY_PASS=... make chat` (host, local relay by default; `ARGS="-url ..."` for another), then open the pairing link it prints: `README.md`, "Try it locally".
- Load test (humans only, against the live relay): `docs/load-test.md`. Against a local relay: `RELAY_PASS=... make loadtest ARGS="-url ws://..."`.

Relay (run from `relay/`):
- Format: `gofmt -l .` (must print nothing) and `gofmt -w .`
- Vet: `go vet ./...`
- Tests: `go test -race ./...`

Infra (run from `infra/`):
- Install: `uv sync` and `npm ci` (the CDK CLI)
- Lint and format: `uv run ruff check .` and `uv run ruff format .`
- Types: `uv run mypy`
- Tests: `uv run pytest`
- Synthesize: `ALERT_EMAIL=admin@example.com RELAY_DOMAIN=example.com RELAY_ZONE_ID=Z0000000000EXAMPLE npx cdk synth`, and without the domain (never `cdk deploy` or `cdk destroy`)

Update these commands when the Makefile changes.

## How to work on a task

1. Read the spec in `docs/specs/`. If it's ambiguous or contradicts the code or an ADR, stop and ask instead of guessing.
2. Read the relevant ADRs in `docs/adr/` before changing anything they cover.
3. Make a short plan before editing more than two files.
4. Keep changes scoped to the task. Note unrelated problems in the summary instead of fixing them.
5. When a task requires a new architectural decision, draft an ADR in `docs/adr/` with status `Proposed` and ask for approval. Never change an `Accepted` ADR; write a new one that supersedes it.
6. Commit messages follow Conventional Commits (`feat:`, `fix:`, `docs:`, `test:`, `chore:`).
7. Work on a branch; never commit directly to `main`. Merge into `main` only when asked, with a fast-forward (`git merge --ff-only`) so each commit is kept as is. Keep commits small and meaningful so they are worth keeping. Squash only when a branch has messy in-between commits (e.g. "wip", "fix typo"), and say so before merging.

## Boundaries

Ask first:
- Adding a dependency (state the package, why, and the alternative you considered). Approved already: `github.com/coder/websocket` (relay and chat host), `rsc.io/qr` (chat host), `aws-cdk-lib` (infra).
- Changing the protocol: endpoint, handshake, control messages, close codes or their meaning. Peers depend on it; a breaking change needs a new version (`v: 2`).
- Changing default limits, or what gets logged.
- Adding any persistence, storage or new HTTP endpoint (the relay has only `/v1/connect`, `/v1/redeem` and `/healthz`, and stores only `state.json`).
- Changing the Lightsail bundle, firewall ports, DNS or IAM in `infra/`.

Never:
- Run `cdk deploy`, `cdk destroy`, `scripts/deploy.sh`, `scripts/ssh.sh`, or anything that changes real AWS resources or the instance. The human deploys.
- Log, store or parse payloads (binary frames). Never log relay passes, invite codes, their hashes, full channel IDs or source IPs.
- Commit secrets, relay passes, real pass hashes files, SSH keys or `.env` files. Add new variables to `.env.example` and config fields to `relay/config.example.json`.
- Disable, skip or weaken a test, lint rule, type check or the race detector to make it pass. Fix the code, or report that you couldn't.
- Edit generated files (`cdk.out/`). Change the source and regenerate.

## Gotchas

- Replacement races: when a connection is replaced (`4409`), the old connection's cleanup must not remove the new one from the channel table. Compare the connection itself, not just the role.
- A host disconnecting closes its clients with `4404`; a client disconnecting only sends `peer online: false` to the host.
- After the handshake, any text frame from a peer is a protocol error (`4400`). Only the relay sends text frames.
- Frames to an absent peer are dropped, never queued. Don't let a slow peer block the sender or grow memory: a full send buffer drops or closes, it doesn't wait forever.
- In `coder/websocket`, an expired context on `Read` or `Write` closes the connection with the library's own code. To close with one of ours (e.g. `4408`), use a timer that calls `Close`. Likewise its read limit closes with `1009`, so the read limit is off and `readFrame` enforces `max_frame_bytes` with `4413`.
- Every connection's goroutines must end when it closes. Tests should check the channel table is empty after all peers leave.
- No identifiers in URLs (path or query): they end up in access logs, including Caddy's.
- The relay listens on `127.0.0.1` only; Caddy terminates TLS in front of it.
- Log the channel only as the first 8 characters of `SHA-256(channel ID)`. The log check test enforces the rules above.
- Lightsail has only L1 constructs in CDK (`CfnInstance`, `CfnStaticIp`). Use an IPv4 bundle, never an IPv6-only one (many phones have no IPv6).
- Port 22 is open only to the admin's IP. Never open it to `0.0.0.0/0`.
- CDK creates the infrastructure only. The binary is deployed by `scripts/deploy.sh`, which must be safe to run twice.
- The instance has no user data: `deploy/setup.sh` sets it up on every deploy, so it must stay idempotent. Test it in an `ubuntu:24.04` container (stub `systemctl`) before asking for a deploy.
- With a domain, its hosted zone is imported by ID (`RELAY_ZONE_ID`), never created: a new zone gets other name servers and nothing resolves.
- The apex CAA record set lives in the `Relay` stack. Other stacks add their CAA values to it instead of creating their own (a name has only one CAA record set). Caddy uses Let's Encrypt only, which the CAA records allow; don't loosen them without asking.
- Lightsail resources have fixed names (`relay`, `relay-ip`; also in `scripts/deploy.sh`). A change that makes CloudFormation replace the instance fails until the name changes too.
- Relay passes and invites live only in `/var/lib/relay/state.json` on the instance (backed up by the daily snapshot). A change is written to disk (atomically) before it takes effect; a redemption never returns a pass that isn't saved.
- Source IPs: `X-Forwarded-For` is trusted only on connections from `127.0.0.1`. Never add `trusted_proxies` to the Caddyfile (`make check` refuses it): Caddy then passes on client-sent addresses.
- In `coder/websocket`, `Close` waits up to 5 s for the close handshake. Closing another connection (replace, revoke) happens in a goroutine, so the caller isn't blocked.
- Unix socket paths are limited to about 100 bytes: tests put sockets in a short `os.MkdirTemp` directory, not `t.TempDir()`.

## Where to look

- Spec: `docs/specs/relay-service-spec.md` (protocol, limits, security, infrastructure, milestones, open questions)
- Architecture decisions: `docs/adr/`
- Definition of done: `docs/definition-of-done.md`
- Deploying (the human's steps): `README.md`, "Deploy your own"; running the relay afterwards: `docs/running.md`
- Load test steps and results: `docs/load-test.md`
