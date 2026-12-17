P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select id,name,cc_group_id,cc_switch_group_id,(cc_key_ciphertext is not null),updated_at from cdn_site order by id desc limit 6" 2>&1 | head
$P -c "select id,name,enabled from cdn_cc_rule_group order by id" 2>&1 | head -12
journalctl -u cdn-s8-master-task -u cdn-s8-master-api --no-pager --since "-20min" | grep -vE 'TLS handshake' | grep -iE 'task|node|config' | tail -6 | cut -c1-900
