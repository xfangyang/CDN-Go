docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -c "select n.id,n.status, a.last_heartbeat_at, now() from cdn_node n join cdn_node_agent a on a.node_id=n.id" 2>&1 | head -3
curl -sS -m 8 -o /dev/null -w "node :80 -> %{http_code}\n" http://47.236.205.175/ 2>&1
