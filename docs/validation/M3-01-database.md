# M3-01 保留数据库与复用记录

日期：2026-10-21。最终完整 `make check` 退出 0，浏览器 92/92（M3-01 5/5）。本记录只包含连接元数据；密码、令牌、激活码、私钥及完整环境快照均不写入文档。

## 最终审查数据集

| 项目 | 实值 |
| --- | --- |
| 私有保存目录 | `/Users/ifangyang/develop/CDN-Go/frontend/admin/vue-vben/.cache/review/M3-01-final/cdn-go-e2e-3336134182` |
| 运行标识 | `54a86632dd6165ea6000b34e` |
| PostgreSQL 容器 | `cdn-go-e2e-54a86632dd6165ea6000b34e-postgres` |
| PostgreSQL 命名卷 | `cdn-go-e2e-54a86632dd6165ea6000b34e-postgres-data` |
| 库 | `cdn_go_e2e`（主控）、`cdn_go_e2e_license`（授权中心），同一保留 PG 容器 |
| PG 当前映射 | `127.0.0.1:64286` → `5432/tcp` |
| Redis 容器 | `cdn-go-e2e-54a86632dd6165ea6000b34e-redis` |
| Redis 命名卷 | `cdn-go-e2e-54a86632dd6165ea6000b34e-redis-data`，AOF 已开启 |
| Redis 当前映射 | `127.0.0.1:64296` → `6379/tcp` |
| 主控迁移 | 0001–0009，历史共 9 条 |
| 连接材料 | 保存目录内 `reuse.json` / `runtime.json`，均 0600；配置、数据 keyring、文件签名根、TLS 及节点目录验证公钥沿用原路径 |

当前两容器均保留并运行，API/task/Vite/测试 SMTP 进程已由夹具停止。按要求没有删除 M2-08 的容器、卷和私有材料，也没有在旧库隐式升级或重造数据。

最终主控数据数量（门禁结束及复用检查后相同）：区域 1、节点 1、附加 IP 1、Agent 0、安装意图 1。节点和三组件惰性小文件都是明确的隔离测试夹具，不是联网注册或可安装产品；元数据可用于页面继续审查，原始安装令牌不提供恢复接口。

## 复用命令

从仓库根运行；这些命令启动现有容器并读取当前端口，不迁移、不重造数据、不重新拉取数据库镜像。

```sh
python3 scripts/e2e/reuse.py "$PWD/frontend/admin/vue-vben/.cache/review/M3-01-final/cdn-go-e2e-3336134182" "master HTTPS api"
python3 scripts/e2e/reuse.py "$PWD/frontend/admin/vue-vben/.cache/review/M3-01-final/cdn-go-e2e-3336134182" "master task"
python3 scripts/e2e/reuse.py "$PWD/frontend/admin/vue-vben/.cache/review/M3-01-final/cdn-go-e2e-3336134182" "license api"
python3 scripts/e2e/reuse.py "$PWD/frontend/admin/vue-vben/.cache/review/M3-01-final/cdn-go-e2e-3336134182" "license task"
```

每条前台运行，可在独立终端启动；主控页面为 `https://localhost:7794/admin/`，同源用户门户为 `https://localhost:7794/`。审查完成后用 Ctrl-C 停止所启动的进程，继续保留容器及卷。

已实际使用上述助手启动 `master HTTPS api`，用保存的测试 CA 验证 TLS，`GET /api/admin/v1/captcha` 返回 200；随后 Ctrl-C 停止，确认 7794 监听已释放，五张新表及迁移数量不变。此检查没有运行数据库迁移或数据导入。

SQL 与实际端口：

```sh
docker exec -it cdn-go-e2e-54a86632dd6165ea6000b34e-postgres psql -U e2e -d cdn_go_e2e
docker exec -it cdn-go-e2e-54a86632dd6165ea6000b34e-postgres psql -U e2e -d cdn_go_e2e_license
docker port cdn-go-e2e-54a86632dd6165ea6000b34e-postgres 5432/tcp
docker port cdn-go-e2e-54a86632dd6165ea6000b34e-redis 6379/tcp
```

Docker 重启后以实时映射为准。账号、密码及审查身份材料只从本地私有配置读取。测试 TLS/授权有有效期；邮件夹具进程已停止，邮件联调需要另启本地测试收件服务。完整机制和旧库升级的备份/显式迁移要求见 [复用说明](../specs/e2e-database-reuse.md)。

前四轮定向浏览器的数据集也保留在 `frontend/admin/vue-vben/.cache/review/M3-01/` 下，用于失败追溯；日常复用优先采用上述最终通过数据集，不删除这些旧材料。
