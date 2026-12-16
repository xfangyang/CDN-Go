#!/bin/sh
P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master"
$P -c "select id,status,attempts,next_attempt_at,completed_at,left(last_error,200) err from cdn_outbox where id=34" 2>&1
$P -c "select id,action,stage,status,left(coalesce(last_error,''),200) err from cdn_node_lifecycle_operation order by id desc limit 1" 2>&1
