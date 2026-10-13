# 未决问题

实现中遇到规格没写清楚的地方记在这里。涉及计费金额、授权判定、DNS 写入或数据删除的问题，必须先请项目所有者确认再实现。

每条格式：

```text
## U-编号 标题
- 发现于：日期、任务编号
- 问题：
- 临时做法：（做成了哪个配置项或函数）
- 影响范围：
- 状态：待确认 / 已确认（日期、结论，并同步修改总体规格）
```

## U-001 固定单租户与上游平台身份的映射

- 发现于：2026-10-03、M0-02
- 问题：总体规格第 5 节要求保留多租户机制并固定单一租户，第 16 节 M0-02 要求不使用上游租户套餐计费，但未明确该租户与上游平台身份的映射。当前 `backend/pkg/entgo/viewer/user_viewer.go` 按 `tenant_id == 0` 判定平台上下文；`backend/pkg/middleware/auth/auth.go` 仅对非零租户执行租户访问检查；`backend/app/admin/service/internal/service/authentication_data_scope.go` 与 `authentication_field_permission.go` 对零租户跳过范围或字段权限聚合。非零租户则经 `backend/app/admin/service/internal/data/tenant_access_checker.go` 强制检查租户套餐白名单，未绑定套餐会拒绝访问。因此直接选择零租户或非零租户会改变权限行为，不能只隐藏界面。
- 原待确认方案：建议播种唯一的非零租户（固定 `tenant_id=1`），管理员与终端用户均归属它；保留租户数据隔离机制；停用上游租户套餐访问闸门、菜单套餐过滤和租户到期扫描；平台管理能力改由经过验证的账号类型与角色判定，不由租户 ID 自动赋予。另一个选择是沿用零租户，但必须明确其平台上下文及数据范围豁免如何收敛。两种方案都必须满足总体规格第 6.4 节的用户归属隔离和第 7 节的权限要求。
- 确认前临时做法：仅完成文档与相关实现的只读核查，暂停 M0-02；未改业务代码、未删除底座内容、未连接或变更数据库，也未增加临时配置或函数。确认后再将固定租户及平台身份判断集中到独立函数并添加测试。
- 影响范围：M0-02 的账号播种、登录与令牌、用户与角色管理、租户与套餐入口、租户访问检查和后台到期任务；后续权限及用户归属隔离实现。
- 状态：已确认（2026-10-03，项目所有者）。结论：
  - 不采用 1 号租户方案。原因：GoWind 播种的默认管理员、系统角色、菜单都属于 0 号租户；改用 1 号租户需要迁移全部默认数据，并关闭或改写多处上游安全机制（租户套餐闸门、菜单套餐过滤、到期扫描、管理员角色的数据范围），改动面大，也难与上游比对。
  - 采用：所有账号固定为 0 号租户，租户功能完全闲置，终端用户的隔离不依赖 GoWind 的租户和数据范围，而由三道防线保证：终端用户令牌不能访问 GoWind 自带接口；用户端功能在 `/api/user/v1` 单独实现并强制按当前用户过滤；CDN 业务表只按 `user_id` 隔离。
  - 已写入总体规格：第 5 节，第 7.3 节 R-AUTH-07 到 R-AUTH-09，任务 M0-02 和 M2-01。M0-02 可以继续。

## U-002 M0-02 上游存量 lint 告警的处理范围

- 发现于：2026-10-03、M0-02，删除任何类别之前的基线检查；代码基线为 `b788d8b`，检查前工作区干净。
- 问题：使用现有 `backend/.golangci.yml` 执行 `golangci-lint run --config .golangci.yml`，退出码为 1，报告 25 项上游存量告警，涉及 18 个文件。其中 errcheck 6 项、govet 1 项、staticcheck 16 项、unused 2 项；至少 13 项在需要保留的代码中，不能仅通过删除 AI、脚本模块解决。25 是原命令实际报告数量，默认同类输出限制可能隐藏更多同类问题，不视为底层问题总数。按项目所有者明确要求及 `docs/plans/M0.md` 第 4.2 节，需先记录并停止询问，不得自行放宽配置或批量添加忽略注释。
- 原始验证命令及结果：

  | 工作目录 | 命令 | 结果 |
  | --- | --- | --- |
  | `backend/` | `go build ./...` | 通过，退出码 0 |
  | `backend/` | `golangci-lint run --config .golangci.yml` | 失败，退出码 1，报告 25 项告警 |
  | `frontend/admin/vue-vben/` | `pnpm run check:type` | 通过，退出码 0；Turbo 1 successful / 1 total，0 cached |

- 代表性告警（以下路径相对 `backend/`）：

  | 文件 | 告警 | M0-02 范围 |
  | --- | --- | --- |
  | `app/admin/service/internal/data/audit_log_archive_repo.go:205` | 未检查 `f.Close()` 错误 | 保留 |
  | `app/admin/service/internal/data/config_repo.go:386` | 未检查 `sub.Close()` 错误 | 保留 |
  | `pkg/mailer/smtp.go:91` | 未检查 SMTP client Close 错误 | 保留 |
  | `app/admin/service/internal/server/rest_server.go:77` | 使用已弃用的 `validate.Validator()` | 保留 |
  | `app/admin/service/internal/data/audit_driver_wrapper.go` | 3 项冗余嵌入字段选择 | 保留 |
  | `app/admin/service/internal/server/policy_eval_logging_engine.go` | 2 项冗余嵌入字段选择 | 保留 |
  | `app/admin/service/internal/service/access_key_service_sqlite_test.go:156` | 传入 nil Context | 保留 |
  | `app/admin/service/internal/service/internal_message_notify_seam_sqlite_test.go:49` | 传入 nil Context | 保留 |
  | `pkg/eventbus/middleware_test.go:99`、`pkg/middleware/logging/options_test.go:87` | 冗余显式类型 | 保留 |
  | `app/admin/service/internal/service/ai_query_service.go` | 未检查返回错误、复制含 mutex 的 protobuf 消息 | 随 AI 类删除 |
  | `app/admin/service/internal/service/script_runtime.go`、`pkg/scripting/` | 资源关闭错误、未使用函数及其他静态检查告警 | 随脚本类删除 |

