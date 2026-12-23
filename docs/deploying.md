# Deploying

How to run your own relay on AWS. Run these from the repo root.

## Before you start

- **An AWS account,** and an AWS CLI profile for it with admin rights (`<profile>` below).
- **A domain whose DNS is in Route 53,** e.g. one registered there. The relay is served at `relay.<domain>`. The stack adds that record and replaces the apex CAA records (it fails if the zone already has some).
- **The tools:** the AWS CLI, `jq`, Go, uv and Node. Run `make install` once.
- **Cost:** about $5 a month for the Lightsail instance (`nano_3_0`, 1 TB transfer a month, in and out counted together), plus Route 53 ($0.50 a month per hosted zone) and the domain. The alerts email you if Lightsail costs more than $7 in a month.
- **Fixed names:** the stacks create a Lightsail instance `relay` and a static IP `relay-ip`. The deploy fails if those names are taken in the region.

## To go live

1. Copy `.env.example` to `.env`, which git ignores, and fill it in:
   - `ALERT_EMAIL`: where the alerts go.
   - `RELAY_DOMAIN`: your domain, e.g. `example.com`.
   - `RELAY_ZONE_ID`: its hosted zone ID: `aws route53 list-hosted-zones-by-name --dns-name <domain> --profile <profile> --query 'HostedZones[0].Id' --output text`, the part after `/hostedzone/`.
   - `RELAY_REGION`: optional, the region closest to your users (default `us-east-1`).

   Load it in every shell you deploy from; every `cdk` command and script needs it. Then, once per account, bootstrap CDK in the relay's region and in `us-east-1` (the budget's):

   ```sh
   set -a; source .env; set +a
   cd infra && npx cdk bootstrap --profile <profile> aws://<account>/${RELAY_REGION:-us-east-1} aws://<account>/us-east-1
   ```

2. Create the infrastructure: the Lightsail instance, static IP, DNS records and alarms (`Relay`), and the budget (`RelayBudget`). Run `cdk diff` first; if it shows the instance being replaced, stop and find out why:

   ```sh
   cd infra && npx cdk diff --all --profile <profile>
   cd infra && npx cdk deploy --all --profile <profile>
   ```

   The first time, AWS emails a verification link for the Lightsail alerts: click it, or no alarm email arrives. Then send yourself a test from the Lightsail console (instance `relay` → Metrics → an alarm → test notification). The budget emails you directly, without verification.

   Before step 3, check that `dig +short relay.$RELAY_DOMAIN` prints the static IP. Otherwise Caddy can't get a certificate.

3. Deploy the relay. It prints the relay's `wss://` URL when it's live. The first time, it records the instance's host key in `~/.config/relay/known_hosts` and prints its fingerprint. To check it, open the instance's browser SSH in the Lightsail console and run `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`; the fingerprints must match:

   ```sh
   scripts/deploy.sh <profile>
   ```

4. Invite someone (yourself, the first time). The relay prints a one-time code; send it to the user, whose host app redeems it for a relay pass. Neither you nor the user sees the pass:

   ```sh
   scripts/ssh.sh <profile> sudo relay admin invite -name alice -expires 7d
   ```

   The sample chat's host has no redeem screen; redeem the code in the terminal you'll start it from (`docs/trying-the-relay.md`, "Live relay").

## Later

- **New relay version, or a config change:** run step 3 again. Relay passes and invites stay: they're in the relay's state file on the instance.
- **Alerts:** emails for the instance down (`relay-down`), traffic on pace to use up the monthly transfer (`relay-traffic`), CPU about to be throttled (`relay-cpu`), and Lightsail costing more than $7 in a month (the budget `relay-lightsail`). Each alarm emails again when it's over. Traffic and CPU: see the instance's Metrics tab; consider the bigger bundle, or check `relay admin list` for a pass to revoke.
- **Who has access, and how much they use:** `scripts/ssh.sh <profile> sudo relay admin list`. For each pass: connections and data this month and last month (UTC, saved hourly).
- **What's open right now:** `scripts/ssh.sh <profile> sudo relay admin stats`: open channels and clients, by name.
- **Revoke someone:** `scripts/ssh.sh <profile> sudo relay admin revoke <name>`. Their connected hosts are closed at once; the host app should then ask for a new invite.
- **All admin commands:** `scripts/ssh.sh <profile> sudo relay admin help`.
- **State lost** (instance replaced without a snapshot): every user needs a new invite. Restore from a Lightsail snapshot instead where you can; it's taken daily at 02:00 UTC.
- **Infrastructure change:** step 2 again, with `cdk diff` first.
- **"REMOTE HOST IDENTIFICATION HAS CHANGED":** expected only if the instance was replaced. Then remove the old key with `ssh-keygen -R <static IP> -f ~/.config/relay/known_hosts` and run step 3. Otherwise, stop and find out why.
