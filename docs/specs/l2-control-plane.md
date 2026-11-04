# M4-06 L2 控制面契约

本契约落实总体规格 §8.2、§9.4、§10.11、R-L2-01～03 与已确认 U-065。条件、缓存资格、加权 URL 身份和内部 HTTP 运行时的共享定义见 `backend/pkg/l2policy` 与 `backend/pkg/configbundle`；本文只约束实际管理资源、引用及配置生产。

## 资源与接口

管理端使用 `cdn:l2:view` 和 `cdn:l2:manage`，均仅属于管理门户。写路由有授权只读守卫；服务直接调用和仓储事务也执行既有授权守卫。业务 ID 与 revision 都使用 uint64，HTTP JSON 编码为十进制字符串，不通过 JavaScript number 缩窄。

| 资源 | API | 写入语义 |
| --- | --- | --- |
| L2 配置 | `/api/admin/v1/l2-configs`，`/{id}` | 名称、区域、明确的 CACHE_ONLY/GLOBAL 和 ROUND_ROBIN/URL_HASH；更新/删除带 revision |
| 配置节点 | `/api/admin/v1/l2-configs/{id}/configuration` 与 `/{id}/members` | GET 给出现有成员、L2 主 IP 候选及条件；PUT 按配置 revision 原子替换完整成员集合 |
| L2 条件 | `/api/admin/v1/l2-conditions`，`/{id}` | 名称、严格的 expressionJson；更新/删除带独立 revision |
| 区域 | 既有区域 API | 新增 `isOverseas`，默认 false，显式维护；`l2ProbePort` 仍默认 80 |
| 节点 | 既有节点 API | 新增 `labels`，默认空；去首尾空白、去重且匹配区分大小写 |
| 线路 | 既有线路 API | `l2ConfigId` 为 0 表示不引用，非 0 必须引用存在、所属区域启用的实际配置 |

列表复用既有分页/过滤/排序协议。名称搜索用 contains，ID 只能用明确 ID 条件；未知过滤/排序字段及未知 field mask 拒绝。更新合并 field mask 后再做完整业务校验，不把部分请求中省略的字段改成默认值。

L2 配置、成员、条件分别持久化到 `cdn_l2_config`、`cdn_l2_member`、`cdn_l2_condition`。配置和节点允许跨区域使用；不会根据节点名、IP 地理库、采集接口或区域名称推导海外身份。探测端口来自被探测 L2 节点当前区域，配置区域不代替节点区域。

## 条件与成员

expressionJson 使用版本 1 的封闭 DSL。内置“海外节点”为 `{"version":1,"match":{"is_overseas":true}}`；以唯一内部键 `OVERSEAS` 幂等播种，不向 API 暴露该内部键，禁止修改或删除内置项。自定义条件复用唯一 `l2policy` 解析器；空、null、重复字段、未知字段/操作和任意 Lua 均拒绝。条件中每个明确 area_id 都必须存在，并对区域删除形成真实引用。

成员只接受尚未删除、类型为 L2 的节点，不接受附加 IP。主 IP 在快照读取时从节点库存取得。conditionId=0 表示无条件；没有空表达式形式的无条件。省略 weight 默认 1，显式范围 1～100；同配置内 `(node_id, condition_id)` 唯一，同节点跨条件权重冲突整项拒绝，包括暂时不可用节点。保存按配置 revision 和共享库存事务围栏执行，失败不修改成员、不推进 revision、不留下配置 outbox。

快照保留所有配置成员和条件；先按 L1 显式元数据求匹配的有条件池，无匹配才选无条件池。其后过滤控制面资格和本地 TCP 健康；已匹配条件池全部不可用时直接回源，不跨池回落。控制面的 Available 只表示启用且生命周期可用，不冒充 L1 每十秒 TCP 探测结果。

## 引用、删除与并发

所有管理写入、节点库存编辑、生命周期及配置快照共用既有库存事务围栏。PostgreSQL 使用同一 advisory transaction lock，revision 在围栏内复核；先查后写不在事务外分拆。明确的配置删除可以清理其自有成员，参照线路分组既有约定；任何线路或实际网站引用阻止删除。配置删除不会删除条件、其他配置或节点。条件仍被成员引用时拒删，区域被配置或表达式引用时拒删。

