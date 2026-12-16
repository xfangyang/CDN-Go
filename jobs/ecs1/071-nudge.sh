P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master"
$P -c "update cdn_outbox set next_attempt_at=now() where id=1905 and status='RETRY'" 2>&1
sleep 80
$P -c "select id,status,attempts,left(last_error,60) from cdn_outbox where id=1905" 2>&1
$P -c "select id,status,left(coalesce(last_error,''),100) from cdn_certificate" 2>&1
journalctl -u cdn-s8-master-task --since "-3min" --no-pager 2>&1 | grep -i "certificate issue attempt failed\|Server responded\|Validations" | tail -4 | sed 's/.*msg=//;s/ service.id.*//' | cut -c1-400
