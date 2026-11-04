# M4-06 L2 控制面定向验证

整理日期：2026-11-04。本报告记录 2026-11-03 起已实际完成的控制面验证。**本报告所列定向检查通过；共享配置契约触发的完整 `make check` 仍由主任务执行，尚不在这里记录为通过，也不据此勾选 M4-06。**

模块契约见 [L2 控制面](../specs/l2-control-plane.md) 和 [L2 共享契约](../specs/l2-contract.md)，原始命令及完整日志索引见 [检查清单](M4-06-control-plane-checks.txt)。页面证据由 [管理页验证](M4-06-ui.md) 单独记录；本文不重复登记主任务的生成、构建、浏览器、Agent/OpenResty 或完整门禁结果。

## 范围与选择依据

依据总体规格 §6.7、§8.2、§9.4、§10.11、§17.1，R-L2-01～03、R-LIC-05、R-AUTH-06，已确认 U-037/U-065 及 [M4 执行计划](../plans/M4.md)。本项涉及 L2 配置/成员/条件 CRUD，区域 `is_overseas`、节点 `labels`，线路 L2 引用、节点/IP/生命周期保护，以及真实配置快照、schema/能力协商和配置发布重试。

定向范围包括新用例及直接既有调用方：M3-01 库存与 bigint/field mask，M3-03 配置构建/发布/回退与能力，M3-07 生命周期，M3-09 继承配置，M4-03 线路/成员和 M4-05 监控/库存交互；同时覆盖管理服务、实际 HTTP 路由、手写装配及默认权限。完整 biz 包单独统计覆盖率，未用 `TestM406` 筛选后的覆盖率代替整包覆盖率。

本项跨主控、Agent、渲染与 Lua 改变共享配置契约语义，已触发 §6.7 的完整回归要求。这里的定向结果不能替代主任务正在执行的完整 `make check`，也不替代真实 OpenResty 行为、系统矩阵、真实 DNS 服务商验收或暂缓的 M3-10 双真实 VM。

## 实际结果

全部日志位于主项目目录 `/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/`。下表耗时为日志中的包测试耗时，不包含首次编译和调度等待时间。

| 检查 | 实际结果 | 完整日志 |
| --- | --- | --- |
| 整包 biz，竞态与覆盖率 | 退出 0；2.910 秒；**86.6% of statements**，覆盖整个 biz 包及全部既有用例 | `backend-biz-cover.log` |
| data 新用例和直接既有链路竞态 | 退出 0；81.988 秒；实际筛选 M406/M301/M303/M307/M309/M403/M405 | `backend-data-direct-race.log` |
| 未来网站引用及实际 schema 2 发布补充竞态 | 两项均通过；包耗时 4.385 秒 | `backend-data-final-additions.log` |
| 六组 PostgreSQL 首次验证 | 全部通过；包耗时 5.701 秒 | `backend-pg.log` |
| 六库首次只读原数据复验 | 全部通过；1.867 秒 | `backend-pg-reuse.log` |
| 同卷停启后六库只读复验 | 主任务执行；六库全部通过；1.795 秒；逐表 count/SHA256 与原收据一致 | `pg-retained-after-restart.log` |
| service / cmd/server / constants | 分别通过，13.235 / 1.747 / 0.424 秒；同次 server 首轮失败保留在原日志中 | `backend-services-http.log` |
| 原 HTTP 失败用例复跑 | 通过；2.441 秒；原认证、nonce、只读断言继续执行 | `backend-http-monitor-fix.log` |
| 整个 server 包复跑 | 退出 0；2.992 秒 | `backend-http-final.log` |
| 六个改动包静态检查 | `go vet` 退出 0；最终 golangci 退出 0、`0 issues.` | `backend-vet.log`、`backend-lint-final.log` |

`TestM406TypedPublicationUsesActualSchemaAndCapability` 实际验证了三步：旧 Agent 无 schema 2/L2 能力时，重试预检和构建均拒绝，拒绝的重试不增加配置变更 outbox；声明 schema 2 与 `l2-routing-v1` 后，同一实际资源可构建并下载 schema 2；只声明 schema 2 的有效 Agent 不再被重试入口硬编码的 schema 1 预检误拒。构建仍独立复核实际快照 schema/能力，无 L2 的旧用例继续保留 schema 1。

