#!/bin/sh
# read-only: state after the reboot and resize
nproc; free -g | awk '/Mem:|Swap:/{print $1, "total", $2, "avail", $NF}'
df -h / | tail -1 | awk '{print "disk free", $4}'
systemctl list-units --all --no-legend 'cdn-s8-*' 'elasticsearch*' 2>/dev/null | awk '{print $1, $3, $4}'
docker ps --format '{{.Names}} {{.Status}}' 2>/dev/null
ss -lnt | awk '$4 ~ /:(443|18443|9200|5432|6379)$/ {print "listening", $4}' | sort -u
curl -sS --noproxy '*' -m 10 --cacert /opt/cdn-go-s8/master-tls/test-only-ca.pem --resolve admin.8-219-112-231.sslip.io:443:127.0.0.1 -o /dev/null -w "admin api code=%{http_code}\n" https://admin.8-219-112-231.sslip.io/api/admin/v1/captcha 2>&1 | tail -1
git -C /opt/cdn-go-src status --short | head -8; git -C /opt/cdn-go-src log --oneline -1
ls /opt/cdn-go-s8/bin
echo STATE_DONE
