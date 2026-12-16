#!/bin/sh
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "select id,status,retry_count,left(coalesce(last_error,''),200) err,updated_at from cdn_outbox where id=34" 2>&1 || true
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "\d cdn_outbox" 2>&1 | head -30
journalctl -u cdn-s8-master-task --since "-20min" --no-pager 2>&1 | grep -iv "heartbeat" | tail -20 | cut -c1-300
