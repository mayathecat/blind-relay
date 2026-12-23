# Spec: Alerts for Cost, Abuse and Outages

## Goal

Email the admin when the relay:

- is about to cost more than its bundle (the 1 TB monthly transfer is used up)
- is used far more heavily than the beta expects (a leaked pass, or abuse)
- is down, or its CPU is throttled

**Why:** the relay is shared with other people. The admin should hear about a problem from an email, not from the AWS bill or a user.

This changes `infra/` only. Showing who uses the relay (by pass) is a separate spec.

## What Lightsail can and can't do

- Lightsail alarms check one instance metric in 5-minute periods, over at most a day. They can't add up a month, so they can't watch the monthly transfer allowance.
- An **AWS Budget** can: Lightsail bills transfer beyond the allowance as an extra charge, and the budget sees it in the month's cost.
- Lightsail sends alarm emails only to a **contact method** in the same region. AWS emails a verification link when it's created; until the admin clicks it, no alarm email arrives.

## Design

The contact method and alarms in the `Relay` stack (the relay's region). The budget in its own stack, `RelayBudget`, in `us-east-1`: CloudFormation lacks `AWS::Budgets::Budget` in some regions, but not there. All L1 constructs.

### Email address

- From the environment variable `ALERT_EMAIL`, read in `infra/app.py` and passed to `RelayStack` as a parameter. It's the admin's private address: never commit it. Add `ALERT_EMAIL=` to a new root `.env.example`.
- `app.py` fails with a clear message when `ALERT_EMAIL` is unset, so a deploy can't go out without it. `make check` and the tests use `admin@example.com`.

### Contact method

- `lightsail.CfnContactMethod`: protocol `Email`, endpoint `ALERT_EMAIL`.

### Lightsail alarms

On the instance `relay`, each with `contact_protocols=["Email"]`, `notification_triggers=["ALARM", "OK"]` (so the admin also hears when it's over), and a dependency on the contact method.

| Name | Metric | Condition | Missing data | Means |
|---|---|---|---|---|
| `relay-down` | `StatusCheckFailed` | ≥ 1 in 2 of 2 periods (10 min) | `breaching` | the instance is down or unreachable |
| `relay-traffic` | `NetworkOut` | > the pace threshold in 12 of 12 periods (1 h) | `notBreaching` | traffic would use up the allowance within the month if it kept on |
| `relay-cpu` | `BurstCapacityPercentage` | ≤ 20 in 6 of 6 periods (30 min) | `notBreaching` | the CPU will be throttled soon; consider the bigger bundle |

**Pace threshold:** the bytes out per 5 minutes that use the allowance in 30 days. Both directions count towards 1 TB and every forwarded byte goes in and out once, so out is half: `TRANSFER_BYTES / 2 / (30 × 24 × 12)` ≈ 58 MB. Compute it in code from a constant `TRANSFER_BYTES = 1_000_000_000_000` next to `BUNDLE`, with a comment that both change together.

### Budget

- `budgets.CfnBudget`, monthly, `COST`, limit **$7**, filtered to the service Amazon Lightsail. $5 for the instance, about $1 for snapshots, the rest as margin: about 20 GB of extra transfer.
- One notification: `ACTUAL` cost `GREATER_THAN` 100% of the limit, emailed to `ALERT_EMAIL` (budgets email directly; no contact method needed).
- The limit is a constant `BUDGET_USD = 7` in `infra/stacks/budget_stack.py`, with a comment to raise it with the bundle.

## Not in scope

- **Is the relay process up?** The status check sees the instance, not the relay or Caddy. A Route 53 health check on `/healthz` would, but its alarm must live in `us-east-1` (a second stack, plus SNS). Revisit if outages happen.
- Usage by pass, a dashboard, SMS.

## Tests (`infra/tests/test_relay_stack.py`)

- One contact method, email, with the address passed in.
- Three alarms on instance `relay` with the metrics, operators, thresholds, periods and missing-data rules above; all notify by email on `ALARM` and `OK`.
- The traffic threshold equals the pace formula.
- `infra/tests/test_budget_stack.py`: the `RelayBudget` stack is in `us-east-1` and holds only one budget: monthly, cost, $7, Lightsail only, one actual > 100% notification to the address passed in.
- Existing tests still pass: the instance, static IP and DNS records are unchanged.

## Docs

- `docs/deploying.md`: bootstrap `us-east-1` too; set `ALERT_EMAIL` and deploy both stacks (`--all`); after the first deploy, click the verification link AWS emails, then send a test from the Lightsail console (instance → Metrics → an alarm → test notification).
- `docs/specs/relay-service-spec.md`, Infrastructure: one line pointing to this spec.
- `AGENTS.md`: `ALERT_EMAIL` in the commands for deploy and the infra check.

## To check before or while deploying

- `cdk diff` shows only new resources: no change to the instance, static IP or DNS.
- Lightsail accepts the evaluation periods above for these metrics. If not, use the nearest allowed value and say so.

## Report back

- `cdk diff` output
- That the verification email arrived and a test notification was received
- Any deviation from this spec, and why
