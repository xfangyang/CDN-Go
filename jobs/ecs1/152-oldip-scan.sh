# 只读：数据库里旧节点 IP 出现的位置（只输出表名、列名、行数）。
P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F|"
OLD=47.236.205.175
$P -c "select table_name, column_name from information_schema.columns where table_schema='public' and data_type in ('text','character varying','jsonb','json','inet') order by 1,2" > /tmp/cols.txt
while IFS='|' read -r t c; do
  r=$($P -c "select count(*) from \"$t\" where \"$c\"::text like '%$OLD%'" 2>/dev/null)
  [ -n "$r" ] && [ "$r" != "0" ] && echo "$t.$c = $r"
done < /tmp/cols.txt
rm -f /tmp/cols.txt
echo "--- node"
$P -c "select id,name,main_ip,status from cdn_node"
echo done