控制面快照用例验证真实空网站/证书集合、显式区域/标签上下文、L2 主 IP、被探测 L2 当前区域端口、真实启用 L1 主/附加 IP 来源，以及匹配条件池在成员不可用时不会落入无条件池。`Available` 为控制面资格；本报告没有把它当作真实十秒 TCP 探测、三失败/三恢复或 HTTP 层级头的运行时证据。

## 规则到自动化用例

| 规则/约束 | 实际自动化入口 | 本报告中的证据范围 |
| --- | --- | --- |
| U-065 明确模式/负载方式、封闭条件、默认/范围/冲突权重 | `TestM406U065L2ValidationAndWeights` | 完整 biz 包竞态；共享 DSL 的更多固定向量由共享契约报告负责 |
| U-065 显式标签去空白、去重、区分大小写 | `TestM406U065LabelsExplicitCaseSensitive` | 完整 biz 包竞态 |
| 内置条件只读、条件/区域/线路真实引用、L2 节点类型、跨区、revision | `TestM406U065CRUDReferencesAndRevisions`；PG `TestM406PostgresDomains/crud` | SQLite 与真实 PG 均运行相同业务断言 |
| U-065 条件池先于资格过滤；R-L2-01 探测端口来源 | `TestM406U065SnapshotInventoryAndConditionalPool`；PG `TestM406PostgresDomains/snapshot` | 保留不可用条件成员、无跨池回落；端口取被探测节点区域；不替代本地探测状态机 |
| R-L2-03 只使用 L2 主 IP；下发真实 L1 来源 | 同上 | 附加 IP 不被用作 L2 回源候选；启用 L1 显式主/附加 IP 来源与节点 ID 关联 |
| U-037 无实际 L2 保持 schema 1，生产网站/证书为空 | `TestM406EmptyInventoryKeepsSchemaV1` 及快照用例 | 实际元数据配置，没有生产演示网站 |
| 成员/revision/outbox 事务一致性 | `TestM406AtomicMemberOutbox`；PG `TestM406PostgresDomains/atomic` | 注入 outbox 失败后成员、revision、事件均回滚；后续一次正常保存通过 |
| 实际 schema 2 与能力协商、重试/构建/下载 | `TestM406TypedPublicationUsesActualSchemaAndCapability` | 旧 Agent 拒绝、仅 schema 2 消费者接受，保留构建时再次校验 |
| 未来网站形状未接入时拒绝猜测引用 | `TestM406FutureSiteReferencesFailClosed` | 未知非空 `cdn_site*` 表阻止配置删除 |
| PG 同 revision 并发、唯一键和权重范围 | `TestM406PostgresConcurrentRevision` | 两个保存恰好一个成功；真实 PG 拒绝重复无条件成员、权重 0/101 |
| 条件/线路/节点改型/生命周期删除并发引用 | `TestM406PostgresConcurrentReferences/{condition,line,type,delete}` | 引用建立与破坏引用的操作恰好一个成功，最终成员不悬空 |
| `0021 → 0022` 升级和默认值 | `TestM406PostgresUpgrade0021` | 保留既有 bigint 区域/节点；新增海外标记为 false、标签为空；内置项幂等播种 |
| R-LIC-05 直接服务写入守卫 | 既有 `TestM206DirectServiceWrites_R_LIC_05` 中两个 L2 服务 | service 整包测试，不能靠直接调用绕过 HTTP 只读守卫 |
| R-AUTH-06 实际路由与权限登记 | `TestRoutePolicy_R_AUTH_06_ActualAdminRoutes` 及旧监控通信测试 | server 整包复跑；实际注册集合与显式策略一致 |
| 最终通过库及同卷停启复用 | `TestM406RetainedPostgresReuse` | 两次只读逐表 count/SHA256 比较，没有迁移、播种或业务重放 |

R-L2-02 当次 `X-Cache-Status`/`Via`、L2 真实 TCP 来源拒绝，以及十秒/三次健康行为属于真实运行时验证，交由主任务的 Agent/OpenResty 证据汇总。

