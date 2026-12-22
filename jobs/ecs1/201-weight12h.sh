journalctl -u cdn-s8-master-task --since "-24h" --no-pager -o short-iso | grep -E "aliyun weight switch not on|dns provider failure" | sed -E 's/^([0-9T:-]{16})[^ ]* .*(aliyun weight.*|dns provider.*)/\1 \2/' | cut -c1-210 | tail -5
q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F' | ' -c "$1" 2>&1 | head -3; }
q "select status, attempts, next_attempt_at::timestamp(0), updated_at::timestamp(0), last_error from cdn_outbox where id=(select task_id from cdn_dns_record_state where id=1)"
date -u +%FT%TZ
