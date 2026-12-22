#!/bin/sh
# read-only: after the log pages deploy. No client addresses or log contents are printed.
set -a; . /opt/cdn-go-s8/es.env; set +a
q() { curl -s -m 15 --cacert /opt/cdn-go-s8/es-ca.pem -u "$CDN_MASTER_ES_USERNAME:$CDN_MASTER_ES_PASSWORD" -H 'Content-Type: application/json' "https://172.31.192.1:9200/$1" -d "$2"; echo; }
echo "== marked requests"
q 'cdn-access/_search?filter_path=hits.total.value,aggregations.*.buckets' '{"size":0,"track_total_hits":true,"query":{"bool":{"filter":[{"range":{"@timestamp":{"gte":"now-2h"}}},{"prefix":{"uri_path":"/m8-log-check-1223"}}]}},"aggs":{"path":{"terms":{"field":"uri_path"}},"status":{"terms":{"field":"status"}},"user":{"terms":{"field":"user_id"}}}}' | head -c 1200
echo "== permissions"
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "select p.code, r.code from sys_permissions p join sys_role_permissions rp on rp.permission_id=p.id join sys_roles r on r.id=rp.role_id where p.code like '%access-log%' order by 1,2" 2>&1 | head -20
echo "== download table"
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "select status, count(*) from cdn_log_download group by 1" 2>&1 | head
echo "== task process errors since deploy"
journalctl -u cdn-s8-master-task --since '-25 min' --no-pager 2>/dev/null | grep -i 'level=error\|ERROR\|panic' | grep -iv 'heartbeat' | tail -5 | sed -E 's/[A-Za-z0-9+\/_-]{32,}/***/g' | cut -c1-220
ls -ld /opt/cdn-go/data /opt/cdn-go/data/downloads 2>&1
echo END
