# M4-05 最终复用数据

日期：2026-11-03。本轮唯一保留组为 `frontend/admin/vue-vben/.cache/review/M4-05-final/`，runId `9871c3bc670556cc2d6aefb3`。全部最终停启/只读检查已通过，UI_SUCCESS 已原子生成，PENDING 已移除。此前通过的 M4-03/04 与 M3-10 数据保持，本项不借用它们做播种或效果验证。

## 组成与归属

该组只有专属 PostgreSQL、Redis、TLS ES 9.5.4 存储容器及其原命名卷；两个独立 Linux monitor 程序使用原容器/加密状态目录，业务阶段结束后保持停止。容器/卷均有本 task 与 runId 标签，操作工具逐项核验。正式秘密、真实 DNS 服务商、SSH/WSL/VM、宿主机 DNS/防火墙和其他组件不在本组操作范围。

| 数据库 | 用途 |
| --- | --- |
| cdn_go_m405_rounds | 持久轮次、有效结果/截止、精确重复和不足冻结 |
| cdn_go_m405_dns | 自动 DNS 摘除/恢复、双原因及独立 IP |
| cdn_go_m405_bandwidth | 主机 TX 去重、共享节点阈值和恢复 |
| cdn_go_m405_concurrent | 并发/版本/CAS |
| cdn_go_m405_upgrade | 0019/0020 到 0021 升级及约束/回滚 |
| cdn_go_m405_identity | 稳定监控身份和幂等注册 |
| cdn_go_m405_guard | 许可/任务/路由守卫及只读观察 |
| cdn_go_m405_recovery | 旧未知删除只读确认及当前配置恢复 |
| cdn_go_m405_recovery_nomembership | 无 DNS 成员终态和重复消费收据 |
| cdn_go_m405_precision | 纳秒时间身份在 PG 微秒列往返后的精确恢复 |
| cdn_go_m405_reopen | 开关 DTO 独立副本、新有效已结算轮/不足冻结 |
| cdn_go_m405_secret | 五个明显假身份的密钥轮换与 CAS |
| cdn_go_m405_ui | 原浏览器/双实际进程/受控 Agent TX/DNS 与投影历史 |
| cdn_go_m405_license | 本组 TEST ONLY 许可和激活状态 |
| cdn_go_m405_tests | 预留空基库，未作为业务通过证据 |

`ui/reuse.json` 已登记实际存在的 15 个库，登记只更新本地元数据；数据库没有因此写入。DSN、测试账号、解密材料、签名 key 和 monitor 身份仅存在本组 0600 私有文件；文档/命令/截图不包含其内容。`dependencies.json`、`ui-dependencies.json`、`secret-postgres-dsn.txt` 随原容器的回环端口刷新，不换用户、口令或卷。

## 已保留的通过事实

十一组控制面 PG 与 secret 组均只创建一次通过数据，后续用只读事务验证。浏览器六个逻辑组分段续验，明确不是一次连续 6/6；已成功写组不重放。失败的孤立 CRUD 对象和无引用第二恢复夹具仅按完整归属/修订/引用守卫清理，通过历史摘要与 DNS 效果计数保持。

双实际 Linux 进程完成 HTTP/HTTPS/TCP/PING、原身份停止/恢复及可用性首次摘除；后续关闭/重开与受控 Agent TX 已证明目标判定，但最终审计发现恢复/BANDWIDTH 为 NO_DNS_TARGET，尚不算原生效果。追加20条受控监控结果与 Agent TX 的严格原生主备效果补验已通过。受控 TX 不计为物理主机采样证明。检查点和 live-monitor-success.json 记录分段事实；原投影尾部续验不恢复生产者；缺失的实际效果用独立检查点补验，旧成功标记不能单独证明它们。

原 UI 检查点保存85条实际监控结果及其固定 backing index，85个 MONITOR_PROJECT 与4个 ES_PROJECT 当时均成功并完成全文只读；追加后105条事实、105个监控和8个遥测投影任务全成功，最终原卷全文比对通过。ES 的原生 append API 失败和持久重试历史保留；修正 upsert/noop 后由原任务完成，没有重置状态/时间、换 ID、清空流或重新播种。合法结果 ID 1/2 的真实冲突、并发、rollover 和旧索引首次写入检查不增加 PG 行；新的 write backing index 没有这些旧事实的副本。

## 源码与执行物

独立候选位于 `dist/validation/M4-05/candidate/`，从 de74d12 恢复并剥离主工作区未提交 M3-10。308 个生成输入、1,653 个生成后端输入和 116 个生成提交文件与此前通过候选字节一致。原临时候选被清理后，从原收据匹配的二进制只读恢复公开门户资产，不复制主工作区旧门户。admin/user/license 分别为 569/58/48 文件，原树摘要不变；17 个生产 UI 文件清单 SHA-256 为 0ee8f4a58de2100de50c7eac63c69d2005512ee09b6a76d473815af8fbe257f2。

最终 v5 二进制和 2,658 个 backend/monitor 输入绑定于 dist/validation/M4-05/final-binary-receipt.json。与 v4 相比唯一生产源码差异是本项 ES writer；core v4 与原 license 二进制保持。测试/生成/原生与 Linux 构建、公开资产恢复收据完整保留在同目录。

## 同卷复验与停止状态

最终步骤为：先停止调度器与两个 monitor，运行浏览器只读 capture；停止本组服务/存储，用原 CA/原 key/SAN 为 TEST ONLY 叶证书续期，启动原卷后运行浏览器 verify、十一组 PG/secret 与 ES 全文只读检查，再停止本组所有服务/容器。最终结果为 PASS，全部原5容器/服务停止，原4卷/15库保留；清单为 dist/validation/M4-05/final-stopped-inventory.json。没有重运行 prepare、迁移、播种、轮换或已经通过的效果脚本。

原探测地址 192.168.0.50 在恢复时已不属于当前接口，真实探测证据仍为原已通过阶段；最终 snapshot-only 模式只读原计数且拒绝修改，不绑定旧地址、不重跑探测。这个模式要求原四协议、注册/重启及历史 target 判定检查点完成；这些标志本身不证明实际 DNS 效果，后者已经 schema2 的独立严格补验通过。它不代表恢复了旧网络，不代替双真实 VM 或真实服务商验收。

复用原始命令见 [检查清单](M4-05-checks.txt)、[UI](M4-05-ui.md)、[控制面](M4-05-control-plane-dataset.md) 与 [ES](../specs/monitor-es.md)。优先使用只读检查；成功标记阻止效果场景重放。最终复用状态为 PASS；浏览器检查点 SHA dd39c3beadc088c0c0302bd059d4f5b74aedd7b4cdef558dd5578b69b96fa041，105条事实跨两原索引精确一致。当前只保留本轮通过组，旧失败数据库/孤立对象的清理收据和迭代日志独立保留。


严格补验最终只发布主 A192.168.0.50；暂停时选原有 BACKUP node2，恢复时选 PRIMARY node1。原生计数 C5/U0/D4/W9，每次后续主备互换均 create+1/delete+1/writeAttempts+2，两个 DNS 状态各推进一代并完整回读。原85程序结果与原身份/成员摘要不变，新增20条清楚标识为受控结果；不把整个105条语料称作105次物理探测。
