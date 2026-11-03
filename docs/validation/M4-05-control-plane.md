# M4-05 控制面专项验证

日期：2026-11-02～03。实现基线为 `de74d127339595518f83e261f85370b86560f02c`；总体规格 U-063 整套方案 1、U-064 方案 1 已先获所有者确认。本记录覆盖核心后端，整体状态、独立候选、真实浏览器和 Linux 监控进程联合验收由 [M4-05 总记录](M4-05.md) 汇总。

模块契约见 [监控控制面](../specs/monitor-control-plane.md)。完整原始命令见 [专项检查清单](M4-05-control-plane-checks.txt)，数据与恢复路径见 [专项数据集](M4-05-control-plane-dataset.md)。全部原始日志位于 `dist/validation/M4-05/`，没有将未运行项或筛空记为通过。

## 实现与验证范围

本项新增三个源 proto/BFF、七个管理服务共 25 条路由、独立监控通信入口、12 个 Ent 模型和仅新增表/索引的迁移 0021。业务包含持久 UTC 轮次与指派版本、结果准入/去重/结算、节点真实 TX 样本共享判定、独立带宽阈值、双暂停原因、desired/applied/pending 分离、线路投影、DNS outbox/回读、通知和 ES 明细投影。安装使用独立 monitor artifact 目录和信任对象，没有依赖未提交的 NodeInstallationBootstrap 契约。

直接影响链包括 M4-02/04 固定 zone、完整原生对象、当前凭据、generation 和未知效果保护，M4-03 成员解析/发布和节点生命周期，既有 Agent 主机指标入站、M2 许可/任务/投递/轮换以及接口同步、角色、默认拒绝和门户隔离。新增观察例外仅私有 scope 下明确资源/字段；没有放宽节点库存、点凭据、策略/组配置、总开关、applied 路由或任意 outbox。新增资源和权限本身不触发总体规格 §6.7 的全仓条件；没有改变通用 HMAC、nonce、许可算法、迁移执行器或既有计费语义，因此本专项没有运行完整 `make check` / `make check-full`。

| 规则/边界 | 自动化证据 |
| --- | --- |
| R-MON-01/02：任意组名、每组最小有效结果、60 秒心跳、有效分母和比例 | `TestM405RMON02HeartbeatBoundary`、`TestM405RMON01To03EffectiveResultsQuorum`、`TestM405RMON02EveryGroupMustHaveQuorum` |
| U-063：UTC 槽、持久指派、截止、缺报、重复/冲突、迟到、配置版本及序列 | `TestM405U063UTCSlot`、`TestM405U063RoundsQuorumIdempotenceAndVersions`；真实 PG rounds/concurrent |
| R-MON-03/05：双向连续计数、不足冻结、单 IP 隔离、继承保留原因 | `TestM405RMON03CountersFreezeAndBothDirections`、`TestM405IPIsolationFallbackAndLifecycleReferences` |
| R-MON-04：真实 TX 新样本、去重/reset/迟到、节点共享阈值及撤销 | `TestM405RMON04ActualSamplesSharedThresholdAndFreeze`、`TestM405RMON04SharedBandwidthRevocationAndSamples`；真实 PG bandwidth |
| R-MON-06/U-063：未配置/关闭只观察、效果前二次守卫、等待不耗次数/失败窗口 | `TestM405RMON03To06DNSGateAndReadback`、`TestM405GateWaitHasNoAttemptOrFailureWindow`；真实 PG dns/guard |
| U-063：重开时间独立、旧证据拒绝、最新 OPEN 不遮蔽既决、后来不足冻结 | `TestM405U063GateDTOBoolDoesNotAliasEntity`、`TestM405U063GateTimestampTransitions`、`TestM405U063ReopenRequiresFreshRound`、`TestM405U063SettledEvidenceSurvivesOpenRound`；真实 PG reopen |
| applied 与普通成员保存一致，权重变更不复活已暂停 IP，同节点其他 IP 保留 | `TestM405AppliedPauseSurvivesMemberSaveAndWeightChange`，使用支持权重的 Huawei 完整对象夹具；全部直接受影响 M4-03 用例复核 |
| U-057/U-063：未知 DELETE 的最后策略撤销、只读确认、当前补偿及旧回读幂等 | `TestM405WithdrawnPolicyAfterUnknownDeleteEventuallyRestores`、`TestM405WithdrawnPolicyRetiresWithoutNewDNSGeneration`；真实 PG recovery/recovery_nomembership |
| R-LIC-05：入站观察与 ES 固定 backing 持久化的最窄例外 | `TestM405LicenseReadOnlyObservationScope`、`TestM405ProjectionPersistenceNarrowReadOnlyScope`、`TestM405MonitorServiceWriteGates`；真实 PG guard |
| 独立身份、稳定注册回执、只写秘密、签名/nonce/跨身份拒绝与只读准入 | `TestM405IdentityStableRegistrationAndWriteOnlyCredentials`、`TestM405MonitorCommunicationIdentityNonceAndReadOnlyObservation`；真实 PG identity |
| 可靠通知与实际错误展示，NONE 零 DNS 动作 | `TestM405NotificationsIndependentOfDNSActionAndReliableRetry`、`TestM405FailedConvergenceReceiptVisibleWithoutMutation`、`TestM405SettingsRejectCorruptNotificationShape` |
| R-AUTH-06：真实管理路由、许可意图、接口同步、默认拒绝及直接调用方 | `TestM405MonitorManagementRouteBoundaries`，已有 `TestRoutePolicy_*`、API 同步/角色/门户/许可用例和管理服务写守卫 |

