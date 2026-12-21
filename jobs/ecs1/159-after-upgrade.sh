echo "ip: $(curl -s -m 5 https://api.ipify.org 2>/dev/null || curl -s -m 5 http://100.100.100.200/latest/meta-data/eipv4)"
echo "priv: $(hostname -I)"; nproc; free -m | sed -n 2p; df -h / | tail -1; uptime
systemctl is-active cdn-s8-master-api cdn-s8-master-task cdn-s8-license-api docker cdn-relay
docker ps --format '{{.Names}} {{.Status}}' | head
pgrep -af deploy-fe | head -2
