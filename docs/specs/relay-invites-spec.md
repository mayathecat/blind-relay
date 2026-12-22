# Spec: Relay Passes through One-Time Invite Codes

## Goal

The admin never handles relay passes. To onboard a user, the admin creates a short, one-time **invite code** and sends it to the user. The Mac app redeems the code at the relay and receives a relay pass, which it stores in the Keychain. The user never sees the pass.

**Why:** a leaked invite code is useless once redeemed or expired; a leaked relay pass works until revoked. A short code is also easy to type.

This changes the relay server. It replaces "the admin edits the pass hashes file" from `relay-service-spec.md` (Security section).

## Terms

| Term | Definition |
|---|---|
| **Invite code** | A one-time secret the admin gives a user. Expires, and can be redeemed only once |
| **Relay pass** | The long-lived secret a host uses in its hello (see `relay-service-spec.md`) |
| **Name** | The admin's label for a user or device, e.g. `alice` or `alice-macbook`. Not secret, not unique per pass |

## Admin workflow

```
$ sudo relay-admin invite --name alice --expires 7d
Invite for alice, expires 2026-12-25 10:00 UTC:
  K7QM-2XWP-9HJD-4RTC

$ sudo relay-admin list
NAME     KIND    STATUS     CREATED           EXPIRES / LAST USED
alice    invite  pending    2026-12-18 10:00  2026-12-25 10:00
bob      pass    active     2026-12-10 09:12  2026-12-18 08:55

$ sudo relay-admin revoke alice
Revoked 1 pass and 1 invite for alice.
```

- `invite --name <name> [--expires <duration>]`: default 7 days, maximum 30 days.
- `list`: invites (pending, redeemed, expired) and passes (active, revoked). Never shows codes or passes. Since `relay-usage-spec.md` it also shows each pass's usage this month and last month.
- `revoke <name>`: revokes all passes and pending invites with that name. Hosts connected with a revoked pass are disconnected immediately with close code `4401`.
- The admin runs these on the server over SSH.

## Invite codes

- **80 random bits**, from a cryptographically secure generator.
- **Crockford base32**, 16 characters, shown in 4 groups: `K7QM-2XWP-9HJD-4RTC`.
- **Normalized before checking:** uppercase; remove spaces and dashes; map `O`→`0`, `I` and `L`→`1` (Crockford). So users can't mistype ambiguous characters.
- **Stored as SHA-256 of the normalized code.** No slow hash needed: 80 random bits can't be guessed offline.

## Relay passes

- 32 random bytes, base64url (unchanged from `relay-service-spec.md`).
- Stored as SHA-256 hashes, with their name, creation time, last use and revocation time.
- One name can have several active passes, e.g. a user who redeemed two invites for two Macs.

## Redeem endpoint

`POST https://relay.example.com/v1/redeem`

**Request** (`Content-Type: application/json`, body at most 1 KiB):

```json
{ "code": "K7QM-2XWP-9HJD-4RTC" }
```

**Responses:**

| Status | Body | When |
|---|---|---|
| 200 | `{ "pass": "<relay pass>" }` | Valid, unused, not expired. The code is now used |
| 400 | `{ "error": "bad_request" }` | Malformed JSON or code |
| 403 | `{ "error": "invalid_code" }` | Unknown, already used, expired or revoked: **one error for all**, so it reveals nothing about which codes exist |
| 429 | `{ "error": "rate_limited" }` | Too many attempts |

**Rules:**

- All responses carry `Cache-Control: no-store`.
- The pass is returned **once**. It's never shown or logged again.
- Marking the code as used and storing the new pass happen in **one atomic state change**. Two simultaneous requests with the same code: exactly one gets a pass.
- **Rate limits:** 10 failed attempts per source IP per hour, and 100 requests per hour overall. Then `429`.

## State and the admin interface

- **The relay process is the only writer of the state.** `relay-admin` doesn't edit files; it sends commands to the relay over a **Unix socket** (`/run/relay/admin.sock`), owned by the `relay` user with mode `600` (hence `sudo`).
- State file: `/var/lib/relay/state.json`, mode `600`, written atomically (write a temporary file, `fsync`, rename).
- Schema:

  ```json
  {
    "version": 1,
    "passes": [
      { "name": "bob", "sha256": "…", "created": "2026-12-10T09:12:00Z",
        "last_used": "2026-12-18T08:55:00Z", "revoked": null }
    ],
    "invites": [
      { "name": "alice", "sha256": "…", "created": "2026-12-18T10:00:00Z",
        "expires": "2026-12-25T10:00:00Z", "redeemed": null, "revoked": null }
    ]
  }
  ```

- All times in UTC.
- Invites expired or redeemed more than 30 days ago are deleted at startup and once a day.
- **Migration:** at first start, existing pass hashes from the old file are imported as passes named `legacy-1`, `legacy-2`, …; the old file is then renamed to `*.migrated`.
- **Back up `state.json`.** It's now the only copy of who may use the relay. Losing it means re-inviting every user. A daily Lightsail snapshot is enough for the beta.

## Logging

- Log each redemption and each admin command: time, action, name, result.
- **Never log** invite codes, relay passes or their full hashes.
- Failed redemptions: log the source IP's rate-limit state only in memory, as for handshakes.

## Requirements on the Mac app (informative)

- First run: a screen asking for the invite code, accepting it with or without dashes and in any case.
- On `200`: store the pass in the Keychain and continue to pairing.
- On `403`: "This code is invalid or has expired. Ask for a new one."
- If the relay later closes the host connection with `4401`: the pass was revoked. Delete it from the Keychain and show the invite screen again.

## Out of scope

- Accounts, email delivery, a web admin interface
- Usage quotas per user
- Sending invites from the Mac app

## Tests

- **Codes:** generation, normalization (`k7qm 2xwp…`, `O`/`0`, `I`/`L`/`1`), formatting.
- **Redeem:** valid code returns a pass that then works in a host hello; reuse, expired, revoked and unknown codes all return `403 invalid_code`; malformed bodies return `400`; bodies over 1 KiB are refused.
- **Concurrency:** 10 parallel redemptions of one code yield exactly one `200`.
- **Rate limits:** the 11th failed attempt from one IP within an hour returns `429`.
- **Revocation:** `revoke` disconnects a connected host with `4401`, and its next hello is refused.
- **State:** restart keeps passes and invites; migration imports old hashes once; a crash during a write leaves the previous state intact.
- **Admin socket:** refuses connections from other users.
- **Logs:** after running all tests, contain no codes, passes or full hashes.

## Report back

- The `relay-admin` commands as implemented, with example output
- Test results
- Any deviation from this spec, and why
