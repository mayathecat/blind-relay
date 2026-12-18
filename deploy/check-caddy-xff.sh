#!/usr/bin/env bash
# Checks that the Caddyfile hides a client's forged X-Forwarded-For from the
# relay: Caddy must pass on the client's real address only. Runs Caddy in
# Docker with deploy/Caddyfile (minus TLS) in front of an echo of the header.
#
#   deploy/check-caddy-xff.sh
set -euo pipefail
cd "$(dirname "$0")"

# The site on :9080 is the Caddyfile's, without its tls block; the one on
# 127.0.0.1:8080 stands in for the relay.
config=$(sed -e 's|^RELAY_HOST {|http://:9080 {|' -e '/^\ttls {/,/^\t}/d' Caddyfile)
config+=$'\nhttp://127.0.0.1:8080 {\n\trespond "{header.X-Forwarded-For}"\n}\n'

name=caddy-xff-check-$$
docker run -d --rm --name "$name" -e CADDYFILE="$config" caddy:2 \
	sh -c 'printf "%s" "$CADDYFILE" >/tmp/Caddyfile && caddy run --adapter caddyfile --config /tmp/Caddyfile' >/dev/null
trap 'docker rm -f "$name" >/dev/null' EXIT
sleep 2

fail=0
for forged in "198.51.100.66" "198.51.100.66, 198.51.100.67"; do
	got=$(docker exec "$name" wget -qO- --header "X-Forwarded-For: $forged" http://127.0.0.1:9080/healthz)
	if [[ $got == 127.0.0.1 ]]; then
		echo "ok: forged '$forged' -> relay sees '$got'"
	else
		echo "FAIL: forged '$forged' -> relay sees '$got', want '127.0.0.1'" >&2
		fail=1
	fi
done
exit $fail
