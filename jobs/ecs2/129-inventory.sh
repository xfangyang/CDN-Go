#!/bin/sh
# read-only inventory for the rehearsal plan: no changes, no file contents
echo "== os"; . /etc/os-release; echo "$PRETTY_NAME $(uname -m)"; nproc; free -h | head -2; df -h / | tail -1
echo "== services"; systemctl list-units --no-legend --type=service 'cdn*' | awk '{print $1,$3,$4}'
echo "== listeners"; ss -lntp | awk 'NR>1{print $4}' | sort -u | tr '\n' ' '; echo
ls -d /opt/cdn-go* /etc/cdn-go* /var/lib/cdn-go* 2>/dev/null
echo INVENTORY_END
