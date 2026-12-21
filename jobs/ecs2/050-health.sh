# 只读体检：节点服务状态与版本。不打印任何密钥。
date -u; uptime
echo "--- mem/disk"; free -m | head -2; df -h / | tail -1
echo "--- services"
for u in cdn-agent cdn-edge cdn-filebeat cdn-relay; do echo "$u: $(systemctl is-active $u 2>/dev/null)"; done
echo "--- versions"
(/opt/cdn-agent/bin/cdn-agent version || cdn-agent version) 2>&1 | head -2
(openresty -v || /opt/cdn-edge/openresty/bin/openresty -v) 2>&1 | head -2
echo "--- listen"; ss -ltnp 2>/dev/null | awk '{print $4,$6}' | grep -E ':(80|443)\b' | sed 's/users:.*//' | sort -u
echo "--- agent recent"; journalctl -u cdn-agent --since '-15 min' --no-pager 2>/dev/null | tail -n 8 | cut -c1-220
echo "--- done"
