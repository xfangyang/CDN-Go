#!/bin/sh
# read-only: is ES healthy and still receiving access logs? counts and times only
set -a; . /opt/cdn-go-s8/es.env; set +a
q() { curl -s -m 15 --cacert /opt/cdn-go-s8/es-ca.pem -u "$CDN_MASTER_ES_USERNAME:$CDN_MASTER_ES_PASSWORD" -H 'Content-Type: application/json' "https://172.31.192.1:9200/$1" -d "$2"; echo; }
echo "== now"; date -u +%FT%TZ
echo "== health"; curl -s -m 5 http://127.0.0.1:9200/_cluster/health | head -c 300; echo
echo "== indices (name, docs, size)"; q '_cat/indices/.ds-cdn-*?h=index,docs.count,store.size&s=index' '' | head -30
for s in cdn-access cdn-stream-access cdn-waf cdn-stat-minute; do
    echo "== $s count and last @timestamp"
    q "$s/_search?filter_path=hits.total,aggregations" '{"size":0,"track_total_hits":true,"aggs":{"last":{"max":{"field":"@timestamp"}}}}' | head -c 400
done
echo "== disk"; df -h /opt | tail -1
