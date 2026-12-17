#!/usr/bin/env bash
# Runs a command on the relay instance (humans only); stdin is passed through.
#
#   scripts/ssh.sh <aws-profile> <command>
#   scripts/ssh.sh <aws-profile> 'tail -n 20 /var/log/relay/relay.log'
#
# SSH access: see scripts/instance.sh.
set -euo pipefail

if [[ $# -lt 2 ]]; then
	echo "usage: $0 <aws-profile> <command>" >&2
	exit 2
fi
profile=$1
shift
source "$(dirname "$0")/instance.sh"
connect_instance
ssh_to_instance "$@"
