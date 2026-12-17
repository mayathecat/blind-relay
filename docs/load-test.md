# Load test

Milestone 4: 500 concurrent channels through the live relay, with the relay's memory and CPU recorded on the instance. Run from the repo root, after `docs/deploying.md`.

The load comes from one machine, so it would hit the per-IP limits (20 connections, 30 handshakes a minute). The test deploys `relay/config.loadtest.json`, which only raises those two, and deploys the normal config again at the end.

## Steps

1. Create a load-test pass, in a separate passes file that also keeps your real passes:

   ```sh
   cp ~/.config/relay/passes ~/.config/relay/passes.loadtest
   loadpass=$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=')
   printf '# load test\n%s\n' "$(printf %s "$loadpass" | shasum -a 256 | cut -d' ' -f1)" >> ~/.config/relay/passes.loadtest
   ```

2. Deploy the load-test config and passes:

   ```sh
   RELAY_CONFIG=relay/config.loadtest.json scripts/deploy.sh <profile> ~/.config/relay/passes.loadtest
   ```

3. Light run: 1 frame/s each way, 64 B, 5 minutes. In a second terminal, start the measuring first (it runs 6 minutes):

   ```sh
   scripts/ssh.sh <profile> 'bash -s 360' < deploy/measure.sh
   ```

   Then, in the first terminal (same shell as step 1, so `$loadpass` is set):

   ```sh
   RELAY_PASS=$loadpass make loadtest ARGS="-url wss://relay.203-0-113-10.sslip.io/v1/connect"
   ```

4. Heavy run: 10 frames/s each way, 1 KiB. It needs about 80 Mbit/s of upload from this machine; with less, it measures your connection, not the relay. Measuring again in the second terminal, then:

   ```sh
   RELAY_PASS=$loadpass make loadtest ARGS="-url wss://relay.203-0-113-10.sslip.io/v1/connect -rate 10 -size 1024"
   ```

5. Deploy the normal config and passes again (this also revokes the load-test pass):

   ```sh
   scripts/deploy.sh <profile> ~/.config/relay/passes
   rm ~/.config/relay/passes.loadtest
   ```

6. Paste both outputs of each run (load generator and measuring) to Claude, to record them below.

## What the outputs mean

- Load generator: channels connected and refused (with close codes), peers closed during the run, frames sent, received and lost, and latency from sending to receiving (this machine → Spain → this machine).
- Measuring, every 10 s: the relay's resident memory and CPU (% of one of the 2 vCPUs), the instance's available memory, peers connected through Caddy, and the 1-minute load average.

## Results

Not run yet.
