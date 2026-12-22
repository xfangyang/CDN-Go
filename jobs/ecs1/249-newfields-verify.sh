#!/bin/sh
# read-only: do the access logs after the node upgrade carry region, ISP, fingerprints and origin figures?
sleep 90
set -a; . /opt/cdn-go-s8/es.env; set +a
q() { curl -s -m 15 --cacert /opt/cdn-go-s8/es-ca.pem -u "$CDN_MASTER_ES_USERNAME:$CDN_MASTER_ES_PASSWORD" -H 'Content-Type: application/json' "https://172.31.192.1:9200/$1" -d "$2"; echo; }
r='{"range":{"@timestamp":{"gte":"2026-12-22T14:50:20Z","lt":"2026-12-22T14:52:00Z"}}}'
echo "== test requests: fields"
q 'cdn-access/_search?filter_path=hits.total,aggregations' '{"size":0,"track_total_hits":true,"query":{"bool":{"filter":['"$r"',{"prefix":{"uri_path":"/m8-node-"}}]}},"aggs":{"country":{"terms":{"field":"country","missing":"-none-"}},"province":{"terms":{"field":"province","missing":"-none-"}},"city":{"terms":{"field":"city","missing":"-none-"}},"isp":{"terms":{"field":"isp","missing":"-none-"}},"tls":{"terms":{"field":"tls_fingerprint","missing":"-none-"}},"http":{"terms":{"field":"http_fingerprint","missing":"-none-"}},"layer":{"terms":{"field":"layer","missing":"-none-"}},"cache":{"terms":{"field":"cache_status","missing":"-none-"}},"origin_n":{"value_count":{"field":"origin_time"}},"origin_s":{"sum":{"field":"origin_time"}},"origin_b":{"sum":{"field":"origin_bytes"}},"out":{"sum":{"field":"bytes_sent"}}}}' | head -c 2500
echo "== waf stream"
q 'cdn-waf/_search?filter_path=hits.total' '{"size":0,"track_total_hits":true}' | head -c 300
echo END
