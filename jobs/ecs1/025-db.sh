P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -x"
$P -c "select * from cdn_system_task order by id desc limit 3" | cut -c1-200
$P -c "select id,status,main_ip from cdn_node" 2>&1 | cut -c1-200
