# 0004：Ent/Atlas 开发生成与内嵌事务迁移

- 日期：2026-10-03
- 状态：按总体规格第 6.3、6.8 节及已确认的 M0-05 计划实施
- 范围：主控与授权中心共用执行器，各自持有独立数据库与迁移历史
- M0-R1 复核：2026-10-04

## 背景与结论

Ent 模型是数据库结构的唯一来源。开发时使用仓库已固定的 `entgo.io/ent v0.14.6` 和 `ariga.io/atlas v1.3.0` Go 包生成 SQL 与 `atlas.sum`；不下载或执行官方 Atlas 二进制，不引入新版本。Ent 官方文档提供通过 Go 包生成版本化迁移的方式，本项目用其 `schema.Diff`、`ModeReplay` 及现有生成的 `migrate.Tables` 接入。[Ent 版本化迁移文档](https://entgo.io/docs/versioned-migrations/)

客户只执行内嵌迁移的 `cdn-master migrate`，不安装 Atlas CLI。公共执行器先验证目录和历史，再以一个 PostgreSQL 事务执行全部待执行 SQL 与历史记录；正常启动只检查，不创建或修改业务表。默认管理员、角色、菜单、权限仍由 Go 代码播种，不生成 SQL 种子。

未采用的方案：运行时 Ent 自动建表会绕过已审查迁移；客户执行 Atlas CLI 增加部署依赖，且官方默认二进制与源码适用不同条款。开源 CLI 自编译可以作为开发者的独立检查工具，但本项目生成和门禁不依赖它。

## 固定版本与许可证核实

以下为本次核实到的上游材料与本项目分发边界，不把源码许可证推导为官方默认二进制的再分发许可。

| 对象 | 核实结果 | 一手来源 |
| --- | --- | --- |
| `ariga.io/atlas v1.3.0` 源码 | tag 指向 `9a6bc601212130aaaefcbc8dd36c710baf9716ff`；根 `LICENSE` 为 Apache-2.0 | [固定版本源码](https://github.com/ariga/atlas/tree/v1.3.0)、[LICENSE](https://github.com/ariga/atlas/blob/v1.3.0/LICENSE) |
| 使用的 Atlas Go 包 | `sql/migrate`、`sql/postgres`、`sql/sqlclient`、`sql/schema` 来自上述模块；文件头指向根 Apache-2.0 许可证，不是 CLI SDK 或商业二进制 | [迁移包](https://github.com/ariga/atlas/blob/v1.3.0/sql/migrate/dir.go)、[PostgreSQL 驱动](https://github.com/ariga/atlas/blob/v1.3.0/sql/postgres/driver.go)、[模块文件](https://github.com/ariga/atlas/blob/v1.3.0/go.mod) |
| Ent `v0.14.6` | Apache-2.0；版本化生成继续使用现有 Ent 包 | [Ent LICENSE](https://github.com/ent/ent/blob/v0.14.6/LICENSE)、[Ent Atlas 适配](https://github.com/ent/ent/blob/v0.14.6/dialect/sql/schema/atlas.go) |
| 官方默认 Atlas 二进制 | v1.3.0 发布说明将默认二进制列为 MSA，社区二进制列为 Apache-2.0；不能把两类下载混为一谈 | [v1.3.0 发布说明](https://github.com/ariga/atlas/releases/tag/v1.3.0)、[社区版本说明](https://www.atlasgo.io/community-edition) |
| EULA 与当前 MSA | 官网说明自 2026-07-23 起以 MSA 合并原 EULA/SaaS 协议，原 EULA 页面标为 Deprecated；旧客户协议另有说明。因此计划中的“EULA 核实”在本版本记录为当前 MSA 与旧 EULA 的区别 | [官方 Trust Center](https://www.atlasgo.io/trust)、[当前 MSA](https://ariga.io/legal/msa)、[原 EULA](https://ariga.io/legal/atlas/eula) |

Apache-2.0 的再分发条款要求保留适用的许可证、版权及归属通知，修改上游文件时标注修改，并处理上游适用的 NOTICE。本项目未修改 Ent/Atlas 源码。后续客户发行包应将实际链接的 Ent/Atlas 及其他依赖的适用许可证和通知纳入第三方许可清单；这与是否安装 CLI 是两件事。[Apache-2.0 第 4 节原文](https://github.com/ariga/atlas/blob/v1.3.0/LICENSE)

客户发行边界：发行本项目二进制、内嵌 SQL/校验清单及依赖许可通知；不打包官方默认 Atlas 二进制、社区 CLI、开发 PostgreSQL 容器或 `migrategen`。不使用 Atlas Cloud、`atlas login`、Pro 功能或外部许可证服务。这里记录的是采用的工程边界，不对未采用的官方二进制或具体商业合同作法律许可结论。

## M0-R1：实际链接包按模块核对

本次使用 `go list -deps` 分别核对 `./app/admin/service/cmd/server`、`./app/license/service/cmd/server`、`./app/admin/service/cmd/migrategen`，三者当前均引用以下完整包集合。服务链接 Ent/Bootstrap 的数据库适配代码，所以不能只列执行器直接 import 的 `sql/migrate`，也不能把 MySQL/SQLite 包的链接误写成运行时支持这些数据库；运行时数据库仍只允许 PostgreSQL。

| Go 模块与固定版本 | 实际包（相对于模块根） | 许可证与源码 |
| --- | --- | --- |
| `ariga.io/atlas v1.3.0` | `schemahcl`；`sql/schema`、`sql/migrate`、`sql/sqlclient`、`sql/sqlspec`、`sql/sqltool`；`sql/internal/sqlx`、`sql/internal/specutil`；`sql/postgres`、`sql/postgres/internal/postgresop`；`sql/mysql`、`sql/mysql/internal/mysqlversion`；`sql/sqlite` | Apache-2.0，[固定版本目录](https://github.com/ariga/atlas/tree/v1.3.0)、[LICENSE](https://github.com/ariga/atlas/blob/v1.3.0/LICENSE) |
| `github.com/hashicorp/hcl/v2 v2.24.0` | 模块根；`ext/customdecode`、`ext/tryfunc`、`gohcl`、`hclparse`、`hclsyntax`、`hclwrite`、`json` | **MPL-2.0**，不是 Atlas 的 Apache-2.0；[固定版本 LICENSE](https://github.com/hashicorp/hcl/blob/v2.24.0/LICENSE)、[固定版本源码](https://github.com/hashicorp/hcl/tree/v2.24.0) |

HCL 是实际链接的独立模块，应在 M9 发行许可清单中单独保留其版权、MPL-2.0 文本及所用版本的源码获取信息；当前未修改 HCL 源码。发行前依据 MPL 第 3 节核对覆盖代码的源码提供和可执行形式分发要求，不把该模块归入 Apache-2.0。[HCL 许可证第 3 节](https://github.com/hashicorp/hcl/blob/v2.24.0/LICENSE)

复核命令（在 `backend` 下，对三个入口各执行一次）：

```sh
go list -deps -f '{{if .Module}}{{if or (eq .Module.Path "ariga.io/atlas") (eq .Module.Path "github.com/hashicorp/hcl/v2")}}{{.Module.Path}} {{.Module.Version}} {{.ImportPath}}{{end}}{{end}}' ./app/admin/service/cmd/server
go list -deps -f '{{if .Module}}{{if or (eq .Module.Path "ariga.io/atlas") (eq .Module.Path "github.com/hashicorp/hcl/v2")}}{{.Module.Path}} {{.Module.Version}} {{.ImportPath}}{{end}}{{end}}' ./app/license/service/cmd/server
go list -deps -f '{{if .Module}}{{if or (eq .Module.Path "ariga.io/atlas") (eq .Module.Path "github.com/hashicorp/hcl/v2")}}{{.Module.Path}} {{.Module.Version}} {{.ImportPath}}{{end}}{{end}}' ./app/admin/service/cmd/migrategen
```

## 开源 CLI 的固定源码自编译方式

`cmd/atlas` 是独立 Go 模块。固定 tag 的 `cmd/atlas/go.mod` 声明 Go 1.26.4，并以 `replace ariga.io/atlas => ../..` 指向同一 checkout 的核心源码；因此从完整仓库的 `cmd/atlas` 目录构建，不使用 `go install ...@latest`，也不把独立模块声明的历史伪版本误认为最终核心版本。[固定版本 CLI go.mod](https://github.com/ariga/atlas/blob/v1.3.0/cmd/atlas/go.mod)

以下只供核查社区源码构建，不是项目迁移前置条件；需要 Go 1.26.4 和 CGO 所需的 C 工具链。构建产物留在独立开发目录，不进入客户发行包：

```sh
git clone --depth 1 --branch v1.3.0 https://github.com/ariga/atlas.git atlas-source
git -C atlas-source rev-parse HEAD
cd atlas-source/cmd/atlas
go build -mod=readonly -trimpath \
  -ldflags '-X ariga.io/atlas/cmd/atlas/internal/cmdapi.version=v1.3.0' \
  -o ../../../atlas-community .
ATLAS_NO_UPDATE_NOTIFIER=true ../../../atlas-community version
```

`rev-parse` 应输出上表记录的固定提交。本次已在独立临时目录按上述步骤构建成功，版本输出为 `atlas community version v1.3.0`；版本核实时关闭更新提示，不下载官方二进制。此构建保留该源码版本的社区功能集，不等价于官方默认二进制或 Pro 功能集。[社区版本说明](https://www.atlasgo.io/community-edition)

## 本项目的生成与保护机制

入口为根目录 `scripts/generate-migration.sh NAME`，或 `make migrate-diff NAME=initial`。脚本构建开发 CLI，创建一次性的 `postgres:17-alpine` 容器，只向 `127.0.0.1` 随机端口发布 PostgreSQL；数据库、用户和明显的测试密码均专用于此空库，运行结束或失败时清理容器。该镜像沿用当前 PostgreSQL 17 开发/集成测试镜像；具体镜像小版本与摘要随 M0-12 的统一版本决策固定，不将开发容器作为客户部署方式。

`migrategen` 只从 `CDN_MIGRATION_DEV_URL` 读取脚本生成的连接信息，拒绝非回环地址、非专属数据库/用户及额外连接参数，并核验 PostgreSQL 大版本为 17。Atlas 重放和清理只发生在此开发库，不读生产 `configs/data.yaml`。错误返回时不打印完整 DSN。

生成步骤：

1. 独占锁定迁移目录，检查四位顺序编号及 `atlas.sum`，与 Git HEAD 比较已提交 SQL；重算校验和也不能掩盖本地历史改写。
2. 将历史复制到临时目录，使用 Ent 的完整 `migrate.Tables` 和 Atlas `ModeReplay` 对比。表、列、索引及约束全部由模型导出，不手写 schema SQL。
3. 用固定顺序版本格式生成文件，首份为 `0001_initial.sql`。正常追加时只新建下一个 SQL 文件；已有文件不可覆盖，成功后原子替换 `atlas.sum`。
4. 失败时删除未发布或部分生成的文件，不改变原有 SQL。遇并发文件变化或校验失败直接停止，不尝试修复历史。
5. `--check` 在临时目录重放当前全部迁移并比较 Ent 模型，有差异即失败，不将新 SQL 写回仓库。它同时用于根门禁。

首份迁移覆盖现有 49 张表、350 个索引，含 `cdn_idempotency_records` 和闲置的 GoWind 租户/套餐模型；没有 `0002`、调度状态表或 SQL 播种。GoWind 的 Go/proto ID 保持 uint32；现有 Ent PostgreSQL 方言将 uint32 映射为 bigint 以容纳其范围，本次未改 GoWind schema 或 ID 类型。新增幂等表按 M0-04 的显式 bigint 模型生成。

历史提交后仍须通过代码审查保证只追加；目录校验和用于完整性检查，不代替 Git 审查或发行签名。

## 运行时入口

部署环境以 `deploy/dev/.env.example` 为环境变量模板，通过 `CDN_MASTER_DATABASE_DSN` 提供 PostgreSQL 连接信息；仓库 `data.yaml` 不保存连接凭据。迁移与 API 启动读取同一配置来源。Redis 配置使用 `CDN_MASTER_REDIS_ADDR`、`CDN_MASTER_REDIS_PASSWORD`，迁移命令本身不依赖 Redis。

```sh
cdn-master migrate --conf /opt/cdn-go/conf
```

M0-R1：主控历史表为 `cdn_schema_migrations`，授权中心为 `lic_schema_migrations`。执行器必须显式指定服务身份；另一服务历史、旧通用历史或无归属的非空数据库均拒绝，不自动重命名或改写历史。空迁移清单也需执行 `migrate` 建立所属服务的空历史表。每个服务的咨询锁 ID 从服务名派生，另以共同归属锁串行化首次空库认领，避免两个服务同时占用同库。事务的 `lock_timeout` 及咨询锁等待默认 30s，分别由 `CDN_MASTER_MIGRATION_LOCK_TIMEOUT`、`CDN_LICENSE_MIGRATION_LOCK_TIMEOUT` 覆盖。

命令使用二进制内嵌的 SQL 与 `atlas.sum`，不读取外部迁移目录，也不调用 Atlas CLI。配置目录应替换为部署环境实际目录；数据库连接信息由进程环境提供，不写入命令历史。

## 验证命令

在仓库根执行：

```sh
sh -n scripts/generate-migration.sh
scripts/generate-migration.sh initial
scripts/generate-migration.sh --check
go -C backend test ./app/admin/service/cmd/migrategen/... ./app/admin/service/migrations/...
go -C backend test -tags=integration ./app/admin/service/cmd/migrategen/...
```

本次上述生成、结构差异检查、单元测试和 PostgreSQL 17 集成测试均通过；生成器与内嵌迁移包按现有 `backend/.golangci.yml` 检查为 0 条告警。生成器测试覆盖非法目标库、校验和篡改、提交后改写、序号缺口、并发文件变化和发布失败保护。真实 PostgreSQL 17 测试执行两次空库生成并逐字节比较，还重放内嵌历史验证与当前 Ent 模型无差异。运行时整批事务、并发迁移与启动检查由 `pkg/migrate` 和服务启动集成测试覆盖。

## M1-01：双服务生成入口（2026-10-13）

生成实现抽取为 `backend/pkg/migrategen`，两个服务在自己的 `cmd/migrategen` 薄入口传入各自 Ent Tables。新增 `scripts/generate-migration.sh --service license NAME` / `make migrate-diff SERVICE=license NAME=...`，省略服务时仍为 admin；`make migrate-check` 检查两个库。主控历史 SQL 原样保留；授权库新增自己的 `0001_initial.sql`（26 表），可从 M0 合法空历史升级，没有初始化账号或业务数据。

授权服务仍用 `cdn-license migrate` 内嵌执行；API/task 要求迁移就绪和 0600 数据密钥文件，迁移命令本身不需数据密钥。错误 SQL 的整批回滚、迁移生成确定性、双库隔离和空历史升级均有 PostgreSQL 集成测试。

复核新生成入口的依赖后，Atlas/HCL 的版本及完整包集合与上文一致，没有新增模块或许可证类别。原始命令（在 `backend` 执行）：

```sh
go list -deps -f '{{if .Module}}{{if or (eq .Module.Path "ariga.io/atlas") (eq .Module.Path "github.com/hashicorp/hcl/v2")}}{{.Module.Path}} {{.Module.Version}} {{.ImportPath}}{{end}}{{end}}' ./app/license/service/cmd/migrategen
```

M1-01 的实际验证与完整门禁输出见 `docs/validation/M1-01.md`。
