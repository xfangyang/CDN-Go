# 主控客户、邮箱与用户组（M2-02）

总体规格 §7.2（R-AUTH-03/04、U-020、U-026）、§6.4、§8.1 是规则来源。本文记录接口和实现落点；完整管理员角色矩阵、七分区设置和通用任务管理分别在 M2-03、M2-04、M2-05 扩展。

## 身份与资料

GoWind `sys_users`、USERNAME 密码凭据及角色关联继续作为身份来源。`cdn_customer_profile` 保存 bigint 身份引用、用户组、启停状态、管理备注、邮箱验证时间和 revision；不把 GoWind 自带表改为 bigint。新客户固定 CUSTOMER、tenant_id=0、单一 `cdn_customer` 角色，客户端不能指定角色、身份类型或已验证标志。管理接口与用户接口各自注册到权限登记表，用户令牌不能访问管理路由。

管理员创建客户所填邮箱初始未验证，只能用账号密码登录。自助注册通过邮箱验证码后建立已验证 EMAIL 别名，才允许邮箱登录和找回。找回查询同时核对当前邮箱、门户身份、有效 EMAIL 别名及客户验证时间，不能把普通联系字段当作恢复凭据。手机号能力为 false，未接入短信时不显示入口。

管理员改客户邮箱时，同一事务删除旧 EMAIL 别名、失效旧验证码、清除验证时间、更新邮箱和安全代次。旧访问/刷新令牌立即失效，新邮箱仍未验证；密码、TOTP、启停状态不变。本人换绑必须提供当前密码和新邮箱验证码；成功前保留旧邮箱，成功后同事务替换别名、标记新邮箱已验证、失效旧码并递增安全代次。管理编辑先取得身份锁再重新检查资料 revision，与本人换绑冲突时返回 409。

找回重置只修改密码/历史和安全代次，不关闭 TOTP、不启用已停用账号。停用客户同步身份与资料状态并撤销会话，不联动网站或删除资源。账号名沿用 GoWind 的不可变约束，编辑页只读。

## 验证码与事务

验证码由密码学随机源生成六位数字，bcrypt 存储，10 分钟有效；截止时刻即失效。同门户、规范化邮箱的 60 秒冷却跨注册、找回、绑定用途共享。前四次输错后第五次正确仍可成功，第五次输错即失效。门户、用途、邮箱分别参与查询；绑定还限定当前用户和发码时的安全代次。

辅助表 `cdn_email_verifications` 是校验材料的权威来源。它与客户、凭据、安全代次和邮件 outbox 使用同一数据库事务，使正确码的消费与业务变更一起提交或回滚；错误次数则单独提交。没有用 Redis 与 SQL 的两次写入假装原子性。PostgreSQL 使用行锁和按门户/邮箱派生的事务咨询锁，保证并发发码只有一次成功、消费只有一个赢家、失败次数不超过五次。与生产一致的审计驱动转发原始事务 SQL 接口，锁不脱离外层事务。

重发替换同用途材料，并保留尚在有效窗口内的旧 hash/截止时间，仅用于拒绝随机碰撞，确保旧六位码不会因重发再次有效。旧码邮件在实际投递前再次检查当前 hash、有效期、次数、消费和账号安全代次，过时任务取消。未注册或未验证邮箱的找回也记录不投递的冷却材料，返回与已验证邮箱相同的应答/冷却，不借连续请求暴露账号是否存在。

验证失败不修改密码或邮箱；唯一邮箱/账号冲突、资料、角色、凭据、安全状态或 outbox 写入失败，均回滚整个业务事务。测试不把真实验证码写入断言快照或日志。

## 接口与页面

| 门户与路径 | 功能 |
| --- | --- |
| 管理 `/api/admin/v1/customers`、`/{id}` | 分页筛选、创建、编辑、启停；没有客户删除入口 |
| 管理 `/api/admin/v1/user-groups`、`/{id}`、`/{id}/default` | 用户组 CRUD、原子切换默认组 |
| 管理 `/api/admin/v1/settings/registration` | 注册开关及当前默认组；修改默认组通过组操作完成 |
| 管理 `/api/admin/v1/settings/mail`、`/test` | SMTP 元数据、只写密码、测试邮件排队；仅 super_admin |
| 用户 `/api/user/v1/registration`、`/registration/code`、`/register` | 公开读取注册能力、发码、注册 |
| 用户 `/api/user/v1/forgot-password`、`/reset-password` | 公开找回/重置，按门户限定恢复身份 |
| 用户 `/api/user/v1/me/profile`、`/me/email/code`、`/me/email` | 本人资料、验证/换绑，使用已认证身份，忽略外部归属 |

