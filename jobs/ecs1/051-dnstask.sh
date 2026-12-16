P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master"
$P -c "\d cdn_dns_record_task" 2>&1 | head -40
$P -c "select * from cdn_dns_record_task order by id desc limit 3" 2>&1 | cut -c1-600
journalctl -u cdn-s8-master-task --since "-15min" --no-pager 2>&1 | grep -i "dns" | tail -8 | sed 's/.*msg=/msg=/' | cut -c1-300
