# structure-only warnings (names, flags, counts) from the last 10 minutes
journalctl -u cdn-s8-master-task --since "-10min" --no-pager -o cat | grep -E "aliyun weight switch not on|dns provider failure" | sed -E 's/^.*(aliyun weight|dns provider)/\1/' | cut -c1-200 | sort | uniq -c | sort -rn | head -5
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F' | ' -c "select operation, desired_generation, written_generation, kind, desired_json::jsonb->>'weight', desired_json::jsonb->>'Weight' from cdn_dns_record_state where id=1" 2>&1 | head -3
