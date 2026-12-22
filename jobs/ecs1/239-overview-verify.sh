#!/bin/sh
# read-only: compare 60 test requests (path /m806-check) with usage minutes and access logs; counts only
sleep 150
q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "$1" 2>&1 | head -30; }
echo "== now"; date -u +%FT%TZ
echo "== usage minutes 08:49-08:53 by resource"
q "select to_char(minute at time zone 'UTC','HH24:MI'), resource_type, resource_id, requests, bytes_out from cdn_usage_minute where minute >= '2026-12-22 08:49:00+00' and minute < '2026-12-22 08:54:00+00' order by 1,2,3"
echo "== today (Asia/Shanghai day) total requests / bytes_out / peak bps"
q "select coalesce(sum(r),0), coalesce(sum(b),0), coalesce(max(b)*8/60,0) from (select minute, sum(requests) r, sum(bytes_out) b from cdn_usage_minute where minute >= '2026-12-21 16:00:00+00' group by minute) t"
set -a; . /opt/cdn-go-s8/es.env; set +a
es() { curl -s -m 15 --cacert /opt/cdn-go-s8/es-ca.pem -u "$CDN_MASTER_ES_USERNAME:$CDN_MASTER_ES_PASSWORD" -H 'Content-Type: application/json' "https://172.31.192.1:9200/cdn-access/_search?filter_path=hits.total,aggregations" -d "$1" | head -c 1500; echo; }
echo "== path /m806-check"
es '{"size":0,"track_total_hits":true,"query":{"bool":{"filter":[{"term":{"uri_path":"/m806-check"}},{"range":{"@timestamp":{"gte":"2026-12-22T08:49:00Z"}}}]}},"aggs":{"site":{"terms":{"field":"site_id","missing":0}},"host":{"terms":{"field":"host"}},"user":{"terms":{"field":"user_id","missing":0}},"bytes":{"sum":{"field":"bytes_sent"}}}}'
echo "== last 30 min top hosts"
es '{"size":0,"track_total_hits":true,"query":{"range":{"@timestamp":{"gte":"now-30m"}}},"aggs":{"host":{"terms":{"field":"host","size":8},"aggs":{"bytes":{"sum":{"field":"bytes_sent"}}}}}}'
echo "== master errors since deploy mentioning overview"
journalctl -u cdn-s8-master-api --since '20 min ago' --no-pager 2>/dev/null | grep -i overview | grep -iE 'error|fail|panic' | sed -E 's/[A-Za-z0-9_\/+-]{40,}/***/g' | cut -c1-220 | tail -10
echo END
