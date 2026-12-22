#!/bin/sh
# read-only: are usage minutes current, and do recent access logs belong to a site? counts only
q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "$1" 2>&1 | head -20; }
echo "== now"; date -u +%FT%TZ
echo "== tables"; q "select table_name from information_schema.tables where table_schema='public' and table_name ~ 'usage|ban|recharge|order|audit|user_package' order by 1"
echo "== usage minute: rows, first, last"; q "select count(*), min(minute), max(minute) from cdn_usage_minute"
echo "== usage last 10"; q "select minute, resource_type, resource_id, requests, bytes_out from cdn_usage_minute order by minute desc limit 10"
set -a; . /opt/cdn-go-s8/es.env; set +a
echo "== access logs since 06:40Z by site_id (empty = no site matched)"
curl -s -m 15 --cacert /opt/cdn-go-s8/es-ca.pem -u "$CDN_MASTER_ES_USERNAME:$CDN_MASTER_ES_PASSWORD" -H 'Content-Type: application/json' \
  'https://172.31.192.1:9200/cdn-access/_search?filter_path=hits.total,aggregations' \
  -d '{"size":0,"query":{"range":{"@timestamp":{"gte":"2026-12-22T06:40:00Z"}}},"aggs":{"site":{"terms":{"field":"site_id","missing":0}},"status":{"terms":{"field":"status"}}}}' | head -c 900; echo
