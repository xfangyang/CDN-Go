# CDN-Go 后端

沿用 GoWind 的 Kratos 服务、Ent 仓储和手写构造注入。Go 模块为 `cdn-go`；只保留 Vben 管理端。本地磁盘承担头像和文件存储，无需 MinIO。脚本系统、自定义定时任务及 GORM 平行实现已裁剪。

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

完整门禁包括 Go 编译、vet、现有 lint 配置和测试，Buf STANDARD，重新生成后无差异，Vben lint、类型检查、单元测试和真实后端 Playwright。浏览器测试自行创建并清理独立 PostgreSQL/Redis 容器，不接触现有数据库。

## 服务与代码生成

入口为 `app/admin/service/cmd/server`，构造顺序见 `wiring_ent.go`。启动前配置 PostgreSQL、Redis 和可写的文件目录，并通过环境变量 `CDN_GO_AUTH_JWT_PRIVATE_KEY`、`CDN_GO_AUTH_JWT_PUBLIC_KEY` 提供 JWT 密钥；仓库配置不内置私钥。修改 proto 或 Ent schema 后，在 `backend/` 执行：

```sh
gow api
gow ent admin
make openapi
make ts
gow run admin
```

`gow api` 覆盖保留的 Buf 模板。生成的 Go、Ent、OpenAPI、TypeScript 不手工编辑；`scripts/check-generated.sh` 在隔离副本重新生成并比较当前文件，包含未提交的修改。

新增接口之后按 `AGENTS.md` 执行接口同步、菜单同步。默认数据由 Go 启动播种；租户与套餐的底层模型保留闲置，管理 HTTP 服务已注销。登录、刷新令牌和用户写入仅接受零号租户。

## 文件与系统任务

`app/admin/service/configs/storage.yaml` 的 `storage.root_dir` 默认为 `/opt/cdn-go/data/files`，开发时设置可写的独立目录。签名使用环境变量 `CDN_GO_CRYPTO_KEY` 初始化的密钥；真实密钥不得写入仓库。文件采用临时写入与原子完成，下载验证签名及有效期，并拒绝路径穿越和符号链接逃逸。

审计 JSONL 归档仍使用独立的 `AUDIT_ARCHIVE_DIR`，不进入公开文件目录。代码中登记审计归档、通知台账清扫；通知和广播使用独立投递器。数据库备份脚本保留在 `scripts/backup/`，不代表 M9 已完成。

当前仍为 M0 工程基线；版本化迁移、API/task 子命令与前端内嵌分别在后续任务实现。总体规格与进度以 `../docs/00_master-plan.md`、`../docs/progress.md` 为准；上游资料只在 `../docs/gowind/` 保留参考。
