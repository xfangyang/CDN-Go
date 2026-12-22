q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F' | ' -c "$1" 2>&1 | head -25; }
echo "== by type/status/error (error text cut, hosts and ids masked)"
q "select type, status, count(*), min(created_at)::timestamp(0), max(updated_at)::timestamp(0), left(regexp_replace(coalesce(last_error,''), '[0-9a-f-]{16,}|https?://[^ ]+', '*', 'g'),140) from cdn_outbox where status in ('FAILED','RETRY') group by 1,2,6 order by 3 desc limit 12"
echo "== dns tasks of the new package name"
q "select t.operation, o.status, o.attempts, o.created_at::timestamp(0), o.updated_at::timestamp(0), left(coalesce(o.last_error,''),120) from cdn_dns_record_task t join cdn_outbox o on o.id=t.outbox_id where t.fqdn like 'b0szchviv4uf%' order by o.id desc limit 6"
echo "public lookup: $(getent hosts b0szchviv4uf.pulsehighspeedcdn.com | awk '{print $1}' | tr '\n' ' ')"
