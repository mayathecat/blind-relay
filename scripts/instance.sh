# Shared by deploy.sh and ssh.sh (source it; set $profile first).
#
# connect_instance opens port 22 to this machine's IP until the calling script
# exits, gets a short-lived SSH key from Lightsail and defines ssh_to_instance.
# Lightsail returns no host keys, so the first connection records the instance's
# host key in RELAY_KNOWN_HOSTS (default ~/.config/relay/known_hosts) and later
# ones refuse a different key.

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
region=${RELAY_REGION:-us-east-1} # as in infra/stacks/relay_stack.py, like the names below
instance=relay
static_ip=relay-ip
lightsail() { aws --profile "$profile" --region "$region" lightsail "$@"; }

ip=$(lightsail get-static-ip --static-ip-name "$static_ip" --query staticIp.ipAddress --output text)
# As in infra/stacks/relay_stack.py: without a domain, an sslip.io name.
if [[ -n ${RELAY_DOMAIN:-} ]]; then host=relay.$RELAY_DOMAIN; else host=relay.${ip//./-}.sslip.io; fi

connect_instance() {
	admin_ip=$(curl -fsS https://checkip.amazonaws.com)
	port22="fromPort=22,toPort=22,protocol=tcp,cidrs=$admin_ip/32"
	work=$(mktemp -d)
	trap close_instance EXIT
	lightsail open-instance-public-ports --instance-name "$instance" --port-info "$port22" >/dev/null

	lightsail get-instance-access-details --instance-name "$instance" --protocol ssh --output json >"$work/access.json"
	jq -r .accessDetails.privateKey "$work/access.json" >"$work/key"
	jq -r .accessDetails.certKey "$work/access.json" >"$work/key-cert.pub"
	user=$(jq -r .accessDetails.username "$work/access.json")
	chmod 600 "$work/key"

	known_hosts=${RELAY_KNOWN_HOSTS:-$HOME/.config/relay/known_hosts}
	mkdir -p "$(dirname "$known_hosts")"
	touch "$known_hosts"
	local first_time
	first_time=$(ssh-keygen -F "$ip" -f "$known_hosts" >/dev/null && echo no || echo yes)

	# The firewall change takes a few seconds.
	for _ in $(seq 12); do
		ssh_to_instance true 2>/dev/null </dev/null && break
		sleep 5
	done
	ssh_to_instance true </dev/null || { echo "cannot SSH to the instance" >&2; exit 1; }
	if [[ $first_time == yes ]]; then
		echo "Recorded the instance's host key in $known_hosts:" >&2
		ssh-keygen -l -F "$ip" -f "$known_hosts" | grep -v '^#' >&2 || true
		echo "To check it, run 'ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub' in Lightsail's browser SSH." >&2
	fi
}

ssh_to_instance() {
	ssh -i "$work/key" -o CertificateFile="$work/key-cert.pub" \
		-o UserKnownHostsFile="$known_hosts" -o StrictHostKeyChecking=accept-new \
		-o ConnectTimeout=5 "$user@$ip" "$@"
}

close_instance() {
	lightsail close-instance-public-ports --instance-name "$instance" --port-info "$port22" >/dev/null ||
		echo "WARNING: port 22 may still be open to $admin_ip; close it in the Lightsail console" >&2
	rm -rf "$work"
}