## 已通过的核心检查

- 完整 biz 包竞态与覆盖率，`biz-freeze-final.log`：142 个 Test/子 Test 通过，覆盖率 **86.5%**。这是全包统计；首次 86.6% 的证据保留在 `biz-final.log`，冻结前增加明确 JSON 错误处理后使用最终统计。
- 直接影响 data 竞态，`data-affected-final.log`：141 个 Test/子 Test 通过，包耗时 119.475 秒。范围包括本项与 M4-02/03/04、M2 任务/许可/轮换及 M3 注册/配置/生命周期的真实直接调用方；没有执行历史 PG 创建入口。
- 线路 applied 过滤与撤销补偿审阅修复，`readback-receipt-final.log`：四个最终竞态均通过，包耗时 7.702 秒。此前全部 M4-03 真实成员/生命周期/替换/多根发布也在 `routing-recovery-recheck.log` 通过；后续只增加了监控专属回读收据，不改变无监控的旧行为。
- HTTP/服务/装配直接用例，`http-service-final.log`：223 个 Test/子 Test 通过，service/server/cmd 三包分别 40.344 / 6.087 / 3.012 秒。覆盖新服务的 12 个写入口守卫、25 条管理路由、独立机器身份和 nonce、只读观察/新注册拒绝、接口同步和既有权限边界。早期统计 226 包含三个包结果，最终用例数为 223。
- 设置持久 JSON 形状错误明确返回，`settings-json-error-final.log`：单例竞态通过，包耗时 3.164 秒；没有把坏配置静默解释为空通知。
- `core-vet-final.log`：biz/data/service/server/task/cmd 六个直接包，带 `integration,m405_review` 的 `go vet` 退出 0。
- `direct-small-packages-final.log`：constants/routepolicy/task 三个完整直接小包竞态，139 个 Test/子 Test 通过，三包分别 1.511 / 1.452 / 1.588 秒。
- `core-lint-final.log`：biz/data/service/server/task/cmd/constants 带真实 `integration,m405_review` 调用方的 golangci-lint 退出 0，`0 issues`。首次仅 QF1003 建议连续计数采用 tagged switch；保留旧日志 `core-lint-switch-review.log`，最小等价改写后 `counter-switch-final.log` 的 R-MON-03 竞态通过，再取得最终 lint 0。没有放宽规则或扩散格式。

