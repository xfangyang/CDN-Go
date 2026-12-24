#!/bin/sh
# read-only baseline before the live tier switch approved 2026-12-24
set -u
q() { echo "## $1"; docker exec cdn-s8-postgres psql -U cdn -d cdn_master -Atc "$2"; }
q members "select id,line_group_id,node_id,dns_line,role,backup_default,weight,enabled,node_ip_id from cdn_line_member order by id"
q l2_config "select id,name,mode,load_method,area_id from cdn_l2_config order by id"
q l2_member "select id,l2_config_id,node_id,weight,condition_id from cdn_l2_member order by id"
q line_group_columns "select string_agg(column_name,',') from information_schema.columns where table_name='cdn_line_group'"
q line_group_l2 "select row_to_json(g)::jsonb - 'provider_capability' - 'remark' from cdn_line_group g"
q nodes "select id,type,status from cdn_node where deleted_at is null order by id"
q usage "select node_id, second_layer, count(*), sum(requests), sum(bytes_out) from cdn_usage_minute where resource_type='site' group by 1,2 order by 1,2"
q today "select coalesce(sum(requests),0), coalesce(sum(bytes_out),0) from cdn_usage_minute where resource_type='site' and not second_layer and minute >= date_trunc('day', now() at time zone 'Asia/Shanghai') at time zone 'Asia/Shanghai'"
echo DONE
