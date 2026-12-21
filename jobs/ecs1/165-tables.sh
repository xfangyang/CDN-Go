for t in $(docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -c "select table_name from information_schema.tables where table_schema=current_schema() and (table_name like 'cdn\_line\_%' or table_name like 'cdn\_dns\_%' or table_name like 'cdn\_monitor\_%') order by 1"); do
  echo "$t $(docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -c "select count(*) from $t")"
done