- 检查环境：Go 1.26.4 darwin/arm64；golangci-lint 2.14.0（官方二进制构建使用 Go 1.27.0，项目编译仍使用 Go 1.26.4）；Node 24.12.0；pnpm 11.18.0。Go 与 lint 工具从官方来源获取并核对 SHA256，模块 sumdb 校验保持启用。未修改仓库版本约束、锁文件或 lint 配置。
- 环境准备问题：默认 Go 缓存不可写，已通过独立临时 GOPATH、模块缓存和构建缓存解决；前端首次 frozen-lockfile 安装因约 97.8 MiB 的图标包触发请求超时，使用相同固定版本和锁文件，仅给该次安装增加 `--fetch-timeout=240000` 后成功。上述环境问题已解决，不是当前停点。
- 确认前临时做法：尚未删除任何类别、未改业务代码、未新增临时业务函数或配置项；只记录本问题，暂停 M0-02。根目录尚未建立 `make check`，没有运行该命令；Playwright 仅核实 CLI 可用，未新增测试配置、未执行浏览器测试。未更新任务完成进度、未勾选总体规格、未创建 M0-02 完成提交。
- 原待确认方案：
  1. 建议继续按已批准的类别顺序裁剪，每类仍执行后端编译和前端类型检查；待删除模块中的告警随模块删除，在最终 `make check` 前修复保留代码的存量告警，保持原 lint 配置，不批量忽略。
  2. 或者先修复当前全部存量 lint 告警，使完整上游基线通过，再开始第一类删除；这会包含随后即被删除的 AI、脚本代码修复。
- 影响范围：M0-02 开始删除的前置决策及最终根门禁；涉及审计归档、配置仓储、邮件、HTTP 验证中间件、审计/授权包装器和已有测试。若修复过程中涉及业务语义不清或新增大型依赖，仍需单独记录并询问，不能由本项授权推定。
- 全量复核：项目所有者使用 `golangci-lint run --config .golangci.yml --max-issues-per-linter=0 --max-same-issues=0` 确认基线共 39 项，其中保留代码 16 项（errcheck 3、staticcheck 12、unused 1）。后续门禁采用此全量口径。
- 状态：已确认（2026-10-03，项目所有者）：方案 1。
- 执行结论：
  - 按已批准的类别顺序裁剪，待删除模块中的告警随模块删除；保留代码的 16 项存量问题授权在 M0-02 修复。保持现有 lint 配置，不添加忽略注释。
  - 审计归档文件的 Close 错误并入写入结果；Sync 或 Close 任一失败均视为归档失败，不删除数据库记录，并补测试。配置仓储及邮件客户端的 Close 错误记录日志。
  - 在 `backend/pkg/middleware/validate` 实现与旧校验行为相同的中间件：请求实现 `Validate() error` 时调用，失败返回参数错误；补单元测试，不引入另一套校验规则依赖。
  - 根门禁与 CI 固定使用 golangci-lint 2.14.0，安装流程核验 SHA256，不依赖本机临时安装。临时 GOPATH 和缓存仅用于本机，不写入项目脚本或配置。

## U-003 Buf 门禁规则与 GoWind 接口复用约定冲突

- 发现于：2026-10-03、M0-02，第二类 AI 裁剪完成后的根门禁准备。
- 问题：批准计划第 4.1 节要求执行 `buf lint`，现有 `backend/api/buf.yaml` 对 `protos` 模块启用 `STANDARD`。其中 RPC 消息唯一性及命名规则要求每个 RPC 使用独立的标准命名请求/响应，与总体规格第 6.2、6.8 节沿用的领域接口与 BFF 复用消息、通用 `PagingRequest`/`Empty` 不一致。既有枚举前缀、零值及大小写规则也涉及已有 JSON 字面值，直接批量重命名会改变认证等接口行为，不能自行决定。
- 原始复核命令：工作目录 `backend/api/`，执行 `buf lint --error-format=json`。相同 Buf 1.72.0、相同配置与依赖锁下，将 `b788d8be65c7ce52c83cd81140d638eefce07b7e` 的原始 API 从 `git archive` 导出到独立目录复核；两次退出码均为 100。

  | 规则 | 原始基线 | 当前 AI 裁剪后 |
  | --- | ---: | ---: |
  | `RPC_REQUEST_RESPONSE_UNIQUE` | 932 | 820 |
  | `RPC_REQUEST_STANDARD_NAME` | 429 | 376 |
  | `RPC_RESPONSE_STANDARD_NAME` | 468 | 416 |
  | `ENUM_VALUE_PREFIX` | 890 | 833 |
  | `ENUM_ZERO_VALUE_SUFFIX` | 54 | 53 |
  | `IMPORT_USED` | 13 | 9 |
  | `ENUM_VALUE_UPPER_SNAKE_CASE` | 14 | 14 |
  | `FIELD_LOWER_SNAKE_CASE` | 16 | 16 |
  | 合计 | 2816 | 2537 |

