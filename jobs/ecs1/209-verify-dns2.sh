q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F' | ' -c "$1" 2>&1 | head -12; }
open_jobs() { q "select id, type, status, attempts, next_attempt_at::timestamp(0), coalesce(last_error,'-') from cdn_outbox where type in ('DNS_RECORD','PACKAGE_DNS') and status not in ('SUCCEEDED','CANCELLED','FAILED') order by id"; }
date -u +"now %FT%TZ"; echo "== before"; open_jobs
for i in $(seq 1 24); do
  [ -z "$(open_jobs)" ] && break; sleep 15
done
echo "== after"; date -u +"now %FT%TZ"; open_jobs
echo "== records: fqdn kind desired/written/readback error"
q "select fqdn, kind, desired_generation||'/'||written_generation||'/'||readback_generation, coalesce(nullif(last_error,''),'-') from cdn_dns_record_state order by id"
NS=$(dig +short NS pulsehighspeedcdn.com | head -1)
for h in 0wqt0dgqosq6 b0szchviv4uf 84a82q70l2qf; do echo "$h: $(dig +noall +answer @$NS $h.pulsehighspeedcdn.com A | awk '{print $2, $4, $5}' | tr '\n' ';')"; done
