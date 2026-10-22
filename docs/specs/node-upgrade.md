# Agent 分批升级契约（M3-08）

依据总体规格 R-NODE-07、§10.4/14.5/15.4、U-035/Q6 和已确认的 U-046 方案 1。管理端只提供 Agent 升级；Edge 管理升级明确未支持，主控升级属于 M9。

## 固定计划和版本准入

管理端 `POST /api/admin/v1/node-upgrades` 接受 UUID `requestId`、目录版本及有序节点 ID；ID 在 TypeScript 中保持字符串。相同请求号和相同输入返回原计划，不重复创建任务；改变输入返回冲突。GET 列表沿用统一分页、过滤/排序白名单，详情及列表要求 `cdn:node:view`，提交要求 `cdn:node:manage`，取消沿用系统任务权限和 revision。

提交在既有节点清单/授权事务锁内校验全部目标：节点启用、无阻塞生命周期、身份有效、最近心跳未超过 60 秒、无未收敛升级。任何目标不合格即拒绝整个固定计划，不悄悄剔除。保存节点顺序、当前实际 Agent 版本、目标版本、已签最低来源版本、清单和 Agent 文件的摘要/大小。

U-046 的独立准入函数只接受无 `v` 前缀的严格 SemVer 2.0.0：`minimum <= current < target`。数字及预发行按规范比较，构建元数据不参与优先级；同版、降级、低于最低来源或不可比较均拒绝。提交、分发及执行开始时复核，来源变化不继承旧批准。此规则不修改 v1 安装/下载的一般版本标识协议，也不推导 M9 的准入规则。

## 主控持久推进

`cdn_node_upgrade_batch` 保存计划，`cdn_node_upgrade_target` 保存固定目标与阶段；0014 迁移追加两表及约束，不修改旧迁移。主任务 `NODE_UPGRADE` 和逐节点 `UPGRADE_AGENT` 复用既有 SystemTask/outbox、加密任务正文、领取租约、失败告警和取消入口，不另建队列。一次推进只持有短事务；等待通过既有 `TaskDeferred` 重新调度。

第一台是金丝雀（批号 0）。从恢复执行器实际开始、下载之前计算五分钟健康截止；健康需要目标版本心跳及重启后的本机健康确认。金丝雀首次健康后另连续观察五分钟，持续核对心跳、版本、租约和本机检查，随后依次运行后批。后批大小固定为 `min(20, max(1, ceil(原目标总数 × 20%)))`，不随剩余目标减少。

计划状态为 `PENDING / UPGRADING / OBSERVING / STOPPING / SUCCEEDED / FAILED / CANCELLED`；目标为 `PENDING / QUEUED / RUNNING / HEALTHY / ROLLBACK_PENDING / SUCCEEDED / FAILED / CANCELLED / ROLLED_BACK`。任务被领取不表示升级成功。未开始任务租约丢失、目标离线/禁用/吊销、版本变化、执行失败或健康超时都会停止后批；启动过的失败节点等待真实回退回执，未开始目标取消。其他已经健康的节点保留效果。取消亦停止未开始目标并收敛在途节点，不能把旧租约重新变成新的执行窗口。

机器接口 `POST /agent/v1/upgrades/{target_id}/status` 复用 TLS/HMAC，绑定认证节点、目标、NodeTask ID 和租约 revision。`STARTED / HEALTHY / FAILED / ROLLED_BACK / STOPPED` 回报只续自己的租约，主控回复 `WAIT / ROLLBACK / CANCEL / COMPLETE`。旧租约不得执行或提交成功；已记录失败目标的原 revision 可以提交上一版本回退回执以收敛。普通 TaskResult 的成功上报不能代替升级健康确认。主任务失败/取消后，既有 task 扫描仍可推进安全收敛，不能自动重新升级。

## Agent 原子替换和恢复

Agent 保存当前可执行文件为该目标的 `previous`，记录摘要和实际来源版本；以私有 0700 目录、0600 原子 journal 保存阶段、身份关联、执行截止和最后一次主控确认时间。保留原节点身份/密钥和配置目录。

独立 `systemd-run` 恢复服务运行保存的程序及 `--upgrade-recover`，设置失败重启；重启 `cdn-agent.service` 不会杀死唯一恢复执行器。恢复锁独立于 Agent 身份锁，重复启动只允许一个恢复者。恢复程序在下载期间续租，验证销售方签名、固定清单摘要、Agent 文件名/大小/SHA-256，执行候选程序 `--version` 并要求与目标清单精确一致，随后 fsync 并原子替换。

新 Agent 上报实际版本，运行既有 OpenResty/配置健康探针，并写入含 PID/版本/时间的本机健康标记；恢复程序同时检查服务状态与新进程的健康标记。服务启动失败、本机检查失败、五分钟超时、失联超过 60 秒或主控回退指令触发上一版本恢复。`LastAck` 持久化，恢复程序重启不重置离线宽限；在 `SWITCHING / SWITCHED` 中断则保守恢复上一版本，健康阶段可继续监督。

回退校验保存程序的摘要与来源版本，原子替换、重启并确认本机健康后提交回执；失败或断网则保留阶段继续恢复。回退上一稳定版本不受向前升级/最低来源限制。计划 `COMPLETE` 后才写终态 journal。路径/符号链接、坏签名、文件大小/摘要或候选版本不符均不能作为新版本成功。

## 验证与后续边界

[定向验证](../validation/M3-08.md)覆盖真实 PostgreSQL 并发、TLS/HMAC、原生 Linux 进程、独立恢复、真实 OpenResty 探针、五分钟观察、成功及两类回退，管理页面使用真实身份和接口。[最终数据](../validation/M3-08-dataset.md)供只读复用。

原生测试以测试专用进程监督器替代 systemd，仍执行实际 Agent、二进制替换、SIGKILL 和重启；没有把该证据称作真实 VM 的 systemd 安装验收。systemd/安装器联合验证按 M3-10 及 M3 总体验收执行；本项不修改真实节点、DNS 或防火墙。
