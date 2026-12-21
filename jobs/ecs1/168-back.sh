systemctl is-active cdn-s8-master-api cdn-s8-master-task
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -c "select agent_version,now()-last_heartbeat_at from cdn_node_agent"
