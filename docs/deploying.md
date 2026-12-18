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

   Before step 4, check that `dig +short relay.example.com` prints the static IP. Otherwise Caddy can't get a certificate.

3. Create a relay pass. Keep the pass itself for the Mac app; only its hash goes in the passes file, which stays outside the repo:

   ```sh
   mkdir -p ~/.config/relay
   pass=$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=')
   echo "$pass"   # keep this for the Mac app
   printf %s "$pass" | shasum -a 256 | cut -d' ' -f1 >> ~/.config/relay/passes
   ```

4. Deploy the relay. It prints the relay's `wss://` URL when it's live. The first time, it records the instance's host key in `~/.config/relay/known_hosts` and prints its fingerprint. To check it, open the instance's browser SSH in the Lightsail console and run `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`; the fingerprints must match:

   ```sh
   scripts/deploy.sh <profile> ~/.config/relay/passes
   ```

## Later

- **New relay version, or a config change:** run step 4 again.
- **Add a relay pass:** repeat step 3, then step 4.
- **Revoke a relay pass:** delete its line from `~/.config/relay/passes` (add a `# name` comment above each hash to know which is which), then step 4.
- **Infrastructure change:** step 2 again, with `cdk diff` first.
- **"REMOTE HOST IDENTIFICATION HAS CHANGED":** expected only if the instance was replaced. Then remove the old key with `ssh-keygen -R <static IP> -f ~/.config/relay/known_hosts` and run step 4. Otherwise, stop and find out why.
