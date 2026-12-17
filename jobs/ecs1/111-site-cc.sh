P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select id,domain,cc_group_id,cc_switch_group_id,(cc_key_ciphertext is not null),updated_at from cdn_site order by id desc limit 6" 2>&1 | head
journalctl -u cdn-s8-master-task --no-pager --since "-30min" | grep -vE 'TLS handshake|Retry exhausted|persistent retry' | tail -12 | cut -c1-500
journalctl -u cdn-s8-master-task --no-pager --since "-30min" | grep -oE 'task[ _]?(type|name)[=:][^ ]+' | sort | uniq -c | head
