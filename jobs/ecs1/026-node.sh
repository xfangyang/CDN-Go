P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -x"
$P -c "select id,status,node_type,enabled,last_heartbeat_at from cdn_node" 2>&1 | cut -c1-200
$P -c "select * from cdn_node_config_state" 2>&1 | cut -c1-200 | head -20
$P -c "select id,type,status,left(coalesce(last_error,''),120) from cdn_node_lifecycle_operation order by id desc limit 3" 2>&1 | cut -c1-200
