#!/bin/sh
# read-only: can this host take a monitor point without touching existing services
. /etc/os-release; echo "os=$ID $VERSION_ID"
python3 -c 'import sys; print("python", sys.version.split()[0])'
ls -d /opt/cdn-go /opt/cdn-go/* /opt/cdn-go-s8 2>/dev/null | tr '\n' ' '; echo
systemctl list-units --no-legend 'cdn-*' | awk '{print $1, $3}' | tr '\n' ' '; echo
df -h / | tail -1 | awk '{print "disk free", $4}'; free -m | awk '/Mem:/{print "mem available MB", $7}'
ip -4 -o addr show scope global | awk '{print $2, $4}' | head -3
curl -sS -m 8 -k -o /dev/null -w "new master comm port code=%{http_code}\n" https://172.31.192.5:18443/ 2>&1 | tr '\n' ' '; echo
echo PRECHECK_DONE
