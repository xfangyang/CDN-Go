P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "\dt *node*" 2>&1 | cut -d'|' -f2 | tr '\n' ' '; echo
$P -c "select id,node_id,version,status,created_at from cdn_node_config_version order by id desc limit 4" 2>&1 | head
$P -c "select id,agent_version,capabilities,config_version,last_error from cdn_node where id=1" 2>&1 | cut -c1-600 | head -3
