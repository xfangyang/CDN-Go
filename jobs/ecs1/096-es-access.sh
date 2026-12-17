#!/bin/sh
# read-only: shape/freshness of cdn-access docs (selected fields only, no headers/bodies)
set -a; . /opt/cdn-go-s8/es.env; set +a
q() { curl -s -m 15 --cacert /opt/cdn-go-s8/es-ca.pem -u "$CDN_MASTER_ES_USERNAME:$CDN_MASTER_ES_PASSWORD" -H 'Content-Type: application/json' "https://172.31.192.1:9200/$1" -d "$2"; echo; }
echo "== now"; date -u +%FT%TZ
echo "== latest 3 docs"
q 'cdn-access/_search' '{"size":3,"sort":[{"@timestamp":"desc"}],"_source":["@timestamp","host","scheme","status","cache_status","node_id","site_id","user_id","user_package_id","request_time","body_bytes_sent","upstream_addr","http_version","tls_protocol","blocked_by","country","isp"]}' | head -c 2500
echo "== agg host/cache_status/status/site_id/user_id"
q 'cdn-access/_search' '{"size":0,"aggs":{"host":{"terms":{"field":"host"}},"cache":{"terms":{"field":"cache_status"}},"status":{"terms":{"field":"status"}},"site":{"terms":{"field":"site_id"}},"user":{"terms":{"field":"user_id"}},"first":{"min":{"field":"@timestamp"}},"last":{"max":{"field":"@timestamp"}}}}' | head -c 2500
echo "== stat-minute latest 2"
q 'cdn-stat-minute/_search' '{"size":2,"sort":[{"@timestamp":"desc"}]}' | head -c 1500