生产源码已格式化并冻结，最终 49 个源输入散列见 `dist/validation/M4-05/backend-core-freeze.json`，最终 revision 4 收据 SHA256 为 `bdc43a8bcb87c1a2d626c0f55877aa8179d5f195476bad43b5c3504da42a7d2e`。共享 `wiring_api.go` 的工作区原字节仍包含预存 M3-10 overlay；批次主智能体从已提交 HEAD 加本项增量制作独立候选，不能把这个工作区散列当作候选去除 M3-10 后的 blob 散列。revision 1 后的等价 tagged switch 形成 revision 2；精确样本收据形成 revision 3（旧收据 `backend-core-freeze-v3.json` SHA256 为 `7be1ff432406654748cbb69e282aebc2f678c323d704df108ca88b97a2201f08`）。真实进程联合验证定位的两项准入缺陷与新任务错误分类按下节定向修复为 revision 4；此后不再修改生产源码。

## 两项审阅修复的事实边界

普通成员保存的 `resolveInputs` 原先只使用节点/IP 启用资格，遗漏 `Members` 已采用的 monitor applied 资格；原样保存可能生成故障 IP 的普通 UPSERT。现在两处使用相同 applied 读取，监控计划才通过私有上下文读取已守卫的最终 desired。回归在真实支持权重的完整对象夹具中先确认主 IP 摘除，再关闭总开关并原样/修改权重保存，原生写计数不增加，同节点附加 IP 保留。

最后策略撤销可能发生在真实 DELETE 已执行、响应丢失、applied 尚未确认之间。现在旧计划完整回读时，把实际 applied 事实、该来源 switch-log 的 VERIFIED 消费收据和必要的当前配置补偿后继在同一事务提交。后继按当前 revision/configuration/desired 去重活跃任务，继续受许可、总开关、生命周期和 DNS 围栏守卫，不等待已经不存在的探测策略。

重复旧回读既检查自身 current/readback generation，也检查来源完整计划是否已经消费；后者覆盖“移除全部成员、NO_DNS_MEMBERSHIP 完成但没有新 DNS generation”的分支。首次事实仍能排当前补偿，补偿后重复旧 callback 或旧终态任务不能回退 applied、增加日志/任务或重复 DNS。gate 关闭时补偿只等待，尝试次数为 0；真正未知效果未被清除。

## PostgreSQL 与夹具恢复

本专项保留十一个独立子库：rounds、dns、bandwidth、concurrent、upgrade、identity、guard、recovery、recovery_nomembership、precision、reopen。前三类领域、并发与升级回滚在 `pg-core-final.log` 全部通过（9.651 秒包）；身份/观察守卫在 `pg-identity-guard-final.log` 全部通过（5.971 秒包）。迁移覆盖空库、重复应用、20→21、失败 0022 回滚和大 ID 旧数据保留。

`pg-recovery-final.log` 的 restore 子用例通过（2.01 秒），随后同库第二个新 fixture 在重复根域名处失败。第一个已通过的恢复历史保持；仅第二 fixture 已提交的未引用假账号 ID 2 经库存围栏、全部引用为零核验后定点清理，`failed-recovery-fixture-cleanup.json` 证明此前 target/DNS/log/outbox 等事实散列前后一致，没有重置/重播。失败分支拆到独立新库，`pg-recovery-nomembership-final.log` 单例退出 0（3.725 秒包），没有筛空或重放 restore 成功效果。

增强只读入口 `TestM405RetainedPostgresReuse` 在连接上强制 `default_transaction_read_only=on`，不调用 migrate Apply、种子或业务写。`pg-retained-nine-final.log` 九库全过（1.495 秒包），逐库检查 21 个迁移、12 张监控表、9 个真实唯一索引、结果/投影一一对应、精确重复唯一性及各组关键计数/暂停/回读/终态。它是最终统一停启之前的读取证据；同卷重启后的总批次只读核验由主智能体统一记录，二者不混用。

