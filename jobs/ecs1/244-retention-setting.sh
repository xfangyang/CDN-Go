# read only: retention days stored in settings (value_json only, never the secret column)
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "select key, value_json, updated_at from cdn_setting where section='retention'" 2>&1
