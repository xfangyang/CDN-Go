#!/bin/sh
# read-only: desired vs last applied content of the two rehearsal line records (IPs, TTL, weight only)
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "
select id, desired_generation, written_generation, last_error,
  'desired', convert_from(desired_json::text::bytea,'UTF8')::jsonb->'Values', convert_from(desired_json::text::bytea,'UTF8')::jsonb->'Weight',
  'applied', applied_json::text
from cdn_dns_record_state order by id" 2>&1 | cut -c1-600
echo STATE_DONE
