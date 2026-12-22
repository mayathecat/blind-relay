# ADR 0002: Usage totals per pass in the state file

Status: Accepted
Date: 2026-12-22
Spec: `docs/specs/relay-usage-spec.md`

## Context

The relay is shared with people the admin invites. The alerts (`docs/specs/relay-alerts-spec.md`) tell the admin when traffic or cost is high, but not who causes it. ADR 0001 stores passes and invites in `state.json`, with `last_used`; nothing records how much a pass is used. The connection logs have bytes per connection but no pass, and are kept for 7 days.

## Decision

- **Monthly totals per pass in `state.json`:** connections and bytes for this month and last month, nothing older. Recorded in memory and saved with `last_used` (hourly, or with the next change).
- **Not in the logs.** The connection log stays without pass names: that would tie a person to every connection's time, duration and channel tag for 7 days. Totals are less metadata than a timeline.
- **A live view from memory:** `relay admin stats` reads the channel table only.

## Alternatives considered

- **Pass name in the connection log**, summed with `jq` over SSH: no state change, but more metadata stored, only 7 days of history, and the admin has to parse logs.
- **Lightsail metrics only:** total traffic, no names (`relay-alerts-spec.md`).

## Consequences

- `state.json` holds a little usage metadata: per name and month, how many connections and bytes. Still no times beyond `last_used`, no channels, no IPs.
- A restart loses up to an hour of usage, as it already loses `last_used`.
- Bytes are data bytes; the transfer allowance also counts TLS and WebSocket overhead, so the totals are slightly lower than what Lightsail counts.
- The state file format stays version 1: the new field is optional.
