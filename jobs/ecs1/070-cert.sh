cat /root/rebuild.out; pgrep -af rebuild-master | head -1 | cut -c1-60; date -u
P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master"
$P -c "select id,status,attempts,next_attempt_at from cdn_outbox where id=1905" 2>&1
$P -c "select id,status,left(coalesce(last_error,''),100) from cdn_certificate" 2>&1
journalctl -u cdn-s8-master-task --since "-15min" --no-pager 2>&1 | grep -i "certificate issue attempt failed" | tail -3 | sed 's/.*msg=//;s/ service.id.*//' | cut -c1-400
