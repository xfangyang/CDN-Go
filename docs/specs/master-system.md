# M2-04 系统设置、公告、消息与通知

依据总体规格 §6.2–6.5、§8.1、§9.18/9.19、R-MSG-01、R-AUTH-08，以及 U-020、U-024、U-026、U-028 的确认结论。总体规格仍是唯一规格来源。

## 设置与公告

管理端 `/cdn/settings` 提供 `site / retention / user / mail / sms / notification / misc` 七分区。五个通用分区由 `SystemRepo` 的字段白名单校验；`user`、`mail` 适配原有注册与 SMTP 仓储，不创建第二套配置来源。仅超级管理员可读写设置；更新携带 revision，冲突返回 409 `CONFLICT_REVISION`。保留天数初始为空，仅保存正整数设置，不新增清理动作。通知设置保存六类邮件标题、正文及短信模板编号；六类业务触发及其变量渲染在 M8-07 接入。

SMTP 密码、短信凭据只写不读，使用已有 keyring、随机 nonce 和用途 AAD 加密，响应仅提供是否设置及末四位。通用设置更新请求不记录正文；清除秘密需确认。显式测试邮件仍通过统一 SMTP outbox，只由 task 发送，不受业务订阅控制，也不改变邮箱验证状态。

公告使用 `cdn_announcement`，支持标题、富文本、链接、弹窗、样式、可见性、排序和 revision。管理端支持新增、编辑、筛选、分页及预览；用户端只查询可见公告。协议链接限制为安全 HTTPS 或站内绝对路径，拒绝危险协议、协议相对地址及凭据。两个门户显示富文本前均使用已锁定的 DOMPurify 3.2.7 净化；不信任编辑器或服务端已保存的 HTML。沿用现有富文本编辑器，未新增大型依赖。没有公告删除接口。

## 本人消息与订阅

`cdn_message` 独立于平台视角的 GoWind 收件箱。用户列表、详情、单条已读、全部已读均在仓储条件中强制绑定已验证 user_id；禁止 noPaging 和客户端 owner 条件。跨用户资源返回 404，已读幂等。管理员可按客户、类型、用户套餐 ID、网站 ID 查询；尚未建立的套餐/网站仅为可选引用，不提供虚构详情。

`cdn_notification_subscription` 为每个客户保存固定六类 × EMAIL/SMS 选择，初始全部关闭。复选框立即保存；同一行串行提交并使用最新 revision，保留快速切换后的最终意愿，失败可重新读取后重试，卸载后忽略迟到结果。响应分别返回意愿、可送达布尔值与原因：`UNSUBSCRIBED / CONTACT_UNBOUND / CONTACT_UNVERIFIED / CHANNEL_UNAVAILABLE`。未验证邮箱和无真实短信渠道均可保存意愿，不显示已送达。

业务邮件仅使用当前已验证的邮箱别名及验证时刻。M2 没有已验证手机绑定或真实短信适配器，SMS 始终不可送达；普通 mobile 字段不充当已验证联系人。短信实现仅提供适配接口、能力声明和测试替身。

## 事务与投递

`RecordNotificationTx` 供后续业务在同一 Ent 事务内写通知意图。准入时检查订阅、联系人及渠道，满足条件才快照目标、验证证明、订阅代次和已渲染标题/正文，写入加密 `cdn_outbox` 与 `cdn_notification_task`；不满足时明确返回未排队及原因，不扫描或补发历史事件。事件/用户/渠道唯一键及事务锁保证重复投递入口返回同一任务。

`cdn_notification_task` 只存脱敏元数据及 outbox 引用；任务状态、尝试次数、租约、revision、重试时间均以 outbox 为唯一来源。task 每两秒通过去重的 Asynq 周期任务唤醒数据库扫描；API 不运行消费者。领取使用行锁与 SKIP LOCKED，租约过期可恢复，结果更新检查 revision。发送失败采用现有 1/5/15/30 分钟及后续 30 分钟重试，首次失败后 24 小时终止；错误结果不保存 SMTP 原文或秘密。

每次领取及实际发送前复核意愿和联系人。退订、退订后重新订阅、换绑或失去验证使旧任务进入 CANCELLED，记录 `SUBSCRIPTION_REVOKED / CONTACT_CHANGED / CONTACT_UNVERIFIED` 等稳定原因，不删除、不改投、不复活。邮箱验证时刻和按渠道递增的订阅代次可识别变更后恢复到原值的情况。检查与外部发送之间无法保证撤回已产生的效果，不宣称外部发送恰好一次。

保留的 GoWind 站内信发送将消息正文、收件人意图及 outbox 同事务提交；task 幂等生成收件记录及客户本人消息副本。保留的通知发送同事务写旧投递账本与新 outbox，Redis 故障不造成业务已提交而投递意图丢失。新通知任务页从数据库查询安全状态，正文与收件人快照保存在加密载荷中。

管理端消息和通知任务共用 `system-record-grid.vue` 与 `system-detail-drawer.vue`，替代计划中两个重复的详情抽屉文件。相关接口显式进入 routepolicy 登记表，沿用 M2-03 角色校准、完整性和门户边界测试。

## 自动化证据

| 规则/场景 | 验证入口 |
| --- | --- |
| R-MSG-01、U-028 意愿与可送达、未验证/缺渠道 | `biz/system_test.go`、`data/system_repo_test.go`、`e2e/m2-system.spec.ts` |
| 退订/重新订阅、换绑/失去验证、重试复核、租约与旧 worker | `data/system_repo_test.go`、`task/notification_dispatch_test.go` |
| PostgreSQL 事务回滚、并发同事件只生成一个任务 | `data/system_integration_test.go` |
| 实际 SMTP 成功、451 失败后重试成功、退订后无外部发送 | `data/system_delivery_integration_test.go` |
| R-AUTH-08 本人列表/详情/已读隔离、客户参数限制、只读角色和跨门户拒绝 | `data/system_repo_test.go`、现有全路由测试、`e2e/m2-system.spec.ts` |
| 设置 revision/校验/密文/脱敏、富文本 XSS、公告可见性 | `biz/system_test.go`、`data/system_repo_test.go`、`pkg/middleware/logging/url_credentials_test.go`、浏览器测试 |
| 快速切换、错误重试、迟到响应、字段与模板往返 | 前端 `subscription-controller.test.ts`、`setting-form.test.ts`、浏览器测试 |

真实外部短信与六类业务事件触发未在本项实现；生产短信需另行确认提供商及凭据，六类触发仍属于 M8-07。完整原始命令及本次门禁结果见 `docs/validation/M2-04.md`。
