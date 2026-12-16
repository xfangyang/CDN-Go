hostname; id -un; uptime; free -m | sed -n 2p; df -h / | tail -1
systemctl is-active cdn-relay
docker ps --format '{{.Names}} {{.Status}}' || true
ls /opt/cdn-go-s8 2>/dev/null | head -20
tail -n 5 /root/s8.out 2>/dev/null