## 发现与修复记录

**迁移默认值。** 首次候选生成中，Ent 的应用层 `labels` 默认值只作用于 Go 创建流程，DDL 为 `ADD COLUMN labels jsonb NOT NULL`，没有数据库默认值；已有节点库升级将失败。修复仅落在 Ent 源：`.Default([]string{}).Annotations(entsql.Default("[]"))`，由主任务重新生成 Ent 与 `0022_l2.sql`。最终 DDL 为 `labels jsonb NOT NULL DEFAULT '[]'`，区域海外标记为 `boolean NOT NULL DEFAULT false`。没有手改生成文件/SQL，没有对历史 M4-05 库试迁移；六组新库和专门 `0021` 既有数据升级用例已通过。

**旧 HTTP 总数。** `backend-services-http.log` 首轮 server 唯一失败为 `TestM405MonitorCommunicationIdentityNonceAndReadOnlyObservation`，固定预期 19、实际 17。主任务核对后确认，旧固定总数包含尚未提交的 M3-10 两条 Agent 安装路由；M4-06 独立候选不能为满足总数带入这些产品改动。修复为 `len(AgentRoutes()) + 7`，并对七条监控 method/path 增加固定 `ElementsMatch`：Installer、register、heartbeat、targets、results、installation、artifacts。原 Agent 路由独立断言、监控认证/nonce/只读断言全部保留。失败用例与整个 server 包分别复跑通过，原失败日志保留。

**静态检查启动参数。** 首次局部 golangci 命令遗漏项目既定 integration 标签，使旧的集成测试 helper 被报告为 unused；默认用户缓存目录也不在可写范围。最终使用 `integration,m406_review` 标签与本项可写缓存重新执行，退出 0、0 issues。没有增加忽略项、删除旧 helper 或放宽检查规则。

## 最终 PostgreSQL 数据与只读复用

依赖文件为主项目目录下 `frontend/admin/vue-vben/.cache/review/M4-06-final/dependencies.json`，读取时不输出 DSN。该组的基础连接库标识是 `cdn_go_m406_tests`；业务验证只使用下面精确六库，UI/授权库由主任务独立管理。

| 数据库 | 已通过内容 | 原通过收据 |
| --- | --- | --- |
| `cdn_go_m406_crud` | 配置/条件/成员、引用、revision、节点类型和跨区 | `pg-crud.json` |
| `cdn_go_m406_snapshot` | 真实上下文/主 IP/来源、条件池、改区探测端口、bigint 传输 | `pg-snapshot.json` |
| `cdn_go_m406_atomic` | 成员/revision/配置 outbox 原子回滚与正常保存 | `pg-atomic.json` |
| `cdn_go_m406_concurrent` | 同 revision 双保存、成员唯一键、权重约束 | `pg-concurrent.json` |
| `cdn_go_m406_references` | 条件/线路/改型/删除四类并发引用 | `pg-references.json` |
| `cdn_go_m406_upgrade` | `0021 → 0022` 保留旧区域/节点及数据库默认值 | `pg-upgrade.json` |

收据均位于上述依赖文件同目录，每份包含最终 **104 张表**的 count 与规范行集合 SHA256。首次通过后以排他创建写入，不覆盖原通过收据。收据文件自身摘要记录在 [检查清单](M4-06-control-plane-checks.txt)。

首次只读复验与主任务同卷停启后的复验都读取原六库、比较原收据；不重新建库、不迁移、不播种、不重建夹具、不重放成功业务。复用命令见检查清单。容器/卷归属、停启过程和最终停止状态由主任务总报告登记，本文没有新增基础设施操作。

## 本次文档整理边界

本次只读取现有源码、日志和收据，新增本报告及对应检查清单；没有修改源码、生成资产、数据库、收据或历史数据，也没有执行 Git 命令。已检查文档内容、引用链接及收据元数据；最终文档 diff 检查和完整门禁、完成状态由主任务统一汇总。M3-10 真 VM 及原未提交候选、M4-05 停机通过数据保持既有边界。
