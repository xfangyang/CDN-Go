#!/bin/sh
# new master: install it against the existing license center (stays unactivated), then ES
export HOME=/root NODE_OPTIONS=--max-old-space-size=4096
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
private=$(ip -4 route get 100.100.100.200 | sed -n 's/.* src \([0-9.]*\).*/\1/p')
public=$(curl -sf -m 5 http://100.100.100.200/latest/meta-data/eipv4 || curl -sf -m 5 http://100.100.100.200/latest/meta-data/public-ipv4)
echo "private=$private public=$public"
export CDN_S8_VENDOR_LICENSE_URL=https://license.47-236-66-47.sslip.io
export CDN_S8_VENDOR_LICENSE_KEY=TI4nRTgHsAd7ScZgPiHAhPKBkNxb_2Pi1lJvx-w1pmg
curl -s -m 10 -o /dev/null -w "license center healthz: %{http_code}\n" $CDN_S8_VENDOR_LICENSE_URL/healthz
# Job output is public: mask anything that looks like a key or password.
run() { rc=0; "$@" > /root/job.log 2>&1 || rc=$?; sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g' /root/job.log; [ $rc -eq 0 ] || exit $rc; }
run sh scripts/s8/prepare-master.sh "$public" "$private"
run sh scripts/s8/prepare-es.sh "$private"
echo PREPARE_DONE
