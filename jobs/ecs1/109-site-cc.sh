P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select id,domain,cc_group_id,cc_switch_group_id,(cc_key_ciphertext is not null),updated_at from cdn_site where domain like 'awm%'" 2>&1 | head
$P -c "select id,name,enabled,builtin from cdn_cc_rule_group order by id" 2>&1 | head -12
$P -c "\d cdn_node_config_version" 2>&1 | head -3
journalctl -u cdn-s8-master-api -u cdn-s8-master-task --no-pager --since "-40min" | grep -iE 'cc|snapshot|capab|invalid|error' | tail -12 | cut -c1-300
