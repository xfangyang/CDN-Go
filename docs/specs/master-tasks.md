# 主控后台任务与本人日志（M2-05）

依据：总体规格 §6.5、R-TASK-01、§6.4、§8.1、§9.18/9.19，以及已确认 U-021/U-024。M2-06 的授权运行模式守卫尚未实施。

## 持久化与执行

`cdn_outbox` 是唯一的状态、尝试次数、下次执行时间、首次失败、租约和 revision 来源。新增 `cdn_system_task` 用相同 bigint ID 关联 outbox，以外键、ID 等值检查和幂等键唯一约束保证关系；只保存名称、类型、资源、依赖、优先级、开始时间、取消请求和实际记录的失败次数。后台任务和通知任务页面均读取同一份 outbox 状态，不维护平行状态机，也不通过通用 CRUD 暴露加密载荷。

业务与 outbox、任务元数据在同一数据库事务提交。生产者不执行任务；两个既有扫描唤醒入口都调用统一 Runner，Asynq 使用 `MaxRetry(0)` 和周期去重，数据库承担重试。Redis 暂时不可用不丢意图；恢复扫描或 task 重启后继续。只登记 MAIL、CDN_NOTIFICATION、INTERNAL_FANOUT、LEGACY_NOTIFICATION 四种已有执行器，不提供脚本、命令、自定义周期或尚未实现的 DNS/证书执行器。

领取按优先级降序、ID 升序，在 PostgreSQL 行锁和 `SKIP LOCKED` 下进行。依赖全部 SUCCEEDED 才执行，失败或取消依赖使子任务取消；新增关系验证存在性、重复边及环路。依赖等待不消耗尝试次数、不启动失败窗口。一次领取递增尝试和 revision，租约一分钟；Runner 每秒复核所有权、协作取消并续租，每次外部尝试有三十秒期限。结果回写脱离请求取消并有五秒期限，仍必须匹配 RUNNING、revision 和有效租约。旧 worker 不能续租或覆盖回收后的结果。

重试间隔是 1、5、15、30 分钟，此后每三十分钟；首次真实执行失败才保存首次失败时间，到二十四小时边界转 FAILED。同一事务创建一个以原任务 ID 为键的可靠站内告警意图，发送给有效 super_admin 账号；告警本身失败不递归创建告警。外部错误只保存稳定错误码，错误对象保留因果但不会在队列错误文本中回显 SMTP 回复或载荷。

验证码邮件保留 U-026 的过期、旧码及身份代次复核；六类业务通知每次发送继续执行 U-028 的订阅、联系人和验证状态复核。旧通知台账清扫不处理已经由持久任务管理的投递，旧 Redis 派发也不能旁路统一状态机。站内信收件唯一键继续保证重复消费不重复创建业务结果。

本地数据库结果可以通过幂等约束做到重复执行结果唯一；SMTP 等外部效果可能在“已发送但未记下结果”的崩溃窗口重复，不能宣称外部恰好一次。

## 取消与管理端

管理端提供列表、详情、取消，权限为 `cdn:task:view`、`cdn:task:cancel`，登记到预置角色显式矩阵。列表包括 ID、优先级、名称、类型、资源、依赖、开始时间、耗时、状态、尝试和失败次数；详情包含下次执行时间、错误码和取消请求时间，不含载荷或收件凭据。

PENDING/RETRY 在锁内原子取消；RUNNING 只记录请求，执行器确认协作停止后才写 CANCELLED。取消不撤销已经发生的外部效果。执行器已经完成并返回成功时，竞态取消不能把成功改成取消；终态不再覆盖。取消前有二次确认，说明上述后果。

追加迁移 0005 为旧 outbox 记录建立关系，保留原状态、重试时间、首次失败与租约。旧记录无法区分崩溃与真实失败，新增失败计数自 M2-05 开始记录，开始时间在下一次实际领取时建立；不虚构历史。不新增自动删除任务或消息记录的规则。

## 日志归属与脱敏

用户端通过独立生成的 AccountLogService 查询自己的登录与操作日志，仓储强制 `user_id = 当前身份` 与单租户条件，详情查他人记录返回 404，分页最多一百，禁止 noPaging 和任何归属筛选。日志表使用 user_id 而不是 created_by，因此绕过 GoWind 组织数据范围后，仍以不可省略的 SQL 归属谓词限制；不转调管理日志接口。

列表只返回 ID、动作、资源、时间、来源 IP、结果、稳定原因和 MFA 状态，排除请求正文、凭据、签名和内部诊断。管理端沿用 GoWind 登录/操作日志权限编码，修正日期与风险筛选。认证中间件捕获验签及身份验证后的主体，审计不再从未验签 JWT 推断归属；失败登录按门户解析目标账号。归属在签名前补齐，事件时间保持原值，审计写入错误有日志且写入不受请求取消影响。

登录审计区分成功、失败、需要 MFA、MFA 校验及首次改密。首次改密归入 PASSWORD_RESET；需要下一认证步骤的登录记为 PARTIAL，不假报完整登录成功。安全正文继续禁记，用户日志不包含验证码、密码、票据或令牌。

## 验证入口

```sh
go -C backend test -race -cover ./app/admin/service/internal/biz ./app/admin/service/internal/task ./pkg/middleware/auth ./pkg/middleware/logging
go -C backend test -tags=integration -race -p 1 -count=1 -run TestM205 -v ./app/admin/service/internal/data
go -C backend test -tags=integration -p 1 -count=1 -run TestM008RuntimeProcesses -v ./tools/e2e
pnpm --dir frontend/admin/vue-vben exec playwright test --project master-auth --grep M2-05
make migrate-check
make check
```

完整结果、失败修复及未运行范围见 `docs/validation/M2-05.md`。
