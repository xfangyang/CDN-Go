#!/bin/sh
# read-only: usage recorded while node 6 is a second layer
set -u
q() { echo "## $1"; docker exec cdn-s8-postgres psql -U cdn -d cdn_master -Atc "$2"; }
sleep 150
q usage "select node_id, second_layer, count(*), sum(requests), sum(bytes_out), sum(body_bytes_out) from cdn_usage_minute where resource_type='site' group by 1,2 order by 1,2"
q today "select coalesce(sum(requests),0), coalesce(sum(bytes_out),0) from cdn_usage_minute where resource_type='site' and not second_layer and minute >= date_trunc('day', now() at time zone 'Asia/Shanghai') at time zone 'Asia/Shanghai'"
q line "select line_group_id,node_id,enabled from cdn_line_member order by id"
q nodes "select id,type,status from cdn_node where deleted_at is null order by id"
echo DONE
