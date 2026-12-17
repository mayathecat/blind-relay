#!/usr/bin/env bash
# Deploys the relay to its Lightsail instance (humans only). Safe to run again.
#
#   scripts/deploy.sh <aws-profile> <passes file>
#
# RELAY_DOMAIN sets the host name; without it: relay.<static IP with dashes>.sslip.io.
# RELAY_CONFIG sets the config file; without it: relay/config.example.json.
# SSH access: see scripts/instance.sh.
set -euo pipefail

if [[ $# -ne 2 ]]; then
	echo "usage: $0 <aws-profile> <passes file>" >&2
	exit 2
fi
profile=$1
passes=$2
[[ -f $passes ]] || { echo "no passes file: $passes" >&2; exit 2; }
source "$(dirname "$0")/instance.sh"
config=${RELAY_CONFIG:-$root/relay/config.example.json}

make -C "$root" build
echo "Deploying to $host ($ip) with $(basename "$config")"
connect_instance

files="$work/files"
mkdir -m 700 "$files"
cp "$root/relay/bin/relay" "$root/deploy/setup.sh" "$root/deploy/relay.service" "$root/deploy/logrotate" "$files/"
cp "$config" "$files/config.json"
cp "$passes" "$files/passes"
sed "s/RELAY_HOST/$host/" "$root/deploy/Caddyfile" >"$files/Caddyfile"

tar -C "$files" -cz . | ssh_to_instance '
	set -e
	d=$(mktemp -d)
	trap "rm -rf $d" EXIT
	tar -xz -C "$d"
	sudo bash "$d/setup.sh"'

# Caddy may need a moment for the certificate on the first deploy.
for _ in $(seq 12); do
	if curl -fsS "https://$host/healthz" >/dev/null 2>&1; then
		echo "Live: wss://$host/v1/connect"
		exit 0
	fi
	sleep 5
done
echo "https://$host/healthz did not answer" >&2
exit 1