UI 播种先完成真实原生 Cloudflare 适配器的首发和精确回读，最后导出时误传 `ListTargets(nil)` 被既有非空校验拒绝。修正未来 fresh 入口后，当前组只通过 `TestM405CompleteBrowserSeedExport` 读已存在事实并导出，未重播种或执行 DNS；`ui-seed-export-before.json` / `ui-seed-export-after.json` 的 PostgreSQL 与完整原生对象散列完全相同，原生计数为创建 1 / 更新 0 / 删除 0 / 写尝试 1。私有测试 Agent 身份文件只保存于忽略目录的 0600 文件，不进入公开 JSON、日志或截图。

## 纳秒采样身份精度修复

首次真实 Agent TX 帧之前，根代理发现 PG 时间列精度会影响已定的精确去重。`precision-original-readonly-proof.log` 在原 v2 结构上仅执行 SELECT，证明 `123456789ns` 经真实 pgx/timestamptz 往返为 `123456000ns`；以原 column-only previous 再送同一精确样本，会错误判为 EXCEEDED 并把计数从 1 推到 2。这是缺陷诊断证据，不是把旧行为当正确性通过。

v3 在现有 `sample_digest` 中保存版本化完整时间、原摘要和绑定 node/boot 的完整性校验；从收据重建 previous 精确时间，不截断入站时间、不改判定函数。旧 64hex 仅为明确整秒历史保留兼容；损坏/未知版本、列不一致或无法恢复的旧小数身份以 503 拒绝，管理 GET 同样返回完整时间或明确错误。生产增量只涉及新私有 `monitor_bandwidth_receipt.go`、`monitor_settings_repo.go` 接入和 `biz/monitor.go` 的错误码 503 分类，三个 proto、Ent schema、0021 和 atlas 散列保持不变。

`precision-unit-final.log` 竞态全部通过（5.932 秒包）：精确纳秒原样重报、同时间冲突、同微秒内更晚的两个新样本、仓储实例重建、迟到、完整 GET 时间、正常恢复以及整秒 legacy→新收据升级；同时复核既有带宽撤销、readonly 观察及设置错误传播。

新增独立 `cdn_go_m405_precision` 首次运行成功，`precision-postgres-final.log` 为 1.29 秒 Test / 3.670 秒包。七种坏收据逐个返回 503、计数/原因/任务不推进，每次只恢复该测试行原有的正确收据、列时间和 boot；随后继续合法样本并以合法的完整 1ns 收据结束。没有清理或重播原九库、secret 或 UI。负例及恢复摘要为 `precision-negative-restoration.json`。

`precision-vet-final.log` 对 biz/data/service/server 四个直接包退出 0；`precision-lint-final.log` 为 `0 issues`。没有因此重跑已通过的全包/HTTP 或十库读取；增强只读入口已包含 precision 的完整时间与合法收据断言，留给总批次最终同卷停启后统一执行。完整 biz 86.5% 为前述已运行全包证据，v3 新存储路径使用本节直接竞态/PG/静态证据，不冒称再次运行全包。

## 重开与已结算准入修复

真实双 Linux 联合流程已经通过四协议、身份停启和第一次 DNS 摘除，gate 关闭时也正确只恢复 desired；重新开启后却在 45 秒内没有执行恢复。严格只读 SQL 证明此间连续 15 个轮次均为两点有效的 HEALTHY，而 15 个恢复任务停在 attempts=0 / MONITOR_EVIDENCE_WAIT，没有恢复 DNS 新代。`gate-recovery-readonly-{diagnostic,tasks-final,evidence}.log` 保存去敏证据，没有重新播种、改写目标或重放已通过效果。

第一项原因是 `lastRoundId` 在新 OPEN 指派创建时即指向新轮，原准入只读取这个轮次，遮蔽已经成立的 HEALTHY 判定。v4 查询当前 target/policy/assignment 版本的最近已结算轮次；OPEN 不覆盖它，而后来已结算的不足仍冻结，不能向更旧的健康状态回退。当前点有效性、每组门槛、gate 重开的新证据、许可和写前 DNS fence 全部保留。

