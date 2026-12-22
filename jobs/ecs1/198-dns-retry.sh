q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F' | ' -c "$1" 2>&1 | head -25; }
echo "== the retrying record task"
q "select t.fqdn, t.kind, t.operation, o.status, o.attempts, o.next_attempt_at::timestamp(0) from cdn_dns_record_task t join cdn_outbox o on o.id=t.outbox_id where o.status in ('RETRY','FAILED','PENDING') order by o.id desc limit 6"
echo "== ES projections since the last failure"
q "select status, count(*), max(created_at)::timestamp(0) from cdn_outbox where type='ES_PROJECT' and created_at > '2026-12-21 13:30' group by 1"
echo "== master-task log, last 3h, dns errors (masked)"
journalctl -u cdn-s8-master-task --since "-3h" --no-pager -o cat | grep -iE "dns" | grep -iE "error|fail|warn" | sed -E 's/(password|secret|token|key)[^ ]*/\1=*/Ig' | cut -c1-220 | sort | uniq -c | sort -rn | head -6