- 归因：按路径、规则和消息比较，忽略删行造成的位置变化，本次新增 0 条，减少 279 条。
- 原待确认方案：建议继续保留 `STANDARD`，对保留的 GoWind proto 明确列出 `ignore_only` 路径，仅豁免上述三条 RPC 规则及枚举前缀、零值两条规则；新 CDN/授权中心 proto 不豁免。不使用整目录 `ignore`。另请确认保留认证协议现有小写枚举字面值（如 `password`、`refresh_token`、`bearer`、`admin`），只在对应认证 proto 对枚举大小写规则设限定例外。未使用 import 直接清除，菜单字段可改为 snake_case 并显式保留原 JSON 名称；任务相关告警随后续删除消失。本地存储相关枚举随其改造核查。
- 另一方案：保持全部 Buf 规则，授权改造整个保留接口的消息复用方式、命名和调用方；这偏离当前沿用 GoWind 的实现约定，需先修订总体规格及计划。
- 确认前临时做法：没有修改 Buf 检查配置、跳过检查或重命名保留接口。完成当前类别的后端编译和前端类型检查后暂停，不开始脚本/自定义任务类别。暂不建立依赖此决策的最终根门禁，不更新任务完成状态、不提交。
- 影响范围：M0-02 的 `make check`、接口生成一致性及后续新增 proto 的检查标准。
- 状态：已确认（2026-10-03，项目所有者）。
- 执行结论（覆盖此前建议）：保留 `STANDARD`；三条 RPC 规则在整个模块用 `except` 关闭。四条命名规则 `ENUM_VALUE_PREFIX`、`ENUM_ZERO_VALUE_SUFFIX`、`ENUM_VALUE_UPPER_SNAKE_CASE`、`FIELD_LOWER_SNAKE_CASE` 仅对 GoWind 保留 proto 用 `ignore_only` 逐文件豁免；不改枚举或菜单字段名、不整目录忽略，新 `cdn/`、`license/` proto 严格检查。`IMPORT_USED` 直接修复，最终 `buf lint` 必须退出 0。已写入总体规格第 6.8 节第 9 条（`6d4ce69`）。

## U-004 前端完整门禁的上游存量失败与修复范围

- 发现于：2026-10-03、M0-02，第二类 AI 裁剪后的完整前端门禁核查。
- 问题：`pnpm run check:type` 基线及两类裁剪后的检查均通过，但批准计划要求的完整 `pnpm lint` 和单元测试尚不通过。U-002 已明确授权 Go 保留代码的 16 项整改，未覆盖本次发现的大范围前端存量整改；按批准计划第 4.2 节，不将门禁要求解释成自行扩大整改范围的授权。
- 已修复的检查入口：补齐现有 `@vben/vsh` manifest 已声明但缺失的 `scripts/vsh/bin/vsh.mjs`，并精确解除该文件的 Git 忽略；将现有八项 `public-hoist-pattern` 原样迁移到 pnpm 11 读取的 `pnpm-workspace.yaml` 中的 `publicHoistPattern`。`pnpm install --frozen-lockfile --offline`（本机另指定临时 store 及 npm 官方镜像）通过，锁文件未变，未改变工具链版本、lint 规则或依赖版本。
- 确认前全量结果：
  - `pnpm run lint` 退出 1。原工具分别执行后：ESLint 1272 errors、3 warnings，涉及 220 个文件；其中 214 个本次未改文件贡献 1213 errors、1 warning。Prettier 150 个文件格式不符。Stylelint 65 errors、0 warnings。
  - 对 14 个 AI 共享修改文件使用相同检查器比较 HEAD 与工作区：ESLint 28 项降至 24 项，新增诊断 0；Prettier 仍为原有 3 个文件（`basic.vue`、`role-drawer.vue`、`analytics/index.vue`），新增 0；这些 Vue 文件的 Stylelint 均为 0。没有批量修复未改文件。
  - 生成 TS 单独比较：原始 Prettier 已失败，当前仍失败；ESLint 原始 5 项、当前 35 项，本次生成新增 30 个 `dot-notation`（29 个 `["id"]`、1 个 `["userId"]`）。这 30 项是本次生成流程尚待修复的问题，不计为存量，也不需要额外授权才能修复；不得手改生成文件，继续实施时从可复现的生成流程解决。
  - `pnpm run test:unit`：265/267 通过。两处失败均在本次未改文件：偏好设置的 `enableCheckUpdates` 实现为 false、快照仍为 true；上传测试发现默认 `application/json` 请求头重新合并后使 FormData 被 Axios 转成 JSON 字符串，返回 400。后者应修实际上传请求头，不能修改成功断言使其通过。
- 原待确认方案：建议沿用 U-002 的节奏继续逐类裁剪，待删模块的告警随删除消失；在最终门禁前按现有规则修复保留前端代码的存量问题，不放宽规则、不增加忽略、不升级工具链。授权修复上传请求头缺陷并保留成功断言，依据已确认的偏好设置行为修正过期快照。若具体修复涉及未明确的业务行为，仍单独记录询问。
- 确认前临时做法：只修复检查命令的缺失入口和已失效的 pnpm 配置位置，未开展批量 lint 整改、未改上述两处单元测试或上传逻辑；第二类最后一次类型检查通过，随后停止。
- 影响范围：M0-02 根 `make check` 的前端 lint、单元测试及上传回归验证。
- 状态：已确认（2026-10-03，项目所有者）。
- 执行结论：先完成全部类别裁剪，再用 `pnpm run format` 一次性自动修复保留代码，自动修改独立提交且不得夹带手工修改；提交后复跑类型检查、单元测试。其余手工修复保持现有规则、不加忽略注释；需要改变业务行为的项另行记录询问。生成 TS 目录从 ESLint、Prettier 排除，改由 `scripts/check-generated.sh` 重新生成后无差异检查保证一致性。上传请求头缺陷获准修复，保留成功断言；`enableCheckUpdates` 快照按现实现 false 更新。已写入总体规格第 6.8 节第 10 条（`6d4ce69`）。

