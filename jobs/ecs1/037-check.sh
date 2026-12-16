P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select action,stage,status,last_error from cdn_node_lifecycle_operation order by id desc limit 1"
$P -c "select id,status,lifecycle_operation_id from cdn_node"
journalctl -u cdn-s8-master-task --since "3 min ago" --no-pager -o cat | grep -c "persistent retry"
