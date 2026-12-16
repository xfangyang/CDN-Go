hostname; id -un; uptime; free -m | sed -n 2p; df -h / | tail -1
systemctl is-active cdn-relay
ss -ltn | awk 'NR>1{print $4}' | sort -u | head
