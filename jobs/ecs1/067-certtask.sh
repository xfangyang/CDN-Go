P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master"
$P -c "select t.id,t.type,t.name,t.outbox_id,o.status,o.attempts,o.next_attempt_at from cdn_system_task t join cdn_outbox o on o.id=t.outbox_id where o.status<>'SUCCEEDED' and t.type not in ('ES_PROJECT') order by t.id desc limit 6" 2>&1