L2 成员引用阻止节点改成其他类型及删除/替换；先明确解除引用才能执行。禁用保留成员和条件关系，快照标记不可用。生命周期开始、执行删除最终阶段都复核保护，成员保存拒绝正在执行生命周期的节点，避免异步操作与新引用交错。普通改区、名称和标签编辑仍支持；改区后按新区域重建探测端口和条件上下文。

M6 网站生产者通过 `L2ReferenceSource` 在同一事务提供实际配置引用。尚未接入时生产无网站；检测到未知的非空 `cdn_site*` 表就阻止删除，不猜测网站 JSON 字段，也不安装总返回成功的引用适配器。

## 配置快照与发布

`L2SnapshotSource` 默认安装在 `NewNodeConfigRepo`，从当前事务的真实 Area、Node、NodeIP、L2Config、L2Member 和 L2Condition 读取。无 L2 配置保持 schema 1 及原空集合的规范编码；存在实际配置则显式使用 schema 2 和 `l2-routing-v1` 能力，不让旧 Agent 忽略 L2 字段。生产 sites/certificates 在 M5/M6 接入前仍是实际空集合。

L1 快照包含完整配置、条件成员、L2 主 IP、被探测 L2 当前区域端口，以及 L1 自身海外标记/标签。L2 快照不含再转 L2 的配置，只包含已启用且生命周期可用的 L1 节点 ID 与显式主 IP/启用附加 IP；不会使用采集 IP、XFF 或请求头推断来源。禁用、删除中和生命周期未完成的 L1 不进入受信来源名单。

L2 配置/成员/条件编辑、区域海外标记和探测端口编辑、节点改区/改型/标签、附加 IP 新增/启停/删除以及节点生命周期开始/结束都在原事务中记录配置变更，触达仍启用的已初始化节点。共享 L1 授权源和候选信息按真实库存重建；移除最后一个配置同样触发发布，使节点退回对应的真实空配置。

## 规则与验证入口

| 规则 | 自动化入口 |
| --- | --- |
| U-065 严格条件、明确模式/算法、权重、标签 | `biz.TestM406U065L2ValidationAndWeights`、`biz.TestM406U065LabelsExplicitCaseSensitive` 和共享 l2policy 用例 |
| 引用/内置只读/真实区域/节点类型/跨区/revision | `data.TestM406U065CRUDReferencesAndRevisions` |
| R-L2-01 条件池与资格隔离、真实探测端口 | `data.TestM406U065SnapshotInventoryAndConditionalPool` 与 Agent/OpenResty 用例 |
| R-L2-03 主 IP、真实 L1 IP 白名单 | `data.TestM406U065SnapshotInventoryAndConditionalPool` |
| U-037 无资源维持 schema1、生产空网站 | `data.TestM406EmptyInventoryKeepsSchemaV1` 与快照用例 |
| 事务失败回滚成员/revision/outbox | `data.TestM406AtomicMemberOutbox` |
| 真实 schema2/能力、拒绝旧 Agent 与只支持 schema2 的有效 Agent | `data.TestM406TypedPublicationUsesActualSchemaAndCapability` |
| 未来网站未接入时引用保护 | `data.TestM406FutureSiteReferencesFailClosed` |
| PostgreSQL 并发引用/唯一键/范围/0021 升级及只读复用 | `l2_integration_test.go` 的 `TestM406Postgres*` 与 `TestM406RetainedPostgresReuse` |
| R-LIC-05 直接服务写守卫 | 既有 `service.TestM206DirectServiceWrites_R_LIC_05` 中 L2 两服务 |
| R-AUTH-06 真实路由覆盖 | 既有 `server.TestRoutePolicy_R_AUTH_06_ActualAdminRoutes` |

实际运行命令、范围、结果、PG/进程联调与保留数据记录由 M4-06 总验证文档登记；本契约不将未运行项写成通过。

2026-11-03 补充实测：在 `backend/` 执行 `go test -race -count=1 -cover ./app/admin/service/internal/biz`，覆盖整个 biz 包及其全部既有用例，没有按 `TestM406` 筛选。命令退出 0，实际结果为 `coverage: 86.6% of statements`（测试耗时 2.910 秒）。完整日志保存于 `dist/validation/M4-06/backend-biz-cover.log`。本次只补验证和文档，没有修改生产源码或复跑、改动已通过的 PostgreSQL 数据；共享契约触发的完整 `make check` 仍由 M4-06 总验证统一登记。
