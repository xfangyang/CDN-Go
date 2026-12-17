P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select id,event_key,status,attempts,last_error,updated_at from cdn_outbox where event_key like 'config-build:1:%' order by id desc limit 3" -x 2>&1 | cut -c1-400
$P -c "select id,merged_at,created_at from cdn_change_outbox order by id desc limit 3" 2>&1 | head -4
