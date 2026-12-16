docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "select node_id,desired_version,applied_version,status,last_error from cdn_node_config_state"
