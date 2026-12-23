#!/bin/sh
# new master: check out the repository and install the tool chain and edge runtime
set -eu
export HOME=/root
[ -d /opt/cdn-go-src ] || git clone -q https://github.com/xfangyang/CDN-Go.git /opt/cdn-go-src
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
sh scripts/s8/setup-host.sh
echo SETUP_DONE
