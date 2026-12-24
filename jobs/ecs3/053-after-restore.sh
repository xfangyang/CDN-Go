#!/bin/sh
# read-only: state after node 6 is back to L1 and in the line
set -u
q() { echo "## $1"; docker exec cdn-s8-postgres psql -U cdn -d cdn_master -Atc "$2"; }
q members "select line_group_id,node_id,dns_line,role,backup_default,weight,enabled from cdn_line_member order by node_id"
q line_l2 "select id,l2_config_id from cdn_line_group"
q l2_members "select count(*) from cdn_l2_member"
q nodes "select id,type,status from cdn_node where deleted_at is null order by id"
q usage_by_tier "select node_id, second_layer, sum(requests) from cdn_usage_minute where resource_type='site' and node_id in (5,6) group by 1,2 order by 1,2"
q today_overview "select coalesce(sum(requests),0), coalesce(sum(bytes_out),0) from cdn_usage_minute where resource_type='site' and not second_layer and minute >= date_trunc('day', now() at time zone 'Asia/Shanghai') at time zone 'Asia/Shanghai'"
q today_old_rule "select coalesce(sum(requests),0) from cdn_usage_minute u where resource_type='site' and minute >= date_trunc('day', now() at time zone 'Asia/Shanghai') at time zone 'Asia/Shanghai' and not exists (select 1 from cdn_node n where n.id=u.node_id and n.type='L2')"
for h in demo.pulsescdn.com auto-test.pulsescdn.com; do for ip in 47.237.130.143 47.237.123.50; do curl -s -o /dev/null -m 10 -w "$h $ip %{http_code}\n" --resolve "$h:80:$ip" "http://$h/"; done; done
echo DONE
