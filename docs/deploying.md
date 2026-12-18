# Deploying

Run these yourself, from the repo root. Needs the AWS CLI, `jq`, Go, uv and Node; run `make install` once first.

## To go live

1. Once per account and region, bootstrap CDK:

   ```sh
   cd infra && npx cdk bootstrap --profile <profile>
   ```

2. Create the infrastructure (the Lightsail instance, static IP and DNS records). Run `cdk diff` first; if it shows the instance being replaced, stop and find out why:

   ```sh
   cd infra && npx cdk diff --profile <profile>
   cd infra && npx cdk deploy --profile <profile>
   ```

   Before step 3, check that `dig +short relay.example.com` prints the static IP. Otherwise Caddy can't get a certificate.

3. Deploy the relay. It prints the relay's `wss://` URL when it's live. The first time, it records the instance's host key in `~/.config/relay/known_hosts` and prints its fingerprint. To check it, open the instance's browser SSH in the Lightsail console and run `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`; the fingerprints must match:

   ```sh
   scripts/deploy.sh <profile>
   ```

4. Invite someone (yourself, the first time). The relay prints a one-time code; send it to the user, whose Mac app redeems it for a relay pass. Neither you nor the user sees the pass:

   ```sh
   scripts/ssh.sh <profile> sudo relay admin invite -name alice -expires 7d
   ```

## Later

- **New relay version, or a config change:** run step 3 again. Relay passes and invites stay: they're in the relay's state file on the instance.
- **Who has access:** `scripts/ssh.sh <profile> sudo relay admin list`.
- **Revoke someone:** `scripts/ssh.sh <profile> sudo relay admin revoke <name>`. Their connected hosts are closed at once; the Mac app then shows the invite screen.
- **All admin commands:** `scripts/ssh.sh <profile> sudo relay admin help`.
- **State lost** (instance replaced without a snapshot): every user needs a new invite. Restore from a Lightsail snapshot instead where you can; it's taken daily at 02:00 UTC.
- **Infrastructure change:** step 2 again, with `cdk diff` first.
- **"REMOTE HOST IDENTIFICATION HAS CHANGED":** expected only if the instance was replaced. Then remove the old key with `ssh-keygen -R <static IP> -f ~/.config/relay/known_hosts` and run step 3. Otherwise, stop and find out why.
