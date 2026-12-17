#!/usr/bin/env bash
# Prints the relay's memory and CPU every 10 s for the given seconds (default 300).
# Run on the instance: scripts/ssh.sh <profile> 'bash -s 420' < deploy/measure.sh
set -euo pipefail
seconds=${1:-300}
pid=$(systemctl show relay -p MainPID --value)
ticks() { awk '{print $14 + $15}' "/proc/$pid/stat"; } # user + system CPU, 1/100 s

echo "time_utc relay_rss_mb relay_cpu_% avail_mem_mb peers load1"
prev=$(ticks)
for _ in $(seq $((seconds / 10))); do
	sleep 10
	now=$(ticks)
	cpu=$(((now - prev) / 10)) # ticks in 10 s -> % of one CPU
	prev=$now
	rss=$(awk '/VmRSS/ {print int($2 / 1024)}' "/proc/$pid/status")
	avail=$(awk '/MemAvailable/ {print int($2 / 1024)}' /proc/meminfo)
	peers=$(ss -Htn state established '( sport = :8080 )' | wc -l)
	load=$(cut -d' ' -f1 /proc/loadavg)
	printf "%s %12s %11s %12s %5s %5s\n" "$(date -u +%T)" "$rss" "$cpu" "$avail" "$peers" "$load"
done
