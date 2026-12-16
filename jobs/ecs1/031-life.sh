P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -x"
$P -c "select id,status,lifecycle_operation_id,deleted_at from cdn_node"
$P -c "select * from cdn_node_lifecycle_operation order by id desc limit 2" | cut -c1-220
$P -c "select id,type,status,failures from cdn_system_task where type<>'ES_PROJECT' order by id desc limit 5"
