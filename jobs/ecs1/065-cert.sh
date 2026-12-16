P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master"
$P -c "select id,name,type,status,left(coalesce(last_error,''),200) err,updated_at from cdn_certificate order by id desc limit 3" 2>&1 | head -12
$P -c "select id,name,type,status,failures,started_at from cdn_system_task where name like '%证书%' or type like '%CERT%' or type like '%ACME%' order by id desc limit 5" 2>&1 | head
journalctl -u cdn-s8-master-task --since "-40min" --no-pager 2>&1 | grep -i "acme\|certif\|letsencrypt" | tail -8 | sed 's/.*msg=//;s/ service.id.*//' | cut -c1-300
