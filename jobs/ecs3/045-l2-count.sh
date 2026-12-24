#!/bin/sh
# read-only: requests counted per node for the two-tier probe (site traffic since 15:02 local)
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "select node_id, sum(requests) requests, sum(body_bytes_out) billed, sum(bytes_out) raw, max(minute) from cdn_usage_minute where resource_type='site' and minute >= timestamptz '2026-12-24 15:02:00+08' and minute < timestamptz '2026-12-24 15:09:00+08' group by node_id order by node_id" 2>&1
echo DONE
