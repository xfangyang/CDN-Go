P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -x"
$P -c "select id,status,lifecycle_operation_id,revision from cdn_node"
$P -c "select * from cdn_node_lifecycle_operation order by id desc limit 3" | cut -c1-200
