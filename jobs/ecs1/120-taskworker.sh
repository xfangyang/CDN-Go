systemctl status cdn-s8-master-task --no-pager | head -8 | cut -c1-200
journalctl -u cdn-s8-master-task --no-pager --since "-5min" -o cat | cut -c1-300 | tail -8
P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select t.type,o.status,count(*) from cdn_system_task t join cdn_outbox o on o.id=t.outbox_id group by 1,2 order by 3 desc limit 12"
$P -c "select id,event_key,status,available_at,lease_until from cdn_outbox where id=8046" 
