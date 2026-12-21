# 查看防火墙配置变更是否触发节点配置发布（公开信息，无密钥）
docker exec cdn-s8-postgres psql -U postgres -d cdn_master -At -c "select id,scope,scope_id,key,value,updated_at from cdn_scoped_setting where key like '%tls%' or key like '%block_mode%' order by updated_at desc limit 6" 2>&1 | head -8
docker exec cdn-s8-postgres psql -U postgres -d cdn_master -At -c "select table_name from information_schema.tables where table_name like '%bundle%' or table_name like '%publish%' or table_name like '%config_version%' or table_name like '%release%'" 2>&1 | head
