q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F' | ' -c "$1" 2>&1 | head -12; }
sleep 90
echo "== records: fqdn kind op desired/written/readback weight error"
q "select fqdn, kind, operation, desired_generation||'/'||written_generation||'/'||readback_generation, coalesce(desired_json::jsonb->>'weight','none'), coalesce(nullif(last_error,''),'-') from cdn_dns_record_state order by id"
echo "== open dns jobs"
q "select type, status, attempts, coalesce(last_error,'-') from cdn_outbox where type in ('DNS_RECORD','PACKAGE_DNS') and status not in ('SUCCEEDED','CANCELLED','FAILED') order by id"
for h in 0wqt0dgqosq6 b0szchviv4uf; do
  echo "$h A: $(getent ahostsv4 $h.pulsehighspeedcdn.com | awk '{print $1}' | sort -u | tr '\n' ' ')"
done
journalctl -u cdn-s8-master-task --since "-3min" --no-pager -o cat | grep -E "aliyun weight switch|dns provider failure" | sed -E 's/^.*(aliyun weight|dns provider)/\1/' | cut -c1-160 | sort | uniq -c | head -4
