P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "\d cdn_system_task" 2>&1 | cut -d'|' -f1 | tr '\n' ' '; echo
$P -c "select task_type,status,count(*),max(updated_at) from cdn_system_task group by 1,2 order by 4 desc limit 10" 2>&1 | head -12