### M0-02 历史停点的验证记录（U-003、U-004）

以下记录 U-003、U-004 确认前的历史停点，不代表继续实施后的结果。当时根 `make check` 尚未建立，Playwright 仅安装 Chromium，后续类别尚未删除，任务未勾选或提交。原始命令重复执行时合并用途与当时最终结果。

| 工作目录 | 原始命令 | 结果 |
| --- | --- | --- |
| 仓库根 | `go -C backend build ./...` | 第一类、第二类及第二类最终复核均通过 |
| 仓库根 | `pnpm --dir frontend/admin/vue-vben run check:type` | 第一类、第二类及最终检查均通过；最终 1 successful / 1 total、0 cached |
| 仓库根 | `make -C backend/app/admin/service ent` | 成功；首次因提前删除旧 AI 生成实体导致加载失败，恢复旧生成实体、重新生成共享代码后再删除，最终通过 |
| 仓库根 | `make -C backend api openapi ts` | 成功；首次因本机 Buf 缓存写权限失败，调整仅本机缓存位置后通过 |
| 仓库根 | `go -C backend mod tidy` | 失败：下载传递测试依赖时远端连接 unexpected EOF；未变更依赖版本，后续最终清理仍需重跑 |
| `backend/` | `go test ./pkg/middleware/validate/... ./pkg/mailer/... ./pkg/eventbus/... ./pkg/middleware/logging/...` | 全部通过 |
| `backend/` | `go test ./app/admin/service/internal/data -run "TestAuditLogArchive\|TestWriteArchiveRows"` | 通过，含 Sync/Close 故障及六张表不删行断言 |
| 仓库根 | `sh -n scripts/install-golangci-lint.sh` | 通过 |
| 仓库根 | `scripts/install-golangci-lint.sh` | 官方归档 SHA256 与固定 2.14.0 版本验证通过 |
| `backend/` | `../bin/golangci-lint run --config .golangci.yml --max-issues-per-linter=0 --max-same-issues=0` | 退出 1；保留代码 0 项，待删脚本模块 5 项（errcheck 2、staticcheck 2、unused 1） |
| `backend/api/` | `buf lint --error-format=json` | 退出 100；见 U-003 |
| `frontend/admin/vue-vben/` | `pnpm install --frozen-lockfile --offline`（本机 store、镜像参数不写入项目配置） | 通过，锁文件未变 |
| `frontend/admin/vue-vben/` | `pnpm run lint` | 退出 1；见 U-004 |
| `frontend/admin/vue-vben/` | `pnpm run test:unit` | 265 通过、2 失败；见 U-004 |
| `frontend/admin/vue-vben/` | `pnpm exec prettier . --ignore-unknown --check --cache` | 150 个文件格式不符，未截断 |
| `frontend/admin/vue-vben/` | `pnpm exec playwright install chromium` | 安装通过，未执行浏览器测试 |
| 仓库根 | `git diff --check` | 通过 |

### M0-02 确认后的落实结果（2026-10-03）

- U-001：零租户校验及 R-AUTH-07、R-AUTH-09 回归通过，租户套餐 HTTP 服务已注销；门户权限隔离按既定后续任务执行。
- U-002：待删模块随类别删除；保留代码的告警已修复，原 `.golangci.yml` 未放宽，全量口径为 `0 issues`。归档 Sync/Close 故障测试和本地 Validate 中间件测试通过；根门禁及 CI 使用固定 golangci-lint 2.14.0 和 SHA256 校验。
- U-003：模块级三项 RPC `except` 与 GoWind 逐路径四项命名 `ignore_only` 已落实；未重命名菜单字段或旧枚举，未使用整目录忽略；清理无用 import 后 `buf lint` 退出 0。
- U-004：全部类别完成后只执行一次 `pnpm run format`，纯自动修改单独提交为 `3030fb8`；提交后类型检查及 277 项单测通过。剩余项保行为修复，最终前端 lint、类型检查、287 项单测和 3 项 Playwright 全部通过。生成 TS 未手改，重新生成无差异门禁通过。
- 根 `make check` 退出 0，Lua 明确报告不适用。没有新增未决规格问题。详细原始命令、环境问题及处理见 [M0-02 验证记录](validation/M0-02.md)，[完整通过输出](validation/M0-02-make-check.txt) 已保存。

## U-005 Swagger、pprof 和 SSE 的路由权限归属

- 发现于：2026-10-03、M0-03；M0-02 已由项目所有者审查通过，实施基线为 `96c5d31`。
- 问题：总体规格 R-AUTH-06 和已批准 M0 计划要求每条真实路由声明权限或明确公开，并覆盖文档、SSE 和手写路由。但以下三个保留入口没有明确的权限点或公开约定：
  - Swagger UI 与内嵌 OpenAPI：`rest_server.go` 使用上游 Swagger 注册器登记 `/docs/` 前缀及 `/docs/openapi.yaml`；`configs/server.yaml` 默认启用。当前入口绕过 RPC 认证授权链，规格未说明继续公开还是限制为特定管理员。
  - pprof：同一配置默认启用，bootstrap 在 `/debug/pprof`、`/debug/profile`、`/debug/heap` 等路径注册诊断处理器，当前不经过 RPC 认证授权链；没有对应的既有权限编码。
  - SSE：配置路径为 `/events`。`InternalMessageService.HandleAuthorize` 验证 ACCESS 令牌及 `stream == 当前用户ID`，但不执行 Casbin 判定；没有既有的 SSE 权限点。不能自行把它标为公开，或任选一个业务权限改变可订阅的人群。
