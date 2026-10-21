# M3-02 最终通过数据集与复用

2026-10-21：完整 `make check` 退出 0，376/376 前端单元、93/93 浏览器通过。本轮只保留这一组最终数据集；定向验证及前两轮完整门禁的临时资源均已清理。前两轮在浏览器保存阶段之前停止，没有新增保留库。失败日志继续保存，见 [验证记录](M3-02.md)。

## 保留资源

| 项目 | 最终值 |
| --- | --- |
| 私有保存目录 | `frontend/admin/vue-vben/.cache/review/M3-02-final/cdn-go-e2e-2157946324` |
| 归属标签 `cdn-go.e2e.run` | `6e211845cfdd144e91f87c49` |
| PostgreSQL 容器 | `cdn-go-e2e-6e211845cfdd144e91f87c49-postgres` |
| PostgreSQL 卷 | `cdn-go-e2e-6e211845cfdd144e91f87c49-postgres-data` |
| 当前 PostgreSQL 映射 | `127.0.0.1:56742` → `5432/tcp` |
| Redis 容器 | `cdn-go-e2e-6e211845cfdd144e91f87c49-redis` |
| Redis 卷 | `cdn-go-e2e-6e211845cfdd144e91f87c49-redis-data`，AOF 开启 |
| 当前 Redis 映射 | `127.0.0.1:56760` → `6379/tcp` |
| 数据库 | `cdn_go_e2e`、`cdn_go_e2e_license` |
| 主控迁移 | 0001～0010，共 10 条；69 个 Ent 模型表加 1 张迁移历史表 |
| 保留材料 | `reuse.json`、`runtime.json`、原配置/数据 keyring/TLS/文件签名根/独立配置签名根/可信制品目录及本机回归二进制 |

保存目录为 0700，敏感材料 0600，全部在已忽略的 `.cache/`，不提交仓库。浏览器机器协议夹具的 `test-only-m302-agent.json` 最终只保存节点 ID 和客户端凭据，成功注册后已移除原始安装令牌；文档不记录凭据值。不要删除目录或单独替换其数据密钥。

当前仅本轮 PG/Redis 两容器运行，API/task/Vite/测试 SMTP 已停止。历史 M3-01 两容器已按归属核对后停止，原卷和私有材料保留；其他历史卷/私有材料未改动。没有全局 Docker prune 或清理共享镜像。

## 实际复用验证

用保存目录直接执行复用助手启动 `master HTTPS api`，验证临时 CA 的 HTTPS `GET /api/admin/v1/captcha` 返回 **200**；再从私有客户端文件读取原节点身份，以新 nonce 和原始凭据生成 HMAC，`GET /agent/v1/tasks?wait=0` 返回 **200**。随后正常停止 API，确认 7794 端口释放。

前后均未迁移、导入、重新创建容器或生成业务数据。以下数量完全一致：

| 数据 | 复用前 | 复用后 |
| --- | --- | --- |
| 主控迁移历史 | 10 | 10 |
| public 表（含迁移历史） | 70 | 70 |
| 区域 | 1 | 1 |
| 节点 | 2 | 2 |
| 附加 IP | 1 | 1 |
| Agent | 1 | 1 |
| 安装意图 / 已消费意图 | 2 / 1 | 2 / 1 |
| Agent 最近指标记录 | 1 | 1 |
| 节点任务 | 0 | 0 |

节点包含 M3-01 的资料编辑夹具和 M3-02 的机器协议注册夹具，后者节点 ID 为 `1`。两者均明确标记 TEST ONLY。浏览器在线/离线验证使用隔离请求驱动，没有持续运行的 Agent；最后心跳超过 60 秒后显示离线是预期行为。真实 Linux Agent 的采样、任务、崩溃恢复与加密结果由独立一次性 PG/Redis/Ubuntu 夹具验证，相关数据已自动清理，不冒充本保留库中的常驻节点或真实生产指标。

## 复用命令

在仓库根执行，按需在独立终端启动；助手读取现有容器的当前端口并生成独立复用配置，保留原配置、库名及密钥，不执行迁移或导入。

```sh
python3 scripts/e2e/reuse.py "$PWD/frontend/admin/vue-vben/.cache/review/M3-02-final/cdn-go-e2e-2157946324" "master HTTPS api"
python3 scripts/e2e/reuse.py "$PWD/frontend/admin/vue-vben/.cache/review/M3-02-final/cdn-go-e2e-2157946324" "master task"
python3 scripts/e2e/reuse.py "$PWD/frontend/admin/vue-vben/.cache/review/M3-02-final/cdn-go-e2e-2157946324" "license api"
python3 scripts/e2e/reuse.py "$PWD/frontend/admin/vue-vben/.cache/review/M3-02-final/cdn-go-e2e-2157946324" "license task"
```

主控页面为 `https://localhost:7794/admin/`，同源用户门户为 `https://localhost:7794/`。使用保存的测试 CA 和账号材料；测试授权/证书有有效期。邮件联调需另启隔离收件服务。退出所启动的服务用 Ctrl-C，PG/Redis 继续保留。

```sh
docker exec -it cdn-go-e2e-6e211845cfdd144e91f87c49-postgres psql -U e2e -d cdn_go_e2e
docker exec -it cdn-go-e2e-6e211845cfdd144e91f87c49-postgres psql -U e2e -d cdn_go_e2e_license
docker port cdn-go-e2e-6e211845cfdd144e91f87c49-postgres 5432/tcp
docker port cdn-go-e2e-6e211845cfdd144e91f87c49-redis 6379/tcp
```

通用约束见 [数据库复用说明](../specs/e2e-database-reuse.md)。保留状态用于审查和联调；下一次完整回归仍创建隔离数据集，最终仅保留通过的一轮，避免状态修改影响测试可重复性。
