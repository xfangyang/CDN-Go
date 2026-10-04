# 本地开发数据库

## M0-R1 独立授权库

新 PostgreSQL 卷初始化时，Compose 挂载 `init-license-db.sql` 创建 `cdn_license`，主控使用 `cdn_master`；两者分别配置 `CDN_MASTER_DATABASE_DSN` 和 `CDN_LICENSE_DATABASE_DSN`。已有开发卷不会重跑初始化脚本，可在确认当前连接为本地开发容器后执行：

```sh
docker compose --env-file deploy/dev/.env -f deploy/dev/compose.yaml exec postgres psql -U cdn_dev -d postgres -f /docker-entrypoint-initdb.d/10-license.sql
```

此命令只创建缺失库，已存在时会报错，不删除或覆盖已有库。旧通用迁移历史不会自动转换，主控和授权中心必须各自执行 `migrate` 后启动。锁等待默认 30 秒；环境项见 `.env.example`，允许如 `30s` 的正持续时间。不要让授权中心指向主控库。
