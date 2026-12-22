q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F' | ' -c "$1" 2>&1 | head -25; }
echo "columns: $(q "select column_name from information_schema.columns where table_name='cdn_dns_record_state' order by ordinal_position" | tr '\n' ' ')"
q "select row_to_json(s)::jsonb - 'desired_payload' - 'applied_payload' - 'payload_json' - 'desired_json' - 'applied_json' from cdn_dns_record_state s where exists(select 1 from cdn_dns_record_task t where t.state_id=s.id and t.fqdn like '0wqt0dgqosq6%') limit 3" | cut -c1-900
echo "public A: $(getent ahostsv4 0wqt0dgqosq6.pulsehighspeedcdn.com | awk '{print $1}' | sort -u | tr '\n' ' ')"
