systemctl restart cdn-agent
sleep 40
systemctl is-active cdn-agent cdn-edge cdn-filebeat
journalctl -u cdn-agent --since "1 min ago" --no-pager -o cat | cut -c1-300 | tail -n 8
ss -ltn | grep -E ':(80|443)\b'
ls /var/log/cdn-go 2>&1
