# M4-05 控制面保留数据与复用

本记录只描述 M4-05 核心专项数据。批次的 UI/license、Elasticsearch、独立秘密轮换库和最终容器/卷启停归属由 [总记录](M4-05.md)、[UI](M4-05-ui.md)、[进程联合](M4-05-monitor-process.md)和 [秘密库存](M4-05-monitor-secrets.md)记录。M3/M4-01～04 所有历史通过组没有迁移、重置或重播种。

本轮资源归属 `runId=9871c3bc670556cc2d6aefb3`。依赖私有文件为 `frontend/admin/vue-vben/.cache/review/M4-05-final/dependencies.json`，限定回环 PostgreSQL、基库 `cdn_go_m405_tests`；包含认证内容，不打印、不提交。UI 使用同目录的 `ui-dependencies.json`，只用于 `cdn_go_m405_ui`，不能混用到后端子库。端口映射由批次 runtime 在同一归属资源重启时刷新，测试每次从文件读取，不固化旧映射。

## 核心十一库

| 数据库 | 内容与最终持久断言 | 创建/业务证据 |
| --- | --- | --- |
| `cdn_go_m405_rounds` | 截止前有效结果、精确重复/冲突、LATE/INVALIDATED 明细、每组不足冻结、配置重序列 | `pg-core-final.log` / domains rounds |
| `cdn_go_m405_dns` | 主备真实完整对象与回读、总开关在途拒绝、desired/applied/pending 分离、连续恢复期望 | `pg-core-final.log` / domains dns |
| `cdn_go_m405_bandwidth` | 真实 wire TX 样本、新采样计数、<= 限恢复、独立阈值清除及 BANDWIDTH 撤销 | `pg-core-final.log` / domains bandwidth |
| `cdn_go_m405_concurrent` | 12 个并发结果提交最终唯一 3 行，轮次结算一次、计数为 1 | `pg-core-final.log` / concurrent |
| `cdn_go_m405_upgrade` | 20→21、重复应用、错误 0022 整体回滚、`9007199254740993` 旧区域保留 | `pg-core-final.log` / upgrade |
| `cdn_go_m405_identity` | 稳定 installation/registration 身份、消耗 token 精确回执、密文不回显和凭据保留 | `pg-identity-guard-final.log` / identity |
| `cdn_go_m405_guard` | READ_ONLY 仍入站观察，七个库存/凭据/配置/路由/任意任务越权字段负例，零 DNS 效果 | `pg-identity-guard-final.log` / guard |
| `cdn_go_m405_recovery` | 未知 DELETE→最后策略撤销→精确回读→当前补偿恢复；原生仅一次删除/一次恢复创建，当前 generation 3；旧回读/旧终态任务幂等 | `pg-recovery-final.log` / restore 子例通过，随后失败夹具定点清理 |
| `cdn_go_m405_recovery_nomembership` | 同一旧 DELETE 事实，撤销后移除全部成员，以 NO_DNS_MEMBERSHIP 完成；DNS generation 保持 2，重复旧回读不回退、不再排任务 | `pg-recovery-nomembership-final.log` 单例通过 |
| `cdn_go_m405_precision` | 纳秒重复/冲突/同微秒内新样本、重建仓储、完整 GET、七种损坏收据503及精确恢复、整秒旧身份兼容；最终为合法1ns收据、exceeded=2且未暂停 | `precision-postgres-final.log` 首次通过；负例恢复摘要 `precision-negative-restoration.json` |
| `cdn_go_m405_reopen` | gate 转换时间与清除、重开后新证据、当前点/版本守卫、HEALTHY 后新 OPEN 可准入、更新不足冻结 claim/写前、后续恢复完整回读；最终 desired/applied/pending 均 false、generation/readback=3、原生创建/删除=2/1 | `reopen-postgres-final.log` 首次通过，1.53 秒 Test / 4.276 秒包 |

每个新库仅在专用创建型用例中 `CREATE DATABASE`，遇已存在直接失败，不 reset/drop 通过组。应用 0021 后先重复 Apply 和 Check，再运行本组业务；失败升级仅在 upgrade 所属库制造错误 0022 并断言事务回滚，不修改实际迁移清单或历史 SQL。后端子库没有 ES writer，持久结果各自的 MONITOR_PROJECT 只是可靠意图，不把多个库中相同行 ID 投进 UI 的真实 ES 流。

## 失败夹具的精确清理

恢复回归最初把两个 fixture 顺序放在同一新 recovery 库。restore 已通过；第二 fixture 在新根域名创建处被全局唯一约束 `DNS_DOMAIN_DUPLICATE` 拒绝，只留下新建假账号 ID 2，未创建第二组节点、目标、轮次、DNS 期望或效果。

