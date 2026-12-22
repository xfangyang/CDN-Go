#!/bin/sh
# read-only: today's banned IPs (still active or not) and what the failed background tasks are; counts only
q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "$1" 2>&1 | head -30; }
echo "== today bans: user, distinct ips, rows, still active, lifted"
q "select user_id, count(distinct ip), count(*), count(*) filter (where unbanned_at is null and expires_at > now()), count(*) filter (where unbanned_at is not null) from cdn_active_ban where banned_at >= '2026-12-21 16:00+00' group by 1 order by 1"
echo "== today bans by reason"
q "select reason, count(*) from cdn_active_ban where banned_at >= '2026-12-21 16:00+00' group by 1 order by 2 desc"
echo "== failed tasks by type and error code: count, first, last"
q "select type, coalesce(substring(last_error from '^[A-Z0-9_]+'),'(other)'), count(*), min(created_at)::timestamp(0), max(created_at)::timestamp(0) from cdn_outbox where status='FAILED' group by 1,2 order by 3 desc limit 15"
echo "== failed in the last 24h / last 1h"
q "select count(*) filter (where created_at > now() - interval '24 hours'), count(*) filter (where created_at > now() - interval '1 hour') from cdn_outbox where status='FAILED'"
echo END
