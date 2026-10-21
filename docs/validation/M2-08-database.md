# M2-08 保留数据库与复用验证

日期：2026-10-20。按项目所有者要求，保留完整门禁中 Playwright 87/87 通过的数据集。PostgreSQL/Redis 使用命名卷，API/task/Vite/测试 SMTP 已停止。2026-10-21 清理中间资源后，以下两个历史审查容器已停止，原容器、命名卷及私有材料继续保留；复用助手可按原命令启动，无需重新拉容器或导入数据。

## 实际资源

运行标识：`9acd58a727cd4f85efa3b08f`。

| 项目 | 实际值 |
| --- | --- |
| PostgreSQL 容器 | `cdn-go-e2e-9acd58a727cd4f85efa3b08f-postgres` |
| PostgreSQL 卷 | `cdn-go-e2e-9acd58a727cd4f85efa3b08f-postgres-data` |
| PostgreSQL 记录时端口 | `127.0.0.1:53585` |
| PostgreSQL 用户 | `e2e` |
| 主控库 | `cdn_go_e2e` |
| 授权中心库 | `cdn_go_e2e_license` |
| Redis 容器 | `cdn-go-e2e-9acd58a727cd4f85efa3b08f-redis` |
| Redis 卷 | `cdn-go-e2e-9acd58a727cd4f85efa3b08f-redis-data` |
| Redis 记录时端口 | `127.0.0.1:53586` |
| 私有保存目录 | `/Users/ifangyang/develop/CDN-Go/frontend/admin/vue-vben/.cache/review/M2-08/cdn-go-e2e-3676385413` |

端口可能随容器重启改变，复用助手会读取当前映射。连接前可直接查询：

```sh
docker port cdn-go-e2e-9acd58a727cd4f85efa3b08f-postgres 5432/tcp
docker port cdn-go-e2e-9acd58a727cd4f85efa3b08f-redis 6379/tcp
docker exec -it cdn-go-e2e-9acd58a727cd4f85efa3b08f-postgres psql -U e2e -d cdn_go_e2e
docker exec -it cdn-go-e2e-9acd58a727cd4f85efa3b08f-postgres psql -U e2e -d cdn_go_e2e_license
```

密码及测试登录资料只保存在 0600 的原配置、`reuse.json` 和 `runtime.json`，不写入本文。保存目录还包含原测试数据密钥、文件签名根、TLS 文件、机器身份和 `run/` 内的两个本机测试二进制；它们与数据库一起保留，均不提交 Git。

## 直接恢复服务

从仓库根执行，每个服务在独立终端前台运行：

```sh
m208_state="/Users/ifangyang/develop/CDN-Go/frontend/admin/vue-vben/.cache/review/M2-08/cdn-go-e2e-3676385413"
python3 scripts/e2e/reuse.py "$m208_state" "master HTTPS api"
```

主控管理端：`https://localhost:7794/admin/`；用户端：`https://localhost:7794/`。同一命令可以把服务名替换为 `master task`、`license api` 或 `license task`；授权中心地址为 `https://127.0.0.1:7790/`。完整可选清单还包括 `master api` 和 `master domain API`，见私有清单。

助手验证容器标签后启动已有容器，等待就绪，按当前端口生成私有配置并启动原二进制；不执行迁移、初始化测试数据或导入。测试 SMTP 已停止，证书/测试授权仍有有效期，相关后续安排见 [复用说明](../specs/e2e-database-reuse.md)。

## 已完成的复用验证

1. 完整浏览器套件结束后停止全部应用进程，保存两库 64/28 张 public 表的精确行数。主控 64 张包含 63 张业务表和迁移表；授权中心 28 张包含迁移表。
2. 停止再启动两个原容器，确认命名卷保持；两库全部表的行数向量逐项一致。Redis 开启 AOF，DB 15 的明显假测试标记 `test-only:m2-08:reuse-proof` 重启后仍存在；保留此标记供后续检查。
3. Docker 映射从 `53464/53465` 变为 `53585/53586`，复用助手已覆盖动态端口刷新；自动测试同时验证原用户/密码/库名/连接参数、监听器和文件路径不被覆盖，外部 DSN 拒绝。
4. 使用原数据和密钥恢复主控、授权中心，分别严格校验各自临时 CA，HTTPS 均返回 200；随后停止两个 API，保留数据库运行。

```sh
python3 -m unittest discover -s scripts/tests -p test_e2e_reuse.py -v
curl --noproxy '*' --cacert "$m208_state/master-tls/test-only-ca.pem" --fail --silent --show-error --output /dev/null --write-out '%{http_code}\n' https://localhost:7794/api/admin/v1/captcha
curl --noproxy '*' --cacert "$m208_state/license-tls/test-only-ca.pem" --fail --silent --show-error --output /dev/null --write-out '%{http_code}\n' https://127.0.0.1:7790/
```

两项自动测试通过；两个 curl 都为 `200`。重启核对时的代表数据：

| 库 | 表 | 行数 |
| --- | --- | --- |
| 主控 | `sys_users` / `cdn_customer_profile` | 21 / 16 |
| 主控 | `cdn_setting` / `sys_notification_channels` | 7 / 2 |
| 主控 | `cdn_system_task` / `cdn_outbox` | 10 / 10 |
| 主控 | `cdn_secret_rotation` | 0（启动不播种维护进度） |
| 授权中心 | `lic_accounts` / `lic_licenses` | 21 / 7 |
| 授权中心 | `lic_bindings` / `lic_orders` / `lic_releases` | 3 / 3 / 2 |

全表行数核对使用以下只读 SQL，分别在两个库执行：

```sql
SELECT tablename,
  (xpath('/row/c/text()', query_to_xml(
    format('SELECT count(*) AS c FROM public.%I', tablename),
    false, true, '')))[1]::text
FROM pg_tables
WHERE schemaname = 'public'
ORDER BY tablename;
```

Redis 持久性标记可直接读取：

```sh
docker exec cdn-go-e2e-9acd58a727cd4f85efa3b08f-redis redis-cli -n 15 GET test-only:m2-08:reuse-proof
```

本次重启后结果为 `TEST-ONLY-M208-RETAINED`。

后续手工操作会继续改变这些数量。此前浏览器 84/87 的隔离数据集运行标识为 `b6d42353ae62068664de5f04`，原私有目录为同一父目录的 `cdn-go-e2e-2041246736`；项目所有者于 2026-10-21 要求删除多余资源后，其两个容器、专属卷及该缓存目录已删除，失败日志仍保留。本文已验证的 87/87 数据集不变，清理前后主控库及授权中心库全表行数一致；[清理范围与核验](M3-01-database.md)。
