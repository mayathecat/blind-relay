#!/usr/bin/env bash
# Sets up the relay instance from the files next to this script. Run as root
# by scripts/deploy.sh. Safe to run again: every run gives the same state.
set -euo pipefail
cd "$(dirname "$0")"

export DEBIAN_FRONTEND=noninteractive
if ! command -v caddy >/dev/null || ! dpkg -s unattended-upgrades >/dev/null 2>&1; then
	apt-get update -q
	apt-get install -y -q caddy unattended-upgrades
fi
cat >/etc/apt/apt.conf.d/20auto-upgrades <<'CONF'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
CONF
# Reboot when an update needs it, at 03:00 UTC (04:00 in Spain in winter, 05:00 in summer).
cat >/etc/apt/apt.conf.d/52relay-reboot <<'CONF'
Unattended-Upgrade::Automatic-Reboot "true";
Unattended-Upgrade::Automatic-Reboot-Time "03:00";
CONF

# Memory: the instance has about 400 MB. Mask services the relay doesn't need
# (reversible with "systemctl unmask"), and keep a swap file as a safety net.
for unit in multipathd.service multipathd.socket networkd-dispatcher.service fwupd.service fwupd-refresh.timer \
	snapd.service snapd.socket snapd.seeded.service; do
	systemctl cat "$unit" >/dev/null 2>&1 || continue # not there, or masked already
	systemctl mask --now --quiet "$unit"
done
# A snap's unit file lives in /etc/systemd/system, so it can't be masked:
# disable it instead (with snapd masked, nothing enables it again).
ssm=snap.amazon-ssm-agent.amazon-ssm-agent.service
if systemctl cat "$ssm" >/dev/null 2>&1; then systemctl disable --now --quiet "$ssm"; fi
if [[ ! -f /swapfile ]]; then
	fallocate -l 1G /swapfile
	chmod 600 /swapfile
	mkswap /swapfile >/dev/null
fi
swapon --show=NAME --noheadings | grep -qx /swapfile || swapon /swapfile
grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >>/etc/fstab
echo 'vm.swappiness = 10' >/etc/sysctl.d/90-relay.conf # swap only under pressure
sysctl --quiet --load /etc/sysctl.d/90-relay.conf

id relay >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin relay
install -d -m 0755 /opt/relay
install -d -m 0750 -o root -g relay /etc/relay
install -d -m 0750 -o root -g adm /var/log/relay
install -m 0755 relay /opt/relay/relay
install -m 0640 -o root -g relay config.json /etc/relay/
rm -f /etc/relay/passes # replaced by /var/lib/relay/state.json
ln -sf /opt/relay/relay /usr/local/bin/relay # for "sudo relay admin"
install -m 0644 relay.service /etc/systemd/system/relay.service
install -m 0644 logrotate /etc/logrotate.d/relay
install -m 0644 Caddyfile /etc/caddy/Caddyfile

systemctl daemon-reload
systemctl enable --quiet relay caddy
systemctl restart relay
systemctl reload-or-restart caddy

sleep 2
if ! systemctl is-active --quiet relay; then
	echo "relay is not running:" >&2
	tail -n 5 /var/log/relay/relay.log >&2
	exit 1
fi