- 技术核查：Kratos `WalkRoute` 跳过未声明 HTTP Method 的路由，上述 Swagger/pprof 注册方式会被遗漏。完整性检查需要覆盖这些真实入口，不能利用枚举遗漏通过测试。GoWind 已有 API 权限编码由 `ConvertCodeByPath(method, path)` 生成，不使用新增 CDN 接口的命名规则批量改名。
- 建议确认的方案（尚未实施）：

  | 入口 | 建议策略 | 所属门户 |
  | --- | --- | --- |
  | Swagger UI、OpenAPI 文档与静态资源 | 需要认证及既有 `sys:platform_admin` 权限 | admin |
  | pprof 全部诊断入口 | 默认关闭；显式开启后需要认证及 `sys:platform_admin` 权限 | admin |
  | SSE `/events` | 需要认证及既有 `sys:access_backend` 权限，并继续强制只能订阅自己的用户流 | admin |

- 另一选择：项目所有者逐项指定公开性、权限编码和默认开关；若 SSE 需要独立控制订阅权限，请明确使用的权限点。签名文件读取的公开例外已经明确，不属于本次未决项，仍需验证签名与有效期。
- 临时做法：立即暂停 M0-03，尚未建立或应用这三类路由的策略，没有新增临时授权放行分支。无歧义部分的 Casbin 构造、失败传播及对应调用点适配保留为未提交草稿；尚未完成本任务验证，不勾选任务、不更新完成进度。相关路由策略将在确认后集中到 `pkg/routepolicy` 的显式登记表。
- 停止时验证状态：`backend/` 下的 `go test ./pkg/authorizer/...` 编译完成，但 `TestAuthorizer_R_AUTH_06_DefaultDenyAndExplicitGrant` 的参数化路径授权断言失败（`/users/{id}` 与 `/users/42` 的匹配尚待处理）；没有把该测试记为通过。未执行本任务全仓编译、根 `make check` 或 Playwright；实现草稿未提交。
- 影响范围：M0-03 的路由登记、真实路由完整性测试、认证授权及 Playwright；后续 M0-04 的路径前缀调整、M0-08 的 HTTP/SSE 入口集成。
- 停点依据：根 `AGENTS.md` 的“涉及计费金额、授权判定、DNS 写入或数据删除的规则存在歧义”必须先询问，以及本轮项目所有者的“如遇新的规格歧义，记录到 UNKNOWN 并停下询问”。
- 状态：已确认（2026-10-03，项目所有者），规则已写入总体规格第 7.3 节（`112c234`）。
- 确认结论：移除 Swagger UI/OpenAPI HTTP 入口、配置及依赖，内嵌 OpenAPI 仅供接口同步；pprof 默认关闭，单独监听可配置的回环地址（默认 `127.0.0.1:6060`），非回环配置启动失败，不进入门户路由登记表；SSE 属于 admin，要求 `sys:access_backend`，仅接受 Authorization 头且只能订阅本人流。完整性检查须枚举真实处理器，包括未声明方法的前缀路由。参数路径授权匹配属于实现问题，直接修复并测试。
- 原建议中的 Swagger 认证方案不采用。以上结论取代暂停时的建议，继续执行 M0-03。

## U-006 M0-09 完整门禁与 M0-10 ES 验证的执行衔接

- 发现于：2026-10-04、M0-09；规格基线为 `8530e0b`。
- 问题：项目所有者要求按 M0-09 → M0-10 → M0-11A → M0-12 顺序逐项完成、验证和单独提交；同时要求 M0-09 完成前通过 `make check-full`，其定义已包含 ES/Filebeat 实测。批准计划把 ES/Filebeat 的环境、脚本和集成测试安排在 M0-10，当前仓库尚无该验证入口。因此需要明确：M0-09 的完整门禁是否暂不包含 ES，或是否允许把 ES 验证公共基础设施前置到 M0-09 的验收之前。不能把尚未实现的 ES 验证当成通过。
- 更正：本次实施期间曾在计划第 6.7 节草稿中自行补记“M0-09 尚未建立的 ES 验证待 M0-10 接入”，该解释并未获得项目所有者确认，现已撤回。没有以此执行通过 `make check-full`、勾选任务或创建完成提交。
- 待确认选项：
  1. M0-09 的 `check-full` 暂按日常门禁、运行包、六系统矩阵、FFI/JA3 验收，明确 ES 未运行；从 M0-10 起 ES/Filebeat 必须纳入完整门禁。
  2. M0-09 完成前先建立并运行 M0-10 所需的 ES/Filebeat 公共验证基础设施；请明确这部分提前纳入 M0-09 提交是否可以，M0-10 再单独完成其验证记录和决策。
- 临时做法：停止实施，保留未提交草稿；检查入口隔离在 `scripts/check-full.sh`，缺少 ES 验证入口时明确退出 1，不输出完整通过。尚未更新任务完成进度、勾选总体规格或创建任务提交。没有创建或连接云服务器。
- 停止时验证状态：
  - OpenResty、OpenSSL、PCRE2、zlib 源码的 SHA256 和发布签名通过；libinjection 固定 archive SHA256 与已确认值一致，GitHub tag 对应固定提交且其签名验证状态为 valid。82 个固定 RPM 的签名检查通过。
  - Lua 工具及递归依赖已固定版本和 SHA256，从空安装目录安装成功。`scripts/check-edge.sh`：语法通过、luacheck 0 warnings / 0 errors、busted 6 successes。
  - `go test -tags=integration -run '^$' ./internal/integration/edge` 编译通过；该包 `golangci-lint run --config .golangci.yml --build-tags=integration ./internal/integration/edge/...` 为 0 issues。真实运行包、FFI/JA3 和六系统测试尚未通过，不记为完成。
  - `python3 edge/build/runtime.py` 构建失败：补齐固定 Perl Time::Piece、diffutils 后，zlib 的递归 make 报 `write jobserver: Bad file descriptor`。这是待修复的构建实现问题，无版本或签名变更，不作为需要所有者决定的问题。
  - 首次 `make check`：Go build/vet/lint/单测/集成测试、迁移一致性、Buf、生成一致性、前端 lint/类型检查/329 项单测通过；Playwright 为 6 passed / 22 failed，22 项均在 Chromium 启动阶段遇到 macOS 沙箱 `bootstrap_check_in ... Permission denied`。后续需在允许浏览器启动的执行环境复跑；不改测试断言或放宽门禁。
