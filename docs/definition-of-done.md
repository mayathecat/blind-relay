# Definition of done

A task is done only when every item that applies is true. Report anything not met, and why.

## Always
- [ ] The change does what the spec (`docs/specs/`) and relevant ADRs say. Anything unclear was asked, not guessed.
- [ ] `make check` passes. The result is reported, including any failures.
- [ ] No test, lint rule, type check or the race detector was disabled, skipped or weakened.
- [ ] Commits are small, follow Conventional Commits, and are on a branch (not `main`).
- [ ] The summary to the human says what was done, what was not, and anything unusual.

## Tests
- [ ] New or changed protocol rules (handshake, admission, replacement, limits, close codes) have unit tests, including edge cases (e.g. a frame of exactly 1 MiB, the handshake arriving right at the timeout).
- [ ] Behaviour seen by peers is covered by an integration test with real WebSocket clients, checking the close code or message they receive.
- [ ] Time-based behaviour (handshake timeout, keep-alive, rate windows) uses short configured values or an injected clock; tests never wait for real production durations.
- [ ] Concurrency is tested: tests run with `-race`, and races such as a replacement during a disconnect are covered.
- [ ] Nothing leaks: after peers disconnect, the channel table is empty and the connection goroutines have ended.
- [ ] A bug fix comes with a test that fails without the fix.

## Security and privacy
- [ ] Payloads are never parsed, stored or logged.
- [ ] Logs contain no relay passes, invite codes, their hashes, full channel IDs or source IPs; the log check tests pass.
- [ ] No identifiers in URLs.
- [ ] No secrets, relay passes, real pass hashes, keys or `.env` files committed; new variables are in `.env.example`.

## Approvals (asked before, per AGENTS.md)
- [ ] New dependencies, protocol changes, default limit or logging changes, new endpoints or storage, and infra firewall/IAM/bundle changes were approved.

## Infra and deployment
- [ ] `cdk synth` passes and infra tests cover the security settings (port 22 not open to all, IPv4 bundle, static IP attached).
- [ ] Scripts and user data are safe to run twice.
- [ ] New config values have defaults from the spec and are in the example config.

## Performance
- [ ] For milestone 4 and later, when the change touches forwarding or connections: the load test result (memory, CPU, channels) is reported.

## Docs
- [ ] The spec or ADRs are updated if behaviour or a decision changed. New decisions are `Proposed` ADRs.
- [ ] `AGENTS.md` is updated if commands changed; new gotchas are added when learned.

## Not part of done
- Deploying. The human deploys; `cdk synth` passing is enough.
