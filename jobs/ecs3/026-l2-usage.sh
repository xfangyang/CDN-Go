#!/bin/sh
# read-only: billed and raw bytes per node for the rehearsal site, last 12 minutes
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' ' -c "select column_name from information_schema.columns where table_name='cdn_usage_minute' and column_name like '%minute%' limit 3"
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -F ' | ' -c "select node_id, resource_type, sum(requests) requests, sum(body_bytes_out) billed, sum(bytes_out) raw, count(*) rows from cdn_usage_minute where minute >= (select max(minute) from cdn_usage_minute) - interval '12 minutes' group by 1,2 order by 1,2" 2>&1
echo DONE
