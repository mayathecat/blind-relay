# Spec: Deploying Without a Domain

## Goal

Let someone deploy their own relay without buying a domain. Without one, the relay is served at `relay.<static IP with dashes>.sslip.io`, e.g. `relay.203-0-113-10.sslip.io`. With one, nothing changes: `relay.<domain>`, with DNS and CAA records in Route 53.

**Why:** a domain and a Route 53 hosted zone are the biggest hurdle in "Deploy your own", and the relay doesn't need them to work. The relay already ran on an sslip.io name before it moved to its own domain.

## How sslip.io works

- sslip.io is a free public DNS service: a name with an IP address in it resolves to that address. `relay.203-0-113-10.sslip.io` resolves to `203.0.113.10`, with nothing to set up.
- So Caddy gets a Let's Encrypt certificate for that name as it does for any other (HTTP-01 challenge on port 80), and phones and browsers connect with `wss://` as usual.
- Trade-offs, stated in the README:
  - The relay depends on a third-party DNS service. If sslip.io is down, new connections can't resolve the name.
  - The name contains the IP. The static IP is kept when the stack is deleted, so it changes only if it's released by hand.
  - You trust sslip.io's DNS: whoever runs it could point the name at another server and get a certificate for it. There are no CAA records either (with a domain, they allow Let's Encrypt only). The worst case is a stolen relay pass, never the messages: they're end-to-end encrypted.

## Design

### Settings

- `RELAY_DOMAIN` and `RELAY_ZONE_ID` become optional, but go together: set both or neither. `infra/app.py` fails with a clear message when only one is set.
- `.env.example` marks both as optional and says what happens without them.

### Infra

- `RelayStack` takes `domain: str | None` and `zone_id: str | None`. Without them, it creates no Route 53 resources: no zone import, no `A` record, no CAA records. Everything else is the same.
- With them, the template is unchanged: the admin's existing relay keeps its records, and `cdk diff` shows no change.

### Scripts

- `scripts/instance.sh`: `host=relay.$RELAY_DOMAIN` with a domain, otherwise `relay.${ip//./-}.sslip.io` (as before the domain switch). No other script changes: `deploy.sh` already puts `$host` in the Caddyfile and prints `Live: wss://<host>/v1/connect`.

### Docs

- **README, "Deploy your own":**
  - Step 1 (domain) becomes optional: use your own domain for a stable name you control, or skip it and get an sslip.io name, with the trade-offs above.
  - The cost line drops the hosted zone and the domain when there's none.
  - Step 5 (wait for DNS) applies only with a domain.
  - After step 6, set `RELAY_HOST` from a new `scripts/host.sh <profile>`, which prints the host as `instance.sh` computes it (`export RELAY_HOST=$(scripts/host.sh <profile>)`). It's not a setting in `.env`: it's derived, never copied by hand. Steps 7 and 8 use `$RELAY_HOST` instead of `relay.$RELAY_DOMAIN`, so they work either way.
  - "Privacy and security": the CAA sentence says "with a domain".
- `docs/running.md` and `docs/load-test.md`: `$RELAY_HOST` instead of `relay.$RELAY_DOMAIN`.
- `docs/specs/relay-service-spec.md` (DNS) and `AGENTS.md`: the domain is optional, with the sslip.io fallback.

### Switching later

From sslip.io to a domain: set `RELAY_DOMAIN` and `RELAY_ZONE_ID`, run `cdk deploy --all` (adds the records), wait for DNS, then `scripts/deploy.sh`. Caddy serves only the new name, so hosts and clients need the new URL. Relay passes stay valid: they're in the state file, not tied to the name. `docs/running.md` says so.

## Tests

- `infra/tests`: a stack without a domain has no `AWS::Route53::RecordSet` and nothing else changes (same resource counts otherwise). The existing tests keep covering the stack with a domain.
- `make check` synthesizes both ways: with the placeholder domain, and without one.
- Manual, by the admin (optional): deploy a second relay without a domain in another account or region, and check `https://relay.<ip>.sslip.io/healthz` returns `200` with a Let's Encrypt certificate.

## Out of scope

- DNS outside Route 53 (e.g. Cloudflare): with a domain, its DNS still has to be in Route 53.
- Certificates for the bare IP address, without any DNS name.
- Changing the admin's own relay: it keeps its domain.
