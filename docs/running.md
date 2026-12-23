# Running your relay

After [deploying your own](../README.md#deploy-your-own). Run these from the repo root, with `.env` loaded (`set -a; source .env; set +a`) and, where a command needs it, `export RELAY_HOST=$(scripts/host.sh <profile>)`.

- **Invite someone:** `scripts/ssh.sh <profile> sudo relay admin invite -name alice -expires 7d`. The relay prints a one-time code; send it to the user, whose host app redeems it at `https://$RELAY_HOST/v1/redeem` for a relay pass (as in step 7 of deploying). Neither you nor the user sees the pass.
- **New relay version, or a config change:** run `scripts/deploy.sh <profile>` again. Relay passes and invites stay: they're in the relay's state file on the instance.
- **Alerts:** emails for the instance down (`relay-down`), traffic on pace to use up the monthly transfer (`relay-traffic`), CPU about to be throttled (`relay-cpu`), and Lightsail costing more than $7 in a month (the budget `relay-lightsail`). Each alarm emails again when it's over. Traffic and CPU: see the instance's Metrics tab; consider the bigger bundle, or check `relay admin list` for a pass to revoke.
- **Who has access, and how much they use:** `scripts/ssh.sh <profile> sudo relay admin list`. For each pass: connections and data this month and last month (UTC, saved hourly).
- **What's open right now:** `scripts/ssh.sh <profile> sudo relay admin stats`: open channels and clients, by name.
- **Revoke someone:** `scripts/ssh.sh <profile> sudo relay admin revoke <name>`. Their connected hosts are closed at once; the host app should then ask for a new invite.
- **All admin commands:** `scripts/ssh.sh <profile> sudo relay admin help`.
- **State lost** (instance replaced without a snapshot): every user needs a new invite. Restore from a Lightsail snapshot instead where you can; it's taken daily at 02:00 UTC.
- **Switching from sslip.io to your own domain:** set `RELAY_DOMAIN` and `RELAY_ZONE_ID`, run `(cd infra && npx cdk deploy --all --profile <profile>)` (it adds the DNS records), wait until `dig +short relay.$RELAY_DOMAIN` prints the static IP, then run `scripts/deploy.sh <profile>` and set `RELAY_HOST` again. Caddy serves only the new name, so hosts and clients need the new URL; relay passes stay valid.
- **Infrastructure change:** `(cd infra && npx cdk diff --all --profile <profile>)` first; if it shows the instance being replaced, stop and find out why. Then `cdk deploy --all`.
- **"REMOTE HOST IDENTIFICATION HAS CHANGED":** expected only if the instance was replaced. Then remove the old key with `ssh-keygen -R <static IP> -f ~/.config/relay/known_hosts` and run `scripts/deploy.sh` again. Otherwise, stop and find out why.
