systemctl is-active cdn-agent cdn-edge cdn-filebeat
journalctl -u cdn-agent --no-pager -n 8 -o cat | cut -c1-300
journalctl -u cdn-edge --no-pager -n 8 -o cat | cut -c1-300
ss -ltn | grep -E ':(80|443)\b'