- 影响范围：M0-09 完成条件、M0-10 验证基础设施首次建立时间及提交归属。
- 停点依据：本轮项目所有者明确要求“新的规格歧义记录到 UNKNOWN.md 并停下询问”，以及根 AGENTS.md 的逐项执行和不得自行偏离规格要求。
- 状态：已确认（2026-10-04，项目所有者）：方案 1。
- 确认结论：M0-09 的完整门禁为日常门禁、运行包构建、六系统矩阵与 FFI/JA3 实测；ES/Filebeat 输出“未运行（M0-10 接入）”，不计为通过；最终只写“M0-09 范围全部通过”。从 M0-10 起强制运行 ES/Filebeat 验证，入口缺失则退出 1。构建 jobserver 错误自行修复并记录，Playwright 在允许浏览器启动的环境重跑完整门禁，不修改断言或跳过。宿主机 Python 最低版本纳入 M0-12 清单。

## U-007 ES 接受 main 动作，但 Filebeat 还要求读取许可证

- 发现于：2026-10-04、M0-10；M0-09 已完成并提交 `aa9e384`。
- 问题（确认前）：第 10.10 节原先只批准“ES 不接受 `cluster:monitor/main` 写法时”改用 `monitor`。固定 ES / Filebeat 9.5.4 的实际情况是：ES 接受该动作、Key 创建返回 200，但 Filebeat 的连接回调还调用许可证读取，返回 403，缺少 `cluster:monitor/xpack/license/get`。原条件没有覆盖“动作写法已被接受、但仍不足以连接”的情况；因此当时停止，未擅自扩大为 `monitor` 或自行加第二个动作。
- 实测证据（原生 linux/arm64、官方固定镜像、完整 TLS 验证）：
  1. 精确三个数据流的 `create_doc`、`cluster: []`：真实 `filebeat test output` 退出 1，403，拒绝动作 `cluster:monitor/main`。
  2. 同样索引权限、`cluster: ["cluster:monitor/main"]`：创建 Key 成功，并通过管理员读回核验实际权限；`filebeat test output` 仍退出 1，403，拒绝动作 `cluster:monitor/xpack/license/get`。ES 的错误提示该动作由 `monitor/manage/all` 授予。
  3. 未创建 `monitor` Key，未增加许可证动作或任何其他索引权限；未测试扩大权限后能否成功，不能把它记成已通过。
- 证据位置：[第一次失败](validation/M0-10-create-doc-only.txt)、[main 动作后的失败](validation/M0-10-monitor-main.txt)、[状态与权限记录](validation/M0-10-permission-probe.json)、[决策 0006](decisions/0006-es-filebeat.md)。全部凭据已脱敏。
- 原待确认方案：
  1. 将已批准的退路补充为：ES 接受 main 动作但 Filebeat 仍因许可证读取被拒绝时，也允许改用集群 `monitor`；索引权限继续严格限定三个流的 `create_doc`。随后必须实际验证写入及全部负向用例，失败仍停止。
  2. 只追加第二个精确集群动作 `cluster:monitor/xpack/license/get`，不授予完整 `monitor`；需确认此额外动作，随后实测。未验证它是否已足够。
- 确认前临时做法：权限选择集中在 `scripts/es-probe.py` 的 `verify/new_key/beat`，该分支明确失败退出，有“不擅自从已接受的动作扩大到 monitor”回归测试；M0-10 草稿和失败证据保留未提交。所有本次容器、节点 Key、临时数据卷和证书卷均已清理；没有更改开发主库、真实节点或云服务器。
- 确认前验证状态：TLS 正反例通过，预建三个目标数据流及用于越权测试的 `cdn-ban` 成功；真实写入及负向权限测试尚未通过。Shell/Python 语法、Compose 配置、8 项脚本单测和相关 Go 回归通过，相关 Go lint 为 0 issues。未运行 M0-10 的完整 `make check-full`，未勾选 M0-10，未开始 M0-11A/M0-12。
- 停点依据：项目所有者要求“新的规格歧义记录到 UNKNOWN.md 并停下询问”，及根 AGENTS.md 关于授权判定歧义、偏离总体规格必须先确认的规定。
- 状态：已确认（2026-10-03 项目所有者）：方案 1。
- 确认结论：总体规格第 10.10 节已更新（`421803d`）。ES 接受 `cluster:monitor/main`，但 Filebeat 仍因缺少 `cluster:monitor/*` 集群只读动作被拒时，允许将集群权限改为 `["monitor"]`，不逐个追加动作；拒绝动作不是该前缀、无法确认拒绝动作或改用 `monitor` 后仍失败时，必须明确失败退出并记录询问。ES 不接受 main 动作写法时原已授权的退路保持。
- 索引权限边界：始终只给 `cdn-access`、`cdn-stream-access`、`cdn-waf` 三个精确数据流的 `create_doc`；禁止增加读取、`write`、`index`、管理或 `auto_configure`。数据流、模板和 ILM 仍由主控预建。
- 确认后验收要求：保留并改写权限选择回归测试，覆盖允许的只读动作退路及其他动作失败。实际运行 `filebeat test output`、三个流真实写入并由管理员读回核对；节点 Key 的 search/get、写入 `cdn-ban`、创建索引或模板、修改 ILM、删除数据流、使用 index/write 操作覆盖文档均须被拒。决策 0006 保留两次 403、权限原因及边界；完整 `make check` 和 `make check-full` 日志保存到 `docs/validation/` 后才可完成 M0-10。此确认不代表上述实测已通过。

