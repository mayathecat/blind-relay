# Load test

Milestone 4: 500 concurrent channels through the live relay, with the relay's memory and CPU recorded on the instance. Run from the repo root, after deploying (`README.md`, "Deploy your own"). Needs `jq`.

The load comes from one machine, so it would hit the per-IP limits (20 connections, 30 handshakes a minute). The test deploys `relay/config.loadtest.json`, which only raises those two, and deploys the normal config again at the end.

## Steps

1. Deploy the load-test config:

   ```sh
   RELAY_CONFIG=relay/config.loadtest.json scripts/deploy.sh <profile>
   ```

2. Get a load-test pass, in the shell you'll run the load from, one block at a time. Invite `loadtest`:

   ```sh
   export RELAY_HOST=$(scripts/host.sh <profile>)
   scripts/ssh.sh <profile> sudo relay admin invite -name loadtest -expires 1d
   ```

   Run this, then paste the code and press Enter:

   ```sh
   read -r code
   ```

   Redeem it:

   ```sh
   RELAY_PASS=$(curl -fsS -X POST -H 'Content-Type: application/json' -d "{\"code\":\"$code\"}" https://$RELAY_HOST/v1/redeem | jq -r .pass)
   export RELAY_PASS
   ```

3. Light run: 1 frame/s each way, 64 B, 5 minutes. In a second terminal, start the measuring first (it runs 6 minutes):

   ```sh
   scripts/ssh.sh <profile> 'bash -s 360' < deploy/measure.sh
   ```

   Then, in the first terminal (same shell as step 2, so `$RELAY_PASS` is set):

   ```sh
   make loadtest ARGS="-url wss://$RELAY_HOST/v1/connect"
   ```

4. Heavy run: 10 frames/s each way, 1 KiB. It needs about 80 Mbit/s of upload from this machine; with less, it measures your connection, not the relay. Measuring again in the second terminal, then:

   ```sh
   make loadtest ARGS="-url wss://$RELAY_HOST/v1/connect -rate 10 -size 1024"
   ```

5. Deploy the normal config again and revoke the load-test pass:

   ```sh
   scripts/deploy.sh <profile>
   scripts/ssh.sh <profile> sudo relay admin revoke loadtest
   ```

6. Paste both outputs of each run (load generator and measuring) to Claude, to record them below.

## What the outputs mean

- Load generator: channels connected and refused (with close codes), peers closed during the run, frames sent, received and lost, and latency from sending to receiving (this machine → relay → this machine).
- Measuring, every 10 s: the relay's resident memory and CPU (% of one of the 2 vCPUs), the instance's available memory, peers connected through Caddy, and the 1-minute load average.

## Results

2026-12-17, nano_3_0 (2 vCPUs, burstable, 512 MB), from a Mac in a country near the relay's region. 1000 peers (500 channels) both runs; none refused or closed.

| | Light: 1 frame/s, 64 B | Heavy: 10 frames/s, 1 KiB |
|---|---|---|
| Frames sent / lost | 311,818 / 0 | 3,122,710 / 0 |
| Latency p50 / p90 / p99 / max | 18 / 20 / 40 / 118 ms | 18 / 22 / 43 / 232 ms |
| Relay memory | 58 MB (about 50 KB per peer) | 57 MB |
| Relay CPU (of one vCPU) | 9% | 65% |
| Instance CPU (Lightsail, 5 min average) | 12% | 51% |
| Available memory at 1000 peers | 49–60 MB | 54–77 MB |
| Load average (1 min) | under 0.6 | up to 4.3 |

- Memory: the first light run left only 15–20 MB available. Masking unneeded services and adding a 1 GB swap file (`deploy/setup.sh`) raised idle available memory from 157 to 222 MB; swap stayed almost unused. Caddy, not the relay, takes most of the memory under load (the TLS connections).
- CPU is the limit: the instance is burstable. The light load stays about at the baseline (burst capacity flat at about 10%); the heavy load spends burst capacity (10% → 7% in 5 minutes), so it can last only minutes before the CPU is throttled.
- Conclusion: the $5 bundle carries 1000 peers at light traffic indefinitely, and heavy traffic in short bursts. For sustained heavy traffic, a bigger bundle is needed.
