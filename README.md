# Relay

A small WebSocket relay that lets two paired devices talk securely from anywhere. Neither device opens a port to the internet: both connect out to the relay, so there is nothing on them to find or attack. What they send is end-to-end encrypted by the devices themselves; the relay matches them by channel and forwards bytes it can't read.

The relay knows two roles, not device types:

- The **host** opens a channel. It needs a relay pass, and it has to stay connected: when it leaves, the channel closes.
- The **client** joins its host's channel. It needs no pass, but it can join only while the host is connected.

The intended use is a laptop or desktop as the host, running an application that stays online, and a phone as the client: a gateway to that application from anywhere. The phone connects when it's in use and may drop off when it sleeps. A channel has one host and one client for now: a second client replaces the first.

```
phone (client)  ──wss──▶  relay  ◀──wss──  computer (host)
                encrypted frames, opaque to the relay
```

I built it for an AI assistant I'm developing from scratch, which runs on the computer and is reached from the phone.

It runs as a single Go binary behind Caddy on a $5/month AWS Lightsail instance. In a load test, 1,000 connected peers sending 10 frames per second each lost no frames, with a 99th-percentile latency of 43 ms and about 50 KB of memory per peer ([results](docs/load-test.md#results)).

## How it works

- **Pairing.** The host shares a 32-byte key with the client once, for example as a link or a QR code (the sample chat prints a link). Both derive the same **channel ID** from it with a one-way function (HKDF-SHA256), so they find each other on the relay without the relay ever learning the key.
- **Admission.** Only hosts with a relay pass open channels, and clients join only while their host is there, so the relay isn't a free meeting point for strangers.
- **Forwarding.** Binary frames are forwarded unchanged to the other side, or dropped if it isn't there: nothing is queued or stored. Text frames are control messages, sent by the relay only: `ready`, and the other side going online or offline.
- **Close codes** tell peers what happened: `4401` invalid pass, `4404` host offline, `4409` replaced by a newer connection, `4429` rate limited, and more ([spec](docs/specs/relay-service-spec.md#close-codes)).

## Privacy and security

End-to-end encryption:

- **Blind by design, not by promise.** The relay never has the key. Frames arrive encrypted and leave unchanged, so even whoever runs the relay can't read them or change them unnoticed.
- **The apps encrypt.** The relay works with any scheme; the [sample chat](examples/chat#how-it-works) shows one. Each direction gets its own AES-256-GCM key, derived from the pairing key with HKDF-SHA256. GCM rejects any frame that was altered, and a sequence number in every frame rejects replays.
- **Why that holds:** the pairing key is the only secret, and it travels once, from host to client. The channel ID can't be turned back into the key. TLS protects the channel ID and the relay pass on the way to the relay.
- **The one weak spot is pairing:** whoever sees the link or QR code has the key. Share it over a channel you trust; a QR code scanned in person is best.
- **What the relay does see:** that two devices are talking, when, and how many bytes.

The relay itself:

- It never parses, logs or stores frames. Logs carry metadata only: role, close code, duration, bytes, and an 8-character hash of the channel ID. No passes, invite codes, full channel IDs or IP addresses.
- **Invites instead of shared passwords.** The admin creates a short one-time invite code; the host app redeems it for a relay pass. Nobody, including the admin, ever sees a pass, and the relay stores only hashes. Revoking a name disconnects its hosts at once.
- Rate limits per channel and per source IP, a frame size limit, and a cap on open channels, all configurable.
- TLS from Caddy with Let's Encrypt (with your own domain, the only CA its CAA records allow), automatic security updates, and SSH opened only to the admin's IP while deploying.

## Running it

- **Usage:** `relay admin list` shows each pass's connections and data this month and last month; `relay admin stats` shows what's open right now.
- **Alerts:** email when the instance is down, traffic is on pace to use up the monthly transfer, the CPU is about to be throttled, or Lightsail costs more than budgeted.
- **Backups:** a daily snapshot of the instance, which holds the passes and invites.

## Try it locally

Needs Go. The [sample chat](examples/chat) is a host in the terminal and a client in the browser, end-to-end encrypted, in a few hundred lines: a starting point for building on the relay.

1. Start a relay on `ws://127.0.0.1:8080/v1/connect`. Its dev relay pass is `dev-pass`:

   ```sh
   make run
   ```

2. In a second terminal, start the chat's host. It prints a pairing link:

   ```sh
   RELAY_PASS=dev-pass make chat
   ```

3. Open the link in a browser. The page opens from disk (`file://`), keeps the key in its local storage and removes it from the address bar. The page shows `connected`, and the host `peer: the browser is online`.
4. Type in either the terminal or the page.

Things to try:

- Quit the host (Ctrl-D): the page shows `closed: 4404 host offline` and retries until it's back.
- Open the link in a second tab: the first tab is closed with `4409 replaced`, and the host sees the browser go offline, then online.
- Start the host with a wrong pass (`RELAY_PASS=nope make chat`): it stops with `4401`.

`make check` runs every test, linter and type check. It also needs Node and uv; run `make install` once first.

## Deploy your own

Run these from the repo root. What you need:

- **An AWS account,** and an AWS CLI profile for it with admin rights (`<profile>` below).
- **The tools:** the AWS CLI, `jq`, Go, uv and Node. Run `make install` once.
- **Cost:** about $5 a month for the Lightsail instance (`nano_3_0`, 1 TB transfer a month, in and out counted together), and, with your own domain, $0.50 a month for its Route 53 hosted zone and the domain itself. An alert emails you if Lightsail costs more than $7 in a month.
- **Fixed names:** the stack creates a Lightsail instance `relay` and a static IP `relay-ip`. It fails if those names are taken in the region.

Steps:

1. **A domain, optional.** Without one, the relay gets a free name with its IP in it, `relay.<IP with dashes>.sslip.io`, from the public DNS service [sslip.io](https://sslip.io). That means trusting sslip.io's DNS: whoever runs it could point the name at another server. The worst case is a stolen relay pass, never your messages, which are end-to-end encrypted. If sslip.io is down, devices can't find the relay.

   For a name you control, use your own domain with its DNS in Route 53. Either register it in Route 53, which creates its hosted zone, or use a domain from another registrar: create a public hosted zone for it in Route 53, then set the four name servers it lists at your registrar. The relay will be `relay.<domain>`. The stack also replaces the domain's apex CAA records (and fails if there are some already), so prefer a domain you don't use for anything else.

2. **Fill in the settings.** Copy `.env.example` to `.env`, which git ignores:
   - `ALERT_EMAIL`: where the alerts go.
   - `RELAY_DOMAIN` and `RELAY_ZONE_ID`: only with your own domain; leave both empty otherwise.
     - `RELAY_DOMAIN`: the domain, e.g. `example.com`.
     - `RELAY_ZONE_ID`: its hosted zone ID, the part after `/hostedzone/` in `aws route53 list-hosted-zones-by-name --dns-name <domain> --profile <profile> --query 'HostedZones[0].Id' --output text`.
   - `RELAY_REGION`: optional, the region closest to your users (default `us-east-1`).

   Load it in every shell you work from: every `cdk` command and script needs it.

   ```sh
   set -a; source .env; set +a
   ```

3. **Bootstrap CDK,** once per account, in the relay's region and in `us-east-1`, where the budget lives:

   ```sh
   (cd infra && npx cdk bootstrap --profile <profile> aws://<account ID>/${RELAY_REGION:-us-east-1} aws://<account ID>/us-east-1)
   ```

4. **Create the infrastructure:** the Lightsail instance, static IP, DNS records and alarms (stack `Relay`), and the budget (`RelayBudget`):

   ```sh
   (cd infra && npx cdk deploy --all --profile <profile>)
   ```

   AWS emails a verification link for the alerts: click it, or no alarm email arrives.

5. **With your own domain, wait for DNS:** `dig +short relay.$RELAY_DOMAIN` must print the static IP (the `StaticIpAddress` output of step 4). Otherwise Caddy can't get a certificate.

6. **Install the relay** on the instance. It builds the binary, sets up Caddy and the relay, and prints `Live: wss://<relay host>/v1/connect`:

   ```sh
   scripts/deploy.sh <profile>
   ```

   The first time, it records the instance's SSH host key in `~/.config/relay/known_hosts` and prints its fingerprint. To check it, open the instance's browser SSH in the Lightsail console and run `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`: the fingerprints must match.

   The next steps need the relay's host name. Set it once in each shell you use them from:

   ```sh
   export RELAY_HOST=$(scripts/host.sh <profile>)
   ```

7. **Get a relay pass.** Run these one block at a time, in the terminal you'll start the host from. First invite yourself; the relay prints a one-time code:

   ```sh
   scripts/ssh.sh <profile> sudo relay admin invite -name me -expires 1d
   ```

   Run this, then paste the code and press Enter:

   ```sh
   read -r code
   ```

   Redeem it. The pass stays in `$RELAY_PASS` and is never shown:

   ```sh
   RELAY_PASS=$(curl -fsS -X POST -H 'Content-Type: application/json' -d "{\"code\":\"$code\"}" https://$RELAY_HOST/v1/redeem | jq -r .pass)
   export RELAY_PASS
   ```

8. **Chat through your relay,** and open the link it prints:

   ```sh
   make chat ARGS="-url wss://$RELAY_HOST/v1/connect"
   ```

   **On a phone:** it can't open the page from your disk, so use the copy GitHub Pages serves, and scan the QR code the host then prints with the phone's camera:

   ```sh
   make chat ARGS="-url wss://$RELAY_HOST/v1/connect -page https://mayathecat.github.io/blind-relay/"
   ```

   The key is in the link after `#`, which the browser never sends to GitHub. In a fork, the workflow `.github/workflows/pages.yml` publishes your own copy at `https://<you>.github.io/<repo>/` once you set Settings → Pages → Source to "GitHub Actions".

9. **Run it:** inviting others, usage, alerts, upgrades and restores are in [running your relay](docs/running.md).

10. **Tear it down,** when you no longer need it, so nothing keeps billing:
    1. Delete both stacks, with `.env` loaded: it says which region the relay is in. If another relay in the same account still needs the budget (`RelayBudget` is one per account), use `Relay` instead of `--all`:

       ```sh
       set -a; source .env; set +a
       (cd infra && npx cdk destroy --all --profile <profile>)
       ```

    2. Release the static IP. The stack keeps it on purpose, and an unattached static IP is billed:

       ```sh
       aws lightsail release-static-ip --static-ip-name relay-ip --profile <profile> --region ${RELAY_REGION:-us-east-1}
       ```

    3. List the snapshots left, if any, and delete each:

       ```sh
       aws lightsail get-instance-snapshots --profile <profile> --region ${RELAY_REGION:-us-east-1} --query 'instanceSnapshots[].name'
       aws lightsail delete-instance-snapshot --instance-snapshot-name <name> --profile <profile> --region ${RELAY_REGION:-us-east-1}
       ```

## Repository

| Path | What |
|---|---|
| `relay/` | The relay: Go, one dependency (`github.com/coder/websocket`). Protocol rules are plain functions, tested without sockets |
| `examples/chat/` | The sample app: Go host and browser client |
| `infra/` | AWS CDK app (Python): Lightsail instance, static IP, DNS, alarms, budget |
| `deploy/`, `scripts/` | What goes on the instance (Caddy, systemd, logrotate) and the scripts that deploy it |
| `docs/` | [Spec](docs/specs/relay-service-spec.md), [architecture decisions](docs/adr), [running your relay](docs/running.md), [load test](docs/load-test.md) |

Changes start from a written spec in `docs/specs/`, and decisions that shape the architecture are recorded as ADRs in `docs/adr/`.

## How it was built

I designed it and wrote the specs; most of the code was written with [Claude Code](https://claude.com/claude-code), working from those specs and from the conventions in [AGENTS.md](AGENTS.md), and reviewed and tested by me.

## License

[MIT](LICENSE)
