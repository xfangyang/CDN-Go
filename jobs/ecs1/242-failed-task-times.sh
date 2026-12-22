#!/bin/sh
# read-only: when did the failed background tasks actually fail; counts only
q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "$1" 2>&1 | head -40; }
echo "== now"; date -u +%FT%TZ
echo "== failed by type: count, updated in 24h, completed_at set, first_failed_at set"
q "select type, count(*), count(*) filter (where updated_at > now() - interval '24 hours'), count(completed_at), count(first_failed_at) from cdn_outbox where status='FAILED' group by 1 order by 2 desc"
echo "== failed rows by updated_at hour (UTC)"
q "select to_char(date_trunc('hour', updated_at at time zone 'UTC'),'MM-DD HH24'), type, count(*) from cdn_outbox where status='FAILED' group by 1,2 order by 1 desc limit 14"
echo "== the ones updated in 24h: created_at day, first_failed_at day, attempts range"
q "select to_char(created_at at time zone 'UTC','MM-DD'), to_char(first_failed_at at time zone 'UTC','MM-DD HH24'), count(*), min(attempts), max(attempts) from cdn_outbox where status='FAILED' and type='ES_PROJECT' and updated_at > now() - interval '24 hours' group by 1,2 order by 3 desc limit 10"
echo END
