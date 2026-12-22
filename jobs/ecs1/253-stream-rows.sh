#!/bin/sh
# read-only: does any port forward exist that could have produced session records? Counts and ports only.
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "select 'forwards', count(*) from cdn_stream" -c "select 'listens', count(*) from cdn_stream_listen" -c "select column_name from information_schema.columns where table_name='cdn_stream' and column_name in ('status','enabled','deleted_at','user_id')" 2>&1
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "select id, to_jsonb(s)->>'status', to_jsonb(s)->>'enabled', to_jsonb(s)->>'deleted_at' is not null from cdn_stream s order by id limit 10" 2>&1
echo END
