# latest license check events: only counts and result columns, no identifiers
q() { docker exec cdn-s8-postgres psql -U cdn -d "$1" -Atc "$2" 2>/dev/null; }
for db in $(q postgres "select datname from pg_database where not datistemplate"); do
  t=$(q "$db" "select table_name from information_schema.tables where table_schema='public' and table_name like '%check%event%' limit 1")
  [ -n "$t" ] || continue
  cols=$(q "$db" "select string_agg(column_name, ',' order by ordinal_position) from information_schema.columns where table_name='$t' and (column_name like '%node_count%' or column_name like '%site_count%' or column_name in ('id','result','master_version','created_at'))")
  echo "$db.$t: $cols"
  q "$db" "select $cols from $t order by id desc limit 3"
done
