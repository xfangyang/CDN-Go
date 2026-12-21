# 只读：数据库里旧节点 IP 出现的位置（只输出表名、列名、行数）。
S=/opt/cdn-go-s8
set -a; . $S/cdn-s8-master-api.env; set +a
VAR=$(env | grep -E '^CDN_.*(DSN|DATABASE).*=postgres' | head -1 | cut -d= -f1); echo "dsn var: $VAR"
DSN=$(printenv "$VAR")
OLD=47.236.205.175
psql "$DSN" -At -F'|' -c "
select table_name, column_name from information_schema.columns
where table_schema='public' and data_type in ('text','character varying','jsonb','json','inet') order by 1,2" > /tmp/cols.txt
n=0
while IFS='|' read -r t c; do
  r=$(psql "$DSN" -At -c "select count(*) from \"$t\" where \"$c\"::text like '%$OLD%'" 2>/dev/null)
  [ -n "$r" ] && [ "$r" != "0" ] && echo "$t.$c = $r"
done < /tmp/cols.txt
rm -f /tmp/cols.txt
echo done
