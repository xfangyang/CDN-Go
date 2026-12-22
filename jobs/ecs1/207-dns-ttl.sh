# public DNS only: what the authoritative server answers for our test names
NS=$(dig +short NS pulsehighspeedcdn.com | head -1); echo "ns=$NS"
for h in 0wqt0dgqosq6 84a82q70l2qf b0szchviv4uf; do
  echo "== $h"; dig +noall +answer @$NS $h.pulsehighspeedcdn.com A | awk '{print $1, $2, $4, $5}'
done
q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F' | ' -c "$1" 2>&1 | head -8; }
echo "== program's last confirmed vs wanted (ttl, ip)"
q "select fqdn, 'applied', applied_json::jsonb->>'ttl', applied_json::jsonb->'values'->>0, 'want', desired_json::jsonb->>'ttl', desired_json::jsonb->'values'->>0 from cdn_dns_record_state where id=1"
