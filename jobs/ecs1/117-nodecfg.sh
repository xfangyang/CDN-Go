P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select * from cdn_node_config_state" -x 2>&1 | cut -c1-400 | head -30
$P -c "select * from cdn_node_agent where node_id=1" -x 2>&1 | cut -c1-500 | head -30
