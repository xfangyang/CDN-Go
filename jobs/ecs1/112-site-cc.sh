P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select id,cc_group_id,cc_switch_group_id,(cc_key_ciphertext is not null),updated_at from cdn_site order by id desc limit 6" 2>&1 | head
$P -c "select * from cdn_site_domain limit 0" 2>&1 | head -2
journalctl -u cdn-s8-master-api -u cdn-s8-master-task --no-pager --since "-25min" -o cat | grep -vE 'TLS handshake|Retry exhausted' | grep -oE 'msg="[^"]{0,200}"|err[a-z]*=[^ ]{0,200}' | sort | uniq -c | sort -rn | head -12
