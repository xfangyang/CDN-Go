docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -c "select action,stage,status,last_error from cdn_node_lifecycle_operation order by id desc limit 1"
