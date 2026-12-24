#!/bin/sh
# read-only: monitor switch records around today's 150 s outage of node 5 (times in server time)
q() { docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "$1" 2>&1; }
q "select column_name from information_schema.columns where table_name='cdn_monitor_switch_log' order by ordinal_position" | tr '\n' ' '; echo
q "select count(*) from cdn_monitor_switch_log"
q "select * from cdn_monitor_switch_log where id > 130 order by id" | cut -c1-330 | head -30
echo DONE
