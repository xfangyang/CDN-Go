P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master"
$P -c "update cdn_outbox set next_attempt_at=now() where id=1905 and status='RETRY'" 2>&1
sleep 60
$P -c "select id,name,type,status,left(coalesce(last_error,''),120) err from cdn_certificate order by id desc limit 2" 2>&1
$P -c "select status,attempts,next_attempt_at,left(last_error,60) from cdn_outbox where id=1905" 2>&1
journalctl -u cdn-s8-master-task --since "-2min" --no-pager 2>&1 | grep -i "acme\|authoriz\|certif\|problem\|error" | grep -vi "ES_PROJECT" | tail -6 | sed 's/.*msg=//;s/ service.id.*//' | cut -c1-300
