# read-only counts: failed background tasks and the DNS record of the new package
S=/opt/cdn-go-s8
q() { docker exec cdn-s8-postgres psql -U cdn -d "$1" -At -c "$2" 2>&1 | head -30; }
DB=$(docker exec cdn-s8-postgres psql -U cdn -d postgres -At -c "select datname from pg_database where datname like '%master%' limit 1")
echo "db=$DB"
q $DB "select table_name from information_schema.tables where table_schema='public' and (table_name like '%outbox%' or table_name like '%task%' or table_name like '%sync%' or table_name like '%dns_record%') order by 1"
curl -s -m 5 http://127.0.0.1:9200/_cluster/health | tr ',' '\n' | grep -E '"status"|number_of_nodes|unassigned_shards' 
curl -s -m 5 "http://127.0.0.1:9200/_cat/indices?h=index,health,docs.count" | head -12
