# read only: is a data retention setting stored?
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "select section, key, value, updated_at from cdn_setting where section='retention'" 2>&1 || docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "\d cdn_setting" 2>&1
