# 只读体检：服务状态、版本、资源。不打印任何密钥。
date -u; uptime
echo "--- mem/disk"; free -m | head -2; df -h / | tail -1
echo "--- services"
for u in cdn-master-api cdn-master-task cdn-license-api cdn-relay postgresql redis redis-server elasticsearch; do
  s=$(systemctl is-active $u 2>/dev/null); [ -n "$s" ] && echo "$u: $s"
done
systemctl list-units --type=service --no-pager 2>/dev/null | grep -E 'cdn|elastic|postgres|redis' | awk '{print $1,$3,$4}'
echo "--- versions"
for b in /opt/cdn-master/bin/cdn-master /opt/cdn-license/bin/cdn-license; do [ -x $b ] && { echo $b; $b version 2>&1 | head -2; }; done
ls -d /opt/cdn* /srv/cdn* 2>/dev/null
echo "--- source"
for d in /opt/CDN-Go /srv/CDN-Go /root/CDN-Go /opt/cdn-src; do [ -d $d/.git ] && { echo $d; git -C $d log --oneline -1; git -C $d status -sb | head -3; }; done
echo "--- listen"; ss -ltnp 2>/dev/null | awk '{print $4,$6}' | grep -E ':(80|443|7855|8443|18443|5432|6379|9200)\b' | sed 's/users:.*//' | sort -u
echo "--- done"