管理页面位于 `/admin/#/cdn/customers`、`/admin/#/cdn/user-groups`、`/admin/#/cdn/registration-settings`；用户页面为 `/auth/register`、`/auth/forgot-password`、`/auth/reset-password`、`/account/profile`。使用既有 Vben 表格/表单、查询客户端、FieldMask、revision、双语文案与权限路由；loading、空态、读失败重试和保存失败均有明确显示。验证码发送返回“已排队”，不把排队等同送达。

列表复用 go-crud/entgo 的分页、结构化过滤和排序，执行字段白名单。所有 bigint ID、revision、total 通过生成客户端保持十进制字符串；邮箱/账号搜索转换为受控身份查询。仅本人资料 DTO 不返回管理备注或他人信息。

## 默认用户组

启动时幂等创建一个默认用户组并默认关闭注册，数据库部分唯一索引禁止多个默认组。注册、指定组创建、客户分组变更、默认组切换和删除按同一注册设置行串行化。切换默认组及设置引用同事务提交，不移动已有成员；默认组或有成员的组删除返回 409，不自动删除或迁移客户。

M2-01 已有的 CUSTOMER 账号启动时仅补缺失资料，进入当前默认组且邮箱未验证；不重置密码、角色或已有资料验证状态。只播种缺失状态，不覆盖管理员已修改的设置。

## 可靠邮件和唯一 SMTP 来源

`cdn_setting` 的 user/registration、mail/smtp 是本项最小配置。SMTP 公共元数据与 revision 保存在 value_json，密码使用显式注入的主控 Keyring/AES-GCM，AAD 为 `master:settings:mail:smtp:password`。返回值只有 hasPassword、末四位和是否配置；响应 DTO 没有密码字段。更新密码缺席时保留，显式空值清除；不存在明文降级。

设置首次保存时建立系统托管 EMAIL 渠道；既有通知仓储对这个渠道以及默认 SMTP 均从同一设置适配层读取，禁止绕过设置页修改/删除托管渠道。其他既有管理渠道保持自身语义。用户验证码与测试邮件使用相同来源，不出现两套 SMTP 密码。

邮件与业务在同一事务写 `cdn_outbox`，正文以每条随机事件键组成的 AAD 加密。API 不连接 SMTP；task 进程通过代码注册的两秒周期任务扫描数据库，Asynq Unique 去重。每条邮件以行锁、SKIP LOCKED、一分钟租约及 revision 占用/完成；进程退出后可恢复过期租约，过期工作者不能覆盖新工作者的结果。

失败按 1、5、15、30 分钟退避，首次失败满 24 小时转失败终态；验证码先到十分钟截止时会取消。完成持久化脱离任务取消，但有五秒超时。日志/错误台账只记录稳定原因，不记录 SMTP 回复、密码或正文；成功后清除加密正文内容。发送后进程崩溃可能重投，属于至少一次投递；验证码消费本身仍单次。M2 不新增 outbox 自动删除，通用任务页和人工任务操作在后续里程碑接入。

主控迁移只追加 `0003_m2_02_customers.sql` 与 atlas.sum，授权中心迁移不动。API/task 继续需要 `CDN_MASTER_KEYS_FILE`，先执行 `cdn-master migrate`；其余启动配置见 [双门户认证](master-auth.md)。

## 验证入口

```sh
go -C backend test -race -cover ./app/admin/service/internal/biz ./app/admin/service/internal/task ./pkg/mailer
go -C backend test -tags=integration -race -p 1 -count=1 -run TestM202 ./app/admin/service/internal/data ./app/admin/service/cmd/server
pnpm --dir frontend/admin/vue-vben exec playwright test --grep M2-02
make check
```

测试覆盖 U-026 管理创建/改邮箱、本人换绑、旧邮箱/旧码失效、用途/门户/用户隔离、第五次及精确时间边界、发码/注册/重置并发、完整事务回滚、默认组竞争、SMTP 唯一来源、邮件恢复/退避/过期/租约。浏览器使用本地真实 PostgreSQL、Redis、HTTPS 与 SMTP 接收端完成页面操作；只对读失败页面注入一次 500 以验证重试，不替代成功业务接口。结果以 [M2-02 验证记录](../validation/M2-02.md) 为准。
