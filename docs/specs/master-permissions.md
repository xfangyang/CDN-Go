# 主控角色与权限矩阵（M2-03）

依据：总体规格 §7.3、R-AUTH-06/08/09、U-019 和 U-027（2026-10-18，项目所有者确认）。接口绑定唯一来源仍是 `backend/pkg/routepolicy` 登记表；本文件说明角色如何取得权限点，不另外建立接口绑定。

## 固定角色

| 能力 | super_admin | cdn_operator | cdn_finance | cdn_viewer | cdn_customer |
| --- | --- | --- | --- | --- | --- |
| 管理端本人资料、安全维护、登录退出和门户引导 | 是 | 是 | 是 | 是 | 否 |
| 管理端客户、用户组及业务查询 | 是 | 是 | 否 | 是 | 否 |
| 管理端客户、用户组及业务写入 | 是 | 是 | 否 | 否 | 否 |
| 系统设置、RBAC、权限/菜单/接口、管理员账号、机器密钥 | 是 | 否 | 否 | 否 | 否 |
| 用户门户本人资料、安全与邮箱绑定 | 受众隔离，不能用管理员令牌访问 | 否 | 否 | 否 | 是 |
| 后续财务/订单查询 | 是 | 是 | 是 | 是 | 用户门户另行声明 |
| 后续财务/订单普通写入 | 是 | 是 | 是 | 否 | 用户门户另行声明 |
| 后续财务审核 | 是 | 否 | 是 | 否 | 否 |

财务接口在 M5 实施，当前不生成假接口或通配授权；财务管理员现可登录并维护本人安全，默认进入 `/profile`。矩阵中的后续财务分类已有规则测试，实际接口上线时必须逐条登记、分类和验证。

五个预置角色权限集合固定，前端禁用编辑，后端对权限修改（包括清空、无掩码载荷、伪造掩码）返回 403。名称、描述、排序可编辑；角色码、状态、类型和保护属性不可通过该入口修改。预置角色禁止删除，即使数据库旧保护标记缺失。`platform:admin` 作为只读内部兼容标记保留，不供普通创建或新增分配，不产生平台管理员绕过能力；`sys:machine` 只供机器令牌，不能通过普通角色管理占用。模板及租户管理继续闲置。

## 当前登记能力

`backend/pkg/constants/cdn_permissions.go` 显式列出每个权限点的分类，不用名称前缀、HTTP 方法或通配规则推导授权。`internal/biz/role_policy.go` 将实际登记点与分类相交后得到固定矩阵；缺少分类或门户分类不一致时校准失败。新增 CDN 接口使用 `cdn:{模块}:{动作}`，保留 GoWind 接口继续使用其原编码及历史拼写。

| 分类 | 当前权限点或模块 | 授予范围 |
| --- | --- | --- |
| 本人及门户引导 | `sys:access_backend`、`logout:create`、`me:view/edit/create/delete`、`mfa:view/create/delete`、`route:view`、`perm-code:view`、`initial-context:view` | 四种管理员 |
| 只读引用资料 | `dict:view`，用于既有门户字典预加载 | 四种管理员；不包含字典写入 |
| 业务查询 | `cdn:customer:view`、`cdn:user-group:view`、`dashboard:view`、`file:view`、`login-audit-log:view`、`api-audit-log:view`、`operation-audit-log:view`、`datum-access-audit-log:view`、`internal-message:view`、`notification-delivery:view`、`redi-cache-monitor:view`、`server-monitor:view` | super_admin、operator、viewer |
| 业务写入 | `cdn:customer:manage`、`cdn:user-group:manage`、`file:create/edit/delete`、`internal-message:create/edit/delete` | super_admin、operator |
| 系统设置 | `cdn:settings:manage`；role、permission、permission-group、api、menu、user、access-key、config、login-policy、org-unit、position 的已登记操作；字典写入、权限/策略审计、通知渠道/规则、全局会话管理 | 仅 super_admin |
| 用户门户 | `cdn:account:view`、`cdn:account:security` | cdn_customer；管理员受众仍被门户检查拒绝 |

本人安全例外包括密码、TOTP、联系方式/头像与本人基础资料维护，不开放管理员账号管理。`me` 更新只接受本人基础资料字段；角色、账号类型、状态、组织和租户字段即使藏在非选中掩码内也拒绝。密码使用独立接口，不能由通用资料更新请求设置。

旧 `online-session:view/create` 同时覆盖本人和全局会话，当前保持系统专属，不作为普通管理员安全能力授予，页面相应隐藏该标签。只读角色打开站内信详情也不触发标记已读。SSE 仍仅订阅本人流，令牌仅从 Authorization 头读取。终端用户仍逐请求校验受众、账号类型和归属，不能借零租户或权限点访问管理端。

## 播种、同步与自定义角色

启动按既有 Go 代码播种缺少的默认角色/权限，不使用 SQL 种子。角色播种完成后校准固定矩阵；接口同步、权限同步也执行校准，再重载 Casbin。校准只增删或恢复五个预置角色的权限关联，保留角色及权限 ID、名称等可编辑元信息，不写账号角色分配，不重授已移除的账号角色，不覆盖自定义角色授权。有效且未变化的关联及会话不因重复校准被重建或失效。

自定义角色按权限点编辑。系统专属和用户门户专属权限不得授给普通自定义管理员角色；既有自定义关联保留存储，但运行时策略及前端权限码采用同一边界过滤，不能通过历史宽授权得到系统专属能力。内部兼容角色同样不能提供旁路。多管理员角色继续沿用 GoWind 的权限并集，客户始终只能有单个 cdn_customer。

权限变动与受影响账号的安全代次更新在同一数据库事务内完成；账号角色更新也原子更新安全代次，旧访问/刷新证明失效。失败全部回滚，未变化的固定矩阵不撤销会话。Casbin 重载继续先构建后替换，失败为 503 `AUTHZ_UNAVAILABLE`、全部拒绝并自动退避重试；服务向调用方返回失败。

验证覆盖固定角色修改拒绝、三种校准入口、既有 ID/自定义授权/账号分配保留、错误回滚、实际 Casbin 正负矩阵、全路由登记完整性、客户/匿名/无权限访问拒绝，以及真实 HTTPS 浏览器的只读表单、列表状态、菜单按钮、业务准入、资料注入和旧会话撤销。具体命令及结果保存至本任务验证记录。
