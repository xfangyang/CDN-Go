/opt/cdn-go/agent/bin/cdn-agent --version
systemctl is-active cdn-agent cdn-edge
curl -s -m 8 -o /dev/null -w "site http=%{http_code}\n" -H "Host: awm.pulsescdn.com" http://127.0.0.1/
journalctl -u cdn-agent --since "-15min" --no-pager | grep -iE "upgrade|version|rollback" | tail -5 | cut -c1-200
ls /opt/cdn-go/agent/bundles | tr '\n' ' '
