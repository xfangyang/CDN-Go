#!/bin/sh
# read-only: filebeat config with secrets redacted + recent filebeat log
echo "== conf files"; ls -la /opt/cdn-go/filebeat/conf
echo "== filebeat.yml (redacted)"
sed -E 's/(api_key|password|username|token|key)([^:]*):.*/\1\2: <redacted>/I' /opt/cdn-go/filebeat/conf/filebeat.yml | head -80
echo "== filebeat log tail"
ls /opt/cdn-go/filebeat/logs
tail -n 25 /opt/cdn-go/filebeat/logs/* 2>/dev/null | cut -c1-300
journalctl -u cdn-filebeat --no-pager -n 25 2>/dev/null | cut -c1-300
echo "== reach ES https"; curl -sk -m 5 -o /dev/null -w '%{http_code}\n' https://172.31.192.1:9200/
