journalctl -u cdn-s8-master-api --since '-20 min' --no-pager | grep 'LineGroupService/List' | tail -1 | sed -E 's/.*stack=//' | cut -c1-1500
echo; echo "--- node_ip vs member"
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "select id,node_id,address from cdn_node_ip" -c "select id,node_ip_id,ip_snapshot,enabled from cdn_line_member" 2>&1 | head -20
