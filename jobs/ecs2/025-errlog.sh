ls /opt/cdn-go/edge/logs 2>/dev/null | head; find /opt/cdn-go /var/log -name "error*.log" 2>/dev/null | head -5
for f in $(find /opt/cdn-go /var/log -name "error*.log" -mmin -30 2>/dev/null | head -3); do echo "== $f"; tail -15 $f | cut -c1-400; done
journalctl -u cdn-edge --since "-10min" --no-pager | tail -8 | cut -c1-300
