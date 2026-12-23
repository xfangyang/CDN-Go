#!/bin/sh
# read-only: which machine is this
. /etc/os-release
echo "private=$(hostname -I | awk '{print $1}') public=$(curl -sf -m 5 http://100.100.100.200/latest/meta-data/eipv4 || curl -sf -m 5 http://100.100.100.200/latest/meta-data/public-ipv4)"
echo "$PRETTY_NAME $(uname -m) cpus=$(nproc)"; free -h | head -2; df -h / | tail -1
ss -ltn | awk 'NR>1 {print $4}' | tr '\n' ' '; echo
echo HELLO_DONE
