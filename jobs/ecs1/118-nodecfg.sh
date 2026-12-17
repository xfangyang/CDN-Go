P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select desired_version,applied_version,requested_generation,built_generation,status,last_error,updated_at,now() from cdn_node_config_state"
journalctl -u cdn-s8-master-task -u cdn-s8-master-api --no-pager --since "-12min" -o cat | grep -iE 'config|snapshot|bundle|SITE_CC|build' | grep -v asynq | tail -8 | cut -c1-400
