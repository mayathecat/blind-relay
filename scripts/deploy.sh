#!/usr/bin/env bash
# Deploys the relay to its Lightsail instance (humans only). Safe to run again.
#
#   scripts/deploy.sh <aws-profile> <passes file>
#
# RELAY_DOMAIN sets the host name; without it: relay.<static IP with dashes>.sslip.io.
# Port 22 is opened to this machine's IP only while the script runs, and the SSH
# key is a short-lived one from Lightsail.
set -euo pipefail

if [[ $# -ne 2 ]]; then
	echo "usage: $0 <aws-profile> <passes file>" >&2
	exit 2
fi
profile=$1
passes=$2
[[ -f $passes ]] || { echo "no passes file: $passes" >&2; exit 2; }

root=$(cd "$(dirname "$0")/.." && pwd)
region=eu-south-2 # the names below match infra/stacks/relay_stack.py
instance=relay
static_ip=relay-ip
lightsail() { aws --profile "$profile" --region "$region" lightsail "$@"; }

make -C "$root" build

ip=$(lightsail get-static-ip --static-ip-name "$static_ip" --query staticIp.ipAddress --output text)
host=${RELAY_DOMAIN:-relay.${ip//./-}.sslip.io}
admin_ip=$(curl -fsS https://checkip.amazonaws.com)
port22="fromPort=22,toPort=22,protocol=tcp,cidrs=$admin_ip/32"
echo "Deploying to $host ($ip)"

work=$(mktemp -d)
cleanup() {
	lightsail close-instance-public-ports --instance-name "$instance" --port-info "$port22" >/dev/null ||
		echo "WARNING: port 22 may still be open to $admin_ip; close it in the Lightsail console" >&2
	rm -rf "$work"
}
trap cleanup EXIT
lightsail open-instance-public-ports --instance-name "$instance" --port-info "$port22" >/dev/null

# Short-lived SSH key and certificate, and the instance's host keys.
lightsail get-instance-access-details --instance-name "$instance" --protocol ssh --output json >"$work/access.json"
jq -r .accessDetails.privateKey "$work/access.json" >"$work/key"
jq -r .accessDetails.certKey "$work/access.json" >"$work/key-cert.pub"
jq -r --arg ip "$ip" '.accessDetails.hostKeys[] | "\($ip) \(.algorithm) \(.publicKey)"' "$work/access.json" >"$work/known_hosts"
user=$(jq -r .accessDetails.username "$work/access.json")
chmod 600 "$work/key"
# Ask only for the host key types Lightsail returned (ssh-rsa keys sign with rsa-sha2-*).
host_key_algorithms=$(cut -d' ' -f2 "$work/known_hosts" | sed 's/^ssh-rsa$/rsa-sha2-512,rsa-sha2-256/' | paste -sd, -)
ssh_to_instance() {
	ssh -i "$work/key" -o CertificateFile="$work/key-cert.pub" \
		-o UserKnownHostsFile="$work/known_hosts" -o StrictHostKeyChecking=yes \
		-o HostKeyAlgorithms="$host_key_algorithms" \
		-o ConnectTimeout=5 "$user@$ip" "$@"
}

# The firewall change takes a few seconds.
for _ in $(seq 12); do
	ssh_to_instance true 2>/dev/null && break
	sleep 5
done
ssh_to_instance true || { echo "cannot SSH to the instance (host key types: $host_key_algorithms)" >&2; exit 1; }

files="$work/files"
mkdir -m 700 "$files"
cp "$root/relay/bin/relay" "$root/deploy/setup.sh" "$root/deploy/relay.service" "$root/deploy/logrotate" "$files/"
cp "$root/relay/config.example.json" "$files/config.json"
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
