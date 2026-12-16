P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F |"
$P -c "select table_name from information_schema.tables where table_schema='public' and (table_name like '%task%' or table_name like '%node%') order by 1"
