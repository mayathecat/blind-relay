#!/usr/bin/env bash
# Prints the relay's host name: relay.$RELAY_DOMAIN, or the sslip.io name
# without a domain (see scripts/instance.sh).
#
#   export RELAY_HOST=$(scripts/host.sh <aws-profile>)
set -euo pipefail

if [[ $# -ne 1 ]]; then
	echo "usage: $0 <aws-profile>" >&2
	exit 2
fi
profile=$1
source "$(dirname "$0")/instance.sh"
echo "$host"
