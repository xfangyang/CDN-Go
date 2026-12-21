# Section C（真机验收待办）验证记录

日期：2026-12-18。范围：C-01 ES 未配置状态、C-02 密码规则提示、C-03 DNS 服务商失败提示、C-04 安装前置说明与 ACME 邮箱提示、C-05 管理端菜单分组、C-06 用户端导航与概览。

## 实际命令与结果

| 命令 | 结果 |
| --- | --- |
| `go vet -p 1` biz、data、service、pkg/password | 通过 |
| `go test -p 1 ./app/admin/service/internal/{biz,data,service}/ ./pkg/password/` | 通过 |
| `go test ./agent/internal/client ./agent/internal/app`、`go vet ./...`（agent） | 通过 |
| admin：`vitest run --dom`（43 文件 192 项）、`vue-tsc` | 通过 |
| user：`vitest run --dom`（22 文件 106 项）、`vue-tsc` | 通过 |
| `vitest run packages/cdn-api`（vben 根） | 通过（40 项） |
| `eslint --fix`（改动的前端文件） | 通过 |

## 未运行 / 未验证

- 未运行完整 `make check`、PostgreSQL 集成测试（本机无 Docker）；改动不含迁移与 proto。
- 未做真机验证：Agent 的 ES 未配置处理需随下次节点发版验证；用户端左侧导航与概览的实际观感需所有者在浏览器确认（e2e 里 22 个导航链接和各 `nav-*` 测试标识仍保留）。
- 待办中“发布含 f81aa693 修复的节点版本并在 ECS-2 走真实升级”需要 `gh` 登录和真机，仍等所有者。

## 默认做法（可改）

- 未配置 ES 时统计同步任务 30 分钟后重试（`biz.ESUnconfiguredRetryDelay`）。
- DNS 服务商失败用 4xx（422/429/424），因为 5xx 会被传输层统一改写成“服务内部错误”。
- 网络概览、趋势图、TOP10 网站因没有数据来源而隐藏。

## 补充：本机 PostgreSQL 集成测试（2026-12-21）

- CI 暴露 4 个 PostgreSQL 集成测试失败后，本机用官方 Debian 的 PostgreSQL 17.12 软件包（解压到用户目录，仅监听 127.0.0.1，不改系统）复现并修复。
- 集成测试新增可选开关 `CDN_TEST_POSTGRES_ADMIN_URL`（必须是回环地址）：设置后每个测试在该服务器上建一个全新数据库、结束时删除，不再需要 Docker；不设置时行为与 CI 完全相同（Testcontainers）。
- 命令：`CDN_TEST_POSTGRES_ADMIN_URL=postgres://<用户>@127.0.0.1:<端口>/postgres?sslmode=disable go test -tags integration -count=1 -p 1 ./app/admin/service/internal/data/`。
- 结果：626 项通过、3 项跳过（需要保留的 ES/数据库夹具）、0 失败，其中包括原先失败的 `TestRWAF01*`、`TestRWAF03PostgresSubscriptionSync`、`TestM710PostgresSiteWAFReachesNodes`。
- 差异：本机是 PostgreSQL 17.12（Debian），CI 镜像是 17.11（alpine）；其余包（server、pkg/migrate、授权中心）的集成测试本机未跑。
