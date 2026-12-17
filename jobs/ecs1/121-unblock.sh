P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "update cdn_system_task set priority=-10 where type='ES_PROJECT' and priority=0"
$P -c "select count(*) from cdn_system_task where type='ES_PROJECT' and priority=-10"
sleep 25
$P -c "select status from cdn_outbox where id=8046"
$P -c "select desired_version,built_generation,status from cdn_node_config_state"
systemctl is-active elasticsearch cdn-s8-es 2>&1 | head -2; docker ps --format '{{.Names}} {{.Status}}' | head
