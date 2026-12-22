# Spec: Relay Usage by Pass

## Goal

The admin can see who uses the relay and how much, so the relay can be shared safely:

- `relay admin list` shows, for each relay pass, its connections and bytes this month and last month.
- `relay admin stats` shows what is open right now: channels and clients, by name.

**Why:** the alerts (`relay-alerts-spec.md`) say *that* the relay is busy; this says *who*. With it the admin can revoke a pass that uses up the transfer allowance.

This changes the relay server and the state file. It needs ADR 0002 (usage totals in the state file) to be accepted.

## What is counted

For each relay pass, per calendar month (UTC):

- **connections:** host connections admitted with the pass (after `ready`).
- **bytes:** data bytes through the host's channels, both directions: what the host sends plus what is forwarded to it. A channel has one host and at most one client, so this is all the channel's data. That is what the transfer allowance counts (without TLS and WebSocket overhead).

Clients have no pass; their traffic counts through their channel's host. Control frames (`ready`, `peer`) and the hello don't count.

## State file

Each pass gets a `usage` list, newest month first, at most 2 entries (this month and last month). Older months are dropped.

```json
{
  "name": "alice",
  "sha256": "…",
  "created": "2026-12-18T10:00:00Z",
  "last_used": "2026-12-22T09:12:00Z",
  "revoked": null,
  "usage": [
    { "month": "2026-12", "connections": 41, "bytes": 1832004512 },
    { "month": "2026-11", "connections": 12, "bytes": 90311220 }
  ]
}
```

- A missing `usage` is an empty list, so existing state files load as they are. `version` stays `1`.
- Totals only: no times, no channels, no per-connection rows.
- A pruned pass (revoked more than `prune_after` ago) takes its usage with it.

## Recording

Like `last_used` today (ADR 0001): kept in memory and saved with the next save (`state_save_interval`, 1 h) or the next change.

- A connection counts when the host is admitted.
- Bytes are added when the host connection closes, and, for hosts still connected, at every save: what they moved since the last time. So a host that stays connected for days still shows up within the hour, and bytes go to the month they moved in (to the hour).
- A restart loses at most what wasn't saved yet (up to an hour), as with `last_used` now. Accepted.

Rules as plain functions on `State`, unit tested without sockets or files:

- `State.WithUsage(add map[string]Usage, month string) State`: adds connections and bytes to each pass's entry for `month` (by pass hash), starting a new entry when the month changed and keeping at most 2. Passes not in `add` keep their entries, so a pass unused this month still shows last month.
- Months as `YYYY-MM` strings, from the UTC time of the save.

The store keeps the pending usage next to the pending `last_used`, behind its one mutex. No other new shared state: the bytes of open connections are read from the peers in the channel table at save time (each host peer remembers how much it already reported).

## Admin commands

### `relay admin list`

Two new columns for passes; invites show `-`. Bytes in decimal units (as the transfer allowance: 1 TB = 10¹² bytes), one decimal.

```
$ sudo relay admin list
NAME     KIND    STATUS   CREATED           EXPIRES / LAST USED  THIS MONTH          LAST MONTH
alice    pass    active   2026-12-10 09:12  2026-12-22 08:55     1.8 GB, 41 conn.    90.3 MB, 12 conn.
bob      invite  pending  2026-12-18 10:00  2026-12-25 10:00     -                   -
```

"This month" is the current UTC month at the time of `list`: if the newest entry is from an older month, it's shown as last month (or not at all if older still). `list` includes usage not saved yet.

### `relay admin stats`

New command, over the admin socket. Read only: from the channel table, nothing stored.

```
$ sudo relay admin stats
Open channels: 3 of 1000, clients online: 2

NAME     CHANNELS  CLIENTS
alice    2         1
carol    1         1
```

- One row per name with at least one open channel.
- Logged like other admin commands (`action: stats`, `result`).

## Not changed

- Logging: no new fields. Connection log lines stay without pass names.
- Protocol, endpoints, limits, config.

## Tests

- `WithUsage`: adds to the current month; a new month starts a new entry and keeps the previous one; at most 2 entries; unknown hashes are ignored; the input `State` is unchanged.
- The state file round-trips with and without `usage`; an old file without it loads.
- Server: a host and client exchange frames; after a save, the pass shows 1 connection and the sum of bytes both ways. A second save without traffic adds nothing. A host still connected at save time is counted, and again only by the difference at the next save.
- Revoke and prune keep working with usage present.
- `list` output with usage this month, last month only, and none; `stats` output with open channels and with none.
- The log check test still passes: no pass names or hashes in connection logs.

## Docs

- `docs/deploying.md`, "Later": `relay admin stats` and the new `list` columns.
- `docs/specs/relay-invites-spec.md` and `relay-service-spec.md`: point to this spec where the state file and admin commands are described.
- `AGENTS.md`: the admin commands (invite, list, revoke, stats).