按本轮归属持库存围栏复核：库内只有 3 节点 / 1 根域名 / 3 监控点 / 1 目标，账号 ID 2 为固定假名字/provider/revision，根域名、DNS 状态、DNS 任务和审批均无引用。只删除该失败 fixture 的未引用假账号，保留账号 1 及通过的 restore 历史。`failed-recovery-fixture-cleanup.json` 保存精确对象、前后 target/DNS/log/outbox/轮次/结果散列和相等断言；`cleanup_failed_recovery_fixture.py` 是仅此失败状态的一次性证据脚本，不是通用清理入口。

第二分支随后使用新的 `cdn_go_m405_recovery_nomembership` 单独执行。没有重放已经成功的 restore 写组，没有清空数据库或改写结果来让原失败命令变成成功。原完整失败日志保留，最终状态由各自通过子例、单独失败项复跑及九库只读断言证明。

## 只读复用入口

```sh
M405_FINAL="$PWD/frontend/admin/vue-vben/.cache/review/M4-05-final"
CDN_M405_DEPENDENCIES="$M405_FINAL/dependencies.json" \
  go -C backend test -tags=integration,m405_review -p 1 -count=1 -json \
  ./app/admin/service/internal/data -run '^TestM405RetainedPostgresReuse$'
```

当前源码的入口已扩为十一库，precision 断言检查完整收据和 1ns 身份，reopen 断言检查真实启用边界、保留的不足轮次与最终 generation 3 恢复。没有在 v3/v4 后重复运行整组读取，由根代理在最终同卷停启后统一执行。

该入口每个连接强制 `default_transaction_read_only=on`，核对 PostgreSQL 报告 `on`；只调用迁移 Check，不 Apply、不 seed、不重新执行域/DNS/轮换任务。逐库验证 21 个迁移、12 张监控表和 9 个真实唯一索引，并检查每组关键业务状态；结果行与唯一 `(round_id,point_id)` 及 MONITOR_PROJECT 数一一对应。recovery 两库验证明确撤销、来源 VERIFIED 消费收据、终态、相应 generation/native ID 和未引用失败账号已移除。

`pg-retained-nine-final.log` 为统一停启前九库通过收据，耗时 1.495 秒包；批次主智能体最终同卷重启后使用同一入口再次只读核验，与秘密库存和 UI→ES 明细核验统一执行。后者的实际日志在批次总记录登记，不能用重启前结果替代。

## UI 的一次性事实

UI 身份、许可、角色和 TEST ONLY 信任材料先由 fresh helper 创建。业务入口 `TestM405SeedBrowserMonitor` 只接受空的 DNS/节点/监控业务集合；它通过真实原生协议适配器发布 `m405-local.example.test` 并读回，然后建立 3 个本轮节点、1 个附加 IP、3 个未注册点、1 组、1 个显式策略和 1 目标。独立 `crudNodeId` 不参与真实判定或 DNS；点 1/2 供两个真实 daemon，点 3 供 UI 显式安装签发。

初次最后导出误传空列表请求失败，已有事实全部保留。`TestM405CompleteBrowserSeedExport` 严格只读地核验已存在的明确假归属、未注册点、无结果、未配置 gate、精确 DNS readback，再补齐公开 JSON 和私有测试 Agent 身份文件；它不会建表、迁移、重播种、入队或写 DNS。恢复导出前后 PG/native 散列完全相同，记录为 `ui-seed-export-before.json` / `ui-seed-export-after.json`。该时点原生计数创建 1 / 更新 0 / 删除 0 / 写尝试 1；后续真实联合操作的最终计数由总批次记录，不以播种计数覆盖它。

公开字段在 `ui-data.json`，64 位 ID 全为字符串，含 `nodeId`、`nodeIpId`、`crudNodeId`、`backupNodeId`、`areaId`、`pointIds`、`unregisteredPointId`、`groupIds`、`policyIds`、`targetIds`、`rootDomainId`、`lineGroupId`、`probeAddress`、`referencesFile` 和 `targetExpectations`。`ui/references.json` 仅为显式开发标签下 API/task 共同读取的本轮合成引用，生产无套餐引用时仍为空集合。`ui/node-agent-private.json` 是 0600 的本轮假 Agent 身份，不出现在公开 JSON、命令参数、日志或截图。

核心专项不拥有长期运行服务；PG/Redis/ES、API/task/license/native 与监控进程的最终停止由批次主智能体按 runId 统一执行并保留原卷。通过数据没有重置，未增加自动数据清理或保留初值。
