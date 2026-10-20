# 主控门户与服务概览（M2-07）

依据总体规格 §6.6、§7.3、§9.1、§9.18/9.19，R-AUTH-01/08/09、R-STAT-01，以及已确认的 M2 执行计划。本项整合 M2-01 至 M2-06；不实现 M8 的流量统计或 M3 的节点资源。

## 接口与数据

| 门户 | GET 接口 | 权限点 | 返回范围 |
| --- | --- | --- | --- |
| admin | `/api/admin/v1/overview` | `cdn:overview:view` | 当前管理员、版本、真实数据库查询状态；各分区另行复核权限 |
| user | `/api/user/v1/overview` | `cdn:portal:view` | 本人安全账户字段、可见公告数量与最多三条标题预览、本人消息总数与未读数 |
| user | `/api/user/v1/portal/navigation` | `cdn:portal:view` | 本人账户及已实现的用户页面目录，逐条按当前有效权限点过滤 |

三条路由均非公开、登记为授权只读操作。HTTP 认证验证门户、租户、会话与账号类型，业务层再检查账户类型与概览权限，服务端不接受客户端指定用户 ID。响应 `Cache-Control: no-store`；生成的 TypeScript 客户端将 bigint 对应计数表示为 string。

管理员分区：客户数要求 `cdn:customer:view`；其中管理员数还要求 `user:view`，没有该权限时字段缺省。任务状态计数要求 `cdn:task:view`。授权信息要求 `cdn:license:view`，沿用既有只读授权状态；不提供实例凭据。未获授权的分区缺省，不返回伪造的零。数据库可用状态必须建立在真实成功查询上，失败向上返回错误。

用户消息统计在 SQL 中强制 `user_id = 已验证的当前用户`；公告只计可见记录，并按既有列表顺序预览最多三条标题，完整分页列表通过公告入口访问。用户响应没有节点、IP、节点数量、授权中心、部署信息、管理员全局统计或后台任务字段。服务概览只展示已实现数据：余额、套餐流量、网络概览、趋势和 TOP10 显示“尚未接入”；不构造假值、折线或排行。

## 导航与生命周期

用户页面目录固定为概览、公告、消息、本人资料、安全、订阅和日志。详情仍使用资源 ID。菜单必须同时匹配服务端返回的 key、path、permission 及 user 门户；泄漏的管理菜单、未知页面、角色码和权限通配字符串均不能产生路由。路由守卫在导航时重新读取有效目录；失败显示错误与重试，权限不足显示 403。匿名进入受保护深链先登录，再仅向本门户已登记路径跳转。

管理应用继续使用 Vben 布局和菜单生成器。前端模式使用本应用已实现路由与精确权限编码；后端模式只能选择本地已登记的菜单名称，不能注入组件或新路由。菜单为空或读取失败时沿用已有回退机制，仍经本地权限过滤，错误记录安全日志。GoWind 保留接口继续使用原权限编码；新概览页面使用 `cdn:overview:view`。

新概览权限显式归入管理员本人能力，五角色固定矩阵继续校准；`cdn:portal:view` 仅归用户门户。财务管理员可以进入安全的概览及本人页面，但没有客户、全局任务或系统设置权限。自定义角色不会因拥有旧 `dashboard:view` 自动获得新 CDN 概览；原 GoWind 仪表盘接口权限不改名。

保留原概览菜单 ID/name/path，前端 `/analytics` 指向 CDN 概览。启动只校准已知旧概览组件引用，保留菜单状态、排序及无关自定义菜单；菜单/权限同步将新页面绑定新权限点。菜单不承担 HTTP 授权，服务端以路由登记表和现行角色权限继续复验。

两应用维持独立认证状态、请求客户端、查询缓存和偏好命名空间。用户接受新会话、退出或失效时清除本人资料与菜单/查询缓存；迟到的请求响应必须通过会话代次检查，不能写入新账号。刷新/深链通过本门户 refresh Cookie 恢复，恢复失败进入登录页面，不无限刷新重试。授权提示继续沿用 M2-06，两门户都不通过展示层绕过业务只读守卫。

## 验证入口

```sh
go -C backend test -race -cover ./app/admin/service/internal/biz
go -C backend test -count=1 -run TestM207 ./app/admin/service/internal/data
go -C backend test -tags=integration -race -p 1 -count=1 -run TestM207PostgresPortalSummaries -v ./app/admin/service/internal/data
pnpm --dir frontend/admin/vue-vben run check:type
pnpm --dir frontend/admin/vue-vben test
pnpm --dir frontend/admin/vue-vben exec playwright test --project master-auth --grep M2-07
make build
scripts/check-build.sh
make check
```

M0 的两门户四态用例改为控制真实 API 契约，删除用户演示适配器；生产内嵌用例使用真实认证后的用户概览。原命名空间、资源 MIME、深链和 API 边界断言继续保留。M2-07 的浏览器验收补充管理员多页面整合、概览四态、用户页面导航/深链、账号切换、菜单错误重试、泄漏菜单拒绝及会话失效清理；既有 M2 用例继续覆盖注册、角色修改和只读模式。

实际命令、结果及失败修复证据见 `docs/validation/M2-07.md`。本项不新增表、迁移、依赖或版本升级。