第二项原因是可编辑 Settings DTO 直接共享实体的 optional bool 指针，protobuf 反射 Set 会写穿旧实体，false→true 的 transition 检查因此漏记 `enabledAt`。v4 独立复制 bool 并在合并前捕获旧状态。四条确定性原代码失败记录为 `reopen-original-regression.log`：DTO 别名、启用时间转换、重开旧证据拒绝和已结算证据被 OPEN 遮蔽。

根代理同时定位真实 ES 专用账户缺少 backing index 权限；部署侧修复由总批次记录。应用侧只纠正新增类型的错误分类：MONITOR_PROJECT 使用既有 ES_PROJECTION_FAILED / ES_PROJECTION_RETRY_DEADLINE，MONITOR_CONVERGE 使用 MONITOR_CONVERGE_FAILED / MONITOR_CONVERGE_RETRY_DEADLINE，MONITOR_NOTICE 保留通知分类。`TestM405MonitorTaskFailureClassification` 覆盖新增三类及旧 ES_PROJECT、MAIL，未改变旧任务调度、重试窗口或消费者协议。

`reopen-unit-final.log` 竞态 40 个 Test/子 Test 全部通过，含 19 个顶层，包耗时 22.228 秒；覆盖上述新边界、真实恢复 DNS claim/效果前不足拒绝，以及直接的 R-MON-03/04、纳秒身份、未知效果补偿、成员 applied、gate/readonly、M2 任务生命周期和密钥轮换旧调用方。`reopen-classification-before-fix.log` 保留新增类型分类的红例；其中已有 DNS 计划的 Converge 允许领取以核验事实，测试将不足门禁精确落在 DNS claim 与真正写前，而没有阻断已定的只读恢复。

全新 `cdn_go_m405_reopen` 首次运行即通过，`reopen-postgres-final.log` 为 1.53 秒 Test / 4.276 秒包。最终启用时间存在，desired/applied/pending 全为 false，DNS generation/readback=3，受控原生创建/删除为 2/1；中间不足轮次保留。原十库、secret 和 UI 没有被重置或重播。`reopen-vet-final.log` 对 data/service/server/task 退出 0，`reopen-lint-final.log` 同范围为 0 issues。生产增量仅 monitor_settings_repo.go 与 system_task_repo.go，49 输入总数及生成输入不变；没有延长 E2E 超时或修改共享调度。

十一库 retained 入口已增加 reopen 断言，但未再次执行读取；最终同卷停启后由根代理统一核验。最终 native/Linux 与同一 FROZEN checkpoint 下仅续未通过恢复/TX/ES 的结果由总批次登记，不以本专项单元或 PG 代替真实联合证据。

## 环境、数据与未运行项

一次 HTTP 编译在测试运行前因磁盘空间耗尽失败，原日志 `http-service-direct-final.log` 保留。只清理已结束且无活跃引用的本轮 Go 临时编译目录（2.86 GiB，`failed-go-build-cleanup.json`）；共享 Go cache 的旧发布产物清理由主智能体按本轮基线时间完成，`build-cache-cleanup.json` 留证。模块缓存、源码、数据库、ES、卷、签名和加密身份没有被清理；原命令随后在 `http-service-final.log` 全部通过，没有降低断言或检查强度。

核心代理未启动真实 DNS 服务商、SSH、外部节点、邮箱或真实授权服务；通知测试只注入受控投递回调，HTTP/DNS 和 PG 为本轮隔离夹具。真实 Linux 四协议、TLS ES 写读、密钥轮换及浏览器由批次代理独立记录，见 [监控程序](M4-05-monitor.md)、[秘密库存](M4-05-monitor-secrets.md)、[进程联合](M4-05-monitor-process.md)和 [UI](M4-05-ui.md)。这里不把这些独立范围记作本专项已经运行。M3-10 真 VM 继续暂缓；M4-06 未开始。

全部原通过数据、密钥、许可身份、容器/卷按本轮归属保留，没有迁移或重置 M3/M4-01～04 历史通过组。整体服务的启停和最终完成/提交由批次主智能体负责；核心代理没有暂存、提交或修改 master、UNKNOWN、M4 计划和 progress。
