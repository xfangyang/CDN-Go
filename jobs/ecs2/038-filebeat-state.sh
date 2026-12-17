#!/bin/sh
# read-only: filebeat state on node (no secrets printed)
echo "== units"; systemctl list-units --type=service --no-pager 2>/dev/null | grep -iE 'cdn|filebeat' 
echo "== filebeat bin/config"; ls -la /opt/cdn-go /opt/cdn-go/filebeat 2>&1 | head -30
echo "== filebeat proc"; pgrep -a filebeat | head -3
echo "== agent log ES/filebeat lines"; journalctl -u cdn-agent --no-pager -n 500 2>/dev/null | grep -iE 'filebeat|elastic|es_' | tail -8 | cut -c1-240
echo "== access log files"; ls -la /var/log/cdn-go 2>&1 | head
echo "== reach ES private"; curl -s -m 5 -o /dev/null -w '%{http_code}\n' http://172.31.192.1:9200/ 2>&1
