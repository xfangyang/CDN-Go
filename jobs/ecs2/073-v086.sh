for i in $(seq 1 60); do v=$(/opt/cdn-go/agent/bin/cdn-agent --version | head -1); case "$v" in *0.8.6*) break;; esac; sleep 10; done
echo "agent: $v  active=$(systemctl is-active cdn-agent)"; sleep 40
S=/opt/cdn-go/edge/run/mh.sock
echo "drain_bans: $(curl -s --unix-socket $S -m 5 -X POST -H 'Content-Type: application/json' -d '{"operation":"drain_bans","limit":5}' http://unix/firewall)"
echo "drain_crawlers: $(curl -s --unix-socket $S -m 5 -X POST -H 'Content-Type: application/json' -d '{"operation":"drain_crawlers","limit":5}' http://unix/firewall)"
echo "firewall errors in last 3 min: $(journalctl -u cdn-agent --since '-3 min' --no-pager | grep -c FIREWALL_CONTROL)"
journalctl -u cdn-agent --since '-3 min' --no-pager | grep -v FIREWALL_CONTROL_HTTP_404 | tail -n 4 | cut -c1-200
echo "bundle: $(readlink /opt/cdn-go/edge/current)"
