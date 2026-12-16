sleep 20
systemctl is-active cdn-agent cdn-edge cdn-filebeat
journalctl -u cdn-agent --since "5 min ago" --no-pager -o cat | cut -c1-300 | grep -v 500_REJECTED | tail -n 8
ls /var/log/cdn-go 2>&1 | head
ss -ltn | grep -E ':(80|443)\b'
