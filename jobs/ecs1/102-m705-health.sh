systemctl is-active cdn-s8-master-api cdn-s8-master-task
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -Atc "select count(*) from cdn_cc_rule_group" 2>&1 | head -2
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -Atc "select column_name from information_schema.columns where table_name='cdn_site' and column_name like 'cc_%'" 2>&1
journalctl -u cdn-s8-master-api --no-pager -n 40 2>/dev/null | grep -iE 'error|panic|migrat' | tail -5 | cut -c1-250
