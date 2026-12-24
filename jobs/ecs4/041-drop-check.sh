#!/bin/sh
# read-only: did this node record the four requests the client saw dropped? prints counts only, no client addresses
set -u
files=$(find /opt/cdn-go /var/log -type f \( -name '*access*.log' -o -name '*access*.json' -o -name 'waf.json' -o -name 'site*.log' -o -name 'site*.json' \) 2>/dev/null)
echo "log files:"; for f in $files; do echo "  $f"; done
for f in $files; do
  total=$(grep -c 'drop1=' "$f"); [ "$total" -gt 0 ] || continue
  echo "$f drop1_total=$total dropped_four=$(grep -cE 'drop1=(787|788|789|790)([^0-9]|$)' "$f") drop2_total=$(grep -c 'drop2=' "$f")"
done
nstat -az TcpExtListenOverflows TcpExtListenDrops TcpExtTCPReqQFullDrop 2>/dev/null | awk '!/^#/{print $1" "$2}'
dmesg 2>/dev/null | grep -ciE 'syn flood|nf_conntrack: table full' | sed 's/^/kernel drop warnings: /'
echo "worker crashes: $(grep -rhE 'exited on signal|worker process .* exited' /opt/cdn-go 2>/dev/null | wc -l)"
echo DONE
