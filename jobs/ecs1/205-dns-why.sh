q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F' | ' -c "$1" 2>&1 | head -12; }
q "select o.id, o.status, o.attempts, o.created_at::timestamp(0), o.next_attempt_at::timestamp(0), t.generation, t.operation, coalesce(t.payload_json::jsonb->>'weight', t.payload_json::jsonb->'record'->>'weight','none') from cdn_dns_record_task t join cdn_outbox o on o.id=t.outbox_id where t.state_id=1 and o.status not in ('SUCCEEDED','CANCELLED') order by o.id"
q "select intent_generation, intent_operation, task_id, desired_json::jsonb ? 'weight', desired_json::jsonb->>'ttl' from cdn_dns_record_state where id=1"
date -u +%FT%TZ
echo "== task log warnings (dns related, masked)"
journalctl -u cdn-s8-master-task --since "-8min" --no-pager -o cat | grep -E "WARN|ERROR" | grep -iE "dns|aliyun|outbox|task" | grep -viE "password|secret|access_?key|token|dsn" | sed -E 's/service\.(id|instance|version)=[^ ]+//g; s/ts=[^ ]+//; s/trace_id=[^ ]*//; s/span_id=[^ ]*//' | cut -c1-260 | sort | uniq -c | sort -rn | head -8
