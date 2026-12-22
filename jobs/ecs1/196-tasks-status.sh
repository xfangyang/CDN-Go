q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F' | ' -c "$1" 2>&1 | head -25; }
for t in cdn_outbox cdn_change_outbox cdn_system_task cdn_dns_record_task cdn_notification_task; do
  echo "== $t"; q "select column_name from information_schema.columns where table_name='$t' order by ordinal_position" | tr '\n' ' '; echo
  q "select status, count(*) from $t group by 1 order by 2 desc" 
done
echo "ES http: $(curl -s -m 5 -o /dev/null -w '%{http_code}' http://127.0.0.1:9200/)  https: $(curl -sk -m 5 -o /dev/null -w '%{http_code}' https://127.0.0.1:9200/)"