## U-008 激活码只存哈希时的领取、重领与响应丢失

- 发现于：2026-10-13、M1 规划（M1-01、M1-03、M1-05）。
- 问题：总体规格第 14.3 节规定激活码一次性、24 位、授权中心只存哈希；第 14.4 节允许审核后的所属客户领取，并规定已绑定、暂停或吊销时不能重新领取，但没有定义码在审核还是领取时生成、有效期、重复领取和响应丢失的处理。旧第 30 号参考资料将原码加密暂存在订单中，与新规格“只存哈希”冲突，不能照搬。通用幂等结果表若保存含明文激活码的响应，也会破坏该限制。
- 建议确认：审核只签发授权；首次领取时生成一次性码，只保存哈希；未绑定且状态允许时可明确执行“重新领取”，原子作废旧码并生成新码。普通订单查询和重复审核都不返回码；领取响应不缓存、不写幂等结果或日志；响应丢失后使用明确的重领动作恢复。建议码自领取起 24 小时有效，需所有者确认该时长及旧码即时失效的语义。
- 另需确认激活已提交但响应丢失的恢复：建议仅对激活码哈希、deployment、机器码、实例凭据及来源完全匹配的原请求允许精确重试，返回原绑定结果，不再次起算或增加绑定代次；任一不符拒绝。领取响应丢失与激活响应丢失是两种不同场景，不能统一重发新激活码绕过已绑定限制。
- 临时做法：只写计划与本条记录，没有新增 schema、加密码存储、幂等缓存例外或业务代码。确认后将规则集中到 `internal/biz/activation_claim.go`，时效作为授权中心配置项，哈希/失效处理在同一事务。
- 影响范围：激活码模型、订单审核与领取、激活、下载令牌、前端丢失响应提示。
- 状态：已确认（2026-10-13，项目所有者）：采用本条建议方案；结论已同步总体规格第 14 节。以上问题和临时做法保留为确认前历史，后续按确认结论实现。

## U-009 绑定变更、有效绑定与宽限期校验状态

- 发现于：2026-10-13、M1 规划（M1-01、M1-03、M1-04、M1-06）。
- 问题：R-LIC-07 的“同样的次数限制”未明确 IP 更换与清空机器码是各自每 30 天 3 次还是共享；未说明更换 IP 是客户指定目标 IP，还是清空后由下次连接认领。销售方解绑后，deployment、实例凭据及绑定代次如何处理，使用什么凭据重新激活，也未规定。R-LIC-08 的“有效授权/有效绑定”未明确旧授权暂停、吊销或过宽限后，是否仍阻止同 deployment 激活新授权。R-LIC-04 允许商业到期后的宽限期运行，但第 14.3 节列出的 `EXPIRED` 没有明确何时返回及宽限中是否继续签发凭据。
- 请确认以下状态机建议（每项均尚未实施）：
  1. IP 更换、清空机器码分别按滚动 30 天各 3 次计数，失败不计次；销售方解绑不消耗客户自助额度。
  2. 更换 IP 由客户填目标公网 IP；授权中心只接受来自该 IP 且原实例签名有效的后续校验，不能仅凭客户端上报 IP 生效。清空机器码后仍要求原实例凭据和已授权来源，首次成功校验记录新机器码。两类变更锁绑定并推进代次，定义原实例如何安全取得新代次，不能简单清空所有认证条件。
  3. 销售方解绑吊销旧实例凭据、失效旧代次，客户通过新一次性重绑激活码重新激活；原授权起止时间不重算。该专用重绑码与普通“未绑定授权领取码”的权限区分需要明确。
  4. 对同 deployment 的旧绑定，建议不自动替换；需先显式解除旧绑定再激活新授权。此建议比只限制“有效授权”更严格，需所有者明确批准或指定自动释放的状态范围，不能默认为已获授权。
  5. 宽限期内校验继续返回签名凭据，保留原商业到期时间供主控判定 `FULL_WARNING`；宽限结束才返回 `EXPIRED`。暂停/吊销及 IP/机器码不匹配优先拒绝，不以宽限放行。
- 临时做法：只记录状态机问题，没有建立唯一索引的最终有效条件，没有释放/解绑或自动替换授权。确认后规则集中于 `internal/biz/{activation,check,self_service,license_admin}.go`，计数参数可配置；用可注入时钟和真实 PostgreSQL 并发测试验证。
- 影响范围：授权绑定约束、续租、搬迁、销售方解绑、客户自助、未来 M2 运行模式。
- 状态：已确认（2026-10-13，项目所有者）：采用本条建议方案；结论已同步总体规格第 14 节。以上问题和临时做法保留为确认前历史，后续按确认结论实现。

## U-010 受控下载的令牌生命周期与有效授权范围

