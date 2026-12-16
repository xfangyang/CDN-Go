#!/bin/sh
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "select id,status,attempts,next_attempt_at,first_failed_at,lease_until,completed_at,left(last_error,300) err,now() from cdn_outbox where id=34" 2>&1
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "select id,name,type,failures,started_at,cancel_requested_at,outbox_id from cdn_system_task order by id desc limit 5" 2>&1
