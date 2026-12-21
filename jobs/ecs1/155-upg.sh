P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -x"
$P -c "select node_id,agent_version,last_heartbeat_at,now() as now_ts from cdn_node_agent"
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -c "select table_name from information_schema.tables where table_name like '%upgrade%'"
journalctl -u cdn-s8-master-api --since '-5 min' --no-pager | grep -i -E 'upgrade|AGENT_UPGRADE|NODE_UPGRADE|reject|offline' | cut -c1-300 | tail -n 8
echo done