- 发现于：2026-10-13、M1 规划（M1-01、M1-07）。
- 问题：第 14.5 节允许“有效授权的绑定 IP”或“有效的激活码下载令牌”下载程序包，但未定义令牌签发所需凭据、时效、文件/版本范围、是否一次性，以及激活码重领/消费后的令牌状态；也未说明已商业到期但仍在宽限中的授权是否有下载资格。普通 Cookie/JWT 不能被自行解释为第三种下载授权。
- 建议确认：通过 HTTPS POST 提交有效、未消费激活码换取短期随机下载令牌；仅存令牌哈希，建议 15 分钟有效，限定请求时的发行版本及其文件，允许同一有效期内重试/Range；用 Authorization 头传递，不放网址。激活码重领或消费、授权暂停/吊销后令牌立即失效。来源 IP 下载建议允许正常及商业宽限中的已绑定授权，宽限结束/暂停/吊销拒绝。若用户希望安装激活后已有下载令牌仍可用，需要明确例外。
- 临时做法：没有建立令牌模型或新增公开下载处理器。确认后集中到 `internal/biz/download.go`，TTL 配置化；签发、使用时重新核对状态，令牌只给最小文件范围。
- 影响范围：发行下载、安装命令、Range/重试、激活码轮换、下载审计和负向测试。
- 状态：已确认（2026-10-13，项目所有者）：采用本条建议方案；结论已同步总体规格第 14 节。以上问题和临时做法保留为确认前历史，后续按确认结论实现。

## U-011 授权中心订单超时与校验事件保留期限

- 发现于：2026-10-13、M1 规划（M1-05）。
- 问题：第 4.2 节要求 `cdn-license task` 运行订单超时和校验事件清理，但第 14 节没有给订单超时时长、适用状态、转换后的终态以及校验事件保留期。R-FIN-03 已规定 `AWAITING_TRANSFER` 才能取消、已有终态不可回退，不能自行添加自动作废待审核付款订单的规则；清理期限也属于数据删除决策。
- 建议确认：仅 `AWAITING_TRANSFER` 订单创建后 24 小时自动转 `CANCELLED`，原因记录为超时；`PENDING_REVIEW` 不自动取消。校验事件保留 90 天后分批清理；变更审计日志与订单不在此清理任务中删除。上述 24 小时和 90 天是建议，尚未获准。
- 临时做法：没有增加默认时长或运行删除任务。确认后把时长设为明确配置，将订单状态转换与审核/提交哈希共用事务锁；周期任务去重，清理按确定的截止条件分批执行。
- 影响范围：订单状态、后台任务、清理配置、审计和边界/竞态测试。
- 状态：已确认（2026-10-13，项目所有者）：采用本条建议方案；结论已同步总体规格第 14 节。以上问题和临时做法保留为确认前历史，后续按确认结论实现。

## U-012 授权客户与商店账号的归属关系

- 发现于：2026-10-13、M1 规划（M1-01、M1-04、M1-05）。
- 问题：第 14 节分别列出授权客户、商店账号和销售方建客户功能，但没有说明一客户能否有多个商店账号、注册如何关联销售方已建客户、已有授权如何认领。旧资料第 30 号采用旧 system user 与客户一对一，可作参考，不能据此按同邮箱自动接管已有授权。
- 建议确认：一个客户最多关联一个商店账号，账号最多属于一个客户；注册事务创建新账号和新客户，不自动按邮箱认领手工客户。手工客户的关联只能由销售方对已验证邮箱的账号显式执行，不能由客户端传 customerId。若账号已关联注册产生的空客户，建议只允许在原客户无授权、订单和其他业务记录时转关联，否则拒绝并单独制定合并流程；M1 不实现客户合并。
- 临时做法：尚未写关系唯一约束或账号绑定业务，没有改既有身份体系。计划采用授权中心独立 `lic_` bigint 模型及专用 claims；关系确认后由注册/关联 biz 和数据库唯一约束共同保证。
- 影响范围：数据模型、注册、销售方客户管理、授权/订单/下载的 A/B 归属隔离。
- 状态：已确认（2026-10-13，项目所有者）：采用本条建议方案；结论已同步总体规格第 14 节。以上问题和临时做法保留为确认前历史，后续按确认结论实现。

## U-013 商店直接付款与续费的权益边界

- 发现于：2026-10-13、M1 规划（M1-01、M1-05）。
- 问题：第 14.4 节引用 R-FIN-02、R-FIN-03，而 R-FIN-03 含“确认后写一笔正向余额流水”；商店流程只描述直接选择授权套餐付款并签发授权，未列客户余额或从余额购买流程。R-LIC-09 的续费公式只覆盖已有到期时间，未首次激活授权没有 expires_at；续费可选套餐是否必须与原节点额度/功能相同，以及应付价格如何选取也没有明确。旧第 30 号资料的未激活累计时长、同档位续费可作建议，但不得悄悄变成新授权判定。
- 建议确认：商店是直接支付购买/续费授权，审核不增加客户余额、不生成主控的余额流水，收款钱包只保存收款地址。未激活授权允许续费，审核时累计尚未起算的天数；已激活授权按 `max(原到期时间, 审核时间)` 延期。续费仅允许匹配原节点额度与功能的在售套餐，按下单时服务端当前售价快照，续费不自动改额度、功能、宽限或离线租约；没有匹配商品时拒绝自助续费，由销售方管理动作处理。暂停/吊销按 R-LIC-09 原规则执行。
- 临时做法：未创建客户余额、流水或续费规则，没有默认选择收费档位。确认后集中到 `internal/biz/{order,order_review}.go`，快照与签发同事务并测试金额/权益不可篡改。
- 影响范围：金额模型、订单类型和快照、审核、续费、前端商品选择与验收。
- 状态：已确认（2026-10-13，项目所有者）：采用本条建议方案；结论已同步总体规格第 14 节。以上问题和临时做法保留为确认前历史，后续按确认结论实现。
