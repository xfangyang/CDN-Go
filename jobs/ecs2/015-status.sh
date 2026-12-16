systemctl is-active cdn-agent cdn-edge cdn-filebeat
journalctl -u cdn-agent --since "15 min ago" --no-pager -o cat | cut -c1-300 | grep -v 500_REJECTED | tail -n 8
ls -la /var/log/cdn-go 2>&1 | head
ls /opt/cdn-go/agent/ /opt/cdn-go/agent/bundles 2>&1 | head -20
ss -ltn | grep -E ':(80|443)\b'
