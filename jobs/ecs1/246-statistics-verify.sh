#!/bin/sh
# read-only: compare 30 test requests (/m8-verify-1222-a x20, -b x10) with raw logs; check templates and permissions
sleep 60
set -a; . /opt/cdn-go-s8/es.env; set +a
q() { curl -s -m 15 --cacert /opt/cdn-go-s8/es-ca.pem -u "$CDN_MASTER_ES_USERNAME:$CDN_MASTER_ES_PASSWORD" -H 'Content-Type: application/json' "https://172.31.192.1:9200/$1" ${2:+-d "$2"}; echo; }
echo "== now"; date -u +%FT%TZ
range='{"range":{"@timestamp":{"gte":"2026-12-22T14:28:00Z","lt":"2026-12-22T14:31:00Z"}}}'
echo "== test paths: count, bytes"
q 'cdn-access/_search?filter_path=hits.total,aggregations' '{"size":0,"track_total_hits":true,"query":{"bool":{"filter":['"$range"',{"terms":{"uri_path":["/m8-verify-1222-a","/m8-verify-1222-b"]}}]}},"aggs":{"path":{"terms":{"field":"uri_path"},"aggs":{"out":{"sum":{"field":"bytes_sent"}}}},"status":{"terms":{"field":"status"}},"site":{"terms":{"field":"site_id","missing":0}},"cache":{"terms":{"field":"cache_status","missing":"none"}},"minute":{"date_histogram":{"field":"@timestamp","fixed_interval":"1m"}}}}' | head -c 1800
echo "== all requests in the same window by host"
q 'cdn-access/_search?filter_path=hits.total,aggregations' '{"size":0,"track_total_hits":true,"query":{"bool":{"filter":['"$range"']}},"aggs":{"host":{"terms":{"field":"host","size":6},"aggs":{"out":{"sum":{"field":"bytes_sent"}}}}}}' | head -c 1000
echo "== new fields in template"
q '_index_template/cdn-access*?filter_path=index_templates.name,index_templates.index_template.template.mappings.properties.origin_time,index_templates.index_template.template.mappings.properties.http_fingerprint' '' | head -c 600
echo "== ILM errors"
q 'cdn-*/_ilm/explain?only_errors=true&filter_path=indices' | head -c 600
echo "== statistics permissions"
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "select p.code, r.code from sys_permissions p join sys_role_permissions rp on rp.permission_id=p.id join sys_roles r on r.id=rp.role_id where p.code like '%statistics%' order by 1,2" 2>&1 | head -20
echo "== task/api errors since deploy"
journalctl -u cdn-s8-master-api -u cdn-s8-master-task --since '10 min ago' --no-pager 2>/dev/null | grep -iE 'es maintenance|retention|statistics|panic' | sed -E 's/[A-Za-z0-9_\/+-]{40,}/***/g' | cut -c1-220 | tail -10
echo END
