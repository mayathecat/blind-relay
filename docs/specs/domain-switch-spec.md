# Spec: Switch the Relay to example.com

## Goal

Serve the relay at `wss://relay.example.com/v1/connect` instead of `relay.203-0-113-10.sslip.io`, with DNS managed in CDK, and retire the test relay pass.

## Prerequisites (done manually, not by this work)

- `example.com` is registered in Route 53, with auto-renew, privacy protection and transfer lock on.
- The registrant contact email is verified.
- Route 53 created the public hosted zone `example.com` during registration.
- MFA is enabled on the AWS root user and the IAM user used for deployment.

Before starting, check: `aws route53 list-hosted-zones-by-name --dns-name example.com` returns exactly **one** public zone, and its name servers match the domain's (`aws route53domains get-domain-detail --region us-east-1 --domain-name example.com`). If not, stop and report.

## Scope

### In scope

1. DNS records for the relay, in CDK
2. CAA records, in CDK
3. Caddy serving `relay.example.com` instead of the sslip.io hostname
4. Revoking the test relay pass

### Out of scope

- The starter PWA (S3, CloudFront, the `*.start.example.com` certificate): a separate spec
- Changes to the relay protocol or code

## Requirements

### 1. Hosted zone: import, never create

- Import the existing zone: `route53.HostedZone.from_lookup(self, "Zone", domain_name = "example.com")`.
- **Never create a hosted zone in CDK.** A new zone gets different name servers than the registration points to, and nothing resolves.
- `from_lookup` needs an explicit `env` (account and region) on the stack. Commit the resulting `cdk.context.json` change.

### 2. Relay record

- `A` record: `relay.example.com` → the Lightsail static IP (from the existing `CfnStaticIp`, `attr_ip_address`), TTL 300.
- No `AAAA` record for now (the instance is reached over IPv4).

### 3. CAA records

On the apex `example.com`, one `CaaRecord` with these values:

| Flag | Tag | Value | Why |
|---|---|---|---|
| 0 | issue | `letsencrypt.org` | Caddy's certificates for the relay |
| 0 | issue | `amazon.com` | ACM certificates for CloudFront (later) |
| 0 | issuewild | `amazon.com` | Wildcard certificates only from ACM (`*.start.example.com`, later) |

**Caddy must then use Let's Encrypt only.** By default, Caddy falls back to ZeroSSL, which these CAA records would refuse. Configure the issuer explicitly in the Caddyfile:

```
relay.example.com {
    tls {
        issuer acme {
            dir https://acme-v02.api.letsencrypt.org/directory
        }
    }
    ...
}
```

If a certificate isn't issued, check Caddy's logs for a CAA or ACME error. **Don't loosen the CAA records without asking the user.**

### 4. Caddy hostname

- Replace the sslip.io hostname with `relay.example.com` in the Caddyfile. Don't keep both.
- Update any references to the sslip.io URL in the repo (README, test scripts, config).
- Deploy the Caddyfile change with the **deployment script**, not through the instance's user data.
- **Don't replace the Lightsail instance.** Changing a `CfnInstance`'s user data can replace it, which would lose the relay pass hashes file and other state on the instance. Run `cdk diff` before every deploy; if it shows the instance being replaced, stop and report instead of deploying.

### 5. Revoke the test relay pass

- Revoke the relay pass created for testing, which starts with `jhqg`. It was pasted into a chat, so it's considered exposed.
- Issue a new pass for testing and give it to the user through the terminal only. Don't write it into any file in the repo, logs or this spec.

## Verification

Run these after deploying:

| Check | Command | Expected |
|---|---|---|
| DNS | `dig +short relay.example.com` | the Lightsail static IP |
| CAA | `dig +short CAA example.com` | the three records above |
| Health | `curl -s -o /dev/null -w '%{http_code}' https://relay.example.com/healthz` | `200` |
| Certificate | `openssl s_client -connect relay.example.com:443 -servername relay.example.com </dev/null \| openssl x509 -noout -issuer -subject` | issuer Let's Encrypt, subject `relay.example.com` |
| HTTP redirect | `curl -s -o /dev/null -w '%{http_code}' http://relay.example.com/healthz` | `308` |
| WebSocket | upgrade on `/v1/connect` over HTTP/1.1 | `101`, then close code `4408` after 5 s without a hello |
| Old pass | hello as host with the revoked test pass | close code `4401` |
| New pass | hello as host with the new pass, then a client on the same channel | both `ready`, binary frames forwarded both ways |
| Old hostname | `curl https://relay.203-0-113-10.sslip.io/healthz` | no longer served |

## Report back

- `cdk diff` output before deploying
- Results of every verification check
- Any deviation from this spec, and why
