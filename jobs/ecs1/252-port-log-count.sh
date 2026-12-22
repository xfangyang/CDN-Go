#!/bin/sh
# read-only: are there any port session records at all? Counts only.
set -a; . /opt/cdn-go-s8/es.env; set +a
q() { curl -s -m 15 --cacert /opt/cdn-go-s8/es-ca.pem -u "$CDN_MASTER_ES_USERNAME:$CDN_MASTER_ES_PASSWORD" -H 'Content-Type: application/json' "https://172.31.192.1:9200/$1" -d "$2"; echo; }
echo "== port sessions, all time"
q 'cdn-stream-access/_search?filter_path=hits.total.value,aggregations' '{"size":0,"track_total_hits":true,"aggs":{"first":{"min":{"field":"@timestamp"}},"last":{"max":{"field":"@timestamp"}}}}' | head -c 500
echo "== port forwards"
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -c "select table_name from information_schema.tables where table_schema='public' and table_name like 'cdn_%stream%' or table_name like 'cdn_%forward%'" 2>&1 | head
echo END
