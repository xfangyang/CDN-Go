P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select id,event_key,status,attempts,last_error from cdn_outbox where event_key like 'config-build:1:11'" -x
$P -c "select status,last_error,desired_version,built_generation from cdn_node_config_state"
journalctl -u cdn-s8-master-task --no-pager --since "-3min" -o cat | grep -v 'asynq\|TLS' | cut -c1-500 | tail -8
