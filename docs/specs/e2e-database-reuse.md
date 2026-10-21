# 保留及复用本地联调数据库

项目所有者于 2026-10-20 要求保留测试数据库。浏览器联调夹具提供显式保存选项：

```sh
CDN_E2E_PRESERVE_DATABASES_DIR="$PWD/frontend/admin/vue-vben/.cache/review/M2-08" make check
```

夹具仍为本次门禁创建独立数据集。结束后保留 PostgreSQL、Redis 容器和命名卷，停止 API/task/Vite/测试 SMTP 进程，释放测试运行锁。PostgreSQL 使用磁盘命名卷；Redis 开启 AOF 并使用命名卷，因此停止、重启容器也会保留数据。后续手工审查和联调可以直接接续这些库，无需再次建容器或导入数据。

命令输出的 `retained PostgreSQL/Redis and private reuse state` 路径包含：

- `reuse.json`：容器归属标识、库名、服务命令、配置目录与夹具自有环境项；0600。
- `runtime.json`：本次浏览器运行的私有联调参数；0600。
- 原配置目录、数据密钥、文件签名根、临时 TLS 文件和本机回归二进制；保留原绝对路径，以便解密已有测试数据。

目录位于已忽略的前端 `.cache/` 中，不提交仓库。不会保存操作者继承的环境凭据；文档只记录连接元数据和文件路径。不要删除或公开该目录，否则密文可能无法继续读取。

主控库为 `cdn_go_e2e`，授权中心库为 `cdn_go_e2e_license`，均在保存清单的 PostgreSQL 容器里。直接进入 SQL：

```sh
docker exec -it <保存的 PostgreSQL 容器名> psql -U e2e -d cdn_go_e2e
docker exec -it <保存的 PostgreSQL 容器名> psql -U e2e -d cdn_go_e2e_license
```

查询主机端口使用 `docker port <容器名> 5432/tcp`；绑定仅在 `127.0.0.1`。Docker 停止/重启后可能重新分配映射端口，主机客户端以当前查询结果为准。用户名、库名及密码从保存的配置读取，不复制密码到文档或命令历史。

重新启动一个已保存的服务：

```sh
python3 scripts/e2e/reuse.py <保存目录> "master HTTPS api"
python3 scripts/e2e/reuse.py <保存目录> "master task"
python3 scripts/e2e/reuse.py <保存目录> "license api"
python3 scripts/e2e/reuse.py <保存目录> "license task"
```

每条命令在前台运行，可在独立终端执行。助手先核验容器的本次归属标签，启动已有容器并等待 PostgreSQL/Redis 就绪，再读取当前回环映射端口，在 `reuse-configs/<服务名>/fixture.yaml` 生成独立的 0600 配置，恢复夹具环境。原配置、用户名、密码、库名、密钥路径和其他监听器保持；不迁移、不重新造数。可选服务名见 `reuse.json`；`master HTTPS api` 使用 `https://localhost:7794/admin/` 及同源用户门户。原测试 SMTP 进程已停止；邮件联调需重新启动本地测试收件服务并更新对应设置。临时证书和测试授权有有效期，过期时按本地测试流程续配；数据库和加密材料继续保留。

完整门禁中的变更测试会修改账号、角色、任务等状态。保留下来的状态用于继续审查和联调；再次执行完整套件仍创建独立数据集以保证断言可重复，不会覆盖旧保留库。

M2-08 这次实际保留的容器、卷、路径、连接检查和数据数量见 [验证记录](../validation/M2-08-database.md)。

M3-01 的最终通过数据集、当前端口、新表数量及已实测的复用命令见 [M3-01 数据库记录](../validation/M3-01-database.md)；原 M2-08 数据集继续保留。

M3-02 起按所有者要求只保留本轮最终通过的数据集，中间重跑用一次性资源并清理；既有最终归档保留。最新 [M3-02 数据库记录](../validation/M3-02-database.md)含原节点 HMAC、HTTPS 恢复及前后行数核对，历史 M3-01 组已停止。原始令牌/凭据只在必要的私有运行材料中，不放入文档或提交。

M3-03 按新的定向测试要求执行，最终发布用例直接复用同轮库和已保存二进制通过，未重新造数；资源、原节点身份、版本状态及已实测命令见 [M3-03 数据库记录](../validation/M3-03-database.md)。旧 M3-02 组现已停止并保留，当前仅最新组运行。
