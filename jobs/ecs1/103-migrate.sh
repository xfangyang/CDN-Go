systemctl stop cdn-s8-master-api cdn-s8-master-task
set -a; . /opt/cdn-go-s8/cdn-s8-master-api.env; set +a
/opt/cdn-go-s8/bin/cdn-master migrate --conf /opt/cdn-go-s8/master-configs 2>&1 | tail -8 | cut -c1-250
systemctl start cdn-s8-master-api cdn-s8-master-task
sleep 8
systemctl is-active cdn-s8-master-api cdn-s8-master-task
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -Atc "select count(*) from cdn_cc_rule_group" 2>&1 | head -2
