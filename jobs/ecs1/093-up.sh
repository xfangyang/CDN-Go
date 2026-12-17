docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "\dt cdn_node_upgrade*" 2>&1 | head -5
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "select id,status,target_version,created_at from cdn_node_upgrade_batch order by id desc limit 2" 2>&1 | head -6
