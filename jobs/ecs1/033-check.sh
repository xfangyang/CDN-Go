cat /root/s8-es.out
tail -n 15 /opt/cdn-go-s8/prepare-es.log 2>/dev/null | cut -c1-250
docker ps --format '{{.Names}} {{.Status}}'
P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select action,stage,status,last_error from cdn_node_lifecycle_operation order by id desc limit 1"
free -m | sed -n 2p
