P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select type,name,resource_type,sum(failures),count(*),max(updated_at) from cdn_system_task where failures>0 group by 1,2,3 order by 6 desc limit 8" 2>&1 | head -10
$P -c "select * from cdn_system_task where failures>0 order by updated_at desc limit 1" -x 2>&1 | cut -c1-300 | head -20
