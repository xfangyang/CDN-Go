# CDN-Go 后端

沿用 GoWind 的 Kratos 服务、Ent 仓储和手写构造注入。Go 模块为 `cdn-go`；Vben 工作区包含 admin、user、license 三个应用。本地磁盘承担头像和文件存储，无需 MinIO。脚本系统、自定义定时任务及 GORM 平行实现已裁剪。

## 开发环境

- Go 版本以 `go.mod` 为准。
- PostgreSQL 17、Redis 7.2；Docker 仅用于隔离开发和测试，不作为生产部署方式。
- Node.js 24.12.0、pnpm 11.18.0；前端依赖使用现有锁文件。
- 生成器和 golangci-lint 由根目录 `make tools` 安装到 `bin/`，版本固定；golangci-lint 2.14.0 下载包校验 SHA256。

在仓库根目录安装并检查：

```sh
make tools
export PATH="$PWD/bin:$PATH"
pnpm --dir frontend/admin/vue-vben install --frozen-lockfile
pnpm --dir frontend/admin/vue-vben exec playwright install chromium
make check
```

完整门禁包括内嵌前端的交付构建、Go 编译、vet、现有 lint 配置和测试，Buf STANDARD，重新生成后无差异，Vben lint、类型检查、单元测试和真实后端 Playwright。进程和浏览器测试自行创建并清理独立 PostgreSQL/Redis 容器，不接触现有数据库。Docker 集成测试按包串行运行，包内的并发测试仍验证原有并发场景。

## 服务与代码生成

主控入口为 `app/admin/service/cmd/server`，`wiring_ent.go` 提供共享基础设施，`wiring_api.go`、`wiring_task.go` 分别装配 API 和任务进程。独立授权中心入口为 `app/license/service/cmd/server`。修改 proto 或 Ent schema 后，在 `backend/` 执行：

```sh
gow api
gow ent admin
make openapi
make ts
```

`gow api` 覆盖保留的 Buf 模板。生成的 Go、Ent、OpenAPI、TypeScript 不手工编辑；`scripts/check-generated.sh` 在隔离副本重新生成并比较当前文件，包含未提交的修改。

新增接口之后按 `AGENTS.md` 执行接口同步、菜单同步。默认数据由 Go 启动播种；租户与套餐的底层模型保留闲置，管理 HTTP 服务已注销。登录、刷新令牌和用户写入仅接受零号租户。

## 构建与进程

在仓库根目录执行 `make build`，先构建三个生产前端、核验入口引用的资源和门户 base，再以内嵌资源编译 `dist/cdn-master`、`dist/cdn-license`。交付目标按总体规格第 15.1 节固定为 Linux x86_64、`CGO_ENABLED=0`，运行时不需要前端 dist 目录、Node.js 或 Atlas。`scripts/build.sh --prepare-web` 只准备嵌入资源，供本地 `go run` 使用。`scripts/build.sh --native` 额外生成本机开发程序到 `dist/native/`；Darwin 因上游 CPU 采样器限制启用 CGO，不覆盖 Linux 交付文件。本机浏览器测试可使用该开发构建，Linux x86_64 CI 则直接测试交付程序。门禁还验证交付文件的 ELF/Go 构建信息、无动态链接器或动态库，并在隔离的 Linux 环境执行启动检查。直接编译未准备前端的源码仍可运行迁移和任务命令；API 会明确报告缺少前端构建。

前端生成目录由构建脚本管理，不提交资源包；脚本拒绝夹带环境文件、符号链接和源映射。构建保留 GoWind 现有登录传输编码的前后端常量一致性；这是公开的客户端编码参数，不能代替 HTTPS，也不是 `CDN_GO_CRYPTO_KEY` 存储加密主密钥。

配置 PostgreSQL、Redis 和可写文件目录后，通过环境变量提供连接和密钥：

- `CDN_MASTER_DATABASE_DSN` / `CDN_LICENSE_DATABASE_DSN`：两套服务各自的 PostgreSQL 数据库。
- `CDN_MASTER_REDIS_ADDR`、`CDN_MASTER_REDIS_PASSWORD`：主控缓存和站内消息实时转发使用的 Redis。
- `CDN_MASTER_TASK_REDIS_URI`：API 投递器与 task 消费者共用的队列 Redis 连接；未设置时读取 `server.asynq`，与缓存配置分开。
- `CDN_GO_AUTH_JWT_PRIVATE_KEY`、`CDN_GO_AUTH_JWT_PUBLIC_KEY`：主控 JWT 密钥。
- `CDN_GO_CRYPTO_KEY`：主控存储加密主密钥。

在受支持的 Linux x86_64 系统中，分别在独立终端或进程管理器中执行（其它开发机使用 `dist/native/` 下的对应程序）：

```sh
dist/cdn-master migrate --conf backend/app/admin/service/configs
dist/cdn-master api --conf backend/app/admin/service/configs
dist/cdn-master task --conf backend/app/admin/service/configs

dist/cdn-license migrate --conf backend/app/license/service/configs
dist/cdn-license api --conf backend/app/license/service/configs
dist/cdn-license task --conf backend/app/license/service/configs
```

先完成 `migrate` 再启动服务；API 和 task 都检查迁移历史。根命令不隐式启动进程，`--daemon` 不受支持，交由进程管理器监督。

主控 API 在同一门户端口提供 `/admin/` 管理应用、`/` 用户应用、管理 API 和 `/events` SSE，只投递异步任务，不启动消费者和定时调度器。task 消费审计归档、站内信广播、通知派发和台账清扫任务，运行代码登记的周期任务，不监听门户或 SSE 端口。实时推送通过 Redis 转发，消息与收件箱仍以数据库为准。

授权中心 API 在自己的端口提供 `/` license 应用及 `/healthz`。M0 的 license task 只建立检查迁移和正常退出的生命周期骨架；M1 再登记授权中心的邮件、清理和订单任务。用户端、授权中心的真实登录和业务也分别在 M2、M1 实现。

## 文件与系统任务

`app/admin/service/configs/storage.yaml` 的 `storage.root_dir` 默认为 `/opt/cdn-go/data/files`，开发时设置可写的独立目录。文件 URL 签名使用从 `CDN_GO_CRYPTO_KEY` 经 HKDF-SHA256 派生的专属子密钥；真实密钥不得写入仓库。文件采用临时写入与原子完成，下载验证签名及有效期，并拒绝路径穿越和符号链接逃逸。

审计 JSONL 归档仍使用独立的 `AUDIT_ARCHIVE_DIR`，不进入公开文件目录。代码中登记审计归档、通知台账清扫；通知和广播使用独立投递器。数据库备份脚本保留在 `scripts/backup/`，不代表 M9 已完成。

当前仍为 M0 工程基线。总体规格与进度以 `../docs/00_master-plan.md`、`../docs/progress.md` 为准；上游资料只在 `../docs/gowind/` 保留参考。
