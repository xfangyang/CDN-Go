for i in 1 2 3; do echo "-- request $i"; curl -s -m 8 -D - -o /dev/null -H "Host: awm.pulsescdn.com" http://127.0.0.1/ | head -12; echo "curl exit=$?"; sleep 1; done
systemctl is-active cdn-edge cdn-agent
journalctl -u cdn-agent --since "-5min" --no-pager | tail -6 | cut -c1-220
