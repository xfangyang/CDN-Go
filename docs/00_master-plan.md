# 羽驿（Yuyi，仓库名 CDN-Go）全新实现总体方案（实现手册）

日期：2026-10-03。状态：方案定稿 v1，M0-01 已完成。
新项目目录：`/Users/ifangyang/develop/CDN-Go`。
读者：负责实现的模型与工程师。本文是唯一的总体规格，按章节执行，不需要再阅读前几版方案。
本文的正本是 `CDN-Go/docs/00_master-plan.md`；`CDN-Rj/docs/cdnfly-source/38_go-rewrite-master-plan-20261003.md` 只是 2026-10-03 的存档，之后的修改只改正本。

---

## 0. 实现者必读

### 0.1 资料优先级

当资料之间冲突时，按以下顺序取舍：

1. 本文。
2. 实现过程中在 `CDN-Go/docs/` 下新写的模块规格和决策记录（必须与本文一致，若要偏离本文，先写决策记录说明原因）。
3. 旧项目规格 `/Users/ifangyang/develop/CDN-Rj/docs/cdnfly-source/01`–`37` 号文档。只作为业务行为参考；文档中带“最终”“覆盖旧规则”字样的小节优先于同文件较早的小节。
4. 旧项目代码 `/Users/ifangyang/develop/CDN-Rj`（Java 主控、Vue 前端、Go 节点 Agent）。只能阅读理解行为，不允许逐行翻译 Java 代码；Go 代码（`cdn-node-agent`、`cdn-ip-monitor`）可以拷贝后改造。
5. CDNFly v6 公开文档 <https://doc.cdnfly.com/>。只参考功能和业务语义，不复制其源码、文案、图片和品牌。

本项目是全新实现：**不做旧数据迁移，不兼容旧接口、旧节点协议、旧授权协议，不考虑新旧版本切换。**

### 0.2 工作规则

1. 每个任务开始前，先读本文对应章节和第 18 节列出的参考资料。
2. 规格没写清楚的地方不要猜。把问题记入 `CDN-Go/docs/UNKNOWN.md`（编号、问题、临时做法、影响范围），并把临时做法做成可配置项或独立函数，方便以后调整。
3. 小步提交。代码变更提交前须能编译，并通过当前任务及受影响功能的测试与必要工程检查；按第 6.7 节选择验证范围，不默认每项任务运行全仓测试。提交信息说明做了什么，不写密钥、密码、令牌。
4. 每条业务规则至少有一个自动化测试；测试名或注释里写上对应的规则编号（本文中的 `R-xxx`）或任务编号（`Mx-yy`）。
5. 不引入本文第 3 节以外的大型依赖。确实需要时，先在 `CDN-Go/docs/decisions/` 写一条决策记录（背景、选项、结论、许可证）。
6. 密码、令牌、私钥、DNS 凭据、激活码、API Secret 一律不得出现在仓库、日志、测试快照和截图里。测试数据使用明显的假值。
7. 每完成一个任务，在 `CDN-Go/docs/progress.md` 追加一行：日期、任务编号、结果、验证命令。
8. 任务完成的标准见第 17 节。没有达到标准的任务不得标记为完成。

### 0.3 术语

| 术语 | 含义 |
| --- | --- |
| 销售方 | 我们自己。运营授权中心和商店，向运营方出售软件授权。 |
| 运营方 | 购买授权、在自己服务器上部署主控和节点的客户，也就是 CDN 服务商。 |
| 终端用户 | 运营方的客户。在用户端购买套餐、添加网站。 |
| 主控 | 运营方部署的管理系统，含管理端、用户端和后台任务。 |
| 节点 | 运行 OpenResty 和 Agent 的边缘服务器。一台服务器只对应一个节点。 |
| 附加 IP | 节点名下的额外公网 IP，与节点共用进程、缓存和流量统计。 |
| Agent | 节点上的 Go 程序，负责与主控通信、渲染配置、上报数据。 |
| 监控点 | 独立运行的探测程序，从多个地点探测节点 IP 的可用性。 |
| 区域 | 节点的管理归类，例如“中国大陆”“亚太”。 |
| 线路（线路分组） | 一组节点 IP 及其 DNS 解析策略，决定网站配置下发到哪些节点、访客解析到哪些 IP。 |
| 根域名 | 运营方托管在 DNS 服务商的域名，用来生成 CNAME。 |
| 套餐方案 | 管理员定义的可售商品（额度、功能、价格、线路）。 |
| 用户套餐 | 终端用户购买后得到的套餐实例，保存购买时的快照。 |
| 套餐 CNAME | 用户套餐生成的稳定 CNAME，网站的 CNAME 等于它。 |
| 配置版本 | 主控为某个节点生成的完整期望配置，带递增版本号和摘要。 |

---

## 1. 产品与范围

### 1.1 三套系统

1. **授权中心与商店**（销售方部署一套）：销售方管理员管理授权；运营方在商店注册、付款、领取激活码、下载安装包。
2. **主控**（每个运营方部署一套）：管理端给运营方员工用，用户端给终端用户用。
3. **节点**（每个运营方部署多台）：OpenResty 加 Lua 承载加速、CC 防护和 WAF；Agent 负责与主控通信。另有可选的**监控点**程序。

### 1.2 本期范围

对标 CDNFly v6 的管理员与用户功能，全部模块见第 9 节：服务概览、节点、线路、L2、DNS、监控、套餐、财务、网站、证书、刷新预热、CC、ACL、WAF、四层转发、全局配置、统计与日志、系统管理、用户账户中心、授权中心与商店、安装升级运维。

### 1.3 本期不做

- 多租户 SaaS（一套主控就是一个运营方）。
- 支付宝、微信等在线支付。充值只做 USDT/TRC20 人工审核，不预留其他支付渠道（项目所有者 2026-10-03 确认）。
- 实名认证、分销商体系。
- 主控高可用集群、多主控。
- DNS 的 IPv6（AAAA）记录。节点 IPv6 监听可以配置，但不自动发布 DNS。
- 一键 SSH 迁移主控（提供备份恢复和批量修改节点主控地址即可）。

---

## 2. 已定决策

| 编号 | 决策 | 说明 |
| --- | --- | --- |
| D1 | 底座用 GoWind Admin | `tx7do/go-wind-admin`，MIT 许可。只保留 Vben（Ant Design Vue）前端。 |
| D2 | 节点数据面用 OpenResty 加 Lua | CC、WAF、ACL、URL 鉴权在 Nginx 进程内执行，不再每个请求调用外部程序。 |
| D3 | 日志与统计用 Elasticsearch | 访问日志、攻击日志、拉黑记录、节点监控、分钟统计都写入 ES。 |
| D4 | 全部用 Go 实现 | 不迁移旧系统，不做新旧切换。 |
| D5 | 原生安装（脚本加 systemd），不提供 Docker | 理由见下文“D5 说明”。 |
| D6 | 业务数据库用 PostgreSQL 17 | 理由见下文“D6 说明”。 |
| D7 | WAF 检测：libinjection 加自研 Lua 规则引擎 | 理由见下文“D7 说明”。 |
| D8 | 新仓库 `/Users/ifangyang/develop/CDN-Go` | 单仓库，结构见第 5 节。 |
| D9 | 授权绑定参照 CDNFly | 绑定主控公网 IP 和机器码，主控定期校验，到期宽限后只读。见第 14 节。 |
| D10 | DNS 服务商扩展到 CDNFly 列出的全部 | 分三批实现，见第 12 节。 |

**D5 说明（原生还是 Docker）：** 从防逆向的角度看，两者没有区别。Docker 镜像只是打包方式，客户服务器的 root 用户随时可以用 `docker save` 或 `docker cp` 把二进制取出来。真正提高逆向成本的是编译期混淆和服务端签名授权（第 15.8 节）。原生安装的好处：少一层运行时、资源占用更低、和 CDNFly 的使用习惯一致（运营方迁移过来没有学习成本）、节点上的 OpenResty 和内核 ipset 本来就要直接装在宿主机上。所以主控和节点都用原生安装。

**D6 说明（PostgreSQL 还是 MySQL）：** 选 PostgreSQL 17。

- GoWind 默认配置就是 PostgreSQL，测试和备份脚本也以它为主。选它可以少改底座。
- 支持部分唯一索引，例如“未删除的网站里域名唯一”可以直接写 `UNIQUE ... WHERE deleted_at IS NULL`。旧项目在 MySQL 上要用生成列绕开，代码复杂且容易出错。
- 支持事务性 DDL，升级迁移失败可以整体回滚。
- 有 JSONB 类型，适合保存网站配置分段和配置快照。

**D7 说明（WAF 检测引擎是什么、选哪个）：** WAF 要判断一个请求是不是 SQL 注入、XSS 之类的攻击，这个判断由“检测引擎”完成。常见有三条路：

1. 正则规则集，例如 OWASP 核心规则集。规则多、误报高、对性能影响大。
2. 语义检测库，例如 libinjection。它把输入切成词法单元后判断是否构成 SQL 或 XSS 语法，误报低、速度快。ModSecurity 内部也用它。许可证是 BSD-3-Clause，允许商用和闭源分发。
3. 完全自研。工作量大，效果难以保证。

建议：SQL 注入和 XSS 用 libinjection，通过 LuaJIT FFI 调用（绑定代码自己写，约 200 行，避免第三方绑定的许可证不明确）；其余 8 类检测（文件上传、文件包含、命令注入、Java 代码注入、Java 反序列化、PHP 代码注入、PHP 反序列化、模板注入）用自研 Lua 规则引擎实现：先对输入做多层解码和归一化，再进行特征匹配。效果用公开攻击样本和正常流量样本测量（第 10.8 节）。实现前在 M0 再次核对 libinjection 当前版本的许可证。

---

## 3. 技术栈与版本

在 M0 把具体小版本写入 `CDN-Go/docs/decisions/0002-versions.md`，之后升级需要新的决策记录。

| 层 | 选型 |
| --- | --- |
| 后端语言 | Go 1.26 或更高（GoWind 要求） |
| 后端框架 | go-kratos v2（随 GoWind），Protobuf 与 Buf 定义接口 |
| ORM 与迁移 | 只用 Ent（删除 GoWind 的 GORM 平行实现）；迁移文件在开发时用 Atlas 生成，运行时由 `cdn-master migrate` 内嵌执行，客户机器上不安装 Atlas 命令行（第 6.3 节） |
| 文件存储 | 本地磁盘（`/opt/cdn-go/data/files`），替换 GoWind 的 MinIO 实现；不部署 MinIO |
| 数据库 | PostgreSQL 17 |
| 缓存与队列 | Redis 7.2 或更高；异步任务用 Asynq（随 GoWind） |
| 鉴权 | JWT（随 GoWind）、Casbin（随 GoWind，必须启用） |
| 日志库 | Elasticsearch 9.x 单节点，官方 Go 客户端 `go-elasticsearch`；节点用同版本 Filebeat |
| 金额 | `github.com/shopspring/decimal`（MIT） |
| ACME | `github.com/go-acme/lego`（MIT），同时复用它的 DNS-01 服务商实现 |
| 公共后缀 | `golang.org/x/net/publicsuffix`（计算主域名） |
| 节点数据面 | OpenResty 1.31.x（CDNFly 性能测试使用 1.31.1.1；M0 固定具体版本到 `edge/VERSION`），LuaJIT，lua-cjson，lua-resty-core |
| WAF 检测 | libinjection（BSD-3-Clause），LuaJIT FFI 调用 |
| IP 地址库 | ip2region（Apache-2.0，省、市、运营商）；iptoasn 数据（PDDL，ASN 与国家） |
| 前端 | Vben Admin 5、Vue 3、TypeScript、Ant Design Vue、pnpm；Node.js 20.19 以上或 22.12 以上 |
| 前端端到端测试 | Playwright |
| 后端集成测试 | `testcontainers-go`（PostgreSQL、Redis、Elasticsearch、OpenResty） |
| Lua 测试 | busted，在 `resty` 命令行运行 |
| 混淆 | garble |

---

## 4. 总体架构

### 4.1 组件图

```text
                         销售方
   ┌───────────────────────────────────────────────┐
   │ 授权中心 license-api / license-task             │
   │ 商店、授权管理、发行包下载   PostgreSQL  Redis    │
   └───────────────▲───────────────────────────────┘
                   │ HTTPS：激活、每 5 分钟校验、下载发行包
   ┌───────────────┴──────────────── 运营方 ─────────────────────┐
   │ 主控 cdn-master（同一个二进制，两个 systemd 服务）               │
   │   master-api：门户端口 443（管理端 /admin、用户端 /）            │
   │               节点通讯端口 18443（Agent、监控点）              │
   │   master-task：配置构建发布、DNS、证书、计费、授权校验、清理     │
   │   PostgreSQL 17   Redis   Elasticsearch 9                    │
   └──────▲──────────────────────▲──────────────────▲────────────┘
          │ HTTPS 节点协议         │ HTTPS 写日志       │ 监控点协议
   ┌──────┴──────────────────────┴───┐        ┌─────┴──────────┐
   │ 节点                              │        │ 监控点          │
   │  cdn-agent（Go）                  │        │ cdn-monitor（Go）│
   │  OpenResty + Lua（CC/WAF/ACL）    │        └────────────────┘
   │  Filebeat → Elasticsearch         │
   └──────────────▲────────────────────┘
                  │ 访客请求（DNS：客户域名 → 套餐 CNAME → 线路域名 → 节点 IP）
```

### 4.2 进程清单

| 进程 | 部署位置 | 职责 |
| --- | --- | --- |
| `cdn-master api` | 主控 | 门户与接口；节点、监控点接入；静态前端（内嵌） |
| `cdn-master task` | 主控 | Asynq 工作进程和定时任务（见第 6.5 节） |
| `cdn-license api` | 销售方 | 授权中心管理端、商店、授权客户端接口、发行包下载 |
| `cdn-license task` | 销售方 | 邮件发送、校验事件清理、订单超时 |
| `cdn-agent` | 节点 | 注册、心跳、任务、配置渲染与应用、计量上报、封禁执行、升级；本机 unix socket 服务供 Lua 调用 |
| OpenResty | 节点 | 七层与四层代理、缓存、Lua 安全模块 |
| Filebeat | 节点 | 把 OpenResty 输出的 JSON 日志写入 ES |
| `cdn-monitor` | 监控点 | 拉取探测目标，探测 HTTP、TCP、Ping，批量上报结果 |

### 4.3 关键数据流

1. **配置发布**：管理员或用户修改配置并写入数据库 → 同一事务写入“配置变更” outbox → `master-task` 合并 2 秒内的变更，为受影响节点构建新配置版本 → 节点心跳得知新版本 → 下载配置包 → 渲染、`openresty -t` 测试、重载、本机自检 → 回报“已应用”或“失败并已回退”。页面显示“已保存 / 发布中 / 部分失败 / 已生效”四种状态。
2. **计量**：Lua 按网站和分钟累计计数 → Agent 每 60 秒读取已结束分钟的计数，上报主控 → 主控按“节点、网站、分钟”幂等写入 PostgreSQL 用量表，同时写入 ES 分钟统计 → `master-task` 每分钟汇总到用户套餐，判断额度。
3. **日志**：OpenResty 把访问日志、WAF 日志写成 JSON 文件 → Filebeat 用节点专属的 ES API Key 直接写入 ES → 主控查询 ES 时一律附带归属用户条件。
4. **安全事件**：Lua 封禁 IP 时写入共享内存队列 → Agent 批量上报主控（主控保存当前生效封禁，用于解封）→ 同时写入 ES 历史。解封由主控下发任务到节点。
5. **DNS**：网站、线路、套餐、节点状态变化 → 写入 DNS outbox，带单调递增的 generation → `master-task` 调用服务商 API 写入并回读确认 → 旧 generation 的任务直接作废。
6. **授权**：`master-task` 每 5 分钟向授权中心校验，拿到新的签名凭据 → 主控根据凭据计算运行模式（正常 / 警告 / 只读）→ 写操作统一经过只读守卫。
7. **监控**：监控点拉取目标、探测、上报 → 主控按监控组规则判定 → 需要时生成 DNS 摘除或恢复任务 → 发送通知。

---

## 5. 仓库结构

GoWind 的后端结构是 `backend/app/{服务名}/service/internal/{data,server,service}`，接口定义在 `backend/api/protos/{服务名}/service/v1`，前端在 `frontend/admin/vue-vben`。新项目在它的基础上扩展：

```text
CDN-Go/
  AGENTS.md                      实现规则（内容取自本文第 0 节和第 6.8 节）
  third_party/licenses/          上游许可证（GoWind 的 MIT 许可证）
  docs/
    00_master-plan.md            本文的副本（M0-01 拷贝），此后以它为准
    UNKNOWN.md  progress.md  decisions/  specs/
    gowind/                      GoWind 上游文档（原样保留，供查阅）
  backend/                       Go 模块（来自 GoWind 的 backend）
    api/protos/
      admin/ identity/ ...       GoWind 原有服务定义
      cdn/admin/service/v1/      主控管理端接口
      cdn/user/service/v1/       主控用户端接口
      cdn/agent/service/v1/      节点协议
      cdn/monitor/service/v1/    监控点协议
      license/admin|store|client/service/v1/  授权中心
    app/
      admin/service/             主控服务（沿用 GoWind 目录名，减少改动；构建产物叫 cdn-master）
        internal/server  internal/service  internal/data
        internal/biz/            新增：业务规则（纯 Go，便于单元测试）
      license/service/           授权中心服务（复制 admin/service 的骨架后裁剪）
    pkg/
      （GoWind 原有包）
      licenseproto/              授权协议：签名、凭据格式、验签（两端共用）
      agentproto/                节点协议数据结构、请求签名（主控与 Agent 共用）
      configbundle/              配置包结构与摘要（主控与 Agent 共用）
      dnsprovider/               DNS 服务商接口与各家实现
      esx/                       ES 索引模板、写入与查询封装
      money/ units/ geo/         金额、流量带宽单位、IP 库读取
  agent/                         独立 Go 模块：cdn-agent（可从旧项目 cdn-node-agent 拷贝改造）
  monitor/                       独立 Go 模块：cdn-monitor（可从旧项目 cdn-ip-monitor 拷贝改造）
  edge/
    VERSION                      OpenResty 及依赖版本
    build/                       OpenResty、libinjection 构建脚本
    lua/cdn/                     Lua 模块（第 10.6 节）
    templates/                   nginx 配置模板（由 Agent 内嵌使用）
    pages/                       挑战页、错误页默认模板
    test/                        busted 单元测试与集成测试
  frontend/admin/vue-vben/       Vben 工作区（保持 GoWind 原路径，避免上游文档和各级 AGENTS.md 的相对路径失效）
    apps/admin  apps/user  apps/license   三个应用
    packages/cdn-api             由 Buf 生成的 TypeScript 接口客户端
  deploy/
    master/  node/  monitor/  license/   安装、升级、卸载、备份脚本与 systemd 单元
    release/                     发行包构建、签名、门禁脚本
  Makefile                       make check / make build / make release
```

GoWind 的 `vue-element` 和 `react` 两套前端、AI 模块在 M0 删除。多租户机制不拆除，但完全闲置：所有账号都属于 0 号租户（GoWind 的平台租户），不创建任何租户，规则见第 7.3 节 R-AUTH-07 到 R-AUTH-09（项目所有者 2026-10-03 确认，见 `docs/UNKNOWN.md` 的 U-001）。

---

## 6. 工程约定

### 6.1 后端分层

- `internal/service`：接口适配层。只做参数校验、身份取得、调用 biz、转换返回值。
- `internal/biz`：业务规则。不直接依赖 HTTP，依赖接口形式的仓储；本文所有 `R-xxx` 规则都在这里实现并有单元测试。
- `internal/data`：持久化（Ent）、Redis、ES、外部服务客户端。
- 跨服务共用的协议和算法放在 `backend/pkg/`。

### 6.2 接口约定

1. 路径前缀：管理端 `/api/admin/v1`，用户端 `/api/user/v1`，节点 `/agent/v1`（只在节点通讯端口），监控点 `/monitor/v1`（只在节点通讯端口），授权中心另见第 14 节。
2. 风格：沿用 GoWind 和 Kratos 的写法。接口在 proto 中定义并用 `google.api.http` 标注路径，由 Buf 生成 Go 代码、TypeScript 客户端和 OpenAPI 文档。
   - 资源的增删改查按 GoWind 的 CRUD 模式实现（见 `docs/gowind/crud_module_guide/`）：新增和修改的请求体包一层 `{ "data": {...} }`。
   - 业务动作（启用、停用、批量操作、审核等）定义为单独的 RPC，`body: "*"`，请求体不包 `data`，路径形如 `POST /api/admin/v1/sites/{id}/disable`、`POST /api/admin/v1/sites/batch-disable`。
3. JSON 字段名使用 protojson 默认的驼峰写法（例如 `pageSize`、`userPackageId`）；数据库列名用 snake_case。
4. 列表：使用 GoWind 的通用列表查询（见 `docs/gowind/list_query_rule.md`），请求参数为 `page`、`pageSize`、`query`（或 `filter`、`filterExpr`）、`orderBy`、`noPaging`、`fieldMask`，响应为 `{"items":[...],"total":123}`。本项目另加三条约束：
   - 每个列表接口在服务端声明允许筛选和排序的字段白名单，超出白名单的字段返回参数错误。
   - `pageSize` 最大 100；用户端禁止 `noPaging`。
   - 用户端的列表一律由服务端追加 `user_id = 当前用户` 条件，并且不允许客户端在 `query` 中出现 `userId`（第 6.4 节）。
5. 失败：使用 Kratos 错误格式，HTTP 状态码加响应体 `{"code":409,"reason":"SITE_DOMAIN_DUPLICATE","message":"域名已被其他网站使用","metadata":{...}}`。
   - `reason` 是稳定的英文大写业务错误码，前端据此显示文案；`message` 是默认中文提示。
   - 错误码按服务定义在 proto 枚举中（例如 `cdn_admin_error.proto`），写法与 GoWind 的 `admin_error.proto` 相同。
6. ID：
   - 本项目新建的表（`cdn_`、`lic_` 前缀）用 `bigint` 自增，proto 中用 `uint64`，protojson 会自动输出为字符串。
   - GoWind 自带的表（用户、角色、菜单、权限、日志等）保持上游的 32 位 ID，不做改造；新表引用它们时（例如 `user_id`）列类型用 `bigint`。
   - 前端类型生成器必须把所有 64 位整数字段（包括列表的 `total`、数组和 map 中的值）生成为 `string`，不得生成为 `number`。上游的 `protoc-gen-typescript-http` 目前生成为 `number`，在 M0-04 修正。
   - 列表的 `total` 是 64 位整数，接口返回十进制字符串；前端分页组件在确认处于安全整数范围后再转换为数字。
7. 时间：数据库用 `timestamptz` 存 UTC；proto 中用 `google.protobuf.Timestamp`，接口输出 RFC 3339 UTC 字符串；前端按部署配置的时区显示，默认 `Asia/Shanghai`。前端发送时间范围前先转换为 UTC。
8. 金额：数据库 `NUMERIC(20,6)`，接口用十进制字符串，例如 `"12.50"`。币种目前只有 USDT，显示两位小数。
9. 流量：内部一律用字节（int64）。显示时 1 KB = 1024 B，1 GB = 1024³ B，1 TB = 1024⁴ B。
10. 带宽：内部用 bit/s（int64）。显示时 1 Mbps = 10⁶ bit/s，1 Gbps = 10⁹ bit/s。
11. 幂等：创建订单、充值、提交交易哈希、购买套餐等写操作接受请求头 `Idempotency-Key`，同一用户、同一键 24 小时内返回第一次的结果。具体规则（项目所有者 2026-10-03 确认）：
    - 只有显式登记的业务动作启用幂等，不对所有写接口统一缓存。
    - 实现方式：HTTP 中间件只负责读取请求头并放入上下文；幂等检查是一个业务层函数，由业务在自己的数据库事务里调用，幂等记录与业务变更在同一事务中提交。不得做成在事务之外缓存响应的中间件。
    - 范围：同一服务、同一身份、同一个键在所有接口间共用。键相同但接口或规范化后的请求内容不同，返回 409 `IDEMPOTENCY_CONFLICT`；同一请求仍在执行中，返回 409 `IDEMPOTENCY_IN_PROGRESS`。
    - 只重放已提交的结果。事务回滚（包括余额不足之类的业务校验失败）不保存记录，允许用同一个键重试。
    - 重放前重新检查认证和授权。
12. 敏感字段（私钥、DNS 凭据、API Secret、激活码）只写不读：新增或修改时提交，查询时只返回“已设置”和末 4 位。

### 6.3 数据库约定

- 表名、列名用 snake_case；主控业务表统一前缀 `cdn_`，授权中心表前缀 `lic_`。
- 每张业务表有 `id`、`created_at`、`updated_at`；需要软删除的表有 `deleted_at`，唯一约束用部分唯一索引排除已删除行。
- 被多人编辑的配置表（网站、套餐方案、线路、规则组等）加 `revision` 列做乐观锁，修改时比对，不一致返回 `CONFLICT_REVISION`。
- 敏感字段加密保存：AES-256-GCM，随机 nonce，密文前缀带 `key_id`，支持两把密钥轮换。密钥文件在 `/opt/cdn-go/conf/keys/`，权限 0600，不进数据库。
- 迁移：
  - 开发时用 Ent 的版本化迁移和 Atlas 生成 SQL 迁移文件及 `atlas.sum`；历史迁移提交后只追加，不得改写。
  - 迁移文件用 `go:embed` 内嵌到 `cdn-master` 和 `cdn-license`，由 `migrate` 子命令执行：先校验 `atlas.sum`，再在一个事务中执行全部待执行迁移，任一失败整体回滚。客户机器上不安装 Atlas 命令行，既少一个依赖，也避免其官方二进制的许可证问题（在 M0-05 的决策记录中核实）。
  - 服务启动时发现有未执行的迁移，直接报错退出，不自动建表或修表。
  - 升级时先备份再执行迁移。

### 6.4 归属隔离

- 终端用户的资源（网站、转发、证书、用户 DNS API、规则、缓存任务、订单、日志查询、下载任务、消息、API Key）都有 `user_id`。
- 用户端的所有查询和修改都从已验证身份取得 `user_id`，忽略请求里的 `user_id`、`owner_id` 之类字段。
- 访问别人的资源一律返回 404（不暴露资源是否存在）。
- 导出、下载、异步任务的结果文件也要校验归属。
- 管理端可以查看全部用户；管理端的“归属用户”筛选用可搜索下拉框（按 ID、账号、昵称、邮箱、手机搜索）。

### 6.5 后台任务

- 需要可靠执行的动作（DNS、配置发布、证书签发、通知、解封、节点任务）一律先在同一数据库事务里写 outbox 记录，再由 `master-task` 执行。不能只靠内存或 Redis。
- 每个任务有幂等键、状态（`PENDING`、`RUNNING`、`RETRY`、`SUCCEEDED`、`FAILED`、`CANCELLED`）、尝试次数、下次执行时间、最后错误。
- 默认重试间隔：1 分钟、5 分钟、15 分钟、30 分钟，之后每 30 分钟一次，最长 24 小时后标记失败并告警（R-TASK-01）。
- 管理端“后台任务”页可以查看、取消未完成任务。

M2 计划 Q3（U-021，2026-10-18 项目所有者确认）：PENDING/RETRY 可原子取消；RUNNING 先记录取消请求并协作停止，确认停止后才转 CANCELLED，已完成的外部效果不宣称回滚，终态不改。任务依赖必须全部 SUCCEEDED，失败或取消依赖使子任务 CANCELLED 并记录原因；禁止依赖环。24 小时失败窗口从首次真实执行失败起算，依赖等待不计入，超过窗口转 FAILED 并发送一次去重告警。

主控定时任务清单：

| 任务 | 周期 |
| --- | --- |
| 授权校验 | 5 分钟 |
| 配置构建合并 | 2 秒防抖 |
| 用户套餐用量汇总与额度判断 | 1 分钟 |
| 套餐到期检查（到期停服、24 小时后删 CNAME） | 1 分钟 |
| 证书自动续期（到期前 30 天） | 1 小时 |
| WAF 订阅规则库拉取 | 按规则库设置，最短 5 分钟 |
| 监控判定 | 本轮分配结果提前到齐或轮次截止，每目标每轮结算一次（U-063） |
| ES 数据保留清理（通过 ILM，主控只同步保留天数） | 配置变化时 |
| 数据库备份 | 每天，保留 7 份（可配置） |
| 日志下载文件过期清理 | 1 小时 |
| 欠费检查 | 5 分钟 |

### 6.6 前端约定

- 三个 Vben 应用：`admin`（管理端）、`user`（用户端）、`license`（授权中心管理端与商店）。共用组件放 `packages/`。
- 接口客户端由 Buf 从 proto 生成，不手写请求类型。
- 每个列表页必须有：加载态、空态、错误态与重试、分页、刷新；每个写操作必须有成功或失败提示；危险操作必须二次确认，说明后果。
- 用户端不显示任何节点 IP、节点数量等基础设施信息。

### 6.7 测试约定

- 单元测试：按影响范围选择 Go 包及用例；全仓回归时使用 `go test ./...`。biz 层规则覆盖率目标 80% 以上，定向测试不能用缩小统计范围的覆盖率冒充整个 biz 包覆盖率。
- 集成测试：`testcontainers-go` 启动 PostgreSQL、Redis、ES、OpenResty；用 build tag `integration` 区分。
- Lua：busted 单元测试；Go 编写的集成测试驱动真实 OpenResty 加载配置包后发请求。
- 前端：`pnpm lint`、`pnpm typecheck`、组件测试；关键流程用 Playwright。
- 真实环境：按第 15.1 节当前发行的分组件交付矩阵，为纳入认证的每个系统准备干净虚拟机，跑安装、注册、建站、访问、升级、卸载；未来版本的兼容准入不自动计为实测认证。
- `make check` 必须包含：`go vet`、`golangci-lint`、`go test`、`buf lint`、`buf breaking`（M1 之后）、`pnpm lint`、`pnpm typecheck`（Vben 用 `pnpm run check:type`）、`pnpm test`、busted。

验证范围与运行时机（2026-10-21 项目所有者确认，适用于后续任务）：

| 阶段 | 要求 |
| --- | --- |
| 开发迭代 | 运行当前任务及受影响功能的定向单元、集成或页面测试；根据失败继续修复，不在每轮修改后重复全仓回归 |
| 任务提交前 | 根据文件改动、调用关系、共享契约和业务规则确定影响范围，覆盖本项新用例、直接调用方及相关已有回归；完成受影响模块的编译、静态检查，以及适用的生成一致性、API 兼容性、迁移和真实外部效果验证。所选检查全部通过即可满足本项验证要求，未触发下列条件时不强制 `make check` |
| 完整回归 | 里程碑验收、正式发布、改变跨模块公共底座，或无法可靠界定影响范围时，在最终候选代码上运行完整 `make check`；运行包、原生补丁、锁定运行依赖或 ES 等改动需要扩展矩阵时，按既定要求运行 `make check-full` |
| 纯文档变更 | 检查内容一致性、引用链接和 `git diff --check`，不运行与文档无关的构建、数据库或浏览器回归 |

跨模块公共底座包括共用协议/类型的语义或兼容性、认证授权及许可判定、签名加密/密钥轮换机制、通用中间件、迁移执行机制、代码生成器、构建和门禁工具链。单个资源新增接口、字段、表或权限点而未改变共用机制时，依据实际调用链选择相关测试，不仅因修改了 proto/schema/权限文件就触发完整回归。定向测试发现跨模块问题时扩大范围；所有者当轮明确要求的验证优先。

测试筛选必须实际命中用例，不能仅按本项任务前缀而漏掉受影响的旧用例，也不能将 `no tests to run`、跳过环境或未运行项记为通过。协议变更仍须验生成/兼容性，schema 变更仍须验空库、既有库升级及回滚/约束；有页面变更仍验证相关流程的加载、空态、错误、成功，涉及外部效果仍使用相应真实集成环境。规则覆盖、断言、固定工具链和失败处理要求不变。

每项验证记录写明影响范围及选择依据、原始命令、实际命中用例/结果、完整回归是否触发及原因、未运行项。完整日志落文件，交互中只读取失败与必要摘要；通过且代码未再变化的检查无需重复，修复后复跑失败项及受修复影响的检查。一次 `make check-full` 已覆盖的常规门禁不重复执行。既有 `make check`、`make check-full` 和 CI 配置保留，历史实际运行记录不因本次策略调整而改写。项目所有者 2026-12-23 确认：GitHub 检查工作流停用，不再作为推送、部署或任务完成的前提，验证在本机完成。

### 6.8 沿用 GoWind 的开发约定

GoWind 上游的开发指南保存在 `docs/gowind/UPSTREAM_AGENTS.md`，后端和 Vben 前端各自的指南在 `backend/AGENTS.md` 和 `frontend/admin/vue-vben/AGENTS.md`。上游文档已整体移到 `docs/gowind/`，上游文件里写的 `docs/xxx` 路径对应现在的 `docs/gowind/xxx`。与本文冲突时以本文为准，其余照上游执行。最需要注意的几条：

1. 不吞错。任何错误处理至少要记录原始错误或重新抛出；只给用户看提示文案不算处理。
2. Vben 的工具链版本已固定。不得把 catalog 中的精确版本改成 `^` 范围，不得顺手升级 vue、typescript、vue-tsc、pnpm。
3. 依赖注入是手写的 `wiring_*.go`，GoWind 已弃用 Wire，不要引入 Wire。
4. 后端代码生成优先用 `gow` 命令（`gow api`、`gow ent`、`gow run admin`），`gow` 不覆盖的才用 Makefile（`make ts`、`make openapi`、`make test`）。
5. 新增接口后要先 `make openapi` 再重启服务，并在管理页执行“接口同步”，否则新接口不在 Api 表中，会被权限闸门拒绝（403）。新菜单同理需要“菜单同步”。
6. 默认数据（管理员、角色、菜单、权限）由服务启动时在 Go 代码中播种（`pkg/constants/default_data.go`），不使用 SQL 种子脚本。上游播种的固定管理员密码只允许出现在本地开发环境；生产安装必须改为随机密码并强制首次修改（R-AUTH-05，第 15.2 节）。
7. 文本搜索条件用 `contains`，ID 类字段不参与模糊搜索。
8. 上游的“react 先行，再移植到 vue-vben”工序不适用于本项目：本项目只有 Vben 一套前端，直接在 Vben 实现。实现新页面前先读 `frontend/admin/vue-vben/AGENTS.md` 和 `docs/gowind/crud_module_guide/` 中的 Vben 部分。
9. Buf 检查（U-003，项目所有者 2026-10-03 确认）：
   - 保留 `STANDARD` 规则集。`RPC_REQUEST_RESPONSE_UNIQUE`、`RPC_REQUEST_STANDARD_NAME`、`RPC_RESPONSE_STANDARD_NAME` 三条在整个模块用 `except` 关闭，因为本项目沿用 GoWind 的写法：BFF 接口复用领域消息，列表请求统一用 `pagination.PagingRequest`，新接口同样如此。
   - 其余规则对新增的 `cdn/`、`license/` proto 严格执行。新枚举值带枚举名前缀，零值为 `*_UNSPECIFIED`，JSON 中输出带前缀的完整名称。
   - GoWind 保留的 proto 对 `ENUM_VALUE_PREFIX`、`ENUM_ZERO_VALUE_SUFFIX`、`ENUM_VALUE_UPPER_SNAKE_CASE`、`FIELD_LOWER_SNAKE_CASE` 用 `ignore_only` 逐个路径豁免，不改名，以免改变现有 JSON 字面值和 Go 字段名。不得整目录 `ignore`。`IMPORT_USED` 直接修复。
10. 前端检查（U-004，项目所有者 2026-10-03 确认）：
    - 保持现有 ESLint、Prettier、Stylelint 规则，不放宽、不加忽略注释。上游存量问题中能自动修复的，用 `pnpm run format` 一次性修复，单独提交，提交中不得夹带手工修改；其余手工修复。
    - 生成的 TypeScript 代码不参与 ESLint 和 Prettier，在忽略文件中只列出生成目录；它的正确性由“重新生成后无差异”的检查保证，不得手改生成文件。

---

## 7. 身份、权限与安全

### 7.1 身份类型

| 身份 | 使用位置 | 认证方式 |
| --- | --- | --- |
| 平台管理员 | 主控管理端 | 账号密码，可选 TOTP；JWT，受众 `cdn-admin` |
| 终端用户 | 主控用户端 | 邮箱或账号密码，可选 TOTP；JWT，受众 `cdn-user` |
| 节点 Agent | `/agent/v1` | 节点凭据加请求签名（第 10.4 节） |
| 监控点 | `/monitor/v1` | 监控点凭据加请求签名，与节点同一方案 |
| 运营方主控 | 授权中心客户端接口 | 实例凭据加请求签名（第 14.3 节） |
| 销售方管理员 | 授权中心管理端 | 账号密码加 TOTP（强制） |
| 商店客户 | 商店 | 邮箱密码，可选 TOTP |

管理员和终端用户都使用 GoWind 的用户体系，用 `user_type` 字段（`ADMIN`、`CUSTOMER`）区分，登录接口和令牌受众分开。用户端令牌访问管理端接口一律拒绝，反之亦然（R-AUTH-01）。

### 7.2 登录与账号

- 密码策略、图形验证码、登录失败限流（按 IP 和账号）、TOTP 沿用 GoWind 已有能力。
- TOTP：30 秒步长，6 位，允许前后各一个窗口；登录二次验证票据 5 分钟有效，最多尝试 5 次；关闭 TOTP 需要当前密码加有效动态码（R-AUTH-02）。
- 终端用户注册：管理端“系统配置 → 用户相关”可开关注册；开启时需要邮箱验证码（6 位，10 分钟有效，同一邮箱 60 秒内只能发一次）；新用户进入默认用户组（R-AUTH-03）。
- 找回密码：邮箱验证码重置（R-AUTH-04）。
- 手机号绑定和短信验证码：配置了短信服务商时才显示。
- 首次安装后的 `admin` 账号必须修改密码才能进入其他页面（R-AUTH-05）。

M2 计划 Q2（U-020，2026-10-18 项目所有者确认）：首次安装注册默认关闭；幂等播种一个默认用户组，原子切换且始终恰好一个。默认组或有成员的组不能删除（409），不自动迁移/删除客户；切换默认组不改变已有客户。停用客户只阻止登录并撤销会话，M2 不自动停网站或删除业务数据。新客户六类邮件/短信订阅默认均关闭，显式选择后保存；无渠道或联系人时不得宣称可送达。

邮箱身份与验证码（U-026，2026-10-18 项目所有者确认）：

- 自助注册通过验证码后，邮箱成为已验证的登录/找回身份。管理员创建客户所填邮箱初始未验证，客户可用账号密码登录，验证邮箱后才开放邮箱登录/找回。管理员修改客户邮箱立即撤销旧 EMAIL 登录/找回资格和既有会话，新邮箱未验证；不改变密码、TOTP 或启停状态。本人换绑要求当前密码和新邮箱验证码，成功前保留旧已验证邮箱，成功后同事务替换邮箱/凭据、失效旧验证码并撤销旧会话。客户端不得指定 verified、角色或他人归属。
- 注册、找回、绑定统一采用密码学随机 6 位码、10 分钟有效期、每码最多 5 次错误；第 5 次错误使码失效，正确码可在第 5 次提交成功。校验材料按门户、用途、规范化邮箱隔离，绑定另带已验证 user_id；同一门户同一邮箱跨用途共用 60 秒发送冷却。重新发码使同用途旧码立即失效，错误计次原子持久化；正确码与业务写入保证单次成功，事务失败不留部分账号或密码变更。邮箱重置不关闭 TOTP、不启用已停用账号。

### 7.3 权限

- Casbin 默认拒绝。每个接口在 proto 注解或路由表里声明权限点；没有声明、也没有标记为公开的路由，在 `make check` 的路由权限测试中直接失败（R-AUTH-06）。
- 非业务入口（U-005，项目所有者 2026-10-03 确认）：
  - Swagger UI 和 OpenAPI 文档不通过 HTTP 提供，删除 Swagger UI 注册和 `enable_swagger` 配置。内嵌的 `openapi.yaml` 只用于接口同步。
  - pprof 默认关闭，不注册在门户和节点通讯端口上。开启时单独监听 `127.0.0.1` 的独立端口（配置项，默认 `127.0.0.1:6060`），只能通过本机或 SSH 隧道访问，不进入门户路由登记表。启动时如果配置成非回环地址，直接报错退出。
  - SSE（`/events`）登记为 `admin` 门户，要求 `sys:access_backend` 权限，令牌只从 `Authorization` 头读取（不接受网址参数），并且只能订阅自己的消息流。
  - 路由完整性测试必须覆盖所有真实注册的 HTTP 处理器（包括不带方法声明的前缀路由），不能只依赖框架的路由遍历。
- 权限点命名：`cdn:{模块}:{动作}`，例如 `cdn:site:create`、`cdn:finance:approve`。
- 预置管理员角色：`super_admin`（全部）、`cdn_operator`（除财务审核和系统设置外的全部）、`cdn_finance`（财务与订单）、`cdn_viewer`（只读）。
- 终端用户只有一个角色 `cdn_customer`，只能访问 `/api/user/v1`。

M2 计划 Q1（U-019，2026-10-18 项目所有者确认）：既有 GoWind 账号初始化为 ADMIN；首次种子 admin 关联 super_admin，保留原权限 ID，不新建第二个管理员、不重置密码。platform:admin 仅作受保护内部兼容角色，不供普通新增或赋给客户。RBAC、系统权限、管理员账号、机器访问密钥等归入系统设置，仅 super_admin 管理；operator 管理客户/业务但不能提升自己或他人的管理员权限，finance 仅财务/订单加本人必要安全能力，viewer 仅查询加本人必要安全能力。客户只能有 cdn_customer；通用用户更新不得改变账号类型或挂入管理员角色。

U-027（2026-10-18 项目所有者确认，方案 1）：五个预置角色的权限集合由代码中的显式矩阵维护，前端只读，后端拒绝修改；名称、描述、排序继续可编辑。启动和接口/权限同步校准这些预置角色的权限关联，保留角色及权限 ID，不修改账号与角色的分配，也不覆盖自定义角色授权。后续里程碑新增能力必须显式加入矩阵；自定义角色继续按权限点编辑，super_admin 专属管理边界仍须强制执行。

单租户规则（项目所有者 2026-10-03 确认）：

- R-AUTH-07：管理员和终端用户的租户号都固定为 0，不创建任何租户。登录和刷新令牌时，账号的租户号不为 0 一律拒绝。这个判断集中写在一个函数里（例如 `backend/pkg/singletenant`），由登录和刷新流程调用。
- R-AUTH-08：在 0 号租户中，GoWind 的平台视角会跳过数据范围、字段权限和部分归属过滤（例如站内信收件箱在平台视角下不限定收件人）。因此：
  - 终端用户令牌不得访问 `/api/admin/v1` 和 GoWind 自带的任何接口。
  - 用户端需要的个人资料、登录日志、操作日志、消息等功能，都在 `/api/user/v1` 下单独实现，由服务端强制只返回当前用户的数据，不转调 GoWind 的管理接口。
  - 测试：用终端用户令牌逐一访问路由表中所有不属于 `/api/user/v1` 和公开接口的路由，结果全部为 401 或 403。
- R-AUTH-09：管理员角色只按权限点区分。
  - 关闭 GoWind 的租户管理、租户套餐、租户到期扫描。
  - 隐藏角色的“数据范围”和“字段权限”配置界面，因为在 0 号租户中它们不生效。
  - CDN 业务表不使用 GoWind 的租户字段和租户隐私策略，只按 `user_id` 隔离（第 6.4 节）。

### 7.4 安全基线

1. 主控门户强制 HTTPS（HTTP 只做跳转）；节点通讯端口用主控自建 CA 签发的证书，Agent 安装时固定 CA 指纹。
2. 所有外部地址（源站健康检查、WAF 订阅、Webhook）都要做 SSRF 防护：禁止内网、回环、链路本地地址（复用 GoWind 的 `pkg/netutil`）。
3. 节点 IP 访问主控门户返回 404；主控 IP 直接访问只开放节点通讯端口（R-SEC-01）。
4. 上传的证书和私钥只加密保存；接口不返回私钥和证书正文，只返回元数据。
5. 操作日志记录谁、何时、对什么资源做了什么，不记录敏感字段值。
6. 登录、注册、验证码都有速率限制。

M2 计划 Q7（U-025，2026-10-18 项目所有者确认）：生产门户只接受配置的域名；尚无公网 DNS 时使用显式配置的本地域名/hosts 或 SSH 隧道访问自签 HTTPS，不提供公网 IP 免校验的首次引导窗口。测试使用 .test 域名和临时 CA，不依赖真实域名。

U-029（2026-10-20 项目所有者确认，方案 1）：本地门户配置是实际准入域名的唯一来源，与 TLS 文件及监听地址一起由运维管理，并在 API 启动时严格校验。系统设置页只读展示实际生效的管理端/用户端域名，普通设置 API 拒绝修改这两个字段；站点名称、Logo、时区继续使用现有设置流程。保留数据库中的历史域名值，不删除或覆盖，不将其用于实际入口。修改域名须先准备覆盖新域名的证书、更新本地配置并重启 API；不自动申请证书、修改 DNS 或开放 IP 回退。

### 7.5 开放 API（不做）

项目所有者 2026-12-24 决定不做开放 API、API 密钥页和 API 文档页，R-API-01 随之取消；终端用户只通过用户端使用系统。

---

## 8. 数据模型

下面列出每张表的关键字段和约束。实现时可以增加辅助字段，但不能改变语义。通用字段（`id`、时间戳、`deleted_at`、`revision`）不再重复列出。

### 8.1 用户与系统

- `cdn_customer_profile`：`user_id`（GoWind 用户，一对一）、`user_group_id`、`status`（`ACTIVE`、`DISABLED`）、`remark`。余额不存字段，由流水合计得出。
- `cdn_user_group`：`name`、`is_default`、`remark`。用于营销规则定向和筛选。
- `cdn_setting`：`section`、`key`、`value_json`。分区：`site`（站点名称、Logo、门户域名）、`retention`（数据保留天数）、`user`（注册开关、默认用户组）、`mail`（SMTP）、`sms`、`notification`、`misc`。
- `cdn_announcement`：`title`、`content`、`link`、`popup`、`style`、`visible`、`sort`。
- `cdn_message`：`user_id`、`type`、`title`、`content`、`user_package_id`、`site_id`、`read_at`。
- `cdn_notification_subscription`：`user_id`、`message_type`、`email_enabled`、`sms_enabled`。消息类型固定 6 种：`PACKAGE_EXPIRY`（套餐到期）、`TRAFFIC_EXHAUSTED`（流量超限）、`PROTECTION_SWITCH`（防护切换）、`BANDWIDTH_EXCEEDED`（带宽超限）、`CONNECTION_EXCEEDED`（连接数超限）、`CERT_EXPIRY`（证书到期）。
- `cdn_notification_task`：事件幂等键、渠道、接收人、模板快照、状态、重试信息。
- `cdn_system_task`：后台任务（第 6.5 节字段）、`type`、`resource_type`、`resource_id`、`depends_on`、`priority`。
- `cdn_license_runtime`：单例。`deployment_id`、`instance_credential_ciphertext`、`grant_json`、`grant_signature`、`binding_generation`、`mode`、`last_check_at`、`last_error`。
- `cdn_license_event`：授权事件日志。

M2 计划 Q6（U-024，2026-10-18 项目所有者确认）：M2 不新增公告、客户消息、outbox、后台任务记录的自动删除；无已确认初值的保留设置显示未配置，仅接受显式正整数。不扩大已有审计归档和幂等清理范围；消息只提供已读，不提供用户删除或管理员批量清空；公告用显示开关控制，不联动永久清空消息。实际 ES ILM 保留设置同步、删除阶段与六类通知触发仍在 M8；M3 只初始化必要数据流及无删除阶段的 ILM，见 §11.2 / U-036。

### 8.2 区域、节点与线路

- `cdn_area`：`name`、`enabled`、`l2_probe_port`（默认 80）、`is_overseas`（默认 false，表示未标记海外，由管理员显式维护）、`sort`。
- `cdn_node`：`name`、`area_id`、`main_ip`、`type`（`L1`、`L2`）、`status`（`PENDING_INIT`、`ENABLED`、`DISABLED`、`DELETING`）、`bandwidth_limit_bps`（0 表示不限）、`monthly_traffic_limit_bytes`、`cache_dir`、`cache_max_size`、`log_dir`、`sort`、`remark`、`labels`（管理员维护的字符串集合，默认空，去首尾空白并去重，匹配区分大小写）、`deleted_at`。主 IP 由 Agent 配置显式提供，注册时校验并保存，不由接口顺序、连接来源或转发头推断；采集的其他 IP 不自动成为附加 IP（U-040，见 §10.3）。删除完成后设置 `deleted_at`，不物理删除；删除进行中仍占授权名额，版本/任务/用量/审计历史保留（U-033）。
- `cdn_node_ip`：附加 IP。`node_id`、`ip`、`enabled`、`sort`、`remark`。同一节点内唯一，且不能等于主 IP。
- `cdn_node_agent`：`node_id`、`installation_id`（唯一）、`registration_request_id`（唯一）、`credential_hash`、加密的节点 HMAC 验签密钥及吊销时间、`agent_version`、`openresty_version`、`capabilities`（字符串数组）、`supported_schema_versions`、采集 IP、最近已应用版本报告及指标、`os`、`arch`、`last_heartbeat_at`、`online`、`es_api_key_id`。验签密钥按 §6.3 加密并绑定节点/用途 AAD，纳入启动校验、两钥解密和轮换，不保存明文（U-030）；未知旧 schema 支持保持未报告，不凭空回填。在线状态按最后心跳的 60 秒边界计算，已应用报告不能替代配置发布状态。
- `cdn_install_token`：`token_hash`、`area_id`、`expires_at`、`consumed_at`、`consumed_node_id`，并记录签发时绑定的发行版本、节点制品签名清单摘要及所需文件白名单。白名单由主控按 §14.5 的可信本地目录和组件映射生成，不接受签发请求自带清单、公钥或任意文件名（U-039）。主控仅保存令牌哈希；安装意图/令牌不预建计数节点、不占节点名额，注册事务才创建待初始化节点。原令牌仅在签发时的安装参数中展示，查询不回显；待注册 Agent 本地加密保存的例外见 §10.3（U-031/U-033/U-038）。
- `cdn_line_group`：`name`、`area_id`、`resolve_label`（12 位小写字母数字，全局唯一，创建后不可改）、`l2_config_id`、`sort`、`remark`。套餐引用的启用准入取所属区域的 `enabled`（U-066）。
- `cdn_line_member`：`line_group_id`、`node_id`、`node_ip_id`（为空表示主 IP）、`ip_snapshot`、`dns_line`（内部线路代码，第 12.3 节）、`role`（`PRIMARY`、`BACKUP`）、`backup_default`（布尔）、`weight`（1 到 100）、`enabled`。唯一键：`(line_group_id, dns_line, node_id, node_ip_id)`。
- `cdn_l2_config`：`name`、`area_id`、`mode`（`CACHE_ONLY`、`GLOBAL`）、`load_method`（`ROUND_ROBIN`、`URL_HASH`）。
- `cdn_l2_member`：`l2_config_id`、`node_id`（必须是 L2 类型）、`weight`（默认 1，范围 1～100）、`condition_id`（可空，空即无条件）。同一节点经多个条件匹配时去重，权重冲突拒绝。
- `cdn_l2_condition`：`name`、`builtin`（内置“海外节点”，只读且不可删除）、`expression_json`（版本 1 的封闭 JSON DSL：L1 area_id 相等/集合包含、is_overseas 布尔相等、labels 包含任一/全部及 all/any 组合）。空条件和未知字段/操作拒绝，禁止任意 Lua，不从名称、地理库或采集 IP 推断条件。
- `cdn_node_config_state`：`node_id`、`desired_version`、`applied_version`、`status`（`SYNCED`、`PENDING`、`APPLYING`、`FAILED`）、`last_error`、`updated_at`。
- `cdn_node_config_version`：`node_id`、`version`（每节点递增）、`blob_sha256`、`schema_version`、`created_at`。每个节点保留最近 20 个版本作为常规历史窗口，另保留窗口外仍被当前期望、已应用及未完成应用/回退流程引用的版本，允许总数临时超过 20（U-041，2026-10-21 所有者确认方案 1）。引用解除后在后续清理中收敛；只删除窗口外且无受保护引用的版本，blob 仅在不再被任何保留版本引用时回收。正常构建不因保护旧版本而阻塞。
- `cdn_config_blob`：`sha256`（主键）、`size`、`content`（gzip 后的 JSON）。相同内容只存一份。
- `cdn_change_outbox`：配置变更事件（资源类型、资源 ID、原因、时间），由构建任务消费。
- `cdn_node_task`：下发给单个节点的任务（第 10.4 节类型），带租约、结果、错误。复用既有 outbox/SystemTask 的生命周期、租约和 revision；本表关联同一 outbox ID，保存所属节点、具体类型、绑定节点/任务 AAD 的加密结果及结果幂等元数据，不维护第二套任务状态。
- `cdn_node_upgrade_batch`、`cdn_node_upgrade_target`：节点升级批次和目标，记录阶段与结果。

### 8.3 监控

- `cdn_monitor_point`：`name`、`credential_hash`、`region_label`、`enabled`、`last_heartbeat_at`。
- `cdn_monitor_group`：`name`、`minimum_valid_points`（不小于 1）、`failure_ratio`（0 到 1）。组名由管理员定义，代码不得对任何组名做特殊处理（R-MON-01）。
- `cdn_monitor_point_group`：多对多。
- `cdn_monitor_policy`：适用范围（全局、区域、节点、IP）、`protocol`（`HTTP`、`HTTPS`、`TCP`、`PING`）、`port`、`path`、`host`、`expected_status`、`timeout_ms`、`interval_seconds`、`consecutive_threshold`、`action`（`NONE`、`PAUSE`）、`group_ids`。
- `cdn_monitor_target`：每个具体 IP 一个，`node_id`、`node_ip_id`、`policy_id`、`state`（`WAITING`、`INSUFFICIENT_POINTS`、`JUDGED_FAILED`、`HEALTHY`）、`consecutive_failures`、`consecutive_successes`、`pause_reasons`（`AVAILABILITY`、`BANDWIDTH` 的集合）。
- `cdn_monitor_switch_log`：每次摘除或恢复的记录（原因、IP、线路、DNS 结果）。
- 探测结果明细写 ES 索引 `cdn-monitor-result`。
- U-063：持久保存主控轮次/指派及版本、结果去重/结算事实、节点共享带宽样本与计数，以及监控期望/已应用路由状态/待收敛事实；明细仍写 `cdn-monitor-result`，不从 ES 历史峰值推算当前带宽。

### 8.4 DNS

- `cdn_dns_account`：`name`、`provider`（第 12.2 节代码）、`credentials_ciphertext`、`ttl`、`enabled`、`remark`。
- `cdn_root_domain`：`domain`（唯一）、`dns_account_id`、`zone_id`（服务商侧区域 ID）、`enabled`、`remark`。被套餐或线路引用后，`domain` 和 `dns_account_id` 不可修改（R-DNS-01）。
- `cdn_dns_record_task`：outbox。`kind`（`LINE_A`、`PACKAGE_CNAME`）、`fqdn`、`operation`（`UPSERT`、`DELETE`）、`generation`、`payload_json`、`dns_account_id_snapshot`、不可变的 provider/根域名 ID/完整名字/原生 zone ID 快照、状态与重试；不保存历史凭据（U-056）。
- `cdn_dns_record_state`：每个托管记录的期望 generation、已写入 generation、已回读 generation、最后错误、未解决写入意图/代次和已确认原生对象归属。取消/新代不清除不确定事实；无 ID 创建须按 U-057 显式确认恢复。
- `cdn_user_dns_api`：终端用户自己的 DNS API（用于证书 DNS-01 验证）。`user_id`、`provider`、`credentials_ciphertext`、`name`。

### 8.5 套餐

- `cdn_package_group`：`name`、`sort`、`visible`。只有没有任何方案引用的分组才可删除，停用方案同样计入引用（U-067）。
- `cdn_package_plan`：
  - 基本：`name`、`description`、`group_id`、`area_id`、`sale_scope`（`PUBLIC`、`ASSIGNED`）、`enabled`、`sort`。
  - 线路与域名：`line_group_id`（必填）、`backup_line_group_id`（可空）、`root_domain_id`（必填）。
  - 额度：`traffic_quota_bytes`（每个自然月的流量额度）、`bandwidth_limit_bps`、`connection_limit`、`domain_limit`、`root_domain_limit`、`nonstd_port_limit`、`stream_port_limit`、`cert_limit`（0 表示不限）。
  - U-085（2026-11-12，所有者确认方案 1）。基础方案和已售快照增加独立 `website_limit`。存量缺值与 0 均表示不限，正数限制归属该套餐的未删除网站数，停用网站计入。M6 建站使用同一字段。
  - 功能开关：`custom_cc_allowed`、`websocket`、`http3`、`waf`、`l2`。
  - 价格：`price_month`、`price_quarter`、`price_year`（为空表示不出售该周期）。
- `cdn_package_plan_assignment`：专属套餐分配给的用户（`plan_id`、`user_id`）。
- `cdn_upgrade_pack`：升级包。`name`、`type`（`TRAFFIC`、`DOMAIN`、`ROOT_DOMAIN`、`NONSTD_PORT`、`STREAM_PORT`、`CUSTOM_CC`）、`quantity`、`price`、`plan_ids`（为空表示所有套餐可用）、`enabled`。
- `cdn_traffic_pack`：流量包。`name`、`traffic_bytes`、`plan_ids`、`valid_days`、`price`、`enabled`。
- `cdn_user_package`：
  - 归属：`user_id`、`plan_id`、`name`（可自定义）。
  - 快照（购买时复制）：`plan_snapshot_json`（额度、功能、价格）、`line_group_id`、`backup_line_group_id`、`root_domain_id`、`root_domain`、`dns_account_id`。
  - CNAME：`cname_label`（12 位随机小写字母数字，唯一）、`cname_fqdn`（`label.root_domain`）、`line_fqdn`（`line.resolve_label.root_domain`）。
  - 时间：`started_at`、`expires_at`、`cname_delete_after`（到期后 24 小时）。
  - U-086。实际删除时刻 `deleted_at` 随删除事务写入，用于完整 UTC 分钟的历史重算截止。
  - 状态：`status`（`ACTIVE`、`EXPIRED`、`DISABLED`、`DELETED`）、`disable_reasons`（`ADMIN`、`EXPIRED`、`TRAFFIC_EXHAUSTED`、`ARREARS` 的集合）、`stop_on_exhausted`（额度耗尽是否停服，默认开）。
  - 用量：`used_bytes`（本自然月已用）、`current_month_start`（本月起点，部署时区的 1 日 0 点换算为 UTC）、`extra_quota_json`（升级包累加的额度）。
- `cdn_user_package_term`：计费期，用于套餐变更时折算剩余价值。`user_package_id`、`order_id`、`source`（`NEW`、`RENEW`、`CHANGE`、`ADMIN`）、`starts_at`、`ends_at`、`amount`（该期计入的金额）、`closed_at`（被套餐变更提前结束的时间）。
- `cdn_package_change`：套餐变更记录。`user_package_id`、`order_id`、`from_plan_id`、`to_plan_id`、`remaining_value`、`new_cost`、`charged_amount`、`refunded_amount`、`waived`（管理员免收差价）、`line_changed`、`status`（`PUBLISHING`、`SWITCHING_DNS`、`DRAINING`、`COMPLETED`、`FAILED`）、`operator_id`、`last_error`。
- `cdn_user_upgrade_pack`、`cdn_user_traffic_pack`：已售升级包和流量包，固定归属用户和一个已售套餐，保留购买时的权益及目录关联。升级包使用所属套餐的有效期，流量包保存自己的剩余流量、购买和到期时间（U-069）。
- `cdn_marketing_rule`：`name`、`user_group_ids`（空表示不限定用户组）、`category`（`NEW`、`RENEW`、`UPGRADE_PACK`、`TRAFFIC_PACK`）、`discount_type`（`PERCENT`、`AMOUNT`）、`discount_value`、`duration`（可空，仅新购及续费可限定套餐计费周期）、`starts_at`、`ends_at`、`priority`、`enabled`（U-072）。
- `cdn_coupon`：`code`（去除首尾空白、大小写等价、规范化后全局唯一，已有使用记录后不可更改）、`discount_type`、`discount_value`、`min_amount`、`total_limit`、`per_user_limit`、`categories`（空表示四种购买类别均可用）、`plan_ids`（空表示不限定套餐方案）、`starts_at`、`ends_at`、`enabled`（U-071、U-072）。
- `cdn_coupon_usage`：`coupon_id`、`user_id`、`order_id`。

### 8.6 财务

- `cdn_payment_wallet`：`name`、`currency`（`USDT`）、`network`（`TRC20`）、`address`（TRON Base58Check 校验）、`enabled`。不保存私钥。
- `cdn_order`：
  - `order_no`（唯一）、`user_id`、`type`（`RECHARGE`、`PACKAGE_NEW`、`PACKAGE_RENEW`、`PACKAGE_CHANGE`、`UPGRADE_PACK`、`TRAFFIC_PACK`、`ADMIN_ASSIGN`、`RECEIVABLE`）、`status`、`original_amount`、`discount_amount`、`payable_amount`、`payment_method`（`BALANCE`、`USDT_TRANSFER`、`NONE`）、`snapshot_json`（商品、周期、优惠）、`remark`、`paid_at`。
  - USDT 充值专用：`wallet_snapshot_json`、`tx_hash`、`received_amount`、`reviewed_by`、`reviewed_at`、`review_note`。
  - 部分唯一索引：`(network, tx_hash) WHERE status = 'APPROVED'`，同一网络的同一交易只能确认一次。
- `cdn_balance_txn`：余额流水。`user_id`、`amount`（正为入账、负为扣款）、`type`、`order_id`、`idempotency_key`（唯一）、`remark`、`operator_id`。余额等于该用户全部流水之和（R-FIN-01）。
- `cdn_receivable`：应收款（用于欠费）。`user_id`、`amount`、`due_at`、`settled_at`、`source`、`remark`。

### 8.7 网站

- `cdn_site_group`：`user_id`、`name`。
- `cdn_site`：`user_id`、`user_package_id`（必填）、`group_id`、`status`（`ENABLED`、`DISABLED`）、`disable_reasons`（`ADMIN_LOCK`、`USER`、`PACKAGE_EXPIRED`、`TRAFFIC_EXHAUSTED`、`ARREARS`）、`http_enabled`、`http_ports`（int 数组）、`https_enabled`、`https_ports`、`certificate_id`、`cc_rule_group_id`、`acl_id`、`l2_config_id`（仅管理员可设）、`settings`（JSONB，第 9.9 节各分段）、`settings_schema_version`、`remark`。
- `cdn_site_domain`：`site_id`、`domain`（小写、Punycode）、`is_wildcard`。部分唯一索引：未删除网站中域名全局唯一（R-SITE-01）。
- `cdn_site_default`：默认配置。`scope`（`GLOBAL`、`AREA`、`USER`）、`scope_id`、`settings`（JSONB）。新建网站时把默认配置**复制**进网站，之后修改默认配置不影响已有网站（R-SITE-02）。

### 8.8 证书

- `cdn_certificate`：`user_id`、`name`、`type`（`UPLOAD`、`LETSENCRYPT`、`ZEROSSL`）、`domains`（数组）、`auto_renew`、`dns_api_ref`（用户 DNS API 或运营方 DNS 账号，可空）、`status`（`PENDING`、`ISSUING`、`VALID`、`EXPIRING`、`EXPIRED`、`FAILED`）、`not_before`、`not_after`、`issuer`、`fingerprint`、`site_bound_auto`（一键申请生成的）、`last_error`。
- `cdn_certificate_material`：`certificate_id`、`slot`（`ACTIVE`、`CANDIDATE`、`PREVIOUS`）、`cert_pem_ciphertext`、`key_pem_ciphertext`、`generation`。续期失败不得覆盖仍有效的 `ACTIVE`（R-CERT-01）。
- `cdn_acme_account`：每种 CA 一个账号，`ca`、`email`、`key_ciphertext`、`registration_json`。

### 8.9 刷新预热

- `cdn_cache_task`：`user_id`、`type`（`PURGE_URL`、`PURGE_DIR`、`PRELOAD_URL`）、`targets`（文本数组）、`status`、`node_total`、`node_done`、`node_failed`。
- `cdn_cache_quota_usage`：`user_id`、`date`、`type`、`count`。

### 8.10 安全规则

- `cdn_cc_matcher`：`user_id`（为空表示系统级）、`name`、`conditions_json`（数组，每项为 `field`、`key`（请求头名等）、`op`、`values`）。
- `cdn_cc_filter`：`user_id`（为空表示系统级）、`name`、`type`（第 9.12 节 11 种）、`params_json`（统计周期、阈值、允许失败次数、URL 鉴权参数等）。
- `cdn_cc_rule_group`：`user_id`（为空表示系统级）、`name`、`builtin_code`（内置规则组代码，可空）、`visible`、`enabled`、`sort`。
- `cdn_cc_rule`：`rule_group_id`、`matcher_id`、`filter1_id`、`filter2_id`（可空）、`action`（`BLOCK`、`LOG`）、`match_mode`（`CONTINUE`、`STOP`）、`enabled`、`sort`。
- `cdn_acl`：`user_id`、`name`、`default_action`（`ALLOW`、`DENY`）、`enabled`、`remark`。
- `cdn_acl_rule`：`acl_id`、`conditions_json`、`action`（`ALLOW`、`DENY`）、`sort`。
- `cdn_waf_library`：`user_id`（为空表示全局）、`name`、`remark`、`scope`（`GLOBAL`、`USER`）、`subscription_url`、`subscription_interval_minutes`（5 到 10080，默认 360）、`last_synced_at`、`last_sync_error`、`builtin_code`（预置规则库）。
- `cdn_waf_rule`：`library_id`、`external_id`（订阅规则的 ID）、`name`、`enabled`、`action`（`PASS`、`OBSERVE`、`PROTECT`）、`action_config_json`（状态码 403、404、444，或 301、302、307 加地址）、`matcher_groups_json`、`sort`、`source`（`MANUAL`、`SUBSCRIPTION`）。
- `cdn_active_ban`：当前生效的封禁。`scope`（`SITE`、`GLOBAL`）、`site_id`、`ip`、`reason`（`CC`、`WAF`、`ACL_MANUAL`）、`rule_ref`、`node_ids`、`banned_at`、`expires_at`。历史写 ES。
- `cdn_unblock_task`：解封任务（IP 或整站），下发到节点。

### 8.11 四层转发

- `cdn_stream_group`：`user_id`、`name`。
- `cdn_stream`：`user_id`、`user_package_id`、`group_id`、`listens`（数组，每项 `port` 和 `protocol` 为 `TCP` 或 `UDP`）、`origins`（数组，`ip`、`port`、`weight`）、`balance`（`ROUND_ROBIN`、`HASH_CLIENT_IP`）、`proxy_protocol`、`conn_limit_per_ip`、`acl_ip_rules`、`status`、`disable_reasons`、`remark`。
- 部分唯一索引保证 `(protocol, port)` 在未删除转发中全局唯一；TCP 端口不得与任何网站的 HTTP 或 HTTPS 端口重叠（R-STREAM-01）。

### 8.12 全局配置

- `cdn_scoped_setting`：`category`（`FIREWALL_CC`、`FIREWALL_WAF`、`NGINX`、`ERROR_PAGE`）、`scope`（`GLOBAL`、`AREA`、`NODE`）、`scope_id`、`values_json`。运行时按“全局 → 区域 → 节点”逐层覆盖，节点覆盖优先（R-CFG-01）。
- `cdn_resource_limit`：`scope`（`GLOBAL`、`AREA`）、`scope_id`、`values_json`（第 9.16 节字段）。资源限额只按“全局 → 区域”覆盖，不增加节点层级；Nginx/错误页继续按“全局 → 区域 → 节点”覆盖（M3 Q5 / U-034，2026-10-21 项目所有者确认）。

### 8.13 用量与统计

- `cdn_usage_minute`：`node_id`、`site_id` 或 `stream_id`、`minute`（UTC 整分钟）、`requests`、`body_bytes_out`、`bytes_out`、`bytes_in`、`origin_bytes`、`cache_hits`、`status_2xx`/`3xx`/`4xx`/`5xx`、`blocked`、`peak_connections`。主键 `(node_id, resource_type, resource_id, minute)`，重复上报覆盖而不是累加（R-USE-01）。保留 400 天。
- U-043（2026-10-21 所有者确认方案 1）：`body_bytes_out` 是排除停服/挑战/拦截的计费字节，实际传输统计独立保留；HTTP 请求及 Stream 会话按结束时刻的 UTC 分钟归属，长请求/会话不拆分中途字节，额度可见性会延后，跨计费月也按结束月份归属。完整计量口径见 §10.9。
- U-077（2026-11-12，所有者确认方案 1）。用资源在归属 UTC 分钟最后一刻的有效绑定确定整分钟的用户和套餐。首条可证实的归属与逻辑行在 PostgreSQL 同事务固定，覆盖该键时沿用。历史缺失归属时仅按可证实的历史绑定补齐。无法核对的行保留原始数据并标明待核对，暂不计入套餐扣减。M5-07 用受控归属源验证，M6 接入真实绑定记录。
- `cdn_usage_package_minute`：按用户套餐汇总的分钟用量，计费和用量查询使用。
- ES 中的分钟统计用于图表；PostgreSQL 中的用量是计费依据，两者来源相同。

### 8.14 授权中心（独立数据库）

见第 14 节。

---

## 9. 功能模块规格

每个模块写明管理端、用户端的功能和关键规则。界面字段和交互细节以 CDN-Rj 的 `02`、`03` 号文档和 CDNFly 对应文档为参考，第 18 节有对照表。

### 9.1 服务概览

- **管理端**：网络概览（带宽、流量、请求数、命中率）、运营概览（用户数、今日新增、已售套餐数、网站数、转发数、证书数）、系统状态（主控版本、授权状态与到期时间、节点总数与在线数、ES 和数据库状态）、趋势图、TOP10（网站、用户）。
- **用户端**：问候、余额、套餐流量使用、公告、网络概览、TOP10 网站。不显示任何节点信息。
- 项目所有者 2026-12-22 补充（对齐所提供的参考界面功能，见 [M8 计划](plans/M8.md)）：网络概览含带宽峰值、请求数、总流量、拉黑 IP 数及较昨日同期；监控趋势按同四项切换；TOP10 分域名、URL、IP、国家（近 30 分钟）。管理端另有运营数据（按天的注册用户、开通套餐、充值金额）、账号信息与最近登录、系统状态、系统授权、使用统计；用户端另有最近登录与 IP、使用统计。网络概览与趋势读 PostgreSQL 分钟用量。管理端首页对后台任务失败的提醒只算最近 24 小时内失败的任务（项目所有者 2026-12-22 确认），历史记录在后台任务页。
- 规则：
  - R-OV-01：在线节点必须同时满足“节点启用、Agent 在线、最近 60 秒内有心跳”；离线节点只统计“已启用但不满足在线条件”的节点；禁用和待初始化节点既不算在线也不算离线。
  - R-OV-02：疑似攻击的判定条件是存在拦截事件，或峰值 QPS 达到管理员设置的阈值（默认 200）。
  - R-OV-03：时间范围支持近 5 分钟、近 30 分钟、近 1 小时、今天、昨天、近 7 天、近 30 天、自定义。

### 9.2 节点管理

- **节点列表**：新增时选择区域，仅创建安装意图/令牌及安装参数，不预建正式节点、不占授权名额；注册事务创建待初始化节点后才计数（U-033）。M3-01 先展示参数及未就绪状态，M3-10 接通安装脚本和完整命令，按实际部署引导条件显示就绪；这不代表真实 VM 或任务验收完成（U-037，2026-10-24 所有者授权先补齐安装页）。支持启用、禁用、删除、编辑（名称、区域、类型、带宽上限、月流量上限、缓存目录与大小、日志目录、排序、备注）、附加 IP（一行一个，IPv4 校验，去重）、搜索（ID、IP、名称）。
- **待初始化**：Agent 注册成功后进入此列表；“初始化”选择区域、类型后变为启用；“替换节点”选择一个旧节点，新节点接管旧节点在所有线路中的成员身份，旧节点进入删除流程。
- **区域管理**：增删改区域。区域被节点、线路或套餐引用时不可删除。
- 规则：
  - R-NODE-01：一台服务器只对应一个节点和一个 Agent；附加 IP 不单独安装 Agent。
  - R-NODE-02：禁用节点时，先停止向它下发配置和任务，再把它所有 IP 从线路 DNS 摘除；服务商回读确认后才算完成，禁用完成时吊销 ES API Key。禁用时保存线路成员快照，启用时恢复一次快照、先同步全量配置，签发新的 ES API Key 后再恢复 DNS，旧 Key 不复活（U-033）。
  - R-NODE-03：删除节点与禁用前半段相同，摘除完成后吊销 Agent 凭据和 ES API Key，不可恢复。完成后软删除并释放授权名额，版本/任务/用量/审计历史保留；删除进行中继续计数，不新增物理清理任务（U-033）。
  - R-NODE-04：附加 IP 存在线路成员或未完成的 DNS 任务时不允许删除，并提示先解除；只有监控配置时可以删除，监控目标一起软删除，历史记录保留。
  - R-NODE-05：Agent 心跳超过 60 秒视为离线；有未应用配置版本时显示“离线待同步”。
  - R-NODE-06：节点数量受授权中的节点上限约束（第 14.2 节）。
  - R-NODE-08（项目所有者 2026-12-24 要求）：已装节点可更换发布公钥。只允许签名变化，组件名、版本、摘要必须与节点现有记录一致，任一组件验签失败则不改动；见 `docs/specs/node-install.md`。
- **节点升级**（R-NODE-07，M3 Q6 / U-035，2026-10-21 项目所有者确认）：选择节点和已签名 Agent 版本，提交时固定原目标集；先升级 1 台金丝雀，其健康确认后再连续观察 5 分钟。后续每批大小为 `min(20, max(1, ceil(原目标总数 × 20%)))`，依次推进剩余目标。每台从执行起 5 分钟内未收到目标版本及本机健康确认即失败，此超时与金丝雀观察时间分别计算。开跑前目标离线则拒绝该升级计划，不静默剔除；运行期间失败、超时或离线按失败收敛，立即停止后批并自动回退失败节点。M3-08 交付 Agent 升级，Edge 管理升级明确未支持；后续开放须另行确认包、自检和回退验收，不因协议列有 `UPGRADE_EDGE` 就宣称已支持。

Agent 在线升级版本准入（U-046，2026-10-22 项目所有者确认方案 1）：当前实际运行的 Agent 版本、目标节点清单版本及其 `minimum_upgrade_version` 均须为严格 SemVer 2.0.0，不带 `v` 前缀；按数字及预发行优先级比较，构建元数据不影响排序，要求 `minimum_upgrade_version <= current_agent_version < target_version`。同版、降级、低于最低来源及不可比较均拒绝；固定目标集中任一节点不满足则整项拒绝，不静默剔除。提交和执行前分别复核并保存版本快照。目标清单版本也是预期 Agent 程序版本，验签/摘要通过后切换前检查候选程序 `--version` 精确一致，重启健康回报再次确认目标版本；主控自身或安装时绑定的发行版本不代替实际 Agent 来源版本。自动回退到本次保存的上一稳定版本不受向前升级及最低来源限制，仍校验保存制品完整性并保留原身份，不开放任意降级入口。版本准入集中为独立函数，不改变 v1 发行协议既有安全标识规则；非 SemVer 发行仍沿用安装/下载规则，不能通过在线升级入口执行。

节点替换不享有临时超额资格：新节点必须先有注册名额，名额已满时明确拒绝，由所有者调整授权或先完成旧节点删除；不能在计数中先排除仍未删除的旧节点（M3 Q4 / U-033，2026-10-21 项目所有者确认）。DNS/监控后续接入边界见 §16 的 M3 / U-037；存在 DNS 引用但适配器不可用时阻塞生命周期，不能伪造回读成功。

替换成员映射（U-045，2026-10-22 所有者确认方案 1）：旧主 IP 固定映射到新主 IP；每个被接管成员或保存快照引用的旧附加 IP，必须由管理员显式、一对一映射到新节点已有的不同附加 IP。一个旧 IP 在所有线路/DNS 线路使用同一映射，保留成员角色、备用默认标记、权重及启用状态，仅替换归属、IP 身份和地址快照；未被引用的旧附加 IP 无需映射。不自动合并成员、搬移地址或创建附加 IP。在摘除旧 DNS 或转移成员前完整校验，并在执行时复核；映射缺失、目标复用、归属变化或目标成员冲突时整项拒绝，不改旧成员/DNS。附加 IP 不足时先补齐真实可用地址或显式解除旧成员再重试。U-033 的容量/删除/Key 时序和 U-037 的 DNS 接入边界保持。


禁用期间成员保护（U-061，2026-10-25 所有者确认方案 1）：生命周期未完成时拒绝受控节点的成员变更；节点禁用完成但仍为 DISABLED 时，禁止为它新增、修改或移除线路成员，禁止删除包含受保护成员或未消费恢复快照引用的线路组。按实际成员差异校验，全量保存中未改变的保护行不阻挡同组其他节点编辑；不影响保护的名称、排序、备注可修改。页面/API 提示先启用节点再编辑；启用恢复该次原快照一次，全量配置/新 ES Key 后恢复 DNS，成功后解除保护，历史快照不改写。恢复前复核成员身份、U-059 和全部实际 zone 能力；DELETE 可按 R-NODE-03 在摘除回读后解除成员/恢复引用，REPLACE 沿用 U-045，不要求先启用；受快照引用的附加 IP 保持删除保护。保护集中为独立函数，不由普通成员接口绕过。

### 9.3 线路分组

- 新增分组：名称、区域、解析标签（留空随机生成 12 位小写字母数字；自定义时必须是合法 DNS 标签，不含点号）、L2 配置。解析标签创建后不可修改（R-LINE-01）。
- **配置解析**：左侧为未加入的 IP（各节点主 IP 和附加 IP），右侧为已加入的 IP；顶部选择 DNS 线路（第 12.3 节）；支持批量添加、批量移除、设为备用、设为备用默认解析、设置权重。
- 规则：
  - R-LINE-02：同一线路里，只要某条 DNS 线路上还有一个可用的主用 IP，就不发布该 DNS 线路上的备用 IP；可用主用 IP 为零时才发布备用 IP，主用恢复后撤出备用。
  - R-LINE-03：“默认”线路上的 IP 全部不可用时，把标记为“备用默认解析”的 IP 发布到默认线路，保证所有地区都有解析。
  - R-LINE-04：DNS 服务商不支持某条 DNS 线路时，保存时直接报错，不允许保存后再失败。
  - R-LINE-05：同一线路被多个套餐根域名使用时，每个根域名下各维护一组 `resolve_label.根域名` 的 A 记录，成员、DNS 线路和权重保持一致。
  - R-LINE-06：线路被套餐方案引用时不可删除。
- 线路列表显示：ID、名称、区域、解析标签、成员统计（各 DNS 线路的主用、备用数量）、L2 配置、排序。

无根域名引用时的保存与校验（U-058，2026-10-25 所有者确认方案 1）：没有实际引用时，允许保存内部合法的成员、DNS 线路及权重配置，仍核验节点/IP、归属、唯一性、revision 和已定规则；API/页面明确为“未绑定根域名，待服务商校验”，不宣称 DEFAULT 或内部目录中的线路已获服务商支持。此时不发布 DNS、不创建记录 outbox、不选择任意账号/zone 代替目标，也不新增人工线路-根域名绑定或演示套餐。有实际引用时，保存前逐一核验全部目标 zone 的当前线路/权重能力；首次建立实际引用也须先通过同样校验，任一不支持或无法核实时整项拒绝，失败不产生可发布引用或 DNS 任务。目标解析及能力校验集中为独立函数，生产引用在 M5 接入前确实为空，有目标夹具不转成生产绑定。

引用保护、能力校验与发布（U-066，2026-11-10 所有者确认方案 1）。套餐方案中的主、备线路及根域名是实际引用，参与删除和不可变字段保护以及后续线路成员保存的逐 zone 能力校验。DNS 发布单独查询实际发布目标，购买或管理员开通产生真实快照后按 R-PKG-02 维护主线路 A 记录。仅有方案引用的目标在保存方案、变更专属购买资格、编辑线路成员及监控重算时均无 A/CNAME 任务。跨线路变更按 R-PKG-20 的阶段扩展发布目标，到期清理按 R-PKG-06 仅处理套餐 CNAME。

备用默认权重与去重（U-059，2026-10-25 所有者确认方案 1）：同一线路组内，启用且标记备用默认的成员按具体 IP 身份（节点 ID + 主/附加 IP 身份）核验权重一致性，不因暂时健康或暂停状态忽略冲突。新增、批量修改、重新启用、快照恢复或替换出现冲突时，在任何 DNS 效果前整项拒绝；无实际根域名引用时同样校验。实际回退仍按既定可用条件筛选，同一 IP 只发布一个 DEFAULT 期望值并使用一致权重；不取第一条、不累加，不合并或改写原成员/线路配置。未参与备用默认的跨线路成员仍可独立设置权重；已有冲突数据须停止发布并报错。冲突校验和回退归一集中为独立函数。

无权重服务商（U-060，2026-10-25 所有者确认方案 1）：成员新增省略权重时默认 1，范围仍为 1～100。无实际引用时按 U-058 保存内部合法配置并待校验；有实际目标时逐 zone 核验，若服务商不支持权重，该组全部已配置成员（含禁用/暂不可用者）须为 1，非 1 在保存、首次引用、恢复或替换的 DNS 效果前整项拒绝。无权重目标按普通解析发布，明确省略原生 `Record.Weight`，API/页面不宣称支持权重或精确流量比例；有权重目标仍显式传入 1～100，遵守真实套餐及 U-054 权重组前提。不同目标不改写成员配置，任一目标不满足即整项拒绝；独立校验/投影函数落实，不放宽底层 Provider/DNSRepo 拒绝规则，不引入负载均衡资源或隐式操作整组开关。

### 9.4 L2 回源

- **L2 配置**：名称、区域、模式（`CACHE_ONLY` 只有命中缓存规则的请求走 L2，`GLOBAL` 全部请求走 L2）、负载方式（轮询或 URL 哈希）。
- **配置节点**：从 L2 类型的节点中批量加入，设置权重和条件。
- **L2 条件**：内置“海外节点”条件（L1 节点所在区域被标记为海外时选择该 L2）；可自定义条件。
- 线路选择 L2 配置；套餐开启 L2 权限后，使用该套餐的网站才走 L2；管理员可以给单个网站指定 L2 配置。
- 规则：
  - R-L2-01：L1 节点每 10 秒对每个 L2 做 TCP 探测（端口取区域设置，默认 80）；连续 3 次失败停用该 L2，连续 3 次成功恢复。全部 L2 不可用时直接回源。
  - R-L2-02：响应头 `X-Cache-Status` 标明命中层级，例如 `HIT from L2:8, MISS from L1:7`；`Via` 记录经过的节点，例如 `L1:7, L2:8`。
  - R-L2-03：L1 连接 L2 使用该 L2 节点的主 IP。四层转发不支持 L2。
  - R-L2-04（项目所有者 2026-12-24 确认）：线路把成员发布给访客，L2 节点只接受 L1 回源，两者不重叠。线路中的节点不能改为 L2（编辑、初始化、替换旧节点三处一致拒绝），L2 节点不能加入线路；此前已重叠的可以移出。

U-065 已确认整套方案 1（2026-11-03）：

- 条件只读取管理员显式维护的区域海外标记和节点标签，表达式遵守 §8.2 的版本化字段/操作白名单。先求所有匹配的有条件成员，有匹配时只使用这组；无匹配才使用无条件成员。之后过滤不可用节点并按权重选择；已选条件池全不可用直接回源，不跨池退无条件成员。同一节点去重、权重冲突拒绝，引用变更经事务/revision 校验且不自动删除关联配置。
- URL_HASH 的身份由原请求协议、规范 Host、实际网站入口端口、原始 path+query 组成；不解码转义、不重排参数，不随缓存“忽略 URL 参数”改变。相同候选池/权重及 URL 在不同 L1/worker 上选择一致；具体算法为独立函数并有固定向量，候选变化后不承诺仍映射到旧节点。
- CACHE_ONLY 复用请求缓存决策：GET/HEAD、命中首个正向缓存规则且未触发请求侧不缓存条件时，代理请求可选 L2；L1 本地 HIT 直接返回。响应后发现不可缓存不追溯改变已发生的选路。GLOBAL 对所有需要代理且已通过原有权限/安全判断的网站请求选择 L2。M4 只交付两层运行时必需的严格源站/缓存子契约和受控 fixture，M5/M6 接正式套餐/网站资源，生产无网站仍下发真实空集合，不把测试 TTL/缓存键变为隐式默认。

### 9.5 DNS 配置

- **DNS 账号**：服务商、名称、凭据（只写）、TTL、启用；“测试连接”调用服务商只读接口验证凭据。
- **根域名**：选择 DNS 账号，填写根域名，系统查询服务商确认该区域存在并保存 `zone_id`。
- **记录核对**：对某个根域名调用服务商只读接口列出 CNAME 和 A 记录，与系统期望比对，结果分四类：`REFERENCED`（一致）、`REPAIR_ADD`（缺失，可补齐）、`REPAIR_UPDATE`（目标不一致）、`ORPHAN_CANDIDATE`（系统没有引用）。
- **DNS 错误**：列出失败的 DNS 任务及错误原因，可重试。
- 规则：
  - R-DNS-02：核对本身不得写入或删除任何记录。
  - R-DNS-03：“补齐”只处理 `REPAIR_ADD`：再次确认同名记录不存在后才新增，并读回验证；已存在同名记录时拒绝覆盖。`REPAIR_UPDATE` 由管理员确认后才覆盖。
  - R-DNS-04：孤儿候选默认不勾选，必须逐项勾选；删除前再次精确查询，只有恰好一条且带服务商记录 ID 时才删除并读回确认。
  - R-DNS-05：DNS 写入必须带上根域名对应的区域，不能按域名后两段猜测，这样 `example.co.uk` 之类的多段后缀也能正确处理。
  - R-DNS-06：DNS 账号被根域名或用户套餐快照引用时不可删除。
  - R-DNS-07：每次写入后必须读回确认才算成功；generation 落后的任务直接作废。

原生对象及操作边界按 U-054 / §12.1：多值记录集不摊平成共享 ID 的可删除单值项，孤儿确认覆盖整对象全部值；单 IP 摘除通过完整期望集合更新保留其他应服务 IP，不隐式接管外来值或启停整组权重。

账号与任务执行身份（U-056，2026-10-25 所有者确认方案 1）：任务入队时同事务固定账号 ID、provider、根域名 ID/完整名字、原生 zone ID 和完整期望，重试/恢复/回读不改变目标、不寻找其他账号兜底。账号被根域名、套餐快照或未终结 DNS 任务引用时禁止修改 provider，未结任务也参与账号删除保护；无上述引用时换 provider 须完整新凭据并只读校验。同 provider 凭据可替换（含国内 DNSPod 认证模式切换），先验证凭据和所有当前绑定/未结任务引用的 zone 身份完全一致，失败保留旧密文，不自动改 zone_id；提交时按同一引用围栏及 revision 复核。任务每次外部效果前取当前已保存凭据并复核固定目标/当前权限/许可/取消/generation，不复制、保留或回退历史秘密。keyring 重加密不视为上游凭据/目标变更；跨服务商迁移须另有明确流程。

不确定创建恢复（U-057，2026-10-25 所有者确认方案 1）：创建效果不确定且无确切原生 ID 时，持久保存固定目标、完整意图及代次，只读核查，不盲重发、不按同名/同值自动认领；按既定重试/24 小时失败告警，普通重试不清事实，取消/旧代/新代均不能绕过未解决效果。M4-02 提供限定于本次任务的管理员归属确认：DNS 管理权限及许可守卫，显式原生 ID、当前期望/意图代次、完整对象摘要；使用当前凭据在固定 zone 精确回读，全部值/TTL/线路/类型/适用权重/状态须一致，并在库存围栏/CAS 下重查。确认只读服务商，记录去敏审计并绑定这一个原生对象，明确后续可更新/整对象删除，再按当前代次继续；不扩为任意孤儿认领，不清空未知意图后重发，无法核实时继续阻塞。已知 ID 按精确对象正常回读恢复；旧代事实不能确认新代成功。

确认覆盖归属边界（U-062，2026-11-02 所有者确认方案 1）：M4-04 的确认覆盖只处理已有明确原生 ID 归属的托管对象漂移；固定 zone 中该 ID 的名字/类型/线路须仍匹配，预览完整当前对象和完整期望，确认绑定对象摘要、当前 generation 和目标，执行前再次核验，变化则拒绝并要求重新核对。不扩为改名/换类型/换线路或选择其他原生 ID。无归属的同名对象只显示不一致/冲突，不通过普通覆盖确认认领、绑定或写入；提示管理员先在服务商侧明确处理，完整名字缺失后才可按 R-DNS-03 补齐，不因值相同自动认领。旧 ID 消失后出现的新同名 ID 同样属于外来对象。U-057 的本次不确定创建只走原确认恢复，不借覆盖入口解除跨代保护；R-DNS-04 孤儿删除仍为独立逐完整对象确认，不授权覆盖、长期接管或批量删除。归属准入及操作快照校验集中为独立函数。

### 9.6 监控配置

- **监控点**：生成安装命令、启用、禁用、查看心跳、加入监控组。
- **监控组**：名称、最少有效点数、失败比例。
- **监控策略**：协议、端口、路径、Host、期望状态码、超时、间隔、连续次数、故障动作（不处理或暂停）、选择的监控组；可设在全局、区域、节点或单个 IP 上，越具体越优先。
- **通知配置**：节点故障、恢复、带宽超限时通知哪些管理员（邮件、短信）。
- **切换日志**：每次摘除和恢复的记录。
- 规则：
  - R-MON-02：监控点启用且最近 60 秒有心跳才算有效；所选每个监控组的有效点数都达到最小值才进行判定，否则记 `INSUFFICIENT_POINTS`，不改变计数，也不动 DNS。
  - R-MON-03：任一所选监控组中失败点的比例达到该组的失败比例，即记本轮失败；连续失败达到阈值且动作为“暂停”时，给该 IP 加上 `AVAILABILITY` 暂停原因并从 DNS 摘除；连续成功达到同样次数后移除该原因。
  - R-MON-04：节点带宽上限大于 0 时，连续超限达到阈值加上 `BANDWIDTH` 暂停原因，恢复后移除。只有所有暂停原因都移除后才恢复该 IP 的 DNS。
  - R-MON-05：故障只摘除对应的 IP，不影响同一节点的其他 IP。
  - R-MON-06：主控提供部署级“DNS 自动切换总开关”，关闭后只记录判定结果，不改 DNS。

监控轮次、共享带宽及开关收敛（U-063，2026-11-02 所有者确认整套方案 1）：

1. **轮次与计数**：主控按有效策略的 UTC 间隔槽签发持久轮次，绑定目标、策略及组选点版本；截止为槽结束，要求探测超时小于间隔，不把旧程序探测初值带入本项目。只采用服务端在截止前收到、属于本轮分配且结算时仍启用/心跳有效的点结果；每组选中的此类有效结果数也须达到该组最小值，失败比例分母为这些有效结果。任一组不足记 INSUFFICIENT_POINTS，冻结连续计数及对应监控 DNS 动作，不把缺报当成功或失败。每目标每轮只结算一次；提前收齐全部分配结果时可结算，否则等截止。相同点/目标/轮次的精确重复幂等，冲突重复拒绝；迟到只留明细、不改已结算结果。策略/组成员/目标配置版本变化使旧轮失效，开始新连续计数序列；已经生效的暂停原因不因普通配置变更自动清除。
2. **共享带宽**：只用每个新的真实有效主机 TX 样本判定，不用业务分钟、ES 历史峰值或重复轮询累加；按 `(node_id, boot_id, sampled_at)` 去重，缺失、reset、冲突或迟到样本不推进计数、不自行解除原因。采用节点级 BANDWIDTH 状态，作用于该节点所有仍被监控的 IP，使用管理员显式配置的独立节点带宽连续阈值，不从不同 IP 策略中任取一个，也不暗设数值；未配置明确显示待配置，不触发带宽切换。严格大于上限记超限，小于等于记恢复，两个方向用相同次数。共享带宽计数及其自动 DNS 动作仍遵守 R-MON-02：所涉被监控目标任一选中组不满足有效结果门槛时冻结该节点共享带宽判定；各目标可用性计数仍按自身组判断。上限 0 明确关闭带宽判断，并按第 3 点撤销其拥有的 BANDWIDTH 期望，不清 AVAILABILITY 或其他暂停。
3. **开关与恢复**：分别持久化当前判定期望、已应用路由状态及待收敛事实，实际 DNS 状态以回读为准。总开关未配置时明确显示未配置，未显式启用前冻结自动 DNS，不借首个策略保存默认开启。总开关关闭时继续合格轮次/样本判定和计数，冻结监控自动 DNS 效果；旧监控任务在实际外部效果前再次检查开关，等待不计尝试/失败。已经可能发生的效果继续只读确认，不抹事实或宣称回滚。重新开启依据当前配置和新有效轮次/样本重新核验最新期望，只收敛最终状态，旧中间切换按 generation 作废，不重放。停用/删除配置若仍有继承策略，按新策略开新轮，不凭变更清暂停；真正撤销某监控能力时只撤销其拥有的对应原因，保留其他原因并标记待恢复，仍由许可/总开关/节点生命周期和 DNS 围栏收敛，不在删除行时直接改 DNS。明确配置撤销按当前配置版本核验，不要求已不存在的策略再产生结果；关闭总开关期间其自动效果继续等待。节点专用生命周期、人工 DNS 确认等非监控动作保持各自既有授权。未配置策略不自动探测或切换，策略与监控运行参数需显式配置，不新增未经确认的旧项目默认值。

### 9.7 套餐

**管理端：**

- **基础套餐**：新增、编辑、启用、停用、排序、分配给用户（选择用户和周期，立即开通，不扣余额）、同步数据。套餐分组管理。
- **已售套餐**：按用户、套餐、CNAME 筛选；启用、停用（选择原因）、续期（管理员手动加时长）、变更套餐（可勾选“免收差价”）、修改用量、删除；详情中显示计费期和变更记录。
- **升级包**、**流量包**：管理和已售列表。
- **营销配置**：折扣规则、优惠码、优惠码使用记录。
- **套餐监控**：每个用户套餐当前带宽和上限、当前连接数和上限、分布在哪些节点。
- **用量查询**：按用户套餐查询带宽、流量，时间范围今天、昨天、近 7 天、近 30 天、自定义。

U-082（2026-11-12，所有者确认方案 1）。套餐当前连接数按 §10.9 采集同一套餐正在处理的 HTTP 请求和 Stream 会话，随认证心跳提交样本时刻及配置身份。主控按当前投放、已应用配置和实际归属核验，样本有效期为 30 秒。当前带宽取所有当前投放节点最近一个共同完成的 UTC 分钟，使用实际向访客发送的字节按 `bytes_out × 8 ÷ 60` 计算并显示分钟。仅接受分钟结束距当前不超过两分钟的数据。某项缺少任一当前投放节点的有效样本时，总值显示「暂无数据」。明确的有效零样本显示 0。管理端可查看各节点样本，用户端仅返回本人套餐汇总且过滤节点位置、IP 和数量。历史用量按原分钟和发生时点查询，计费沿用 U-077/U-080。M5-09 验证受控真实运行时，M6 接入生产网站及转发资源。

U-083（2026-11-12，所有者确认方案 1）。套餐当前连接数、当前带宽、管理端节点分布和缺报判断均以直接承接访客的已投放入口节点为范围，覆盖 L1 HTTP 及直接接入的 Stream。L2 内部回源继续在现有节点监控查看，历史用量仍按原始分钟和发生时归属查询，计费沿用 U-077/U-080。

**用户端：**

- **我的套餐**：列表、详情（每月额度、本月已用、下次重置时间、到期、CNAME）、续费、变更套餐、购买升级包、改名。
- **变更套餐**：列出可变更的目标套餐；选中后显示资源校验结果（不满足的项逐条列出）和金额明细（剩余价值、新套餐费用、应补或应退金额），确认后执行；之后在详情中显示变更进度。
- **套餐购买**：按分组展示可购买的套餐卡片，选择周期、填写优惠码，显示价格明细后确认。
- **流量包**：已购流量包和购买。
- **用量查询**：同管理端，只能看自己的。

**规则：**

- R-PKG-01：套餐方案必须选择一个启用的线路和一个启用的根域名；保存和购买时都校验线路、根域名、DNS 账号处于可用状态。
  - U-066（2026-11-10，所有者确认方案 1）。所选主、备线路均须存在且所属区域启用，组成员健康与在线性继续用于 DNS 选路和解析进度。根域名、账号分别校验启用状态，结合 U-058～U-060 校验实际 zone 的线路与权重能力。保存方案或变更专属购买资格仅建立或调整实际保护与校验引用，发布按 R-PKG-02 的正式开通流程触发。
- R-PKG-02：购买或分配时生成稳定的套餐 CNAME。顺序为：先幂等写入 `resolve_label.root_domain` 的线路 A 记录，再写入套餐 CNAME 指向它。任一步失败按第 6.5 节重试，套餐仍然开通，CNAME 状态显示“解析中”。
- R-PKG-03：用户套餐保存购买时的快照。管理员之后修改套餐方案不影响已售套餐；只有点击“同步数据”才把选定的额度和功能字段推到已售套餐，价格和到期时间永不同步。
- R-PKG-04：专属套餐（`ASSIGNED`）只有被分配的用户能看到和购买；取消分配只影响以后购买，已购的继续有效到期。
  - U-067（2026-11-10，所有者确认方案 1）。基础方案通过停用退出可购买目录，保留方案记录、专属购买资格和线路/根域名引用。已售套餐继续使用原快照，专属资格可显式取消。分组仅在零方案引用时允许二次确认删除，停用方案也计入引用。引用检查和删除同事务，有引用返回冲突，由管理员先调整归组。
- R-PKG-05：续费从 `max(原到期时间, 当前时间)` 起延长，并新增一个计费期（`source = RENEW`，金额为实付价）。续费不清零本月已用流量；流量包和升级包保留到各自到期。
  - U-076（2026-11-12，所有者确认方案 1）。客户续费使用已售实例当前关联的启用方案、所选在售周期及现价报价，沿用已售快照。专属方案须保有当前专属资格，撤销前购买的期限继续有效。分组隐藏控制新购目录。已有套餐续费按归属、启用方案、在售周期和专属资格核验。
  - U-075（2026-11-11，所有者确认方案 1）。客户新购、续费及管理员选择周期新分配，按主控生效的站点 IANA 时区加 1、3 或 12 个日历月，默认 `Asia/Shanghai`。保留当地钟点，目标月缺少同一日时取月末。遇 DST 跳过的当地时间按跳变长度顺延，遇重复时间优先保留起点偏移量，否则取较早时刻。到期时间写 UTC。历史 `Local` 或无效时区须由管理员修正后才能办理日历周期订单。既有到期时间和 R-PKG-18 的名义天数公式按原记录使用。
  - 管理员在已售套餐详情输入正整数天数，从原到期时间与当前时间中较晚者起按每 24 小时一天追加。管理赠期记录操作者和时长，保留余额、优惠和历史成交快照，写同一套餐的零金额 `ADMIN` 计费期。按 R-PKG-06 和 U-068 恢复原 CNAME，只移除到期原因。
- R-PKG-06：到期后立即给网站和转发加上 `PACKAGE_EXPIRED` 原因，节点返回“套餐到期”页面；宽限 24 小时后幂等删除套餐 CNAME（不删除共享的线路 A 记录），业务数据保留；续费后自动重建 CNAME 并移除停用原因。
  - U-068（2026-11-11，所有者确认方案 1）。人工停用仅增加本套餐的 `ADMIN` 原因，并记录停用说明供审计。资源配置将其投影为 `ADMIN_LOCK`。人工启用只移除套餐贡献的该原因，保留资源自身的锁定和到期、流量耗尽、欠费等独立原因。人工启停不改变 CNAME 的发布或清理期望。
  - 自到期时点起，24 小时内保留已有 CNAME，暂停首次发布、补建和覆盖。旧任务重试和人工核对的实际写入同样受此约束，已可能发生的写入继续按 U-057 只读核验。期满只按固定 zone 和已证实原生归属清理本套餐 CNAME，保留共享线路 A。续费只解除到期原因，以新代次恢复原 CNAME，并先确认当前主线路 A。旧删除任务不得覆盖续费后的期望。
- R-PKG-07：套餐流量按自然月计算（项目所有者 2026-10-03 确认，与 CDNFly 一致；取代旧项目“整个有效期共用”的规则）。
  - `traffic_quota_bytes` 是每月额度。每月 1 日 0 点（部署时区）把本月已用清零，并自动移除 `TRAFFIC_EXHAUSTED` 原因。
  - 月中开通的套餐，当月获得完整的月额度，不按天折算。
  - 类型为 `TRAFFIC` 的升级包增加的是每月额度，每个月都生效，直到用户套餐到期。
  - 流量包不随月清零，按自己的有效期使用，到期后剩余流量作废。
  - 历史月份的用量保留在用量表中，可以在用量查询里按月查看。
- R-PKG-08：计费流量的口径是 Nginx 发送给访客的响应体字节（`body_bytes_sent`），不含响应头和 TLS 开销；停服后返回的拒绝页面不计入额度。
- R-PKG-09：扣减顺序：先扣本月的套餐额度（含升级包），用完后再按到期时间从早到晚扣流量包。每月清零只影响套餐额度，不退回已扣的流量包流量。
  - U-069（2026-11-11，所有者确认方案 1）。流量包购买时绑定一个合资格的已售套餐。该实例的月额度用尽后，才扣本实例持有的有效流量包。同用户的其他套餐各自计算。流量包从购买时刻起按每 24 小时为一天计算有效期，含开始、不含到期时刻。跨月、续费和套餐变更保留其独立到期时间及剩余额度。
  - U-077。按归属分钟的发生月、可证实的计费期、当时额度和有效流量包记录每分钟的实际分配。迟到与覆盖按时间顺序重算受影响的用量及后续包余量，仅应用分配差额。到期包的扣减可作历史更正，其当前可用额度仍为零。精确重复和重跑无额外扣减。
- R-PKG-10：已用量达到总额度且 `stop_on_exhausted` 为真时，加上 `TRAFFIC_EXHAUSTED` 原因，节点返回“流量超限”页面；额度增加（购买流量包、升级包或管理员调整）后自动移除该原因。
  - U-078（2026-11-12，所有者确认方案 1）。管理员填写当前自然月目标占用字节数和原因。服务端同事务计算差额并记录操作者、时间、旧值、目标及原因，复核流量超限。调整在当月按原操作时间生效，影响后续月额度分配，保留实际计量和既有流量包扣减。迟到和覆盖按 U-077 核对，人工差额保留在原时间位置。其他停用原因和独立流量包有效期继续适用。
  - U-080（2026-11-12，所有者确认方案 1）。实际计量、调整后已用、月额度占用分别记录。固定差额在操作时点同时作用于后两项，各自最低为 0，超出的调减不抵消将来用量。调增不直接扣流量包。已计量 140、月额度 100、包已扣 40 时，将已用调到 80，月额度占用改为 40，月额度尚余 60，流量包原扣减保留。迟到和覆盖重放同一原差额及其零下限，审计记录保持原样。
- R-PKG-11：连接数上限在节点上执行：每个节点的上限等于套餐上限除以该线路当前可用节点数并向上取整，超过时返回“连接数超限”页面（HTTP 503）。带宽上限本期只做监控和通知（`BANDWIDTH_EXCEEDED`），不做节点限速。
  - U-081（2026-11-12，所有者确认方案 1）。启用或替换操作恢复成员后，只为该操作目标节点的全量预同步计算临时限额。将该节点的合格成员加入当前可用成员，按现行线路选路、节点去重及向上取整，只有该节点时使用套餐全额上限。正常配置投放和 DNS 的可用性沿用各自原有判断，保持 R-NODE-02 的配置确认、Key、DNS 顺序。生命周期提交后按实际可用节点重新发布；当前可用节点为零且没有合格预同步操作时，有限额网站不进入当次活动配置。
- R-PKG-12：网站数、域名数、主域名数、非标端口数、转发端口数、证书数在创建或修改时按“用户套餐快照加升级包”实时校验，超出时拒绝并说明是哪一项。主域名按公共后缀列表计算。
- R-PKG-13：删除已售套餐有两种方式：“仅删除套餐”在其下还有网站或转发时拒绝；“删除套餐及其网站和转发”需要二次确认，删除后清理 CNAME。
  - U-086（2026-11-12，所有者确认方案 1）。结束时刻不晚于删除时刻的完整 UTC 分钟继续按 U-077 处理删除前待重算、删除后迟到及更正。横跨删除时点及删除后的分钟仅保留原始遥测，历史查询照旧。重算只更新原归属的历史用量和扣减证据，禁止因此启用套餐或发布配置、DNS。订单、余额流水、计费期、审计和权益历史保留，删除本身无余额扣款或退款。
- R-PKG-14：升级包一次性付费，有效期跟随所属用户套餐的到期时间；类型为 `CUSTOM_CC` 时让该用户套餐获得自定义 CC 规则权限。
  - U-069。升级包在所属套餐过期空档无效，同一套餐实例续费后随之恢复并延长。购买新的套餐实例不继承旧实例的升级包。升级包、流量包目录可新增、编辑、启停，通过停用下架，保留历史目录和已售记录。目录编辑或下架只影响后续购买。
- R-PKG-15：价格计算顺序：原价 → 适用的营销折扣（同一订单只取优先级最高的一条）→ 优惠码（在折后价上计算，每单最多一个）→ 实付价，最低为 0。新购和续费都会新增一条计费期，金额为实付价；管理员分配的计费期金额为 0。
  - U-071（2026-11-11，所有者确认方案 1）。同优先级的适用营销规则取 ID 较大的一条。`PERCENT` 取 1～100，`PERCENT=80` 表示应付当前价格的 80%，`AMOUNT` 表示从当前价格减去固定金额。以精确十进制计算，每级折后应付额先限制在零与本级原价之间，再四舍五入到六位小数。折扣额用该级前后价格差保存。优惠码门槛用营销后应付额比较，等于门槛可用。显式填写的优惠码无效、不适用或已耗尽时，报价和下单均拒绝。
  - 折扣规则和优惠码的有效期含起点、不含终点。优惠码去除首尾空白，大小写等价，总上限及每人上限均以 0 表示不限。下单在同一账务事务中重新核对报价、资格和使用上限，失败不留下用券记录。折扣规则和优惠码通过启停下架，保留目录对象与使用历史。优惠码已有使用记录后不可改码，其余编辑仅影响后续报价和下单，已成交订单保留成交快照。
  - U-072（2026-11-11，所有者确认方案 1）。折扣规则的用户组列表为空时适用于全部用户组，优惠码类别为空时适用于新购、续费、升级包和流量包。非空范围只匹配所选项目。管理端明确展示「全部用户组」或「全部购买类别」。
  - U-074（2026-11-11，所有者确认方案 1）。新购、续费、升级包和流量包先获取服务端报价。提交须携带报价确认值，绑定当前客户、动作、目标、周期、规范化券码及六位原价、折扣和实付明细。报价不预留余额和券名额。事务重新核对资格、价格与用券，任一六位金额明细变化时返回价格冲突及新报价，由用户确认后重新提交。订单、余额流水、用券、权益、计费期和 DNS 意图在失败时一并回滚。显式优惠码失效、不适用或耗尽时按 U-071 拒绝。已成功的同一幂等请求按 §6.2 复核当前身份与授权后回放原成交结果。

**套餐变更（升级和降级）**，项目所有者 2026-10-03 确认需要支持：

- R-PKG-16：可以变更的条件。
  - 用户套餐状态为 `ACTIVE`。带 `TRAFFIC_EXHAUSTED` 原因时允许；带 `ADMIN`、`EXPIRED`、`ARREARS` 原因时拒绝。
  - 目标套餐已启用，当前用户有权购买（公开套餐，或已分配给该用户的专属套餐），且不是当前套餐。
  - 目标套餐与当前用户套餐使用同一个根域名，这样套餐 CNAME 保持不变，用户无需修改自己的 DNS。不同根域名的套餐不出现在可选列表中。
  - 同一用户套餐同一时间只能有一个未完成的变更。
  - U-089（2026-11-12，所有者确认方案 1）。主备线路相同或仅移除备线，报价和确认只核对本地有效方案、固定根域名、账号、主线路绑定、归属及资源。主线路变更、新增或替换备线时，报价及确认实时核验受影响的实际 zone 和目标线路能力。无法核验时拒绝本次操作，余额和套餐保持原样。实际 DNS 写入仍在 M5-12 的执行阶段复核能力与原生归属。
- R-PKG-17：资源校验。当前已使用的网站数、域名数、主域名数、非标端口数、转发端口数、证书数，都不得超过“目标套餐额度加已购升级包”；当前正在使用的功能（WebSocket、HTTP/3、WAF、L2、自定义 CC 规则组），目标套餐必须支持。不满足时拒绝，并逐项列出超出或不支持的内容，用户处理后才能变更。
  - U-085。按变更后的有效权益校验自定义 CC。目标基础开关或随同一套餐继续有效的已购 `CUSTOM_CC` 均可满足。网站数独立于域名数，按 §8.5 的 `website_limit` 校验。
- R-PKG-18：金额计算，全部在服务端完成，结果四舍五入到 0.01 USDT。
  - 剩余价值：对每个未结束的计费期，取 `该期金额 × 该期剩余时长 ÷ 该期总时长`，再求和。
  - 目标日价：目标套餐中与当前用户套餐最近一个计费期周期相同的价格（月、季、年），除以该周期的折算天数（月 30 天、季 90 天、年 365 天）。目标套餐不出售该周期时，按月、季、年的顺序取第一个有价格的周期。
  - 新套餐费用：`目标日价 × 剩余时长（秒）÷ 86400`。
  - 差额：`新套餐费用 − 剩余价值`。大于 0 时从余额扣除，余额不足则拒绝，提示“余额不足，请先充值”，不做任何变更；小于 0 时把差额退回余额（正向流水）；等于 0 时直接变更。
  - 营销折扣和优惠码不适用于套餐变更。管理员勾选“免收差价”时不扣款，但降级时照常退款。
  - U-084（2026-11-12，所有者确认方案 1）。每个有效期按实际时长精确折算，未来已预付期按全额、手动赠期按原零值计入，已关闭或自然结束期排除。用未舍入的目标名义日价计算目标费用，将剩余价值合计和目标费用分别四舍五入到 0.01 USDT，再求差额。R-PKG-19 的新计费期使用同一组分值。
  - 从未关闭、未自然结束且有名义月季年周期的计费期中，按起点和 ID 降序取最近一期，含未来已预付期，跳过按天赠期。既有期从关联的不可变订单快照取周期，`CHANGE` 保留本次选定周期。没有合适周期时按月、季、年取首个已标价周期。显式 0 元为已标价，三档全空拒绝变更，免收仍须有定价周期。
  - 确认绑定操作者、套餐和 revision、目标、名义周期、免收选项及分值。成交事务重核资格、资源、余额和报价。时钟推进且绑定与金额一致可成交。变化时返回新报价要求重新确认，本次无账务和套餐变更。审计记录实际计算时间及依据。
- R-PKG-19：变更结果。
  - 到期时间不变。
  - 结束所有未结束的计费期（写入 `closed_at`），新增一个从现在到到期时间的计费期（`source = CHANGE`），金额为 `剩余价值 + 实收差额 − 实退金额`。这样再次变更时不会多退或少收；免收差价的升级，新计费期金额只等于剩余价值。
  - 用户套餐快照换成目标套餐的额度、功能和线路。本月已用流量保留，按新的月额度重新判断是否超限（R-PKG-10）。已购的升级包和流量包继续有效。
  - 扣款或退款、计费期、快照、变更记录、订单（`PACKAGE_CHANGE`，快照中保存全部计算过程）在同一事务中写入。
- R-PKG-20：线路不同时的切换顺序，保证访问不中断。
  1. 构建配置时，这个用户套餐下的网站和转发同时下发到新旧两条线路的节点。变更状态为 `PUBLISHING`。
  2. 新线路的节点全部应用后（最多等 10 分钟，超时则按已应用的在线节点继续，并在变更记录里写明），先幂等写入新线路的 A 记录，再把套餐 CNAME 改为指向新线路，并读回确认。状态为 `SWITCHING_DNS`。
  3. DNS 确认后再保持 10 分钟（覆盖 DNS 缓存），然后从旧线路节点移除这些配置。状态为 `DRAINING`，结束后为 `COMPLETED`。
  4. 任一步骤失败按第 6.5 节重试；24 小时后仍失败则标记 `FAILED` 并告警管理员。计费已在 R-PKG-19 的事务中完成，不因切换失败回滚；管理员可以在已售套餐详情中重试切换。
  线路相同时跳过第 1 步和第 3 步的双发与清理，只按新快照重新发布配置。
  U-087（2026-11-12，所有者确认方案 1）。主线相同且添加或替换备线时，先发布新备线，在具备应用证据前保留旧备线。超时按已应用在线节点继续，零合格节点时保留旧备线并重试。证据满足后清理旧备线中不再属于主备目标的节点。该路径无需改写套餐 CNAME、切换主线路 A 或等待 DNS 缓存。仅移除备线时按新快照发布并移除旧备线。主线变化沿用完整切换流程。
  U-088（2026-11-12，所有者确认方案 1）。未到期续费继续原切换。到期后按 R-PKG-06/U-068 立即停服，暂停切换和 CNAME 新写入，保留旧、新线路引用及阶段证据。宽限期保留已存在的 CNAME，期满按原生归属清理；允许对已可能发生的写入做只读核验。暂停时间不计入切换失败时间。续费恢复后，以同一变更和成交记录从新一轮配置应用证据开始收敛，验证通过后才更新或补建原 CNAME。已终态失败的变更仍由管理员重试。
  删除仍走 R-PKG-13/U-086 的引用复核和确认。删除事务取消未完成切换，终止旧代任务，并记录新旧线路配置清理和精确归属的 CNAME 清理。清理期间继续保护所需引用，完成后释放。保留成交和历史记录，取消切换不撤销成交或重复记账。
  U-090（2026-11-12，所有者确认方案 1）。主线切换等满十分钟后可跳过新线路有效 A 未暴露的等待节点。写入套餐 CNAME 前，所有实际暴露的新线路 A 地址均须可归属到具有本次应用证据的在线节点，覆盖线路、默认回退及完整多值记录。条件不足时保留旧线和当前 CNAME，按原规则重试与告警。共享 A 按线路正常收敛，不因单个套餐切换缩减其地址。
  旧线排空从新 CNAME 精确回读成功起计时，至少十分钟。已证实的旧 CNAME TTL 更长时按该 TTL；旧记录存在且 TTL 无法核实时保留旧线并重试；经精确核验无旧记录时使用十分钟。记录应用、读回、超时和排空依据，保留已成交账务。
  U-091（2026-11-12，所有者确认方案 1）。主线双发与排空期间，用目标快照的连接数上限按 R-PKG-11/U-081 分别计算新旧主线的份额。各侧节点使用本侧份额，共用节点取两个可用份额中较大者。一侧零可用只影响该侧，另一侧继续投放。过渡期两侧合计容量可高于单线。仅改备用线路仍使用同一主线的份额。清理旧线后按新主线单侧计算。

### 9.8 财务

**管理端：** 收款钱包管理；用户充值（给用户加余额或扣余额，必填原因）；所有订单（筛选、详情、录入应收款）；充值审核（确认到账、驳回）；充值统计（按时间汇总，可按用户筛选）。

**用户端：** 账户充值；消费记录（订单列表与详情）。

**规则：**

- R-FIN-02：充值只走 USDT/TRC20 人工审核。没有启用的钱包时禁止充值。下单时快照应付金额和收款地址，状态为 `AWAITING_TRANSFER`。
- R-FIN-03：用户提交 64 位十六进制交易哈希后状态变为 `PENDING_REVIEW`；只有 `AWAITING_TRANSFER` 可以取消。管理员确认时，哈希必须与用户提交的一致，实收金额不得小于应付金额；确认后写一笔正向余额流水。驳回必须填写原因，用户需重新下单。终态（`APPROVED`、`REJECTED`、`CANCELLED`）不可回退。
- R-FIN-04：购买套餐、续费、套餐变更补差价、升级包、流量包都即时扣余额。余额足够时当场开通并写一笔负向流水，订单直接为已支付；余额不足时提示“余额不足，请先充值”，不创建订单、不开通。实付为 0 时直接开通，不写流水。
- R-FIN-05：管理员分配套餐即时开通，不扣余额，订单类型为 `ADMIN_ASSIGN`。
  - U-075。管理员手动续期同样使用零金额 `ADMIN_ASSIGN` 订单，订单快照区分手动续期和新分配并关联同一已售套餐，按 R-PKG-05 写入计费期。
  - U-076（2026-11-12，所有者确认方案 1）。管理员新分配可在通过 R-PKG-01 校验的启用方案中选月、季、年任一周期。未标价周期可零金额分配，界面提示该周期未公开销售。客户自助购买和续费只提供已标价周期。
- R-FIN-06：系统不读区块链、不发起转账、不保存任何私钥。
- R-FIN-07（欠费，默认关闭，系统配置可开启）：管理员录入的应收款超过到期时间且未结清，宽限 2 小时后给该用户所有网站和转发加上 `ARREARS` 原因；结清后自动移除。其他停用原因不受影响。
  - U-079（2026-11-12，所有者确认方案 1）。管理端订单区独立查询、录入及结清应收。应收保存正数金额（最多六位小数）、到期时间、人工来源和备注。管理员确认结清时记录操作者、时间和说明。登记及结清无消费订单或余额划拨。
  - U-079。关闭欠费功能时按既有许可和发布流程解除该功能贡献的 `ARREARS`，保留应收和审计。重新开启时根据当前未结清应收、原到期时间及两小时宽限判断。其他停用原因独立生效。
- R-FIN-08：余额加减、扣款、审核都要写操作日志，并且以 `idempotency_key` 防止重复入账。
  - U-070（2026-11-11，所有者确认方案 1）。充值审核按确认的实收金额全额入账，订单分别保留应付和实收，少付拒绝。管理员调账须填写原因并使用独立财务写入权限，充值审核使用财务审核权限。管理员扣款与充值和购买共用账户事务串行化，余额不足整笔拒绝。充值金额、审核实收和调账金额均接受最多 6 位小数的精确十进制字符串，界面显示两位。
  - U-070。客户从启用的钱包列表选择，服务端在下单事务复核钱包状态并保存币种、网络和地址快照。钱包通过启停管理，历史订单及快照保留。充值统计按审核入账时间及实收入账金额汇总，可按用户和左闭右开的时间区间筛选，日期按部署时区选择。人工调账在独立流水中展示。
  - U-073（2026-11-11，所有者确认方案 1）。充值统计以主控生效的站点 `timeZone` 为唯一口径，未设置时用 `Asia/Shanghai`。页面从主控读取并展示该时区，同一时区用于日期筛选的 UTC 换算和后端分桶。查询时发现时区已改变，提示刷新筛选后重试。既有 `Local` 或统计所用运行时无法共同解释的值，提示管理员显式设置有效的 IANA 时区，保留既有站点设置及历史订单。

### 9.9 网站

**列表**：添加网站、批量修改、申请证书、启用、停用、删除、导出（CSV）、按域名或用户搜索；列显示 ID、用户（管理端）、域名、端口、源站、CNAME、HTTPS 状态（证书到期时间与剩余天数）、套餐、分组、发布状态、状态。

**添加网站**：

- 单个：用户（管理端选择）、用户套餐、域名（空格或换行分隔）、源站地址（IP 或域名，可带端口，默认 80）。
- 批量：一行一个网站，格式 `domain=a.com,b.com|ip=1.1.1.1`；可勾选“忽略错误继续”。
- 校验顺序：先校验域名，再校验源站（R-SITE-03）。

**网站编辑**，分七个选项卡，每个选项卡对应 `settings` 中的一个分段：

1. **基本配置**：所属套餐、分组、域名列表（批量编辑，中文域名自动转 Punycode）、HTTP 开关与端口（默认 80，可多个）、HTTPS 开关与端口（默认 443）。
2. **回源设置**：
   - 回源协议：HTTP、HTTPS、跟随协议、跟随协议和端口；回源 HTTP 与 HTTPS 端口。
   - 回源 Host：访问域名、访问域名加端口、固定 Host。
   - 源站列表：地址可以是多个 IP，或者唯一一个域名，不能混用；每个源站有权重和状态（上线、下线、备用）。
   - 负载方式：IP 哈希、轮询、URL 哈希、最少连接、随机。
   - 健康检查：HTTP 协议、检查域名、路径（默认 `/`）、有效状态码。
   - 回源超时、连接超时（不超过 75 秒）、回源长连接、回源 SSL 协议。
3. **HTTPS 设置**：证书、监听端口、强制 HTTPS（可指定跳转端口，默认第一个 HTTPS 端口）、HSTS、HTTP/2、HTTP/3（需要套餐权限）、SSL 配置（推荐 TLS 1.2/1.3、兼容、自定义）、OCSP Stapling。
4. **缓存设置**：规则从上到下匹配，命中即停止，可拖动排序。每条规则包含：
   - 范围：首页、全站、目录、后缀、单个路径。
   - 有效期：数字加单位（分钟、小时、天）。
   - 开关：忽略 URL 参数、强制缓存（忽略源站 Cache-Control 和 Expires）、分片回源（1 MB 分片）、忽略 Vary。
   - 不缓存条件：请求 URI、不带参数的 URI、IP、协议、请求参数、域名、自定义变量；匹配值支持正则。
   - 与 L2 共用请求缓存资格及本地 HIT 决策，按已确认 U-065 / §9.4 执行；不得维护另一套仅靠 URL 命中且忽略不缓存条件的 L2 分支。
5. **CC 防护**：见第 9.12 节。
6. **WAF 防护**：见第 9.14 节。
7. **高级设置**：
   - 请求与传输：上传大小限制、Gzip（开关与 MIME 类型）、WebSocket（需要套餐权限）。
   - 访问控制：防盗链（允许的域名、是否允许空来源）、CORS、ACL 规则选择。
   - 页面与头：自定义 404 和 50x 页面、回源请求头（默认带 `X-Real-IP`）、CDN 响应头。
   - URL 转向：域名端口匹配、URL 匹配、转向目标。
   - 访问日志：是否记录请求头、响应头、请求体（请求体大小上限，单位 KB）。

**其他功能**：

- **分组管理**。
- **默认设置**：用户端可以设置自己的默认配置；管理端可以设置全局和区域默认配置。
- **解析检测**：检查网站各域名是否已 CNAME 到套餐 CNAME，显示每个域名的检测结果和检测时间。
- **一键申请证书**：见第 9.10 节。

**规则：**

- R-SITE-04：网站的 CNAME 恒等于所选用户套餐的套餐 CNAME。切换套餐时改用新套餐的 CNAME，并同步迁移额度占用。
- R-SITE-05：多个网站可以共享套餐 CNAME 和线路，节点按 HTTP Host 和 TLS SNI 匹配网站。每个监听端口都有默认拒绝的 server：HTTP 返回“域名未配置”页面，HTTPS 拒绝握手。未知 Host 或 SNI 不得落到任何已有网站。
- R-SITE-06：缓存键必须包含 `$host`。
- R-SITE-07：端口范围 1 到 65535；同一组内不能重复，HTTP 与 HTTPS 两组不能冲突；HTTPS 关闭时 HTTPS 端口为空；强制 HTTPS 要求两组端口都存在。非 80、443 的端口算作非标端口，必须在资源配置允许的端口范围内，且不在禁用列表中。
- R-SITE-08：网站新增、修改、启停、删除成功后自动触发配置发布，无需手动发布。页面显示发布状态，并提供“重新发布”按钮。
- R-SITE-09：单个网站最多 100 个域名（资源配置可调）。
- R-SITE-10：删除网站时先写 DNS 和配置的 outbox，写入成功后立即软删除网站；外部清理独立重试。页面不得把“已删除”说成“公网已清理”。
- R-SITE-11：域名支持通配符 `*.example.com`（只允许最左一级）；节点匹配时精确域名优先于通配符。
- R-SITE-12：网站停用时节点返回对应页面：`ADMIN_LOCK` 返回“站点锁定”，`PACKAGE_EXPIRED` 返回“套餐到期”，`TRAFFIC_EXHAUSTED` 返回“流量超限”，`ARREARS` 和 `USER` 返回“站点锁定”。

### 9.10 证书

- **列表**：添加证书、重新申请、启用或停用自动续期、删除、下载证书（不含私钥）；列显示 ID、用户、名称、类型、域名、创建时间、到期时间、自动续期、状态。
- **添加证书**：
  - 上传：粘贴或上传 PEM 证书链和私钥。
  - 申请：选择 Let's Encrypt 或 ZeroSSL，填写域名，可选 DNS API。
  - 批量申请：一行一个证书，每行可以包含多个用空格分隔的域名。
- **DNS API**：用户管理自己的 DNS API 凭据，用于 DNS-01 验证，也可为网站域名添加解析（见 `docs/decisions/2026-12-23-site-dns-auto.md`）。
  - R-SITE-13：用本人的 DNS API 为网站域名添加指向套餐地址的 CNAME，只新增；同名已有任何记录时不改动并提示，根域名不自动添加。
- **默认设置**：默认证书类型。
- 规则：
  - R-CERT-02：上传的证书必须通过证书链、用途、SAN 与私钥匹配、有效期校验。
  - R-CERT-03：不指定 DNS API 时用 HTTP-01 验证，域名必须已解析到本 CDN 的节点（由节点响应 `/.well-known/acme-challenge/`）；通配符证书只能用 DNS-01。
  - R-CERT-04：一键申请：选中网站后，依次执行：校验网站 CNAME 已生效 → 创建或复用该网站的自动证书（每个网站一张，包含网站全部非通配符域名）→ 签发 → 绑定到网站并开启 HTTPS（默认 TLS 1.2/1.3、HTTP/2、端口 443，不默认开启强制 HTTPS 和 HSTS）→ 发布并等待所有相关节点回报结果。同一网站重复点击时复用已有证书；正在签发时拒绝重复执行。
  - R-CERT-05：自动续期在到期前 30 天进行。续期成功的证书先写入 `CANDIDATE`，所有相关节点都应用后才升为 `ACTIVE`；任一节点失败则回退到原 `ACTIVE` 并重新下发。
  - R-CERT-06：证书剩余 7 天时给用户发送 `CERT_EXPIRY` 通知。
  - R-CERT-07：证书数量受套餐 `cert_limit` 约束（0 表示不限）。

### 9.11 刷新预热

- 操作类型：刷新 URL、刷新目录、预热 URL；文本框一行一个；提交后在“操作记录”中查看进度（成功节点数、失败节点数）。
- 规则：
  - R-CACHE-01：空提交拒绝；每行必须是完整 URL，且域名属于当前用户的网站。
  - R-CACHE-02：每日次数受资源配置限制（日刷新 URL 数、日刷新目录数、日预热 URL 数），超过时拒绝并显示剩余次数。
  - R-CACHE-03：任务下发到该网站所在线路的全部启用节点；预热由节点从本机请求一次，回源写入缓存。

### 9.12 CC 防护

**CC 规则页**（管理端和用户端），三个选项卡：

1. **匹配器**：多个条件之间是“且”关系。
   - 匹配项：IP 地址、域名、请求 URI、不带参数的 URI、请求头（填写头名）、独立 UA 数量、404 状态码数量、请求方法、浏览器 UA、Referer、国家代码、AS 号、省份、城市、运营商、HTTP 版本、Accept-Language、TLS 指纹、独立 TLS 指纹数量。
   - 操作符：等于、不等于、大于（数量类）、包含、不包含、前缀匹配、后缀匹配、正则匹配、正则不匹配、存在、不存在、在 IP 段、不在 IP 段。
   - 匹配值可以多个，一行一个。
2. **过滤器**：系统级（管理员创建，所有用户可用）或用户级。共 11 种类型：
   - 请求频率：统计周期、总请求阈值、同一 URL 阈值。
   - 无感验证（JS）、5 秒盾、点击验证、点击验证（简单）、滑动验证、滑动验证（简单）、验证码、旋转图片、302 跳转：均需设置统计周期和允许验证失败次数。
   - URL 鉴权：见下文。
3. **规则组**：一个规则组包含多条有序规则。每条规则包含：匹配器、过滤器 1、可选的过滤器 2、动作（拉黑或仅记录）、匹配模式（继续下一条或停止匹配）。

**内置规则组**（系统预置，不可删除）：宽松、JS 验证、5 秒盾、点击验证、点击验证（简单）、滑动验证、滑动验证（简单）、验证码、旋转图片。每个内置规则组的具体规则和阈值作为种子数据写在 `edge/seed/cc-builtin.json`，必须可配置。CDNFly 没有公开这些阈值，本项目自定默认值（例如“宽松”为：单 IP 10 秒内总请求超过 200 次或同一 URL 超过 60 次时，交给滑动验证，验证失败再拉黑），并记入 `UNKNOWN.md`。

**网站 CC 设置**（网站编辑的“CC 防护”选项卡）：

- 默认防护：从内置规则组和自己的规则组中选择。套餐没有自定义 CC 权限时只能选内置规则组。
- 自动切换：开关、QPS 阈值（预设档位或自定义）、切换到哪个规则组；达到阈值后切换 5 分钟，然后自动恢复，并发送 `PROTECTION_SWITCH` 通知。
- 自定义规则（例外）：匹配条件加执行动作（放行、拉黑、5 秒盾等），用于放行 API。
- 搜索引擎爬虫：不处理、放行、拦截（Google、Bing、百度、搜狗、360、神马等）。
- 黑名单和白名单 IP：单个 IP 或 /8、/16、/24 网段；数量受资源配置限制。
- 黑名单时间（默认取全局值 360 秒）、白名单时间（默认取全局值 21600 秒）。

**URL 鉴权**：

- 方式 A：`?sign=md5hash&t=timestamp`。`md5hash = md5(密钥 + uri + 时间戳)`；开启 IP 鉴权时为 `md5(密钥 + uri + 时间戳 + 客户端IP)`。`uri` 为不带参数的路径并转为小写。
- 方式 B：`?sign=timestamp-rand-uid-md5hash`。`md5hash = md5(uri-时间戳-rand-uid-密钥)`；开启 IP 鉴权时末尾再加 `-客户端IP`；连字符参与计算；`uid` 固定为 0。
- 参数：密钥、签名参数名（默认 `sign`）、时间戳参数名（默认 `t`，仅方式 A）、最大时间差（秒）、签名可用次数（0 表示不限）、统计周期、允许失败次数。
- 合法请求转发给源站时保留原 URI 和业务参数。日志中不记录密钥和带签名的查询串。

**规则：**

- R-CC-01：规则组内规则按排序依次匹配。命中匹配器后执行过滤器 1；只配置一个过滤器时，过滤器失败就执行动作；配置两个过滤器时，过滤器 1 失败后再用过滤器 2 验证，两个都失败才执行动作。匹配模式为“停止匹配”时不再看后续规则。
- R-CC-02：“拉黑”按全局配置的拉黑方式执行：`ipset`（全局，在内核丢包）、断开连接（网站级，返回 444）、返回页面（网站级，返回“拉黑页面”）。拉黑时长取网站的黑名单时间。“仅记录”只写日志，请求继续被后续规则处理，不产生封禁。
- R-CC-03：通过挑战的客户端获得签名 Cookie，有效期等于白名单时间；签名绑定客户端 IP、网站 ID、策略摘要和到期时间，修改网站 CC 配置后旧 Cookie 失效。全局临时白名单时长不得小于 600 秒，上限 604800 秒。
- R-CC-04：可选“共享 Cookie 域”：只能是网站域名的父域，不允许公共后缀；未设置时 Cookie 只对当前主机有效。
- R-CC-05：用户级匹配器、过滤器、规则组在被网站引用时不能删除，停用后才能删除。
- R-CC-06：国家、省份、城市、运营商、ASN 来自节点本地 IP 库；IP 库缺失或校验失败时 Agent 不上报相应能力，主控拒绝发布使用这些匹配项的策略到该节点。
- R-CC-07：节点能力不满足策略要求（例如 TLS 指纹）时，主控在保存或发布时明确报错，不得静默忽略。
- R-CC-08：爬虫放行必须验证：UA 声称是爬虫时，Agent 对该 IP 做反向 DNS 再正向解析确认，结果缓存 24 小时；未验证通过的按普通请求处理。

**全局 CC 配置**（全局配置 → 防火墙配置）：CC 总开关、黑名单时间、临时白名单时间、默认拉黑方式、攻击时自动切换为 ipset（节点每分钟新增封禁 IP 数超过阈值时）、全局白名单 IP、全局黑名单 IP（一行一个，支持 `#` 注释）、防 TLS 握手攻击（单 IP 每秒新握手上限）。

### 9.13 ACL

- ACL：名称、默认动作（允许或拒绝）、有序规则列表；每条规则有多个条件（“且”关系）和动作（允许或拒绝）。匹配项和操作符与 CC 匹配器相同。
- 规则：
  - R-ACL-01：按顺序匹配，命中第一条即执行其动作；全部未命中时执行默认动作。拒绝时返回 403 页面。
  - R-ACL-02：规则列表不能为空；被网站引用时不能删除。
  - R-ACL-03：四层转发的 ACL 只支持 IP 和 IP 段条件，条数受资源配置限制。

### 9.14 WAF

**网站级**（网站编辑的“WAF 防护”选项卡）：

- 站点总开关：开启需要套餐有 WAF 权限，否则提示“当前网站使用的套餐没有 WAF 防护权限”。
- 攻击自动封禁：同一 IP 在统计窗口（默认 60 秒）内被拦截达到阈值（默认 20 次）后封禁（默认 600 秒）。
- 10 个内置模块，每个可设为禁用、仅观察、防护，默认全部为防护，支持批量设置：SQL 注入、XSS、文件上传、文件包含、命令注入、Java 代码注入、Java 反序列化、PHP 代码注入、PHP 反序列化、模板注入（SSTI）。
- 规则库防护：从可用规则库中选择并排序，靠前的先执行。
- 放行规则：命中后跳过所有后续 WAF 检测，条件写法与规则库规则相同。

**WAF 规则页**：

- 规则库：名称、备注、范围（全局只有管理员能建；用户级只有自己可用）。
- 订阅：全局规则库可以填写订阅地址和更新间隔（5 到 10080 分钟，默认 360），响应不超过 8 MB、最多 5000 条；可手动“立即更新”。订阅由主控拉取，校验后随配置下发。
- 预置一个“已知漏洞防护”规则库，内容由销售方随发行包更新（规则内容的维护是独立的长期工作，第一版可以只有少量示例规则）。
- 规则：名称、动作（直接放行、观察记录、防护处理；防护处理可返回 403、404、444，或 301、302、307 跳转）、条件组（组内“且”，组间“或”）。
  - 条件的匹配项：Host、协议、方法、完整 URI、路径 URI、请求头、请求参数、Cookie、请求体、客户端 IP、国家、省份、城市、运营商、ASN、TLS 指纹、日期、时间、星期。
  - 操作符：等于、不等于、包含、不包含、前缀、后缀、正则、正则不匹配、存在、不存在、大于、小于、在列表中、在 IP 段。
  - 转换：小写、URL 解码、长度。
- 数量限制：手动规则每库最多 50 条，订阅规则最多 5000 条；每条规则最多 10 个条件组，每组最多 10 个条件。

**订阅格式**：自定义 JSON，顶层为 `version`、`generated_at`、`rules`；每条规则有 `id`、`name`、`enable`、`action`（`pass`、`observe`、`protect`）、`action_config`、`matcher_groups`（每组含 `matcher` 数组，元素为 `field`、`key`、`op`、`value`、`transform`）。字段代码在 `CDN-Go/docs/specs/waf-rule-schema.md` 中定义并给出 JSON Schema。

**WAF 全局配置**：总开关；单次请求处理上限，推荐值如下。超过任一上限时直接返回 403。

| 配置项 | 推荐值 |
| --- | --- |
| 单个参数检查数量 | 1024 |
| 单次请求检查数量 | 4096 |
| 最多检测次数 | 8192 |
| JSON 字段和值数量 | 512 |
| JSON 结构总数 | 8192 |
| JSON 嵌套层数 | 64 |
| JSON 单项文本大小 | 256 KB |
| JSON 请求体大小 | 1024 KB |
| 表单字段和文件数量 | 128 |
| 单次请求扫描大小 | 16 MB |

**规则：**

- R-WAF-01：执行顺序固定为：放行规则 → 规则库防护 → 内置模块。
- R-WAF-02：套餐关闭 WAF 权限时，自动关闭该套餐下所有网站的 WAF 总开关；重新开启权限后不自动打开。
- R-WAF-03：“仅观察”和“观察记录”只写 WAF 日志，不拦截，也不计入自动封禁。
- R-WAF-04：内置模块和自动封禁的拦截返回 403 加“WAF 拦截页面”，页面上显示请求 ID。
- R-WAF-05：WAF 日志字段：时间、域名、动作（拦截或观察）、模块或规则库名、攻击类型、URI、客户端 IP、命中位置（参数、请求体、某个请求头等）、命中内容片段（截断到 256 字节）。

### 9.15 四层转发

- **转发列表**：添加（单个或批量）、批量修改、启用、停用、删除、搜索监听端口。
  - 单个：监听端口（格式 `88`、`88/tcp`、`88/udp`，多个用空格分隔，不写协议时默认 TCP）、源站 IP（只支持 IP）、源站端口、负载方式（轮询或按客户端 IP 固定源站）、Proxy Protocol、单 IP 连接数限制、ACL。
  - 批量：一行一个，格式 `监听端口|IP|回源端口`，例如 `88/tcp 99/udp|1.2.3.4|8080`。
- **分组管理**、**默认设置**（监听协议、负载方式、Proxy Protocol）。
- 规则：
  - R-STREAM-02：转发数量和端口数受套餐的四层端口数约束。
  - R-STREAM-03：禁用端口默认包括 80 和 443；“公共限制”中的禁用端口优先于允许端口。
  - R-STREAM-04：四层流量计入所属用户套餐的流量额度，口径为发送给客户端的字节数。

### 9.16 全局配置（仅管理端）

1. **防火墙配置**：CC 全局配置（第 9.12 节）、WAF 全局配置（第 9.14 节），以及“区域及节点配置”覆盖。
2. **Nginx 配置**（全局，以及区域或节点覆盖）：
   - Worker：`worker_processes`、`worker_connections`、`worker_rlimit_nofile`、`worker_shutdown_timeout`、日志目录。
   - Gzip：`gzip_comp_level`、`gzip_http_version`、`gzip_min_length`、`gzip_vary`。
   - 回源与缓存：入口 IP 回源、`proxy_request_buffering`、`proxy_buffering`、缓存目录、`proxy_cache_max_size`、`proxy_cache_methods`、`proxy_http_version`、`proxy_max_temp_file_size`、`proxy_next_upstream`、`proxy_connect_timeout`（不超过 75 秒）、`proxy_send_timeout`、`proxy_read_timeout`。
   - 连接与响应：`client_body_buffer_size`、`server` 响应头、`client_max_body_size`、`default_type`、`keepalive_requests`、`keepalive_timeout`、`log_not_found`、`server_tokens`、`large_client_header_buffers`、`server_names_hash_max_size`、`server_names_hash_bucket_size`。
   - Stream：`proxy_connect_timeout`、`proxy_timeout`。
   - 每一项必须有类型、范围校验和默认值，定义在 `backend/app/admin/service/internal/biz/nginxsetting/schema.go`，不允许自由文本注入配置。主控和 Agent 共用的严格校验/默认解析放在 `backend/pkg/nginxsetting/`，biz schema 引用该唯一实现。M3-04 的最低子表已按 U-042 确认，见 §9.16.1；完整字段类型、范围、默认值及空值/继承语义已按 U-047 确认，见 §9.16.3；其余未列值仍不得自行补齐。
3. **资源配置**（全局，以及区域覆盖）：
   - 网站：相关配置数量下限与倍数（DNS API、证书、CC 匹配器、过滤器、规则数相对网站数）、单网站黑名单和白名单 IP 数、日刷新 URL 次数、日刷新目录次数、日预热次数、日解锁 IP 次数、每次解锁 IP 数、单个 CC 规则组规则数、单网站最大域名数（默认 100）、默认监听 80 端口、每天允许下载日志次数、下载文件保存时长（小时）。
   - 转发：禁用端口（默认 80、443）、相关配置数量限制、ACL 规则数上限。
   - 公共：禁用的自定义端口、允许的自定义端口（单个或范围，逗号分隔）。
   - 资源限额只支持全局及区域覆盖，不支持节点覆盖；未定资源值不生效，不得解释为零或无限制。上述已规定的域名数 100、监听 80、Stream 禁用 80/443 保持，其他字段依已确认的 schema 表实施（U-034）。
4. **默认配置**：网站（第 9.9 节的默认值）、转发、证书（默认 CA）。
5. **错误页面**（全局，以及区域或节点覆盖）：拉黑页面、400、403、WAF 拦截页面、502、504、流量超限、套餐到期、站点锁定、域名未配置、访问节点 IP、连接数超限。每个页面是 HTML 文本，留空使用 `edge/pages/` 中的默认页面。

### 9.16.1 M3-04 最低 Nginx 配置（U-042）

2026-10-21 项目所有者确认 U-042 建议方案 1，含字段范围、默认值、继承语义及空节点默认拒绝。最低 `nginx` 子表如下；不是 M3-09 完整 schema 或管理 API/页面的交付。

| 字段 | JSON 类型与允许范围 | 默认值 |
| --- | --- | --- |
| `worker_processes` | 字符串 `"auto"` 或整数 1～1024 | `"auto"` |
| `worker_connections` | 整数 128～65535 | 4096 |
| `worker_rlimit_nofile` | 整数 1024～1048576，且大于最终 `worker_connections` | 65536 |
| `worker_shutdown_timeout` | 整数秒 1～300，渲染时添加 `s` | 30 |
| `log_dir` | 最长 4096 字节的规范化绝对目录；只允许 ASCII 字母、数字、`/`、`_`、`-`、`.`；禁止根目录、`.`/`..` 路径段、重复/末尾斜杠及控制字符 | `/var/log/cdn-go` |
| `lua_shared_dicts.cdn_policy` | 整数字节 1～256 MiB，且为 1 MiB 的整数倍；M3-04 子表仅允许 `cdn_policy`，M3-05 按 §9.16.2 扩展 | 16777216（16 MiB） |

覆盖仍为全局→区域→节点，缺失表示继承，清除覆盖表示删除该层键。最低子表不接受 0、false、空串或 null，不以它们表示继承或无限制；未配置取继承结果或本表默认。`lua_shared_dicts` 对象及其键可缺失但不得为 null，未知字段/类型拒绝。保持 `schema_version: 1`，历史 `nginx: {}` 展开为本表最低配置。主机权限/硬限制不满足 `worker_rlimit_nofile` 时明确失败，不悄悄调低；日志目录和链接在写入时安全检查，不允许路径注入指令。

M3-04 仅显式设置此表及最低默认拒绝所需指令；没有网站、证书和 Stream 时保持对应真实空集合，不添加生产演示站点。空节点仍监听 `0.0.0.0:80` HTTP 和 `0.0.0.0:443` HTTPS 默认拒绝，以支持 NAT/EIP；不自动增加 IPv6，空 Stream 不额外开放端口。HTTP 未知 Host/直接访问 IP 返回 404 与内嵌“域名未配置”HTML，`Content-Type: text/html; charset=utf-8`；本轮不开放自定义错误页。HTTPS 未知/缺失 SNI 使用 `ssl_reject_handshake on` 拒绝握手，不生成兜底自签证书。受控网站夹具中的已知 SNI 配未知 Host 或另一网站 Host 也返回默认 404，禁止跨网站路由；真实网站/证书管理留 M6。每个实际 HTTP/HTTPS 监听都有对应默认拒绝 server。

生产默认端口为 80/443；隔离测试可映射为临时端口，映射不进入生产包。自检按预期 HTTP 响应、TLS 拒绝及实际 Stream 协议判断；网络错误或仅 TCP 建连不算 HTTP/HTTPS 自检成功，不增加公开健康端口绕过检查。后续模块所需未确认配置仍按 U-034 先提交字段表，尚未配置的资源值不解释为零或无限制。

### 9.16.2 M3-05 最低 Lua 配置（U-043）

2026-10-21 项目所有者确认 U-043 建议方案 1（含长请求/Stream 按结束分钟计量）。主控和 Agent 使用唯一严格校验；保持 schema v1 的空包展开兼容，不提前交付 M3-09 管理接口。

| 字段 | 类型与范围 | 默认值及空值语义 |
| --- | --- | --- |
| `nginx.lua_shared_dicts.cdn_metering` | 整数字节 1～256 MiB，1 MiB 的整数倍 | 33554432（32 MiB）；缺失继承/默认；0、false、空串、null 拒绝 |
| `nginx.lua_shared_dicts.cdn_conn` | 同上 | 4194304（4 MiB）；同上 |
| `error_pages` 中 §9.16 已列页面 | UTF-8 HTML，每页至多 262144 字节 | 缺失或空串回退内嵌默认；null、未知键、超长、非法 UTF-8 拒绝 |
| 网站基础策略 `log_options.request_headers` / `response_headers` / `request_body` | 布尔值 | 缺失 false；false 关闭；null、数值、字符串拒绝 |
| `log_options.request_body_limit_kib` | 整数 1～64，KiB | 缺失 4；0、false、空串、null 拒绝，即使记录开关关闭也校验 |

`cdn_policy` 的 16 MiB 默认及范围沿用 §9.16.1。仅启用策略、计量、并发三类字典：HTTP 使用 `cdn_policy` / `cdn_metering` / `cdn_conn`，Stream 使用 `cdn_stream_policy` / `cdn_stream_metering` / `cdn_stream_conn` 独立区，分别取对应容量，默认两套共 104 MiB；不表示已经验证生产容量足够。其余 §10.6 字典留所属模块，不预分配或假称已防护。计量不因重载清空或强制驱逐；写失败明确报告，容量无法平滑调整时按应用失败/回退处理，不擅自停服重建。

覆盖层级沿用 U-034/U-042。错误页某层空串表示明确使用内嵌默认，删除该层键才继承。HTML 只作页面内容，不能注入 Nginx/Lua 指令；动态值转义。无其他已定规则的停服/拉黑页面 403；400/403/502/504、域名未配置/访问节点 IP 的 404、连接数超限的 503 保持，WAF 拦截 403，挑战留 M7。日志开关即使开启也对敏感头/URL 参数及结构化体脱敏，体先脱敏再截断，不能安全解析则省略；关闭时不读取可选体。网站设置管理/持久化留 M6，错误页管理留 M3-09，M3-05 只建立基础契约及受控流量夹具，生产无网站仍真实空集合。

### 9.16.3 M3-09 完整配置字段表（U-047）

2026-10-23 项目所有者确认 U-047 建议方案 1。以下字段表及资源语义为已确认规格。已有 U-042/U-043 的字段范围、默认值、字典容量及错误页 256 KiB 限制原样沿用；只列增量。JSON 大小使用整数字节，时间使用整数秒，UI 可换算显示。缺失键继承、清除覆盖删除键；null 拒绝，布尔 false 保留，零值仅在表中明示允许。结构对象按叶字段覆盖，列表整体替换；未知字段拒绝。

| Nginx 增量字段 | 类型/范围 | 默认值及特殊语义 |
| --- | --- | --- |
| `gzip_comp_level` | 整数 1～9 | 1 |
| `gzip_http_version` | 枚举字符串 1.0 / 1.1 | 1.1 |
| `gzip_min_length` | 整数 0～1048576 字节 | 20；0 表示不设最小长度门槛 |
| `gzip_vary` | 布尔 | false；这些参数不自行打开网站的 Gzip 开关 |
| `origin_bind_ingress_ip`（入口 IP 回源） | 布尔 | false；true 绑定本机实际接收连接的本地地址，不绑定未配置在网卡上的 NAT/EIP，不启用 transparent；地址不可用则应用失败 |
| `proxy_request_buffering` / `proxy_buffering` | 布尔 | 均 true |
| `cache_dir` | 沿用 `log_dir` 的严格绝对目录规则 | `/var/cache/cdn-go`；变更不自动删除旧目录 |
| `proxy_cache_max_size` | 整数 1 MiB～1 TiB，MiB 整数倍 | 10 GiB；0 拒绝；只限制缓存容量，不自行打开网站缓存 |
| `proxy_cache_methods` | 去重枚举数组，GET/HEAD/POST，必须含 GET、HEAD | GET、HEAD；POST 只能显式选择 |
| `proxy_http_version` | 枚举字符串 1.0 / 1.1 | 1.1 |
| `proxy_max_temp_file_size` | 整数 0～1 TiB 字节 | 1 GiB；0 禁止代理响应临时文件，不表示无限制 |
| `proxy_next_upstream` | 去重枚举数组：error、timeout、invalid_header、http_500、http_502、http_503、http_504、http_403、http_404、http_429、off | error、timeout；off 必须独占，空数组拒绝；不开放 non_idempotent |
| `proxy_connect_timeout` | 整数秒 1～75 | 60 |
| `proxy_send_timeout` / `proxy_read_timeout` | 整数秒 1～3600 | 均 60 |
| `client_body_buffer_size` | 整数 1 KiB～16 MiB 字节 | 16 KiB |
| `server_header`（Server 响应头） | 0～128 字节 ASCII 字母/数字/空格及 `._/-` | `cdn-go`；空串明确隐藏，不表示继承；禁止 CR/LF、变量和指令 |
| `client_max_body_size` | 整数 1 字节～1 GiB | 1 MiB；0 拒绝，暂不提供无限制入口 |
| `default_type` | 最长 128 字节的 ASCII MIME type/subtype，不接受参数、空白、变量 | `application/octet-stream` |
| `keepalive_requests` | 整数 1～1000000 | 1000 |
| `keepalive_timeout` | 整数秒 0～3600 | 75；0 关闭客户端 keepalive |
| `log_not_found` / `server_tokens` | 布尔 | 分别 true / false；显式 Server 头优先，server_tokens 不给自定义头追加版本 |
| `large_client_header_buffers` | 对象：count 整数 1～128，size_bytes 为 4 KiB～64 KiB 的 2 的幂 | count=4、size_bytes=8192；不接收自由文本 `4 8k` |
| `server_names_hash_max_size` | 整数 512～1048576 | 512 |
| `server_names_hash_bucket_size` | 整数 64～1024，2 的幂 | 128 |
| `stream.proxy_connect_timeout` | 整数秒 1～75 | 60；与 HTTP 分开保存 |
| `stream.proxy_timeout` | 整数秒 1～86400 | 600 |

指令语法参考 Nginx 官方 [HTTP proxy](https://nginx.org/en/docs/http/ngx_http_proxy_module.html)、[HTTP core](https://nginx.org/en/docs/http/ngx_http_core_module.html)、[Gzip](https://nginx.org/en/docs/http/ngx_http_gzip_module.html)、[Stream proxy](https://nginx.org/en/docs/stream/ngx_stream_proxy_module.html)。上表的产品边界和默认值已获确认，不宣称都是上游默认值；实施仍须用仓库锁定的 OpenResty 做真实语法及行为验证。已有网站级明确设置优先于相应全局/区域/节点基础设置，具体网站配置管理仍留 M6。

| 资源字段组（全局→区域） | 类型/范围 | 默认值 |
| --- | --- | --- |
| DNS API、证书、CC 匹配器、过滤器、规则五类相关数量 | 每类对象 `{minimum, multiplier}`；minimum 整数 0～1000000，multiplier 整数 0～1000 | 每类 minimum=10、multiplier=2 |
| 单网站黑名单 / 白名单 IP 数 | 整数 0～1000000 | 各 10000 |
| 日刷新 URL / 日刷新目录 / 日预热次数 | 整数 0～10000000 | 分别 10000 / 1000 / 1000 |
| 日解锁 IP 次数 / 每次解锁 IP 数 | 整数 0～1000000 | 分别 1000 / 100 |
| 单个 CC 规则组规则数 | 整数 0～10000 | 100；其他已定更严格规则仍优先 |
| 单网站最大域名数 | 整数 1～10000 | 100（已有规定） |
| 默认网站监听端口 | 去重端口数组，每项 1～65535，非空 | [80]（已有规定） |
| 每天允许下载日志次数 | 整数 0～10000 | 10 |
| 下载文件保存时长 | 整数小时 1～720 | 24；不允许 0 或无限保存 |
| Stream 相关配置数量 | ACL 组数量对象 `{minimum, multiplier}`，范围同上 | minimum=10、multiplier=2；其他转发相关对象不凭空新增 |
| 单个 ACL 组规则数上限 | 整数 0～10000 | 100 |
| Stream 禁用端口 | 规范端口集合 | [80,443]（已有规定） |
| 公共禁用自定义端口 / 公共允许自定义端口 | 单端口或闭区间的集合，1～65535；规范化合并重叠/相邻区间，不接收反向区间或自由指令 | 禁用为空；允许为 1～65535，显式允许空集合表示不允许任何自定义端口 |

资源语义：

1. 数量为上限，显式 0 表示不允许新增/执行该项，不表示无限制；已配置上限下降不自动删除既有资源。相关数量上限为 `max(minimum, multiplier × 基数)`，溢出拒绝。网站相关基数取该用户当前未删除网站数（含停用），转发相关基数取该用户当前未删除转发记录数（含停用），不是购买额度或节点份数；共享 DNS API/证书等按实际对象去重，不因多个引用重复计数。
2. 用户跨区域共享的对象或日额度，分别解析其有效套餐所涉区域的全局→区域结果，再取最严格上限；没有可用区域时取全局结果。此步骤只用于跨区域共享额度，不把普通区域覆盖改为全局/区域取最小。套餐或所属业务已有更严格限制仍同时生效，不扩大授权。
3. 日额度按用户、操作类别、UTC 自然日计，URL/目录/预热按去重目标数计，解锁日额度按成功受理操作次数计、每次 IP 数按去重地址数计，下载按成功受理任务计；拒绝或同幂等请求重放不重复计数。具体消费者的事务/任务实现随 M5～M8 接入，本项只实现可复用解析契约和管理持久化，不假称完整额度执行已接通。
4. 公共禁止优先于允许，Stream 再叠加 Stream 禁用集合；数组空值为显式集合，删除键才继承。公共自定义端口限制不关闭空节点默认拒绝的 80/443，也不以修改限制直接删除已有网站/转发。
5. 下载保留时长仅在新下载任务受理时快照为固定期限，后续改配置不回填或提前删除旧文件；未有有效期限的历史文件不自动删。实际到期清理留 M8 的下载任务链，本项不执行文件删除。
6. 上表默认值已成为产品默认。旧资源配置缺失时，确认后的解析器可计算并明确标注默认来源，不把未确认值默默补零或无限制。错误页空串回退内嵌默认、预览隔离和三级覆盖沿用 U-043。


### 9.16.4 节点缓存/日志入口同源（U-048）

2026-10-23 项目所有者确认 U-048 建议方案 1。两个管理入口操作同一份 NODE Nginx 覆盖，不新增优先级层级。以下兼容仅指本仓库已交付的节点接口，不涉及旧 Java 产品接口或数据迁移。

1. `cdn_scoped_setting(category=NGINX, scope=NODE)` 为覆盖的权威来源；旧节点字段/API 保留为兼容投影：`cache_dir` ↔ `cache_dir`、`cache_max_size` ↔ `proxy_cache_max_size`、`log_dir` ↔ `log_dir`。节点 DTO 仍表示显式节点覆盖，缺失返回未设置，不把继承后的全局/区域值写回节点列。页面另展示最终值和来源。
2. 升级迁移前校验历史非空值；符合 U-042/U-047 的非空路径和非 null 容量迁入 NODE 覆盖，旧路径 null/空串及容量 null 不产生覆盖。零容量、越界/非 MiB 整数倍容量或非法路径使迁移明确失败，保留原值，由管理员在旧版节点入口修正或清除后重试；不猜测零的含义，不自动夹取、覆盖、删目录。迁移失败不留下部分导入。
3. 两个入口写入相同覆盖时，在同一受库存锁/只读守卫保护的事务内更新权威覆盖及旧列投影、同时推进节点和该 Nginx 覆盖的 revision，并只记录一次配置变更；双方过期 revision 都拒绝，不能从一个入口覆盖另一个入口的新值。旧接口对这三个字段的后续非空写入统一采用 U-042/U-047 校验，因此不再接受零容量或宽松路径。
4. 旧节点 API 沿用既有 FieldMask 清除约定：路径 null/空串、容量 null 表示清除对应 NODE 覆盖；不在 mask 中的字段不变。Nginx JSON 接口仍拒绝 null，使用显式删除键动作清除。清除后两入口都展示继承；旧 API 的兼容清除语义不扩展到 Nginx JSON。
5. 区域迁移只改变继承上下文，显式 NODE 覆盖保留；通过已有 outbox/CONFIG_BUILD 发布，不直接改节点文件。定向补旧节点 API 与新覆盖 API 双向读写/清除、并发 revision、迁移有效/非法旧值及区域迁移的用例。

### 9.17 统计与日志

- **网站实时监控**：筛选域名、监听端口、时间范围；三个选项卡：
  - 基础数据：带宽、流量、请求数、命中率。
  - 质量监控：状态码分布、平均响应时间。
  - 回源监控：回源带宽、回源状态码、回源耗时。
- **网站统计分析**：8 个排行（域名、URL、TLS 指纹、客户端 IP、国家、省份、运营商、Referer）；时间范围近 5 分钟、10 分钟实时、近 30 分钟、近 1 小时、自定义，默认近 5 分钟；关键字和用户筛选。
- **网站访问日志**：
  - 日志查询：按域名和时间范围，高级搜索（状态码、客户端 IP、URI、缓存状态、节点）；详情弹窗显示请求头、响应头、请求体（仅当记录开关开启）。
  - 申请下载：选择条件后创建异步任务，完成后提供下载链接；记录有状态和过期时间。
- **网站拉黑日志**：
  - 当前拉黑：可解锁 IP、解锁整站、导出黑名单。
  - 拉黑统计。
  - 历史拉黑。
- **WAF 日志**：
  - 安全概览：攻击总数、拦截数、观察数、自动封禁数、独立 IP 数、攻击趋势、攻击类型分布。
  - 日志明细：按域名查询，高级搜索按客户端 IP、URI、攻击类型。
- **四层实时监控**：按端口和时间范围；带宽流量图、端口排行。
- **节点实时监控**（仅管理端）：资源排行（带宽、CPU、负载、连接数）、监控指标、节点流量。
- 项目所有者 2026-12-22 补充：管理端与用户端均提供“统计分析”菜单；网站实时监控另含 QPS、流量命中率、4xx/5xx 明细；排行另含 HTTP 指纹与 UA；新增网站实时连接、端口数据分析（端口、客户端 IP、国家、省份、城市、运营商）、端口实时连接、端口访问日志。用户端只看本人数据。

规则：

- R-STAT-01：排行数据来自真实访问日志，不允许用演示数据填充；没有数据时显示空态。
- R-STAT-02：排行聚合维度为“归属用户加排行对象”；管理端查看全部用户时，同名对象仍按用户分别排行，不合并。
- R-STAT-03：请求数和流量取范围内求和，带宽取范围内峰值，命中率按请求数加权，统计时间显示最新一条数据的时间。
- R-STAT-04：排序：请求数降序，再按流量降序，再按对象名称升序；关键字和用户筛选在聚合之前生效。
- R-STAT-05：客户端 IP 在排行中显示时，IPv4 隐藏最后一段（例如 `1.2.3.*`）；访问日志明细显示完整 IP。
- R-STAT-06：无法识别的国家、省份、运营商显示为“未知”，不得猜测归属。
- R-STAT-07：选择快捷时间范围时，每次查询都以当前时间重新计算起止时间；自定义范围必须同时有开始和结束，且开始不晚于结束。
- R-STAT-08：日志下载每天次数受资源配置限制；文件在保存时长到期后删除；只有归属用户和管理员能下载。
- R-STAT-09：带宽按分钟计算：`该分钟发送字节 × 8 ÷ 60`。

节点实时监控口径（U-051，2026-10-24 所有者确认方案 1）：

1. 主机资源与业务流量分别展示。资源带宽排行使用查询范围内有效 `network_sent_bps` 峰值，名称为“网卡发送带宽峰值”；RX 单独展示。网卡速率沿用 M3-06 真实采样间隔，不套用 R-STAT-09 的业务分钟公式。CPU、1 分钟负载、连接数使用范围内最新实际样本排行，明确标为“最新值”。
2. 节点业务流量使用 `cdn-stat-minute` 中该节点 HTTP/Stream 的实际 `bytes_out`，先按分钟合并资源，再以 `分钟字节 × 8 ÷ 60` 计算业务带宽；范围流量求和、业务带宽取分钟峰值。标为“业务发送流量/带宽”，不使用计费 `body_bytes_out`，不混入网卡累计计数，不用于扣费。
3. 两类 ES 数据先按 `document_id` 选择最高 `revision`，再统计并保留实际样本时间；网卡首次/重启 reset 速率和缺样本不补零、不以业务带宽替代。历史指标与当前在线/待同步状态分别展示，不用历史样本证明当前健康；在线边界沿用 R-NODE-05。节点资源排行的真实来源为心跳，业务流量为分钟计量，R-STAT-01 的禁止演示数据及空态要求保持。

### 9.18 系统管理（管理端）

- **系统配置**：
  - 系统配置：站点名称、Logo、时区可编辑；管理端与用户端域名只读展示本地门户配置中实际生效的值，修改流程遵守 U-029 / 第 7.4 节。
  - 数据清理：访问日志、WAF 日志、拉黑历史、节点监控、分钟统计的保留天数。
  - 用户相关：注册开关、邮箱验证、默认用户组。
  - 发信配置：SMTP 主机、端口、加密方式、账号、授权码（只写），可发测试邮件。
  - 通知设置：短信服务商与模板。
  - 其它配置：欠费停服开关、疑似攻击 QPS 阈值。
- **后台任务**：列表（ID、优先级、名称、类型、资源、依赖、开始时间、耗时、状态、失败次数），可查看详情、取消。
- **用户列表**：新增终端用户（邮箱、账号、密码、用户组）、编辑、启用、停用、调整余额（跳转财务）、查看其套餐、网站、订单；用户组管理。
- **系统日志**：登录日志、操作日志、备份日志、邮件日志。
- **维护升级**：
  - 系统升级：当前主控版本、可用新版本、升级按钮、升级日志；节点安装命令；节点 Agent 升级（第 9.2 节）。
  - 维护操作：数据库立即备份与备份列表；“节点设置任务”（批量修改节点上的主控地址、ES 地址，或重置 Filebeat）。
- **公告管理**：标题、内容、跳转链接、是否弹窗、样式、是否显示、排序。
- **消息查询**：按用户、用户套餐、网站、类型查询发给用户的消息。

### 9.19 用户账户中心（用户端）

- 个人资料：邮箱、手机号绑定。
- 登录安全：修改密码、绑定或解绑 TOTP。
- 消息：列表、详情、标记已读、全部已读。
- 消息订阅：6 种消息类型乘以邮件、短信两个渠道的勾选框，勾选即保存（R-MSG-01）。
- 日志查询：自己的登录日志和操作日志。

U-028（2026-10-18 项目所有者确认，完整方案 1）：

- 订阅意愿与当前可送达分开：缺少联系人或渠道仍可保存选择，另返回可送达状态及稳定原因，保存成功不代表发送成功。业务邮件只发往客户当前已验证邮箱；短信须有已绑定联系人和具备发送能力的适配器，本期未接真实适配器时始终不可送达。
- 业务事件生成通知时检查订阅和可送达条件，符合才快照收件目标/模板，并同事务写任务及 outbox；不符合明确返回未排队及原因，不在以后补齐条件时追补历史事件。六类真实事件触发仍留 M8-07。
- 每次投递（包括重试）前复核订阅仍开启、当前已验证联系人与快照一致。退订、联系人被替换或失去验证状态时，将原任务转 CANCELLED 并记录稳定原因，不删除、不自动改投、不因重新订阅恢复旧任务；已完成的外部发送不宣称撤回。SMTP 临时故障继续既定重试。
- 注册/找回/绑定验证码及管理员显式测试邮件不受六类业务订阅开关控制。验证码沿用 U-026；测试邮件按管理员指定目标发送，不据此建立客户已验证联系方式。

### 9.20 开放 API（不做）

见第 7.5 节。

---

## 10. 节点体系

### 10.1 节点目录

```text
/opt/cdn-go/agent/
  bin/cdn-agent
  conf/agent.yaml            主控地址、通讯端口、CA 指纹、显式主 IPv4、节点 ID
  conf/credential            节点凭据（0600）
  state/                     安装 ID、注册请求 ID、待注册信息、当前配置版本
  bundles/<version>/         已下载的配置包（最近 5 个，加当前及回退所需包；U-041）
  geo/                       ip2region、ASN 数据库及其摘要
/opt/cdn-go/edge/            OpenResty 安装目录（自带 OpenSSL、LuaJIT、libinjection）
  conf/nginx.conf            由 Agent 渲染
  conf/sites/  conf/streams/ conf/certs/（0600）
  lua/cdn/                   Lua 模块
  policy/                    Agent 写出的策略 JSON（Lua 启动和重载时加载）
  pages/                     错误页与挑战页
/var/log/cdn-go/             access.json、waf.json、stream.json（由 Filebeat 读取，按天轮转）
/data/cdn-cache/             缓存目录（可配置）
```

systemd 单元：`cdn-agent.service`、`cdn-edge.service`（OpenResty）、`cdn-filebeat.service`。

### 10.2 Agent 职责

1. 注册、心跳（每 15 秒）、长轮询任务。
2. 下载配置包、校验签名和摘要、渲染 nginx 配置和策略文件、测试、重载、自检、回报。
3. 每 60 秒上报已结束分钟的计量数据。
4. 批量上报封禁、仅记录事件（每 5 秒或满 500 条）。
5. 执行任务：刷新、预热、解封、ipset 操作、升级、节点设置、收集诊断信息。
6. 本机 unix socket 服务（`/run/cdn-go/agent.sock`），供 Lua 调用：生成验证码、滑动和旋转图片挑战素材（Go 生成，预生成池加缓存），查询爬虫验证结果，接收 ipset 封禁请求。
7. 维护 IP 库和 ASN 库：校验摘要，正常时才上报 `geo.region`、`geo.asn` 能力。
8. 管理 Filebeat 配置和 ES API Key。

### 10.3 安装与注册

1. 管理员在“新增节点”时选择区域，主控创建安装意图并生成一次性安装令牌（默认 24 小时有效），绑定签发时的发行版本及所需文件白名单，不预建计数节点。M3-01 只展示参数和未就绪状态；M3-10 接通完整命令，按实际部署引导条件显示就绪（U-033/U-037/U-038，2026-10-24 所有者授权先补齐安装页）。列表与签发时均检查显式配置的通讯公开 HTTPS 地址、匹配域名/有效期/用途/CA 的 TLS 材料、独立配置签名材料、目录实际使用的发行公钥、内嵌安装脚本，以及已验签/摘要的三组件制品；不从门户 Host、转发头或通配监听地址推断公开地址。缺条件时展示具体未就绪原因，不拼凑可执行命令；引导就绪不表示公网可达、目标机器兼容或真实 VM 验收完成。
2. 通讯 CA 证书和销售方发行公钥从可信离线交付或运维预置取得，先核对 CA 指纹，再用已核验 CA 的 HTTPS 下载 `/agent/install.sh`，之后执行安装脚本。安装命令须体现这个信任顺序；不得把指纹仅作为已下载脚本的参数来为脚本自证可信，不使用跳过 TLS 校验的执行管道，也不从同一未可信下载源取得新公钥后自证签名（U-038）。

   安装页复制的完整命令不内嵌原令牌；先核对预置 CA、公钥和 HTTPS 下载脚本的摘要，再从终端静默读入令牌，仅经环境传给安装器，主 IPv4 明确输入。原令牌仍仅在签发响应展示，关闭/离开页面或到期后清除，不进查询缓存、持久存储、截图或日志；历史记录不回显。就绪条件和令牌到期在签发时及安装器/注册端分别复核，不因页面提示绕过服务端校验。
3. 安装脚本检查系统（第 15.1 节）、端口 80/443 空闲、内存不少于 1 GB；然后从主控下载 OpenResty 运行包、Filebeat、`cdn-agent`，校验 SHA-256 和销售方 Ed25519 签名后安装。未消费且有效的安装令牌仅能读取绑定发行的文件白名单，允许重试/Range，下载不消费令牌；注册事务才消费。令牌失效或消费后不可再用于制品下载，已注册节点改用自身 HMAC 认证（U-038）。
4. Agent 第一次联网前，先在本机原子保存安装 ID、注册请求 ID、本机生成的节点凭据，以及加密的待注册原令牌；相关文件和本地密钥权限 0600。网络失败、首次请求未达、响应丢失或进程重启时，用同一组身份值和原令牌重试；注册确认后清除待注册令牌。主控仍只保存安装令牌的 SHA-256，本地加密例外不改变主控存储规则，也不宣称可抵御已取得节点 root 的攻击者（R-AGENT-01，M3 Q2 / U-031，2026-10-21 项目所有者确认，取代本机只存令牌哈希的旧规定）。
5. 主控在事务中锁定授权单例行和令牌行，重新核对运行模式、授权上限及全部未删除节点数，原子创建待初始化节点并消费令牌；令牌已消费时，只有安装 ID、请求 ID、凭据哈希全部一致的精确重试才返回原节点，否则返回冲突（R-AGENT-02）。安装意图不预占名额，待初始化节点计数；容量和只读检查在注册时完成，不推迟到初始化（U-033）。
6. 注册成功后节点进入“待初始化”。管理员初始化后，主控生成该节点的第一个配置版本。
7. 本机已存在正式状态或 systemd 单元时，全新安装拒绝执行；修复安装使用 `--repair`，复用原身份，不接受新令牌（R-AGENT-03）。

注册地址（U-040，2026-10-21 项目所有者确认方案 1）：Agent 配置必须显式提供 `main_ip`，注册请求单独携带该主 IPv4；主控校验其为可用单播 IPv4 后用于首次创建节点，缺失或无效时拒绝注册，不按网卡顺序、连接来源或转发头补值。支持显式 NAT/EIP，不要求主 IP 出现在本机接口列表中；允许可达的受控内网 IPv4，不额外限制为公网地址。“全部 IP”只作为采集信息保存，不自动创建 `cdn_node_ip`；附加 IP 由管理端显式添加。消费后精确重试及后续心跳不改写首次保存的主 IP，也不隐式增删附加 IP。

修复组件绑定（U-050，2026-10-23 所有者确认方案 1）：

1. 修复只恢复该节点已确认的组件组合，不承担升级或降级。首次安装保存三组件发行版本、清单摘要、文件名/大小/SHA-256 和销售方签名证明；Agent 升级成功收敛时只推进 Agent 当前修复绑定，确认回退时恢复来源绑定，OpenResty/Filebeat 保持。逐节点维护，不按整个批次结果推断，也不只凭心跳版本字符串改写绑定。
2. `--repair` 不接受目标版本或新令牌，不选择最新版本，不套用向前升级的 `current < target` 条件。优先复用重新验签/摘要通过的本地精确制品；缺失时已注册节点用 HMAC 下载当前修复绑定的精确文件。主控仅增加该节点当前绑定的只读资格，不授权全部历史成功版本、其他节点或任意目录文件；既有吊销和节点状态检查保持。
3. 升级/回退未收敛时先完成既有独立恢复流程，修复不覆盖在途程序。绑定缺失、主控与本地确认状态冲突、验签/摘要失败或精确制品不可获得时明确拒绝并保留数据，不回退最初发行、不新建节点。缺少修复清单的既有状态只能依据可验证的首次安装/升级记录建立绑定，不凭程序自报版本猜测。
4. 未注册中断安装复用原绑定和加密待注册令牌；主控已消费但本地丢失确认时先精确注册重试取得原身份，再用 HMAC，不开放已消费令牌下载。未注册令牌到期、身份/密钥损坏时失败，不用新令牌替换原身份。

### 10.4 节点协议 `/agent/v1`

- 认证：请求头 `X-Node-Id`、`X-Timestamp`、`X-Nonce`、`X-Signature`。签名为 `hex(HMAC-SHA256(节点凭据, METHOD\nPATH\nTIMESTAMP\nNONCE\nhex(SHA256(BODY))))`。时间差 300 秒以内，nonce 10 分钟内不得重复。注册接口用安装令牌认证。
- 主控保存节点凭据的 SHA-256 及 keyring 加密的原始 HMAC 验签密钥，永不保存明文；密文绑定节点/用途 AAD，纳入启动校验、两钥解密和轮换。请求签名仍使用原始节点凭据，不以存储哈希代替；凭据可以吊销（M3 Q1 / U-030，2026-10-21 项目所有者确认，取代主控只存节点凭据哈希的旧规定）。
- 注册使用安装令牌；已注册节点的配置/任务/上报/制品/ES 凭据接口使用节点 HMAC。安装前制品下载的安装令牌资格仅限 §10.3 定义的版本和文件范围，不扩大为配置、任务或其他节点访问资格（U-038）。
- 心跳保持每 15 秒；任务长轮询响应同时携带期望配置版本，配置就绪时立即唤醒，不必等待下次心跳。Agent 通过断线重连及定期复核防止通知丢失（M3 Q3 / U-032，2026-10-21 项目所有者确认）。

| 接口 | 用途 |
| --- | --- |
| `POST /agent/v1/register` | 注册；请求含令牌、安装 ID、请求 ID、凭据、主机名、显式 `main_ip`（主 IPv4）、全部 IP（仅采集信息）、系统、架构、Agent 与 OpenResty 版本、能力列表；返回节点 ID、心跳间隔、主控配置签名公钥 |
| `POST /agent/v1/heartbeat` | 心跳；上报已应用版本、能力、CPU、负载、内存、磁盘、连接数、网卡流量；返回期望版本、是否有任务、服务器时间 |
| `GET /agent/v1/configs/{version}` | 下载配置包（gzip JSON），响应头带 SHA-256 和主控 Ed25519 签名 |
| `POST /agent/v1/configs/{version}/result` | 回报 `APPLIED` 或 `FAILED`（附 `openresty -t` 输出摘要），失败时说明已回退到哪个版本 |
| `GET /agent/v1/tasks?wait=25&known_version=0` | 长轮询任务，返回任务、租约及期望配置版本；`known_version` 为上次已观察期望版本，仅控制等待、不参与数据授权；配置就绪立即唤醒，无任务也能通知新版本 |
| `POST /agent/v1/tasks/{id}/result` | 回报任务结果 |
| `POST /agent/v1/usage` | 分钟计量批量上报 |
| `POST /agent/v1/events` | 封禁、仅记录、自动切换等事件批量上报 |
| `GET /agent/v1/artifacts/{name}` | 已注册节点用 HMAC 下载获准制品；安装前仅允许有效未消费安装令牌读取其绑定发行/文件白名单，见 §10.3 |
| `POST /agent/v1/es-credential` | 节点 HMAC 领取本节点当前 ES API Key，包含生命周期重签后的新代；领取不另行签发 Key，签发/吊销遵循 R-NODE-02/03、U-033 |

任务类型：`PURGE_URL`、`PURGE_DIR`、`PRELOAD_URL`、`UNBLOCK_IP`、`UNBLOCK_SITE`、`IPSET_SYNC`、`UPGRADE_AGENT`、`UPGRADE_EDGE`、`SET_MASTER_ADDRESS`、`RESET_FILEBEAT`、`COLLECT_DIAGNOSTICS`、`FORCE_RESYNC`、`ACME_HTTP_TOKEN`。

以上是协议类型清单，不表示当前阶段全部具备执行器；M3-08 的升级交付范围及 `UPGRADE_EDGE` 未支持边界见 R-NODE-07 / U-035。未支持动作不得返回假成功。

### 10.5 配置包与应用

**配置包**是主控为单个节点生成的完整期望状态（JSON，`schema_version` 从 1 开始），包含：

- `node`：节点 ID、类型、区域、IP 列表。
- `nginx`：已按“全局 → 区域 → 节点”合并后的 Nginx 配置项。
- `firewall`：已合并的 CC 全局配置和 WAF 全局配置。
- `error_pages`：已合并的错误页面。
- `sites`：该节点所在线路服务的全部网站（含停用网站及停用原因），每个网站带域名、端口、源站、HTTPS、缓存、CC、WAF、高级设置、证书引用、套餐 ID 及其连接数上限。
- `streams`：四层转发。
- `certificates`：网站引用的证书（PEM 证书与私钥；整个配置包通过 TLS 传输，节点上以 0600 权限保存）。
- `cc`：被引用的匹配器、过滤器、规则组（编译成 Lua 可直接执行的结构）。
- `acl`、`waf_libraries`：被引用的 ACL 和 WAF 规则库。
- `l2`：L2 配置与 L2 节点列表（仅 L1 节点）。
- `keys`：挑战 Cookie 签名密钥（每节点每天轮换，保留前一把）。
- `digests`：各部分摘要，用于判断哪部分变化。

**版本保留（U-041，2026-10-21 所有者确认方案 1）：**主控最近 20 版、Agent 本地最近 5 包均为常规历史窗口，在用及恢复引用额外保护，允许临时超出数量，不挤掉窗口内其他版本，也不因此阻塞正常构建/下载。主控保护当前期望、已应用及未完成应用/回退流程引用，Agent 保护当前及回退所需包；引用解除后在后续清理中收敛。主控只回收不再被任何保留版本引用的 blob。M3-03 实现主控部分，Agent 本地清理留 M3-04。

**主控构建规则：**

配置变更同事务写 outbox，由 task 合并 2 秒内的变更；新版本就绪后通过 §10.4 的长轮询立即通知 Agent。十秒发布验收从 DB 保存提交起，到 Agent 完成下载/测试/重载/自检并回报 `APPLIED` 为止，包含两秒合并，记录各阶段耗时；不得只测手工触发或将十五秒心跳当作十秒目标的豁免（U-032）。

- R-CFG-02：哪些网站下发到哪个节点：网站 → 用户套餐快照中的线路（及备用线路）→ 线路成员 → 节点（去重）。用户套餐有未完成的跨线路变更（R-PKG-20 的 `PUBLISHING`、`SWITCHING_DNS`、`DRAINING` 阶段）时，旧线路的节点也要下发。L2 节点额外接收开启 L2 的网站，按 L2 模式生成回源配置。
- R-CFG-03：每个节点的期望版本号单调递增；节点回报的旧版本结果只更新历史记录，不覆盖新状态。
- R-CFG-04：发布状态：网站的发布状态由它涉及的所有节点状态汇总而来。全部 `SYNCED` 为“已生效”；有 `PENDING` 或 `APPLYING` 为“发布中”；有 `FAILED` 为“部分失败”（显示失败节点和原因）。
- R-CFG-05：授权处于只读模式时，不构建新版本，节点继续使用已应用的配置。

**Agent 应用流程：**

1. 校验签名和摘要。
2. 在临时目录渲染 nginx 配置（模板内嵌在 Agent 中）和策略 JSON。
3. 执行 `openresty -t -p <临时目录>`。
4. 测试通过后原子替换目录，发送 HUP 平滑重载。
5. 对本机每个监听端口发协议适配探测，核对当前版本的响应；默认拒绝和空节点行为按 §9.16.1 / U-042，网络失败或仅 TCP 建连不算 HTTP/HTTPS 探测成功。
6. 任一步失败时恢复上一个正常版本并重载，回报 `FAILED`。
7. 主控不可用时，节点保持最后一个正常版本继续服务（R-AGENT-04）。

Agent 在注册和心跳时上报 `supported_schema_versions` 和能力列表（例如 `waf.libinjection`、`tls.fingerprint`、`geo.region`、`geo.asn`、`http3`）。主控只向支持的节点发布对应功能，不支持时报错（R-CC-07）。

### 10.6 OpenResty 结构

**共享内存**（大小在 Nginx 配置中可调）：

| 名称 | 用途 |
| --- | --- |
| `cdn_policy` | 当前策略（网站、CC、WAF、ACL） |
| `cdn_counter` | CC 频率计数、独立 UA 与 TLS 指纹计数、404 计数 |
| `cdn_ban` | 网站级封禁（带过期时间） |
| `cdn_challenge` | 挑战状态、签名使用次数 |
| `cdn_metering` | 按网站和分钟的计量计数 |
| `cdn_events` | 待上报的封禁与记录事件队列 |
| `cdn_conn` | M3-05 资源活动数/并发峰值采样；后续按用户套餐的连接数约束 |
| `cdn_l2_health` | L2 探测结果 |

U-043 的最低三类字典及 HTTP/Stream 独立命名、容量、失败处理见 §9.16.2；其余名称保留给所属模块。

**Lua 模块**（`edge/lua/cdn/`）：`init.lua`（加载策略及 worker 定时器）、`policy.lua`（严格策略及不可变快照）、`error_page.lua`（错误页）、`router.lua`（按 Host 和 SNI 找网站）、`acl.lua`、`cc/`（`matcher.lua`、`filters/*.lua`、`challenge.lua`、`urlauth.lua`、`autoswitch.lua`）、`waf/`（`decode.lua`、`libinjection.lua`、`modules/*.lua`、`rules.lua`、`limits.lua`）、`ban.lua`、`metering.lua`、`logger.lua`、`redact.lua`、`l2.lua`、`pages.lua`、`geo.lua`、`fingerprint.lua`。

**请求处理顺序**（`access_by_lua` 阶段，任一步拒绝即结束）：

1. 网站状态：停用时返回对应错误页（R-SITE-12）。
2. 全局黑名单与白名单 IP；网站级封禁检查。
3. 套餐连接数检查（R-PKG-11）。
4. 网站黑名单与白名单 IP。
5. ACL。
6. CC：自定义例外规则 → 爬虫处理 → 规则组（或自动切换后的规则组）。
7. WAF：放行规则 → 规则库 → 内置模块。
8. 进入代理与缓存。

`log_by_lua` 阶段：计量累加、写结构化日志字段、连接数释放、事件入队。`ssl_client_hello_by_lua` 阶段：计算 TLS 指纹（JA3，可行时也算 JA4）、防 TLS 握手攻击计数。M0 必须验证所选 OpenResty 版本能否在该阶段拿到计算指纹所需的全部字段；拿不到时，参照旧项目 `CDN-Rj/cdn-node-agent/nginx/` 的补丁方式修改构建，并记录决策。

### 10.7 CC 执行要点

- 频率计数用固定窗口加前一窗口加权的滑动近似，键为 `site:rule:ip[:uri]`。
- 挑战页面由 `pages.lua` 渲染：
  - JS 和 5 秒盾：下发带一次性 nonce 的脚本，浏览器计算结果后跳转到校验地址。
  - 点击、滑动、旋转、验证码：素材通过 Agent 的 unix socket 获取。
  - 302：跳转到带签名参数的地址。
  - 校验通过后设置签名 Cookie（R-CC-03）。
- 挑战验证失败按过滤器的“统计周期、允许失败次数”计数，超过后执行规则动作。
- 拉黑方式为 ipset 时，Lua 把 IP 放入事件队列，Agent 执行 `ipset add cdn_ban <ip> timeout <秒>`；Agent 启动时创建 ipset 和对应的 iptables 或 nftables 规则。
- 自动切换：每个网站在共享内存里统计每秒请求数，超过阈值后在共享内存里记录“切换到哪个规则组、到期时间”，并上报事件。

### 10.8 WAF 执行要点

- 请求体读取受 `client_body_buffer_size` 和“单次请求扫描大小”约束；multipart 用 lua-resty-upload 流式解析；JSON 用 cjson 解析，并按全局上限检查深度和数量。
- 解码管线：URL 解码（最多两层）、HTML 实体、`\uXXXX`、`\xXX`、去除 SQL 注释、空白归一化、小写化。每个模块声明自己需要哪些解码步骤。
- SQL 注入和 XSS 调用 libinjection（`libinjection_sqli`、`libinjection_xss`）；其余模块使用 `edge/lua/cdn/waf/modules/` 中的特征集加上下文判断（例如反序列化要求先识别出序列化格式头，再匹配危险类名）。
- 每个请求的检查项数和检测次数受第 9.14 节的上限约束，超过即返回 403 并在日志里标注“超出检查上限”。
- 效果测量：在 `edge/test/waf-corpus/` 放入攻击样本（按模块分类）和正常业务样本（富文本、JSON API、搜索词、文件上传），`make waf-eval` 输出检出率、误报率。M7 的验收目标：在自建样本集上 SQL 注入和 XSS 检出率不低于 90%，正常样本误报率不高于 0.5%；其余模块先建立基线并持续改进。

### 10.9 计量

- `log_by_lua` 按 `site_id` 或 `stream_id` 加分钟累加：请求数、`body_bytes_sent`、`bytes_sent`、`request_length`、回源字节、缓存命中数、各类状态码数、拦截数；连接数峰值单独采样。
- U-043：`body_bytes_out` 是计费字节，正常 HTTP 取实际 `body_bytes_sent`，正常 Stream 取发送给客户端字节；停服/挑战/拦截/拒绝转发计费字节为 0。`bytes_out` / `bytes_in` / `origin_bytes` 仍保存实际传输及回源接收，日志 `body_bytes_sent` 保存实际响应体；拒绝响应仍计请求、拦截、对应 HTTP 状态。不能仅凭 4xx/5xx 排除计费，正常源站错误响应仍按响应体计费（R-PKG-08、R-STREAM-04）。
- HTTP 每个完成请求计一次，Stream 每个完成 TCP 连接或 Nginx UDP 会话计一次，不按 UDP 数据报计数。请求/会话及字节按结束时刻 UTC 整分钟（跨月亦然），不拆分中途字节，长会话额度可见性延后；不宣称按实际发送分钟统计。
- `peak_connections` 是每资源活动 HTTP 请求/Stream 会话的每秒采样峰值，多 worker 合计；HTTP/2 并发请求分别计，不等于物理 TCP 连接或不足一秒的瞬时峰值。Stream 不伪造 HTTP 状态/缓存命中。未知 Host/SNI 不归真实站点、不造计费资源，默认拒绝的可用 HTTP 记录仍写节点日志。
- 分钟移交需防多 worker/分钟边界/重载竞态，不清空未移交数据。持久 spool、确认释放及可靠补报属于 M3-06；M3-05 仅基础计量契约。
- Agent 每 60 秒读取已结束的分钟并上报；主控按主键覆盖写入（R-USE-01）。Agent 本地保留未确认的数据最多 24 小时，主控恢复后补报。
- U-044（2026-10-22 所有者确认方案 1）：每条资源分钟的补报截止点固定为 `minute + 60 秒 + 24 小时`（UTC），`now < expires_at` 可补报，`now >= expires_at` 过期；首次落盘、失败、重试及 Agent 重启不重新起算，混合批次逐分钟判断。过期终止自动补报，按可恢复、幂等流程清理本地未确认 spool 及对应尚未移交/释放的共享计数，避免重新采集；不保存完整过期行供自动或人工补账。记录 `USAGE_UNCONFIRMED_EXPIRED` 去敏摘要并告警，提示可能存在计费缺口；确认丢失不等于主控未入账，不回滚或删除主控既有 PG/ES 数据，不从 ES/日志估算补账。长请求/会话仍按 U-043 的结束分钟归属。截止计算及过期判定集中为独立策略函数。

### 10.10 日志采集

- OpenResty 用 `log_format ... escape=json` 写 JSON 行到 `/var/log/cdn-go/access.json`；字段见第 11.2 节。请求头、响应头、请求体是否记录，按网站设置决定。原始 JSON 行中的头对象先序列化为 `req_headers_json` / `resp_headers_json` 字符串，经 Nginx `escape=json` 写出；M3-10 Filebeat 再解码为 §11.2 的 `req_headers` / `resp_headers` flattened 字段，关闭时原始可选字段缺失。
- Filebeat 读取后写入 ES 数据流 `cdn-access`、`cdn-stream-access`、`cdn-waf`；使用主控为该节点创建的 ES API Key，权限只有对这几个数据流的 `create_doc`。
- 如果实测证明固定版本的 Filebeat 只有 `create_doc` 无法连接或写入（项目所有者 2026-10-03 确认的退路）：先只增加集群动作 `cluster:monitor/main`（读取版本信息）；ES 不接受这种写法，或者加上后 Filebeat 仍因缺少其他集群只读动作被拒绝时（U-007：9.5.4 还需要 `cluster:monitor/xpack/license/get`），改为增加集群权限 `monitor`，不逐个追加动作。除此之外不得增加任何索引读取、写入、管理或 `auto_configure` 权限；数据流、模板和 ILM 由主控预先创建。实际采用的权限和失败证据写入决策记录。
- 节点删除或禁用完成时，主控吊销该 API Key；重新启用在全量配置同步后签发新 Key，再恢复 DNS，不复活旧 Key（R-NODE-02/03、U-033）。
- 本地日志保留（U-049，2026-10-23 所有者确认方案 1）：日志每日轮转并由 OpenResty 重新打开，Filebeat 继续读取受控轮转文件并复用游标；默认保留轮转文件，不按天数/份数删除或自动截断，不借用 ES 保留天数，也不因空间不足静默删除。后续本地自动清理的期限、未采集文件及磁盘不足策略须另行确认。显式卸载清理见 §15.3，删除日志不代表已成功写入 ES。

### 10.11 L2 回源

L1 节点为开启 L2 的网站生成 upstream，成员为可用的 L2 节点（按权重和条件选择）。回源时带 `X-CDN-L1: <节点ID>` 头；L2 节点只接受来自本 CDN 节点 IP 的 L2 请求（按节点 IP 列表做白名单），否则返回 403。L2 按网站的源站配置回源。探测见 R-L2-01。

内部 HTTP 契约（U-065，2026-11-03 所有者确认方案 1）：L1→L2 连接该 L2 的主 IP，使用原网站入口协议、端口及原 Host/SNI；区域 l2_probe_port 只用于 TCP 探测。最终源站的协议、端口、固定 Host 只由实际连接源站的一层应用；L2 不再转 L2。HTTPS 沿用受信 TLS 校验，不以关闭证书验证兜底。

L2 根据真实 TCP 对端校验主控下发的启用 L1 节点显式主 IP/启用附加 IP，并核对 X-CDN-L1 的节点 ID 对应关系；采集 IP、XFF、访客头不能作为授权来源。L1 覆盖生成内部身份头，最终源站不接收该内部身份头。访客/源站伪造的 X-Cache-Status/Via 不作为 CDN 事实，响应按本次实际 L1/L2 及 HIT/MISS 重建层级；L1 本地 HIT 只记录本次 L1，不沿用缓存对象的旧 L2 路径。

### 10.12 监控点程序

`cdn-monitor` 从旧项目 `cdn-ip-monitor` 拷贝改造：注册（安装令牌）、心跳、`GET /monitor/v1/targets`、`POST /monitor/v1/results`（批量）；认证方式与节点相同。

U-063：targets 返回主控持久轮次、目标/策略/组选点版本和服务端截止；results 按该轮次和指派归属提交，去重/冲突/迟到和结算按 §9.6 执行。节点与监控点的路由、身份、令牌、密文用途和 nonce 命名空间隔离，不能把监控请求伪装为 Agent 请求；探测和心跳/轮询参数显式配置，未配置不带入旧程序默认值。

U-064（2026-11-02 所有者确认方案 1）：监控点普通卸载保留稳定身份、注册意图、配置、可信材料和 pending 结果，修复只能复用原身份，不接受新令牌覆盖；已有身份或待注册意图阻止全新安装。本项不提供监控点彻底清理入口，完整归属及保留规则见 §15.3。待上报结果重试保持原轮次/指派/内容，过期按 U-063 只记迟到明细，不重新探测后伪装原结果。

---

## 11. Elasticsearch 设计

### 11.1 部署与安全

- 单节点 ES 9.x，安装在主控（也支持外部 ES）。数据目录由安装参数 `--es-dir` 指定。
- 开启安全功能和 9200 端口的 TLS；主控使用专用账号；节点使用各自的 API Key（第 10.10 节）。
- 防火墙：9200 端口只对主控本机和已注册节点 IP 开放，`master-task` 在节点增删时同步白名单（安装时可以选择不由系统管理防火墙）。
- 内存建议：主控 8 GB 起，访问量大时 16 GB 以上；安装脚本按内存设置 ES 堆大小（物理内存的 40%，最多 16 GB）。
- ES 采用 Elastic License 2.0 等许可。安装脚本从官方软件源安装，不修改、不重新打包 ES，在安装说明里注明其许可证。

### 11.2 数据流与字段

全部使用数据流，加索引模板和 ILM 策略，保留天数取“系统配置 → 数据清理”。

M3 Q7（U-036，2026-10-21 项目所有者确认）：M3 只为必要数据流预建模板和无删除阶段的 ILM，不按下表默认天数自动删除历史，不回填尚未配置的保留初值，设置继续显示未配置。M8 再接实际保留设置同步及删除阶段；节点仍无模板/ILM 管理权限。PostgreSQL 用量保留 400 天的模型契约不变，本项不扩张业务清理任务。

| 数据流 | 写入方 | 默认保留 |
| --- | --- | --- |
| `cdn-access` | 节点 Filebeat | 7 天 |
| `cdn-stream-access` | 节点 Filebeat | 7 天 |
| `cdn-waf` | 节点 Filebeat | 30 天 |
| `cdn-ban` | 主控（来自节点事件） | 30 天 |
| `cdn-cc-record` | 主控（仅记录事件） | 30 天 |
| `cdn-node-metric` | 主控（来自心跳） | 30 天 |
| `cdn-monitor-result` | 主控（来自监控点） | 30 天 |
| `cdn-stat-minute` | 主控（来自计量） | 90 天 |

`cdn-access` 字段：`@timestamp`、`request_id`、`node_id`、`l2_node_id`、`site_id`、`user_id`、`user_package_id`、`host`、`scheme`、`server_port`、`method`、`uri`、`uri_path`、`args`、`http_version`、`status`、`body_bytes_sent`、`bytes_sent`、`request_length`、`request_time`、`upstream_addr`、`upstream_status`、`upstream_response_time`、`upstream_bytes_received`、`cache_status`、`client_ip`（ip 类型）、`country`、`province`、`city`、`isp`、`asn`、`tls_protocol`、`tls_cipher`、`tls_fingerprint`、`referer`、`user_agent`、`req_headers`（flattened，可选）、`resp_headers`（flattened，可选）、`req_body`（截断，可选）、`blocked_by`（`ACL`、`CC`、`WAF`、空）。

U-043：可选头/体默认关闭、体默认 4 KiB（1～64），严格校验和脱敏见 §9.16.2；计费与原始日志字节区分见 §10.9。Stream 日志使用对应资源身份和实际协议/会话字节，不伪造 HTTP 字段。

M3-06 实现约定：`cdn-stat-minute` / `cdn-node-metric` 使用不可变 PG 修订写入 TSDS，`document_id` 标识逻辑记录、`revision` 为内容变化时推进的单调修订，时间戳来自资源分钟/实际采样。精确重试及 rollover 不新增逻辑记录，迟到旧修订不能遮住新值；查询必须先按 `document_id` 取最高 `revision` 再统计，不能对物理修订直接累加。内部 `pkg/esx.LatestPage` 提供当前行分页；M3-11 / M8 接查询时沿用此约定及 §11.3 的用户过滤，不据此提前开放用户查询。PG 是计费唯一来源；[移交、配置及 ES 契约](specs/agent-metering.md)。

`cdn-waf` 字段：`@timestamp`、`request_id`、`node_id`、`site_id`、`user_id`、`host`、`uri`、`client_ip`、`action`、`module`、`library_id`、`rule_id`、`attack_type`、`location`、`snippet`、`country`、`asn`。

### 11.3 查询规则

- 所有用户端查询强制加上 `user_id` 条件，在 `pkg/esx` 的查询构造器里统一处理，业务代码不能绕过（R-ES-01）。
- 排行使用 terms 聚合；每天一个底层索引、每个索引一个分片，保证单节点上的 terms 聚合结果精确。排行时间范围最长 7 天。
- 日志下载用 point-in-time 加 `search_after` 分页导出为 CSV 并 gzip 压缩，文件保存在 `/opt/cdn-go/data/downloads/`。
- 计费不使用 ES 数据（第 8.13 节）。

---

## 12. DNS 服务商

### 12.1 接口

`backend/pkg/dnsprovider` 定义：

```go
type Provider interface {
    Capabilities() Capabilities // 是否支持分线路、权重、记录列表分页等
    Lines(ctx context.Context, zone Zone) ([]Line, error)    // 指定 zone 实际允许的线路及内部代码映射
    VerifyCredentials(ctx context.Context) error
    FindZone(ctx context.Context, domain string) (Zone, error)
    ListRecords(ctx context.Context, zone Zone, filter RecordFilter) ([]Record, error)
    UpsertRecord(ctx context.Context, zone Zone, rec Record) (Record, error)
    DeleteRecord(ctx context.Context, zone Zone, recordID string) error
}
```

每个实现都要有基于录制响应的单元测试，以及一个用真实凭据执行的手动集成测试脚本（凭据从环境变量读取，不进仓库）。ACME DNS-01 的 TXT 记录直接复用 lego 对应服务商的实现。

统一写入契约（U-054，2026-10-24 所有者确认方案 1）：`Record` 表示一个可独立操作的服务商原生记录/记录集，保留原生 ID、zone、完整值集合、线路及适用的 TTL/权重/状态；单值服务商的值集合长度为 1。列表不拆分共享 ID 的多值对象、不合并不同 ID。Upsert 空 ID 只新建，有 ID 才更新，执行前确认 ID 属于显式 zone 且名字/类型/线路匹配；不按名字接管、不隐式合并/拆分、不吞冲突。改名/换类型/换线路走独立明确变更流程；重复或不确定外部效果由上层按完整期望回读，generation/幂等/任务恢复由 M4-02 接入。Delete 的单位始终是原生对象，R-DNS-04 的精确确认覆盖其全部值；单 IP 摘除须更新完整的新值集合以保留其他应服务 IP，非系统管理值或完整范围无法证明时拒绝自动修改。单对象 Upsert 不隐式停用整组开关。修订（所有者 2026-12-16 确认，真机验收发现新线路标签永远无法首次写入带权重记录）：阿里云带权重写入前发现该子域名/类型/线路的权重开关未开时，Provider 调用 `SetDNSSLBStatus` 开启并回读确认（阿里云只允许对已有记录的子域名开启，故新记录先写入、再开启、再设权重；已有记录先开启再更新）；新记录写入后开启失败或回读仍未开，返回带 `PartialRecordID` 的不确定效果，由上层回读，不记成功；能力表区分 API 支持与实际前提，未生效不能记成功。只开启、不自动关闭；关闭整组开关仍须管理员在服务商侧操作。

### 12.2 服务商清单与批次

| 批次 | 服务商（代码） |
| --- | --- |
| 第一批（M4） | 阿里云 `aliyun`、DNSPod 国内版与腾讯云 `dnspod`、DNSPod 国际版 `dnspod_intl`、华为云 `huaweicloud`、Cloudflare `cloudflare` |
| 第二批（M7） | DNSLA `dnsla`、帝恩思 51DNS `dns51`、京东云 `jdcloud`、DNS.COM `dnscom`（DNSDUN 已由所有者 2026-12-18 排除，不接入，见 U-106） |
| 第三批（M8） | ClouDNS `cloudns`、GoDaddy `godaddy`、Name.com `namecom`、Namecheap `namecheap`、NameSilo `namesilo` |

每家服务商是否支持分线路解析、支持哪些线路、是否支持权重，实现时必须按其官方 API 文档核实，写进该实现的 `Capabilities()` 和 `Lines()`，并在 `CDN-Go/docs/specs/dns-providers.md` 维护能力表。不支持分线路的服务商只能使用 `DEFAULT` 线路（R-LINE-04）。

线路作用域（U-055，2026-10-24 所有者确认方案 1）：`Lines(ctx, zone)` 显式查询指定区域实际允许的线路，Provider 可并发复用；Capabilities 描述适配器/API 一般能力及前提，不等同于某域名套餐已授权。需要套餐等级时从该 zone 真实查询，不接受调用者伪造；无法核实明确报错，不使用静态全集、context 隐藏域名或上一次 FindZone 状态。不支持分线路的实现仍核验 zone 后仅返回 DEFAULT。后续多根域名接入逐 zone 验证，不取并集放行；外部效果前复核权限，M4-01 不另造缓存失效规则。U-054 的原生对象和权重前提保持。

### 12.3 内部线路代码

内部代码：`DEFAULT`（默认）、`CN`（境内）、`OVERSEAS`（境外）、`CN_TELECOM`（电信）、`CN_UNICOM`（联通）、`CN_MOBILE`（移动）、`CN_EDU`（教育网），以及省份代码 `CN_<省份拼音大写>`（例如 `CN_GUANGDONG`）。每个服务商实现把内部代码映射到服务商的线路 ID；没有对应线路时返回不支持。

---

## 13. 证书与 ACME

- ACME 用 lego。Let's Encrypt 和 ZeroSSL 各一个账号（ZeroSSL 需要 EAB，在系统配置中填写）。
- HTTP-01：主控用节点任务 `ACME_HTTP_TOKEN` 把验证令牌下发到网站所在的全部节点，节点在 `/.well-known/acme-challenge/` 返回；验证完成后再下发一次同类任务撤销令牌。不走完整配置发布，避免等待配置构建。
- DNS-01：使用用户 DNS API 或运营方 DNS 账号。
- 签发结果写入 `CANDIDATE`，发布成功后升为 `ACTIVE`（R-CERT-05）。
- 签发失败保留错误信息，按第 6.5 节重试，最多 5 次；超过后停止自动重试，提示用户检查解析。

---

## 14. 授权中心与授权协议

### 14.1 角色与页面

- **销售方管理端**：授权客户、授权模板（时长、节点上限、宽限天数、离线租约时长、功能）、授权列表（新建、延期、暂停、恢复、吊销、修改节点上限、解除绑定）、校验事件、变更日志、概览。
- **商店**（官网首页和客户中心）：
  - 官网：公开套餐与价格、产品介绍、安装指南。
  - 客户中心：邮箱注册（验证码）、登录、TOTP、下单（选择套餐和收款方式）、提交交易哈希、取消未付款订单、领取激活码、续费、自助更换授权 IP、自助清空机器码、下载与复制安装命令。
- **商店管理**：官网信息、发信 SMTP、收款钱包、在售套餐（关联授权模板，USDT 价格，最多 6 位小数）、订单审核、发行版本管理。

账号归属（U-012，项目所有者 2026-10-13 确认）：一个客户最多关联一个商店账号，账号最多属于一个客户。邮箱注册在同一事务创建新账号和新客户，不按相同邮箱自动认领销售方手工客户。只有销售方可将已验证邮箱的账号显式关联到手工客户；客户端不能指定 customerId。已有账号仅当原客户没有授权、订单及其他业务记录时才能转关联，否则拒绝；M1 不实现客户合并。授权中心采用独立 `lic_` bigint 身份和业务模型、专用 64 位 claims/context，不与主控共享账号、令牌或数据库。

### 14.2 授权规则

- R-LIC-01：一个授权对应一套主控。授权绑定三样东西：`deployment_id`（主控安装时生成的 UUID）、主控公网 IP（授权中心按连接来源记录，不信任主控上报）、机器码。
- R-LIC-02：机器码等于 `SHA-256(/etc/machine-id 内容 + "|" + /sys/class/dmi/id/product_uuid 内容)`，读不到 `product_uuid` 时只用 `machine-id`。授权中心只保存机器码的哈希。
- R-LIC-03：主控每 5 分钟校验一次。授权中心返回新的签名凭据，其中带离线租约截止时间（默认签发后 72 小时）。
- R-LIC-04：运行模式：
  - `UNACTIVATED`：未激活，只读。
  - `FULL`：正常。
  - `FULL_WARNING`：商业到期后的宽限期内（默认 7 天），或离线租约剩余不足 24 小时；业务可写，界面持续告警。
  - `READ_ONLY`：宽限期结束、离线租约到期、授权被暂停或吊销、IP 或机器码不匹配、签名无效，任一情况发生即进入。
- R-LIC-05：只读模式下：
  - 禁止：业务增删改、新节点注册、生成新配置版本、DNS 写入、证书签发。
  - 允许：查询、授权激活与校验、Agent 心跳、计量与日志上报、监控、已发布配置的读取。
  - 节点上已生效的配置不清除，访客流量不中断。
  - 只读守卫同时覆盖 HTTP 接口、biz 层写方法和后台任务。

只读例外与恢复（M2 计划 Q4 / U-022，2026-10-18 项目所有者确认）：

- 允许登录/注销/刷新/验证码、首次改密、本人改密/TOTP、找回重置及必要会话撤销，仍须认证/限流/票据校验，不得顺带更改角色或业务资料。
- 允许授权激活/校验及可信状态落库、审计；原有查询、心跳、计量/日志上报、监控和已发布配置读取继续允许。
- 注册、客户/组/角色/设置/公告、本人资料、消息已读、订阅及普通消息发送属于业务写，拒绝。
- 已排队业务写任务执行前复核许可；只读时保持 PENDING/RETRY 并记录等待，不消耗尝试次数或失败窗口，恢复后继续领取。运行任务协作停止后续效果，不能撤销已完成的外部效果。
- 已登记的审计归档、幂等过期清理及显式运维密钥重加密允许，不扩大为业务数据删除或清除已发布配置。

离线故障与时间（M2 计划 Q5 / U-023，2026-10-18 确认策略，2026-10-19 项目所有者确认容差及边界）：连接/超时/TLS 不可达/5xx 只记录错误，按最后验签凭据与既有截止时间计算模式，不重置 issued_at/lease；无可信凭据仍 UNACTIVATED。明确业务拒绝（SUSPENDED/REVOKED/IP_MISMATCH/MACHINE_MISMATCH/EXPIRED）、坏签名或主体/代次不符立即 READ_ONLY，后续成功验签且身份一致才恢复。保存最近可信时间与接受的签发时间，本地时钟相对二者较晚值倒退超过 **5 分钟**时 READ_ONLY，恰好 5 分钟及以内不单凭此条件进入只读；容差不加到商业宽限或离线租约截止时间上，回退不得降低模式判断的时间基线。连续小幅回退和进程重启不得绕过该基线；已因回退进入只读时，仅后续成功在线校验且签名/身份符合要求后恢复，不因本地时间自行追平而恢复。此容差与 HMAC 请求时间戳校验的时间窗分别实现，不调整既有协议时间窗。
- R-LIC-06：节点数量上限：未删除的节点都占名额（附加 IP 不占）。名额满时禁止新增节点；数量等于上限时允许重新启用已计数的禁用节点，超过上限时禁止重新启用。降低上限不会自动删除或停用已有节点。安装意图/令牌不占名额，注册事务才创建计数的待初始化节点；禁用、待初始化及删除进行中节点均计数，删除完成软删后才释放名额。替换无临时超额特权，不能预先排除尚未删除的旧节点（U-033）。
- R-LIC-07：IP 变更：客户在商店自助更换授权 IP（每个授权 30 天内最多 3 次），或由销售方解除绑定。机器码变更：客户在商店自助“清空机器码”（同样的次数限制），下一次校验时重新绑定。
- R-LIC-08：同一时间一个 `deployment_id` 只能绑定一个有效授权，一个授权只能有一个有效绑定。
- R-LIC-09：新购授权从首次激活起算；续费从 `max(原到期时间, 审核通过时间)` 延长；暂停的授权续费后不自动恢复；吊销的授权不能自助续费。
- R-LIC-10：授权中心地址和主控节点通讯在生产环境必须使用 HTTPS；只有开发模式且显式打开不安全开关时才允许 HTTP，生产构建忽略该开关。
- R-LIC-11（项目所有者 2026-12-24 要求）：激活码可以在授权中心平台上申请。销售方可为任何状态正常且未绑定的授权发放激活码，包括后台手工建立、没有订单的授权；客户可在“我的授权”里为本人授权申请。发新码即作废未使用的旧码；只保存哈希，明文只返回一次，发放动作写变更日志（不含码）。
- R-LIC-12（项目所有者 2026-12-24 要求“不要老是重新登录”）：授权中心销售方和商店客户的会话在使用中自动续期，闲置超过 24 小时或登录满 7 天后需重新登录（`CDN_LICENSE_SESSION_IDLE_TTL`、`CDN_LICENSE_SESSION_MAX_TTL` 可调）；退出登录和改密仍立即失效。

绑定与宽限细则（U-009，项目所有者 2026-10-13 确认）：

- IP 更换与清空机器码分别按滚动 30 天各最多 3 次计数，失败不计次；销售方解绑不消耗客户额度。
- 自助更换 IP 指定目标公网 IP，后续校验必须来自该 IP 且通过原实例凭据签名，不能仅凭上报 IP 生效。清空机器码后仍要求原实例凭据和已授权来源，首次成功校验记录新机器码。两类变更锁定绑定并推进代次；原实例通过已认证校验取得新代次，不清空认证条件。
- 代次追赶（U-014，项目所有者 2026-10-13 确认）：同一条未解除绑定的原实例凭据认证成功，且当前状态、IP、机器码条件全部满足时，接受 `1 <= 请求代次 <= 当前代次`，允许跨多代追赶，返回当前代次的签名凭据；校验本身不推进代次。请求代次为 0 或高于当前代次时返回 `BINDING_GENERATION_MISMATCH`。解绑后的旧绑定、旧凭据始终拒绝，不能借较小代次进入新绑定。
- 销售方解绑吊销旧实例凭据、失效旧代次，客户用新的专用一次性重绑激活码重新激活，原授权起止时间不重算；专用重绑码与普通未绑定授权领取码分开判定用途。
- 同 deployment 的旧绑定不自动替换，暂停、吊销或过宽限也不自动释放占用；必须显式解除旧绑定后才能激活新授权。数据库以“尚未显式解除”保证授权/部署的唯一绑定，不用随时间变化的索引条件。
- 商业宽限期内继续签发凭据，保留原商业到期时间供主控判定 `FULL_WARNING`；宽限结束才返回 `EXPIRED`。暂停、吊销、IP 或机器码不匹配优先拒绝。

商店自助绑定变更（U-017，项目所有者 2026-10-16 确认）：

- 更换 IP、清空机器码仅允许已首次激活、存在未释放绑定、管理状态 ACTIVE 且尚未超过商业宽限期的授权；正常期和宽限期均可操作。未激活、已解绑、SUSPENDED、REVOKED、宽限结束均拒绝，不改变授权状态、起止时间或实例凭据，拒绝不消耗次数。查询本人绑定和剩余次数不受该写入状态限制。
- 目标 IP 等于当前有效目标（优先 pending_ip，否则 bound_ip），或机器码已清空、尚待首次校验记录时，无实际变更的新请求返回明确业务冲突，不消耗次数、不推进代次、不追加成功变更审计。同幂等键重放先核对当前身份归属，再返回原成功结果。
- 已有待确认 IP 时，可以换成另一个目标（包括改回原 bound_ip），作为一次实际变更计次；重复相同待确认目标不计次。

销售方管理状态（U-015，项目所有者 2026-10-15 确认）：`REVOKED` 为终态。暂停仅允许 `ACTIVE → SUSPENDED`，恢复仅允许 `SUSPENDED → ACTIVE`，吊销允许 `ACTIVE/SUSPENDED → REVOKED`。销售方延期和修改节点上限仅允许 ACTIVE 或 SUSPENDED，且不改变管理状态；已吊销授权禁止恢复、延期和调额。已吊销授权仍可显式解绑以释放部署占用，但不恢复授权或旧实例凭据。非法动作必须与业务变更、审计一起回滚，不产生部分提交。

### 14.3 授权协议

- 共用代码在 `backend/pkg/licenseproto`，主控和授权中心都用它。
- **激活** `POST /license/client/v1/activate`：请求含激活码、`deployment_id`、机器码、主控版本、主控生成的实例凭据。授权中心核对激活码后建立绑定，返回签名凭据和绑定代次。
- **校验** `POST /license/client/v1/check`：用实例凭据签名（头部 `X-License-Deployment`、`X-Timestamp`、`X-Nonce`、`X-Signature`，算法同第 10.4 节）；请求含绑定代次、机器码、节点数、网站数、主控版本；返回新的签名凭据，或明确的状态码（`SUSPENDED`、`REVOKED`、`IP_MISMATCH`、`MACHINE_MISMATCH`、`EXPIRED`）。
- **签名凭据**：JSON，字段为 `schema`（`v1`）、`license_id`、`customer_name`、`deployment_id`、`bound_ip`、`machine_code_hash`、`node_limit`、`features`、`valid_from`、`expires_at`、`grace_days`、`offline_lease_until`、`issued_at`、`binding_generation`。签名为 Ed25519，签名输入为 `"cdn-go-license-grant-v1\n"` 加规范化 JSON（键排序、无多余空白）。
- 验签公钥在构建时写入主控二进制；私钥只存在于授权中心服务器的密钥文件中，权限 0600，不进数据库，不进代码仓库。
- 防重放：nonce 10 分钟内不得重复（Redis）。
- 激活码：一次性，24 位，分组显示；授权中心只保存哈希；领取接口响应禁止缓存，日志里不记录请求和响应体。

激活码生命周期（U-008，项目所有者 2026-10-13 确认）：审核只签发授权；首次领取时才生成码，只保存哈希，自领取起默认 24 小时有效（配置项）。未绑定且状态允许时，明确的“重新领取”动作原子作废旧码、生成新码，旧码立即失效。普通订单查询和重复审核不返回码；明文也不得存入通用幂等结果表。领取响应丢失后通过重领恢复。激活已提交但响应丢失是另一场景：仅激活码哈希、deployment、机器码、实例凭据及来源完全匹配的原请求可精确重试并取得原绑定结果，不再次起算或推进代次；任一不符拒绝。该恢复不能绕过已绑定、暂停或吊销限制。

### 14.4 商店订单

付款和审核遵循 R-FIN-02、R-FIN-03；商店直接支付购买/续费授权，审核不增加客户余额、不生成主控余额流水，收款钱包只保存收款地址（U-013，项目所有者 2026-10-13 确认）。另外：

- 商店套餐售价必须大于零，最多 6 位小数；创建/编辑商品、公开目录和下单均校验。已有零价数据不得上架或下单，不自动改价。商店始终沿用人工付款审核流程，不增加零金额免费开通分支；通用数据层的非负金额约束保留（U-016，项目所有者 2026-10-15 确认）。
- 订单快照：授权模板、节点数、天数、宽限天数、离线租约时长、币种、网络、地址、应付金额。下单后修改配置不影响已有订单。
- 下单接口不接受前端传入的金额、客户 ID、有效期或钱包地址。
- 审核通过和授权签发在同一事务中完成；重复审核返回同一个授权；同一网络的同一交易哈希只能确认一次。
- 激活码只有在审核通过、订单属于当前客户时才能领取；授权已绑定、暂停或吊销时不能重新领取。
- 未首次激活授权允许续费，审核时累计尚未起算的天数；已激活授权按 R-LIC-09 的公式延期。续费仅允许匹配原节点额度和功能的在售套餐，使用下单时服务端当前售价快照；不自动修改额度、功能、宽限或离线租约。无匹配商品时拒绝自助续费，由销售方管理动作处理；暂停续费不恢复，吊销不能自助续费（U-013）。

### 14.5 发行包与下载

- 发行清单：版本、渠道（`stable`、`trial`）、发布时间、每个文件的 SHA-256 与大小、最低可升级版本；整个清单用销售方发行签名私钥（Ed25519，与授权签名密钥不同）签名。
- 授权中心向授权绑定 IP 提供可下载的发行版本列表（版本和已签名清单），资格与按 IP 下载相同（项目所有者 2026-12-24 确认，供主控升级发现新版本）。
- 主控安装脚本公开下载；主控程序包只允许以下两种方式下载：请求来源 IP 是某个有效授权的绑定 IP，或者带着有效的激活码下载令牌（参照 CDNFly 的“授权 IP 下载文件”）。
- 节点所需的 OpenResty 运行包、Agent、Filebeat 包含在主控程序包中，由主控提供给节点下载。

节点制品中转（M3 Q9 / U-038，2026-10-21 项目所有者确认）：主控以本节既有授权资格获取销售方制品并验签后受控提供给节点，不将主控授权凭据交给节点；随包已有制品同样必须校验签名。安装前使用有效未消费、绑定发行及文件白名单的安装令牌，注册后使用节点 HMAC，具体准入及消费时点见 §10.3/10.4。此安装令牌只约束主控到节点的下载，不是授权中心新增的第三种下载资格。引导 CA 和销售方发行公钥须由可信离线交付/运维预置，不能由未可信制品来源自行建立信任。

节点制品目录（U-039，2026-10-21 项目所有者确认方案 1）：主控程序包附带独立的节点制品签名清单及 Agent/OpenResty/Filebeat 文件；节点清单沿用现有 v1 发行签名协议及预置销售方发行公钥，版本与所属主控发行一致。组件到实际文件名的映射由可信本地部署配置提供，各组件必须存在于已验签清单中，文件大小和摘要与清单一致。M3-01 从本地目录列出可选版本，由服务端按三类组件生成文件白名单并绑定清单摘要；缺少可信清单、组件映射或文件，以及验签/摘要失败时拒绝签发，不接受请求自带清单、公钥或任意文件名。M3-02 从同一不可变目录受控读取；M3-10/M9 再完成真实制品、安装脚本及打包交付。自动化测试仅用隔离的明显假制品和测试签名，不作为可安装产品，也不扩大授权中心下载资格。

M3-08 的目录投影须提供已签 `minimum_upgrade_version`，在线 Agent 升级执行 §9.2 / U-046 的独立版本准入及候选程序版本核验；不收紧 v1 协议对其他安装/下载的版本标识规则，也不将该准入自动作为 M9 主控升级规则。

下载准入细则（U-010，项目所有者 2026-10-13 确认）：通过 HTTPS POST 提交有效、未消费的激活码换取随机下载令牌；只存令牌哈希，默认 15 分钟有效（配置项），限定签发时选择的发行版本及其文件，允许有效期内重试/Range。令牌仅通过 Authorization 头传递，不放网址。激活码重领/消费或授权暂停/吊销后令牌立即失效；普通 Cookie/JWT 不构成第三种下载资格。来源 IP 下载允许正常及商业宽限中的已绑定授权，宽限结束、暂停、吊销拒绝。

待确认 IP 的下载资格（U-018，项目所有者 2026-10-16 确认）：按当前有效目标判断来源，有 `pending_ip` 时仅新 IP 可按该授权下载，旧 `bound_ip` 失去该授权的下载资格；无 `pending_ip` 时匹配 `bound_ip`。下载不确认绑定、不推进代次，后续仍需原实例 HMAC 校验才能确认新 IP；未释放绑定、ACTIVE 及正常期/宽限期条件继续适用。

### 14.6 授权中心后台任务

U-011（项目所有者 2026-10-13 确认）：仅 `AWAITING_TRANSFER` 订单创建后默认 24 小时自动转 `CANCELLED`，记录超时原因；`PENDING_REVIEW` 不自动取消。超时和提交哈希/审核使用同一事务锁，终态不回退。校验事件默认保留 90 天后分批清理；订单和变更审计日志不由此任务删除。时长为明确配置项，周期任务去重。API 只投递任务，`cdn-license task` 执行邮件、订单超时、校验事件和幂等记录清理。

---

## 15. 交付、安装与运维

### 15.1 支持的系统

Linux x86_64、glibc、systemd；arm64 列为后续版本。U-053 方案 1 已于 2026-10-24 获所有者确认：不再将原六版本白名单作为永久准入边界，扩大到以下主流发行版家族。

| 目标家族 | 版本范围 |
| --- | --- |
| Ubuntu | 22.04 及以上正式版，优先 LTS，包含 26.04 |
| Debian | 12 及以上正式稳定版 |
| RHEL、Rocky Linux、AlmaLinux、Oracle Linux | 8 及以上正式版 |
| CentOS Stream | 9 及以上 |
| Fedora | 官方维护期内的正式版 |
| openSUSE Leap | 16 及以上正式版 |

- **能力准入**：节点由独立策略/预检函数核对明确家族及版本下限、glibc 不低于 2.28、可工作的 systemd、实际所需内核/网络/文件系统能力，以及 Python 3.9+、能执行 Ed25519 验签的 OpenSSL、logrotate 等依赖；继续检查架构、内存、端口、已有状态和签名信任。未知衍生版不只凭 `ID_LIKE` 冒认已支持；正式新版本满足检查后可进入安装/验证，不因未在原六版本表中一律阻断，也不凭更大的版本号认定自动兼容。缺依赖时准确报错，不替换宿主共享库、不隐式升级操作系统，不提供强制绕过安全检查的选项。维护状态在发行时核对并记录。
- **分组件认证**：兼容准入与实测认证分别记录。交付矩阵逐项列出组件/版本、发行版及小版本、运行环境和证据；完成规定链路才称“已验证支持”，未测/失败/缺依赖不能记为通过。节点/监控点通过不表示主控、授权中心也已通过；主控和授权中心须另有对应系统的签名原生依赖包、包管理适配和固定 PostgreSQL/Redis/ES 版本验证，不复用其他系统包或静默换版本。M3-10 落实节点部分，扩大的完整交付矩阵由 M9 完成。
- 原 Ubuntu 22.04/24.04、Debian 12/13、Rocky Linux 9、AlmaLinux 9 的已有证据保留为历史基线；新目标不能并入历史“六系统已通过”结论。WSL2/systemd 可作为开发兼容环境单独记录，不替代已确认的双真实虚拟机验收。
- Go 程序关闭 CGO 静态编译。
- OpenResty 及其依赖（OpenSSL、PCRE2、zlib、libinjection）继续在 glibc 2.28 的构建环境中编译，自带依赖库，打成 tar.gz；新目标的动态链接和实际运行仍须验证，不能仅据构建基线宣称全范围已通过。

### 15.2 主控安装

命令示例：`bash install-master.sh --ver <版本> --license-url <授权中心地址> --release-id <发行 ID> --es-dir /data/es --master-ip <公网IP> --admin-domain <域名> --user-domain <域名>`。

其他参数：`--no-es --es-url --es-user --es-ca`（使用外部 ES；密码提示输入或读环境变量 `CDN_ES_PASSWORD`）、`--pg-dsn`（使用外部 PostgreSQL）、`--comm-port`（节点通讯端口，默认 18443）。激活码不作为命令行参数（会留在历史记录和进程列表），由脚本提示输入或读环境变量 `CDN_ACTIVATION_CODE`，用于换下载令牌并在安装后激活；激活失败不回滚安装（项目所有者 2026-12-24 确认）。

安装步骤：

1. 检查系统、内存（至少 4 GB，建议 8 GB）、磁盘（至少 50 GB）、端口 80、443、18443、9200 空闲。
2. 从官方软件源安装 PostgreSQL 17、Redis、Elasticsearch 9；只监听本机（ES 按第 11.1 节）。
3. 下载主控程序包，校验发行清单签名和 SHA-256。
4. 生成随机数据库密码、ES 密码、数据加密密钥、主控配置签名密钥、节点通讯 CA；写入 `/opt/cdn-go/conf/`，权限 0600。
5. 执行数据库迁移，初始化 ES 模板和 ILM 策略。
6. 创建 `admin` 账号，密码随机，只写入 `/opt/cdn-go/conf/initial-admin.txt`（0600），首次登录必须修改（R-AUTH-05）。
7. 有域名时用 ACME 申请门户证书，否则使用自签证书并提示。

   无公网域名时仍配置本地域名，通过 hosts 或 SSH 隧道访问自签 HTTPS；不以公网 IP 开放门户，遵守 R-SEC-01 / U-025。
8. 启动 `cdn-master-api.service`、`cdn-master-task.service`，等待健康检查通过。
9. 输出登录地址和初始密码文件位置，不在终端打印密码。

目录：`/opt/cdn-go/{bin,conf,data,logs,releases}`。重复执行安装时检测到已安装就直接退出，不覆盖数据。

项目所有者 2026-12-24 确认（执行计划 `docs/plans/M9.md`）：

- M9-01 的依赖从官方软件源安装；第 15.1 节要求的主控签名原生依赖包在 M9-06 交付。
- 首批支持 Ubuntu 22.04/24.04、Debian 12/13，第 15.1 节其余系统归 M9-06。
- 外部 ES 用账号密码，不用 API Key（ES 不允许用 API Key 签发带权限的节点 Key）。安装脚本只检查版本和权限，不在该集群上建账号或角色；卸载也不删其中数据。
- 普通卸载保留配置和数据；`--purge-data` 删除本安装的数据库、ES 数据和配置；两种都不卸载 PostgreSQL、Redis、Elasticsearch 软件包。

### 15.3 节点与监控点安装

见第 10.3 节和第 10.12 节。卸载脚本先检查本机是否装有主控，装有则拒绝执行；然后只删除本系统安装的服务、文件、ipset 和防火墙规则，单项失败继续处理其余项，最后汇总失败项。

节点卸载的数据边界（U-049，2026-10-23 所有者确认方案 1）：

1. 普通卸载停止并移除本安装拥有的三个服务、程序与部署文件、轮转配置和明确归属本安装的 ipset/防火墙规则；保留身份/凭据/可信材料、Agent 配置及状态、配置包/回退材料、计量 spool、Filebeat 配置和读取游标、缓存、日志，以及后续修复或清理所需的安装归属清单。秘密继续使用受限权限，仅输出保留路径。已有身份仍阻止全新安装，只能 `--repair` 复用，不接受新令牌。
2. 显式 `--purge-data` 才同时清除上述本地保留数据，执行前展示类别及具体路径。存在未确认且未达到 U-044 固定截止点的计量数据时，拒绝彻底清理并保留身份及补报材料，不提供强制丢弃选项。普通卸载不主动删除这些批次，不重置截止时间；到期行为沿用 U-044。
3. 删除只依据本安装的归属记录；记录实际使用过的自定义缓存/日志路径及归属。既有共享目录、其他产品文件、符号链接目标和非本安装资源不因处于父目录内而被递归删除；无法证明归属时保留并报告失败，继续汇总其余项，保留重试所需清单。真实卸载仍需所有者当次明确授权。U-111（2026-12-23 所有者确认）：本安装自己新建的缓存目录及其 `-data` 副目录整体清空，不跟随链接、不跨挂载点，原已存在的目录不动；归属清单中的日志允许在 root 所有、仅系统组可写的系统目录（如 Ubuntu 的 `/var/log`）下删除。
4. 本地卸载和彻底清理不自动调用主控节点删除、DNS 变更或释放授权名额；远端节点生命周期沿用 M3-07 的独立流程。日志轮转保留规则见 §10.10。

监控点卸载与修复的数据边界（U-064，2026-11-02 所有者确认方案 1）：

1. 普通卸载停止并移除本安装明确拥有的监控服务、可执行文件和服务部署文件；保留本地稳定身份/凭据、运行配置、主控 CA/可信签名材料和绑定发行元数据、状态/pending 结果、安装归属清单及重试所需报告。秘密仍用受限权限，只展示保留路径，不输出内容；移除运行文件与保留运行配置按归属清单区分。
2. `--repair` 复用这些原身份、注册意图和可信材料，不能拿新安装令牌覆盖现有身份或另建点。有残留身份/待注册意图时全新安装拒绝；材料缺失、身份不可恢复或归属不明则保留并明确失败，不自动清数据“修复”。结果重试保留原轮次/指派/内容，过期后按 U-063 作为迟到明细，不变成本轮有效结果、不重探伪造原结果。
3. 本项不提供监控点 `--purge-data` 或等价“全部清理/强制覆盖”入口，也不借节点 U-049 擅自删除监控数据或套用计量丢弃期限。保留数据的彻底清理需未来另定监控点专属确认范围及未确认结果处理，再明确交付；这不是本项隐式承诺。
4. 本地卸载不自动删除/禁用服务端监控点、分组、目标或历史，不调用 DNS 写入；服务端管理动作继续走已授权的独立 API/许可/收敛流程。主控、节点、Filebeat、其他监控安装、共享目录/规则和符号链接目标不动。若本机安装主控，按 §15.3 拒绝卸载；无法证明归属的文件保留并汇总失败，不递归删除父目录。

### 15.4 升级

- **主控**：`master-task` 每 6 小时从授权中心获取发行清单；管理员在“维护升级”点击升级后：
  1. 预检（版本可升级、没有进行中的节点升级、磁盘空间、授权状态），下载并验签。
  2. 停止两个服务。
  3. `pg_dump` 备份。
  4. 执行迁移。
  5. 替换二进制。
  6. 启动并做健康检查。
  7. 失败时恢复旧二进制和数据库备份，重新启动旧版本。

  升级日志在页面上可查看。

  项目所有者 2026-12-24 确认（执行计划 `docs/plans/M9-02.md`）：

  - 先停服务再备份，避免两步之间写入的数据在回退时丢失。
  - 版本准入为严格 SemVer 2.0.0：`最低可升级版本 <= 当前版本 < 目标版本`，不允许降级。
  - 升级由本机 root 执行器完成，主控只能传发行 ID；执行器用 root 所有的发行公钥独立验签。
  - 健康检查用检查模式：新版本只开本机门户监听，不开节点通讯端口、不启动 `master-task`。检查通过并正常启动后，不再自动恢复数据库。
  - 回退时把备份恢复到新库再改名替换，失败的库改名保留到下一次升级成功；外部 PostgreSQL 账号没有建库权限时拒绝在线升级。
  - 升级备份单独存放，保留最近 3 份。
  - 只有授权正常或宽限期内可以发起升级；已经开始的升级不因授权状态变化中断。
  - `stable` 发布前页面显示 `trial` 版本并标明测试版，之后默认只显示 `stable`。
  - 除页面外提供 `install-master.sh --upgrade --ver <版本> --release-id <ID>`。
  - 节点和监控点制品跨版本保留，升级后旧版本节点仍能修复。
- **节点**：Agent 按 R-NODE-07 的固定目标、批次公式、五分钟升级健康超时及金丝雀健康后五分钟观察分批，版本准入及自动回退例外按 U-046；保留当前版本和上一稳定版本，健康检查失败自动回退。M3-08 不开放 Edge 管理升级，见 U-035。
- **数据库迁移**：只能前进；每个迁移在测试中都要从上一个发行版本的数据库执行一遍。

### 15.5 备份与恢复

- 每天 `pg_dump` 一次，保存在 `/opt/cdn-go/data/backups/`，默认保留 7 份。
- 恢复脚本 `restore-master.sh <备份文件>`：停服务、恢复数据库、启动、检查。
- ES 数据不备份（可通过 ES 快照自行备份）；恢复后运行 `init-es.sh` 重建模板。

### 15.6 主控搬迁

1. 在旧主控备份并拷贝备份文件和 `/opt/cdn-go/conf/`。
2. 在商店更换授权 IP，并清空机器码。
3. 在新机器安装同版本主控，恢复备份和配置。
4. 在新主控“维护操作 → 节点设置任务”批量修改节点的主控地址；无法连接的节点提供手动修改命令。

### 15.7 发行构建

`make release VERSION=x.y.z` 依次执行：

1. `make check`。
2. 编译主控、授权中心、Agent、监控点（garble）。
3. 构建前端并内嵌。
4. 打包 OpenResty 运行包。
5. 生成发行清单并签名。
6. 运行发布门禁。

发布门禁全部通过才能发布到 `stable` 渠道：

- 构建产物扫描：不含私钥、`.env`、测试凭据、调试符号。
- 在每个支持的系统上完成干净安装、重复安装、升级、卸载。
- 节点注册、建站、真实访问、HTTPS、CC 挑战、WAF 拦截、计量入账。
- 授权激活、校验、只读模式。
- 性能门禁（第 17.3 节）。

### 15.8 防逆向措施

不能做到不可破解，目标是提高成本：

1. garble 混淆（`-literals -tiny`），`-trimpath`，`-ldflags "-s -w"` 去除符号。
2. 授权判断分散在多处（接口守卫、biz 写方法、配置构建、节点注册），不集中在一个可轻易跳过的函数里。
3. 授权凭据由授权中心 Ed25519 签名，主控内只有公钥；伪造需要私钥。
4. 主控启动时校验自身二进制的 SHA-256 是否与已签名的发行清单一致，不一致时记录告警并上报授权中心。
5. 销售方的私钥（授权签名、发行签名）只在销售方服务器，任何客户交付物都不包含。
6. 发行包下载需要授权（第 14.5 节）。

---

## 16. 里程碑与任务

每个任务完成后按第 17 节验收。任务编号用于提交信息和进度记录。

### M0 工程基线与技术验证

- [x] M0-01 初始化 `CDN-Go` 仓库：引入 GoWind（记录上游提交号到 `docs/decisions/0001-gowind-baseline.md`）；上游文档移到 `docs/gowind/`；拷贝本文为 `docs/00_master-plan.md`；写 `AGENTS.md`。（2026-10-03 已完成）
- [x] M0-02 裁剪底座：（2026-10-03 已完成，审查通过）
  - 删除 `vue-element`、`react` 前端和 AI 模块（含 pgvector 依赖）。
  - 按 R-AUTH-07 和 R-AUTH-09 闲置多租户：实现租户号校验函数并接入登录和刷新令牌；关闭租户管理、租户套餐（`docs/gowind/plan_billing.md`）、租户到期扫描的入口和定时任务；隐藏角色的数据范围和字段权限配置界面。
  - 删除 GoWind 的脚本系统（`pkg/scripting` 及其管理页、钩子、脚本任务桥）和“自定义定时任务”管理功能（`sys_tasks` 的管理接口与页面）。GoWind 在代码中注册的系统任务（审计归档、通知派发与台账清扫）保留。
  - 删除 GORM 平行实现（`internal/data/gorm/`、`wiring_gorm.go` 及相关构建标签），只保留 Ent。
  - 用本地磁盘存储替换 MinIO：实现与现有 MinIO 客户端相同用途的存储接口（头像、文件上传、下载签名），文件保存在配置的目录（生产默认 `/opt/cdn-go/data/files`），删除 MinIO 配置和依赖；删除 GoWind 的“导出 JSON 备份到 MinIO”任务（数据库备份按第 15.5 节在 M9 实现）。
  - 删除或改写上游 `.github/` 工作流，使其只检查本项目保留的部分。
  - Go 模块路径和品牌名称改为本项目名称。
  - 建立根目录 `make check`，接入当时已有的 Go、Buf、前端检查；没有 Lua 代码时报告“不适用”，不得伪造通过。
  - 每删除一类内容后执行一次后端编译和 `pnpm run check:type`，保证全绿。
- [x] M0-03 启用 Casbin 默认拒绝；实现“所有路由必须声明权限或标记公开”的测试（R-AUTH-06）。
- [x] M0-04 落实接口约定（第 6.2 节）：错误体、新表的 64 位 ID 与前端类型生成器修正、时间、金额、列表字段白名单与分页上限、幂等（读取请求头的中间件加事务内的业务层函数）。GoWind 自带表的 32 位 ID 不改。
- [x] M0-05 版本化迁移（第 6.3 节）：Ent 加 Atlas 生成迁移文件；`cdn-master migrate` 内嵌执行并整批事务回滚；启动时检查未执行迁移；PostgreSQL 17 本地开发环境（`deploy/dev/compose.yaml`，只用于开发）；Atlas 许可证核实写入决策记录。
- [x] M0-06 在 `backend/app/` 下建立授权中心服务骨架；建立 `pkg/licenseproto`、`pkg/agentproto`、`pkg/configbundle` 空包。
- [x] M0-07 在现有 Vben 工作区（`frontend/admin/vue-vben`，不迁移目录）建立 `admin`、`user`、`license` 三个应用和生成的接口客户端包。
- [x] M0-08 单二进制构建：前端内嵌，`cdn-master api|task` 子命令；`api` 进程提供 HTTP、内嵌前端、SSE，只向队列投递任务；`task` 进程运行队列消费和代码中注册的系统定时任务，不开门户端口；`make check` 全部接入。
- [x] M0-R1 审查修复：授权重载自动恢复与 503、登记表唯一绑定来源、机器保留角色、服务迁移隔离与锁超时、幂等清理及契约、上传前置鉴权、周期去重、静态缓存/MIME、开发 SSE、交付入口与工具缓存、Atlas/HCL 许可记录；回归及完整门禁通过。完成后停止，等待审查，不进入 M0-09。
- [x] M0-09 技术验证：在 glibc 2.28 环境构建 OpenResty 运行包（含 libinjection），在第 15.1 节的系统上运行；用 FFI 调用 libinjection；验证 `ssl_client_hello_by_lua` 能否计算 JA3（第 10.6 节）；核对 libinjection 许可证。
- [x] M0-10 技术验证：单节点 ES 9 开启 TLS；为节点创建只有 `create_doc` 权限的 API Key（不可行时按第 10.10 节的退路）；Filebeat 写入数据流成功。
- [x] M0-11 压测脚手架：按第 17.3 节的 CDNFly 测试方法写好 `edge/bench/` 的脚本和三台机器的准备步骤；在 16 vCPU 机器上测“未加载 Lua 的 OpenResty 直接返回 200”和“最简 JS 挑战原型”两个基线，确认硬件有条件达到第 17.3 节的门禁，记录结果。
- [x] M0-12 写 `docs/decisions/0002-versions.md`，固定所有版本。

M0-11 分两步：M0-11A 只写脚本和准备文档；M0-11B 在项目所有者提供三台机器并批准后执行真实基线。执行顺序为 M0-09 → M0-10 → M0-11A → M0-12；M0-12 完成后可以开始 M1，M0-11B 在机器到位后补做（项目所有者 2026-10-03 确认）。M0-11B 完成前，M0-11 不勾选，M0 不算整体验收；M3（节点运行时与配置渲染）开始前必须完成 M0-11B。

2026-10-21 项目所有者另行批准先在本地准备 M0-11B 构建包和配置，运行 `make check`、更新文档并单独提交后停止；这不构成连接机器、变更三机环境、启动压测或实施 M3 的批准。范围见 [M0 计划 §6.8](plans/M0.md)，制品及检查记录见[本地准备记录](bench/M0-11B-local.md)。M0-11 继续保持未完成。

同日所有者随后提供三台机器并明确批准 M0-11B，确认 load/edge/origin 角色、独占、root:22，以及两个 CC 基线均为 16 worker、CPU 0–15。真实无 Lua/JS 原型正式结果为 621123.45 / 597449.38 RPS，JS 达到 209631 RPS 目标；正式期 socket/timeout、三机监听队列及网卡丢包增量均为零，源站计数增量为零。两项辅助分位数和一次切换未就绪的预热失败均完整留证，三机本轮进程已停止、原系统参数/端口/软件包/规则核验一致，原有服务保留。完整 `make check` 退出 0，M0-11 已完成；[真实报告与复用说明](bench/2026-10-21.md)、[执行范围](plans/M0.md)。独立提交后停止等待本轮审查，不实施 M3。


验收：`make check` 通过；管理端能真实登录；用户端和授权中心两个应用能独立构建和启动，用测试桩验证加载、空态、错误、成功和路由跳转（真实登录分别在 M2 和 M1 实现，不得提前勾选）；M0-09 到 M0-11 的验证结果写入决策记录。

### M1 授权中心与商店

- [x] M1-01 授权中心数据模型：客户、模板、授权、激活码、绑定、校验事件、变更日志、商店账号、设置、钱包、在售套餐、订单、发行版本。已补齐首次金额业务模型的 Ent 辅助函数和测试（M0-R1 审查要求）。
- [x] M1-02 `pkg/licenseproto`：签名凭据格式、规范化 JSON、Ed25519 签名与验签、请求签名；附带固定的测试向量。
- [x] M1-03 客户端接口：激活、校验，含 R-LIC-01 到 R-LIC-03、R-LIC-08、R-LIC-10。
- [x] M1-04 销售方管理端：客户、模板、授权（新建、延期、暂停、恢复、吊销、修改上限、解绑）、校验事件、变更日志、概览。
- [x] M1-05 商店：官网、邮箱注册与登录、TOTP、下单、提交哈希、取消、审核、领取激活码、续费（R-LIC-09，第 14.4 节）。
- [x] M1-06 商店自助：更换授权 IP、清空机器码（R-LIC-07）。
- [x] M1-07 发行版本管理与受控下载（第 14.5 节）。
- [x] M1-08 前端：`license` 应用的管理端与商店页面。
- [x] M1-09 授权中心安装脚本（`deploy/license/`）。

验收：客户 A、B 数据隔离；金额和钱包地址无法被篡改；并发重复审核只签发一次；同一交易哈希无法重复确认；未审核不能领取激活码；模拟主控能激活和校验；IP 或机器码不匹配时返回对应状态。

### M2 主控系统层

注意（M0-R1 审查）：用户端详情路由参数使用 ID，不在路径中放域名；带点路径不会回退到前端页面。随 M2 用户端路由与页面实现，M0-R1 不提前实现。

- [x] M2-01 管理员与终端用户两套登录、令牌受众隔离（R-AUTH-01）、终端用户不能访问 GoWind 自带接口（R-AUTH-08）、TOTP（R-AUTH-02）、首次改密（R-AUTH-05）。
- [x] M2-02 终端用户注册、邮箱验证、找回密码（R-AUTH-03、R-AUTH-04）；用户组。
- [x] M2-03 预置管理员角色和权限点；用户端角色 `cdn_customer`。（2026-10-18 已完成，停止等待审查）
- [x] M2-04 系统配置各分区、公告、消息、消息订阅（R-MSG-01）、通知框架（邮件、短信适配接口、通知任务）。注意（M0-R1 审查）：站内信发送补 outbox，在业务事务内记录待投递事件，交由 M2-05 消费与重试；M0-R1 只记录。M2-04 按已确认计划交付可工作的最小消费者，M2-05 扩展通用任务生命周期。
- [x] M2-05 后台任务框架与页面（第 6.5 节，R-TASK-01）；操作日志、登录日志。（2026-10-19 已完成，停止等待审查）
- [x] M2-06 授权接入：激活页面、定时校验、运行模式计算、只读守卫（R-LIC-04、R-LIC-05）、管理端授权信息展示。（2026-10-20 已完成，停止等待审查）
- [x] M2-07 管理端与用户端布局、菜单、服务概览页面骨架。（2026-10-20 已完成，停止等待审查）
- [x] M2-08 敏感数据加密与密钥轮换（第 6.3 节）；门户与节点通讯端口分离、节点 IP 访问门户返回 404（R-SEC-01）。（2026-10-20 已完成，停止等待审查）

验收：用户端令牌访问管理端接口被拒绝；只读模式下所有写接口和写任务都被拒绝，并有测试覆盖每个模块的代表接口。

### M3 节点、Agent 与配置发布

执行计划：[docs/plans/M3.md](plans/M3.md)，已于 2026-10-21 确认，Q1～Q9 / U-030～U-048 已按各条方案 1 同步。M0-11B、M3-01～M3-09 已完成并审查通过；U-049/U-050 已确认并同步 §10.3/10.10/15.3。2026-10-23 所有者调整执行安排：先进入下一项 M3-11，本轮受环境阻塞的 M3-10 双真实 VM 验证放到 M3-11 之后的下一轮，纳入 M3 总体验收待办。M3-10 本地实现亦未完成，保留工作区改动及未完成项，不因延期勾选或冒称通过；补齐实现和既定验证后才能关闭。此为当次顺序调整，不自动授权 M4。2026-10-24 U-051 方案 1 已同步 §9.17，M3-11 已完成本项及直接受影响链路验证，见[验证记录](validation/M3-11.md)；单独提交后停止等待审查。仅验证当前任务及直接受影响链路，保留最终通过数据，完成项单独提交后停止等待审查。节点制品/主 IP/版本保留仍按 U-039～U-041；支持系统按已确认 U-053 扩大，真实 VM 验收要求及操作授权边界保持。2026-10-24 所有者确认先同步 §15.1 和 M3 计划，再继续 M3-10 本地实现及定向验证；真实 VM 入口另行提供。环境待办不阻塞已授权本地工作，但未达到完成标准前不得勾选或作完成提交。 随后所有者授权先补齐安装页完整命令和实际就绪判断、沿用旧入口；安装页本项定向及浏览器验证通过，旧两端再查仍为 WSL，见[安装页续做](validation/M3-10-install-page.md)。真实双 VM 验收继续待办，不以本地引导就绪关闭任务。 随后所有者明确授权在既有两台 WSL 上执行安装、注册、修复及本轮节点彻底卸载的辅助定向验证，单独记录结果，不替代双真实 VM；未达完成标准前不勾选、不作完成提交。 本轮两端四链路与原数据复用通过，新增依赖及本轮节点资源已清理，见 [WSL 辅助验证](validation/M3-10-wsl.md)；双真实 VM、初始化后联合验收和完成门禁保持待办。

2026-10-24 所有者继续授权的 WSL 联合验证已审查通过：两端正式初始化、三服务实际运行、配置发布（4076/3296 ms）、语法失败保留旧版/回报后恢复、Filebeat 三流/轮转/重启去重及本轮节点彻底卸载通过。补齐运行时默认日志及临时目录创建时的归属登记；详见 [WSL 联合验证](validation/M3-10-wsl-joint.md)。随后已按所有者要求核对剩余条件，整理[双真实 VM 环境与操作清单](plans/M3-10-vm-acceptance.md)，仅作执行准备，未运行真实 VM 验收。WSL 仍为独立辅助证据，不替代双真实 VM 或完成门禁；M3-10 保持未勾选、不作完成提交。

按序交付及验收边界（M3 Q8 / U-037，2026-10-21 项目所有者确认）：

2026-10-24 最新执行安排：所有者明确“真 VM 先跳过，先把后续任务做完”，暂缓 M3-10 双真实 VM 及相关 M3 联合验收，授权推进后续里程碑。此安排覆盖前述仅允许 M3-11 的历史顺序限制；M3-10 仍未完成、未勾选、不作完成提交，双真实 VM 清单及最终通过数据继续保留，恢复验收时重新绑定实际入口和候选。下一项为 M4-01；先准备并确认 M4 执行计划，不把环境延期记为验收通过。

- 保持 M3-01～M3-11 顺序；前项交付后项必需的最小类型、策略加载入口和合法模板，后项再扩展，不提前勾选后项。M3-04 的基础 Lua/最低配置先接通，M3-05/09 完成各自完整能力。
- M3 实现通用节点选择/发布汇总算法、当前已有领域的真实数据接入和严格契约测试；没有网站时下发真实空集合，不添加生产演示网站。M4～M7 的线路、套餐、网站/证书/Stream、安全策略等接入真实数据和服务后，在所属里程碑补齐端到端及相应规则验收，明确此前仅验证契约的边界。
- 节点生命周期有 DNS 引用但适配器不可用时阻塞；零引用路径也必须以真实引用检查为依据，不能用空成功适配器伪造服务商回读。M4 接入真实 DNS/监控后补齐生命周期衔接验证。
- M3-01 只展示安装参数及安装链路未就绪状态；M3-10 按 §10.3 的实际引导条件展示完整命令，安装页可按所有者 2026-10-24 指示先补齐，双真实 VM 及任务完成状态另行验收。M3 的真实网站流量验证使用受控测试夹具并如实说明，不冒充 M6 正式业务接入。
- Q5 / U-034 的覆盖层级和字段表确认流程已批准；M3-04/05 最低子表已按 U-042/U-043 确认，见 §9.16.1/9.16.2。M3-09 完整 schema 表及资源语义已按 U-047 确认，见 §9.16.3；其余未列值仍须另行确认。

- [x] M3-01 区域、节点、附加 IP、安装令牌数据与页面（第 9.2 节）。（2026-10-21 已完成，停止等待审查）
- [x] M3-02 `agent/`：注册、心跳、长轮询任务、制品下载（第 10.3、10.4 节，R-AGENT-01 到 R-AGENT-03）。（2026-10-21 已完成，停止等待审查）
- [x] M3-03 配置包构建与 outbox 合并、版本管理、发布状态（第 10.5 节，R-CFG-02 到 R-CFG-05）。（2026-10-21 已完成，停止等待审查）
- [x] M3-04 Agent 渲染、测试、重载、自检、回退（R-AGENT-04）；默认拒绝 server（R-SITE-05）。（2026-10-21 已完成，定向验证后停止等待审查；[记录](validation/M3-04.md)）
- [x] M3-05 OpenResty 基础 Lua：策略加载、路由、错误页、计量、结构化日志。（2026-10-21 已完成，定向验证后停止等待审查；[记录](validation/M3-05.md)）
- [x] M3-06 计量上报与 `cdn_usage_minute` 写入（R-USE-01）；节点监控数据写入 ES。（2026-10-22 已完成，定向验证后停止等待审查；[验证](validation/M3-06.md)、[数据复用](validation/M3-06-dataset.md)）
- [x] M3-07 节点启用、禁用、删除、替换、初始化流程（R-NODE-01 到 R-NODE-06）；节点数量上限（R-LIC-06）；ES API Key 管理。（2026-10-22 已完成，定向验证后停止等待审查；[验证](validation/M3-07.md)、[数据复用](validation/M3-07-dataset.md)）
- [x] M3-08 节点 Agent 升级分批（R-NODE-07、U-046 版本准入）；Edge 管理升级明确未支持，后续开放另行确认（U-035）。
- [x] M3-09 Nginx 配置及错误页的“全局 → 区域 → 节点”覆盖（R-CFG-01），资源限额的“全局 → 区域”覆盖；按已确认完整 schema 表及资源语义实施（U-034、U-047）。
- [ ] M3-10 节点安装与卸载脚本、Filebeat 配置。
- [x] M3-11 节点实时监控页面。

验收：在两台真实虚拟机上安装节点并注册；修改配置后节点在 10 秒内应用，从 DB 提交至 Agent 完成下载、测试、重载、自检并回报 `APPLIED` 计时，包含两秒合并，保留逐阶段证据（U-032）；故意通过隔离测试夹具下发会导致 `openresty -t` 失败的已签配置时节点回退并报告，不放宽正常接口的 schema 校验；停止测试主控后节点继续服务。后续领域的真实业务验收按上述 U-037 边界补齐，不据此提前宣称完成 M4～M7。

### M4 DNS、线路与监控

执行计划：[docs/plans/M4.md](plans/M4.md)，2026-10-24 已获所有者确认。M4-01～03 已完成并独立提交；M4-04 为 `de74d12`。2026-10-31 所有者授权子智能体依序完成 M4-04～06，逐项通过并独立提交后继续下一项；M4-05 的 U-063 整套方案 1、U-064 方案 1 已确认、先同步并落实，现已完成本项及直接链路验证，勾选并独立提交后继续 M4-06。真实 DNS 总体验收仍需隔离域名/凭据与精确操作范围；本地原生协议夹具不能替代真实服务商，M3-10 双真实 VM 继续暂缓、未勾选且不作完成提交。

2026-10-25：M4-01 已审查通过，所有者授权开始 M4-02。启动核查的 [U-056](UNKNOWN.md#u-056-m4-02-dns-账号变更与在途任务的执行身份)已获所有者确认方案 1，并同步 §8.4/§9.5 和 M4 计划；随后新增接口/模型及基础草稿；继续恢复设计时发现 [U-057](UNKNOWN.md#u-057-m4-02-无原生-id-的不确定创建与人工恢复入口)，U-057 已确认方案 1 并同步 §8.4/§9.5 和计划；账号/根域名、可靠任务及严格限定的人工归属恢复已交付，本项和直接受影响链路通过，见 [M4-02 验证](validation/M4-02.md)。M4-02 单独提交后停止等待审查，M3-10 真实 VM 继续暂缓、不勾选、不作完成提交。

2026-10-25：M4-02（`b5cc1fb`）已审查通过，所有者授权开始 M4-03；启动核查发现 [U-058](UNKNOWN.md#u-058-m4-03-未绑定根域名时的线路保存与能力校验)，U-058 已确认方案 1，并先同步 §9.3 和 M4 计划；无引用可保存内部合法配置、明确待校验且不发布，实际引用前逐 zone 严格校验，继续 M4-03 实现。M4-03 尚未完成/未勾选；M3-10 真实 VM 继续暂缓，不作完成提交。

2026-10-25：U-058 已同步后继续计算规则核查，发现 [U-059](UNKNOWN.md#u-059-m4-03-同一-ip-的备用默认解析权重冲突)，U-059 已确认方案 1，并先同步 §9.3 和 M4 计划；启用备用默认候选同 IP 须同权重，冲突整项拒绝，实际回退只发布一次，继续 M4-03 实现。M4-03 未完成/未勾选；M3-10 真实 VM 继续暂缓。

2026-10-25：U-059 已同步后继续能力投影核查，发现 [U-060](UNKNOWN.md#u-060-m4-03-无权重服务商的成员权重语义)。U-060 已确认方案 1 并先同步 §9.3 和 M4 计划；无权重实际目标仅允许成员权重 1，按普通解析省略原生权重，继续 M4-03。M4-03 未完成/未勾选，M3-10 真实 VM 继续暂缓。

2026-10-25：U-060 已同步并继续 M4-03，已有确定性算法/测试、接口和模型候选；接入成员保存及生命周期前发现 [U-061](UNKNOWN.md#u-061-m4-03-禁用节点的成员编辑与恢复快照)。U-061 已确认方案 1 并先同步 §9.2/§9.3 和 M4 计划；禁用期间冻结该节点成员，同组其他节点可编辑，继续 M4-03 实现。未达完成标准、未勾选/未提交；M3-10 真实 VM 继续暂缓。

- [x] M4-01 `pkg/dnsprovider` 接口与第一批服务商。
- [x] M4-02 DNS 账号、根域名、记录 outbox、generation、读回确认（R-DNS-01、R-DNS-05 到 R-DNS-07）。
- [x] M4-03 线路分组、成员、DNS 线路、主备、备用默认解析、权重（R-LINE-01 到 R-LINE-06）。
- [x] M4-04 记录核对、补齐、孤儿删除、DNS 错误页（R-DNS-02 到 R-DNS-04）。
- [x] M4-05 监控点程序与协议；监控组、策略、目标、判定、DNS 动作、切换日志、通知（R-MON-01 到 R-MON-06）。
- [x] M4-06 L2 配置、成员、条件，L1 回源 L2 与探测（R-L2-01 到 R-L2-03）。

验收：用阿里云或 Cloudflare 的测试域名完成线路 A 记录的发布、摘除、恢复，每一步都有读回确认；监控点不足时不改 DNS。

2026-10-25 M4-03 交付：U-058～U-061 已同步并落实；线路 CRUD/成员与主附加 IP、确定性主备/默认兜底、逐实际目标能力、权重、事务期望/outbox、冻结/启用/删除/替换及管理页完成。定向竞态、十一组真实 PG/停启复用、独立 M4 候选与浏览器连续 5/5、生成/迁移/静态/类型/构建检查通过；[验证](validation/M4-03.md)、[命令](validation/M4-03-checks.txt)、[最终数据](validation/M4-03-dataset.md)、[模块契约](specs/line-groups.md)。无实际套餐引用时待校验且零 DNS 效果；M5 实际引用、M4 真实服务商验收和 M4-06 L2 接入仍由对应任务落实。已勾选本项，单独提交后停止等审查，不开始 M4-04；M3-10 双真实 VM 持续暂缓、未勾选且不作完成提交。

2026-11-02 M4-04 交付：四类只读核对、完整对象/目标/代次摘要确认、缺失精确补齐、仅已归属对象漂移覆盖、逐孤儿精确删除与回读、错误页及可靠重试完成；外来同名对象只冲突，不接管。已知不确定删除的只读后继保留旧终态，实际写入前的零效果意图按自身任务/CAS 清理，不抹真实不确定效果；补齐同名外来混合、并发审批、取消/许可/租约及跨代竞态。八组真实 PG/升级回滚及同卷只读复用、独立 M4 候选、完整 biz 89.8%、前端 9/9、浏览器 6/6 与续期/停启只读复用、生成/Buf/迁移/静态/类型/门户和 Linux 构建通过，见[验证](validation/M4-04.md)、[命令](validation/M4-04-checks.txt)、[最终数据](validation/M4-04-dataset.md)、[浏览器](validation/M4-04-ui.md)。只保留最终通过 UI 和八组 PG 数据，服务/存储已停止；0019→0020 的正确唯一约束保持，Ent 模型已显式对齐，无 DROP 迁移。独立提交本项后按已授权批次继续 M4-05/06，遇新歧义仍记录并停止。真实 DNS 总体验收未执行，M3-10 暂缓及原未提交候选/历史通过组保持。

2026-11-03 M4-05 交付：独立监控程序/身份与安装修复/普通卸载、监控组/策略/目标、持久轮次、精确纳秒 TX 收据、双暂停原因、总开关守卫、通知/outbox、ES 不可变投影和管理页完成。普通卸载保留数据、repair 原身份，本项无 monitor purge。完整 biz 86.5%、本项及直接调用旧例、十一组 PG/secret、四协议双 Linux 进程和身份重启通过；实际 DNS 主备效果以原身份受控签名结果/Agent TX 在本地原生协议夹具严格补验，不冒充新物理探测。105 条结果跨两 backing 全文只读一致，105 个监控与8个遥测投影任务成功；六个浏览器逻辑组分段通过，最终8图/只读检查点、原卷续期/停启复验通过。原5容器/服务停止、4卷和15库保留，UI_SUCCESS 仅在检查完成后生成；原85条事实、身份和成员摘要保持。生成/Buf/迁移/静态/类型/门户与 native/Linux 构建通过；仅 ES writer 相对 core v4 发生最终生产差异，测试引用环境、主备断言及精确 GET 白名单已纠正。见[验证](validation/M4-05.md)、[命令](validation/M4-05-checks.txt)、[数据](validation/M4-05-dataset.md)、[UI](validation/M4-05-ui.md)。未运行真实服务商、系统认证矩阵或全仓回归，原因和边界如实登记；M3-10 原候选及历史通过数据保持。

2026-11-03 M4-06 前置状态：M4-05 已独立提交 `502b1a0`。按已确认批次继续只读核查时发现[U-065](UNKNOWN.md#u-065-m4-06-l2-条件缓存选路与内部-http-协议的边界)，条件/URL 身份/缓存资格及内部 hop 与头信任待确认；提案未作为总体产品规则生效。此为确认前历史停点。2026-11-03 所有者已整体采用 U-065 方案 1，现已先同步 §8.2/§9.4/§9.9/§10.11 与计划并继续 M4-06；完成前仍未勾选、不作完成提交。M4-05 通过数据保持停机、M3-10 双真 VM 继续暂缓。

2026-11-04 M4-06 完成交付：U-065 已落实为严格共享配置、L2 控制面/管理页及 Agent/OpenResty 两层回源与探测。本项/直接链路、真实两层运行时和共享契约完整工程门禁各阶段通过；原 121 条浏览器用例按 14+106+1 分段通过，原通过组只读复验、八张最终截图及停机归属检查通过。所有者已明确授权恢复夹具误写的 Git 元数据，原分支/空索引/工作区状态及 5,384 个文件哈希核对一致；组合候选验证后合入，仅将 M4-06 独立候选内容纳入本次提交，保留 M3-10 未提交内容。本项已勾选，单独提交后停止等待审查；[验证记录](validation/M4-06.md)、[计划](plans/M4.md)、[最终数据](validation/M4-06-dataset.md)。真实 DNS/M4 总体验收未执行；M3-10 双真实 VM 继续暂缓、未勾选且不作完成提交。

### M5 套餐与财务

执行计划见 [M5 计划](plans/M5.md)，2026-11-10 已获所有者审查通过。U-066 和 [U-067](UNKNOWN.md#u-067-m5-01-基础套餐和分组的删除边界)均采用方案 1，已同步 §8.2、§8.5、§9.3 和 §9.7。M5-01 已完成，见[验证记录](validation/M5-01.md)。M4 真实 DNS 总体验收列为[待办](plans/M4.md#m4-真实-dns-总体验收待办)，M3-10 双真实 VM 继续暂缓。

- [x] M5-01 套餐分组、套餐方案、专属分配（R-PKG-01、R-PKG-04）。
- [x] M5-02 用户套餐、快照、套餐 CNAME 生命周期（R-PKG-02、R-PKG-03、R-PKG-06）。（2026-11-11 完成并通过审查，[验证记录](validation/M5-02.md)）
- [x] M5-03 升级包、流量包（R-PKG-09、R-PKG-14、U-069）。（2026-11-11 完成，[验证记录](validation/M5-03.md)）
- [x] M5-04 营销规则、优惠码与价格计算（R-PKG-15）。（2026-11-11 完成，[验证记录](validation/M5-04.md)）
- [x] M5-05 钱包、USDT 充值、审核、余额流水、订单（R-FIN-01 到 R-FIN-06、R-FIN-08）。（2026-11-11 完成，[验证记录](validation/M5-05.md)）
- [x] M5-06 余额购买、续费、管理员分配（R-PKG-05、R-FIN-04、R-FIN-05）。（2026-11-12 完成，[验证记录](validation/M5-06.md)）
- [x] M5-07 用量汇总、额度判断、停服与恢复（R-PKG-07、R-PKG-08、R-PKG-10）及连接数上限（R-PKG-11）。（2026-11-12 完成，[验证记录](validation/M5-07.md)）
- [x] M5-08 欠费（R-FIN-07）。
- [x] M5-09 套餐监控、用量查询页面；用户端“我的套餐”“套餐购买”“流量包”“账户充值”“消费记录”。
- [x] M5-10 删除已售套餐的两种方式（R-PKG-13、U-086）。（2026-11-12 完成，[验证记录](validation/M5-10.md)）
- [x] M5-11 计费期记录（R-PKG-15 中的计费期部分）；套餐变更：可变更条件、资源校验、金额计算、事务写入（R-PKG-16 到 R-PKG-19）；用户端“变更套餐”页面与管理端“变更套餐”操作。（2026-11-12 完成，[验证记录](validation/M5-11.md)）
- [x] M5-12 跨线路变更的双发、DNS 切换、旧线路清理与重试（R-PKG-20，依赖 M3 配置发布和 M4 DNS）。

验收：价格计算、快照、续费、额度扣减顺序、停服恢复都有自动化测试；并发购买不会多扣或少扣余额。另外需要通过以下测试：

- 跨月清零：用测试时钟跨过 1 日 0 点，已用清零、`TRAFFIC_EXHAUSTED` 自动移除、流量包剩余不变。
- 套餐变更金额：用固定数值的测试向量覆盖升级补差、降级退款、多个计费期叠加、免收差价、连续两次变更，结果精确到 0.01。
- 资源不满足时拒绝且不扣款。
- 在真实节点上做一次跨线路变更，切换过程中持续访问网站不出现错误。

### M6 网站、证书、刷新预热与四层转发

2026-12-12 项目所有者确认：先按 [网站最小闭环计划](plans/M6-slice.md) 执行 S0～S9（网站模型、回源、缓存、上传证书 HTTPS，并在真实 VM 和真实域名上验收，同时完成 M3-10），再做本节其余任务。

- [x] M6-01 网站数据模型、域名唯一、默认配置复制（R-SITE-01、R-SITE-02、R-SITE-09、R-SITE-11）。
- [x] M6-02 添加网站（单个、批量）、校验顺序、额度校验（R-SITE-03、R-PKG-12）。
- [x] M6-03 网站编辑的七个选项卡（CC 和 WAF 选项卡在 M7 完成）与对应 Lua 和模板实现；网站 CNAME 与切换套餐（R-SITE-04）；缓存键含 `$host`（R-SITE-06）。
- [x] M6-04 端口规则、停用页面、自动发布（R-SITE-07、R-SITE-08、R-SITE-12）；删除流程（R-SITE-10）。
- [x] M6-05 分组、默认设置、解析检测、导出、批量修改。
- [x] M6-06 证书上传、ACME 申请、批量申请、续期、候选发布（R-CERT-01 到 R-CERT-03、R-CERT-05 到 R-CERT-07）；用户 DNS API。
- [x] M6-07 一键申请证书（R-CERT-04）。
- [x] M6-08 刷新预热（R-CACHE-01 到 R-CACHE-03）。
- [x] M6-09 四层转发与分组、默认设置、计量（R-STREAM-01 到 R-STREAM-04）。

验收：在真实节点上完成建站、回源、缓存命中（`X-Cache-Status`）、HTTPS、强制 HTTPS、HTTP/2、WebSocket、URL 转向、防盗链、刷新与预热、四层 TCP 和 UDP 转发。

### M7 安全

- [x] M7-01 CC 匹配器、过滤器、规则组、规则，用户级与系统级，内置规则组种子数据（R-CC-01、R-CC-05）。
- [x] M7-02 Lua CC 执行：频率、全部挑战类型、302、Cookie 签名与共享域（R-CC-03、R-CC-04）。
- [x] M7-03 URL 鉴权方式 A、B。
- [x] M7-04 拉黑方式与 ipset、自动切换、爬虫验证、TLS 握手防护、全局黑白名单（R-CC-02、R-CC-08）。
- [x] M7-05 网站 CC 设置选项卡；节点能力检查（R-CC-06、R-CC-07）。
- [x] M7-06 ACL（R-ACL-01 到 R-ACL-03）。
- [x] M7-07 封禁事件上报、当前封禁、解封任务、拉黑日志页面。
- [x] M7-08 WAF 内置 10 个模块、解码管线、请求上限（R-WAF-01、R-WAF-04）。
- [x] M7-09 WAF 规则库、规则编辑器、订阅、预置规则库、放行规则、自动封禁（R-WAF-03）。
- [x] M7-10 网站 WAF 选项卡、套餐权限联动（R-WAF-02）、WAF 全局配置与覆盖。
- [x] M7-11 WAF 样本集与 `make waf-eval`（第 10.8 节）。
- [x] M7-12 第二批 DNS 服务商。（DNSLA、51DNS、京东云、DNS.COM；DNSDUN 经所有者 2026-12-18 确认排除）

验收：每种挑战在真实浏览器中可以完成；超过阈值后被拉黑并能解封；URL 鉴权按 CDNFly 文档的示例代码生成的地址可以通过；WAF 样本评估达到第 10.8 节的目标；第 17.3 节性能门禁通过。

### M8 统计、日志与通知

- [ ] M8-01 ES 数据流、模板、ILM 与保留天数同步。
- [ ] M8-02 网站实时监控、四层实时监控（R-STAT-03、R-STAT-07、R-STAT-09）。
- [ ] M8-03 网站统计分析 8 个排行（R-STAT-01 到 R-STAT-06）。
- [ ] M8-04 访问日志查询、详情、下载任务（R-STAT-08）。
- [ ] M8-05 WAF 日志概览与明细（R-WAF-05）。
- [ ] M8-06 服务概览（R-OV-01 到 R-OV-03）。
- [ ] M8-07 6 类用户通知的触发与发送。
- M8-08 已取消：开放 API 与文档页不做（项目所有者 2026-12-24 决定，见第 7.5 节）。
- [ ] M8-09 第三批 DNS 服务商。

验收：用真实流量产生数据后，各页面数字与原始日志手工核对一致；用户 A 看不到用户 B 的任何数据（R-ES-01）。

### M9 交付与运维

- [x] M9-01 主控安装、重复安装检测、卸载（第 15.2 节）。
- [ ] M9-02 主控在线升级与回退；节点升级回退（第 15.4 节）。
- [ ] M9-03 备份、恢复、主控搬迁、节点设置任务（第 15.5、15.6 节）。
- [ ] M9-04 防逆向构建与二进制自校验（第 15.8 节）。
- [ ] M9-05 发行构建与门禁（第 15.7 节）。注意（M0-R1 审查）：补版本号注入与验证、实际链接依赖的第三方许可清单（含独立 MPL-2.0 的 HCL），本轮只记录。
- [ ] M9-06 全系统回归：按第 15.1 节 U-053 扩大的分组件交付矩阵维护目标系统及维护状态；为纳入认证的每个系统完成“主控加两节点加一个监控点”的完整验收，新增主控/授权中心系统须补对应签名依赖包与包管理适配。兼容准入不等于实测通过，不沿用历史六系统结论。

验收：第 17 节全部满足。

---

## 17. 完成标准与验收

### 17.1 单个任务的完成标准

1. 代码、迁移、接口定义、前端页面都已提交。
2. 对应规则及受影响功能有自动化测试并通过，按第 6.7 节完成适用的工程检查，记录影响范围、实际结果及未运行项；仅在触发完整回归条件时要求 `make check` 或相应 `make check-full` 通过。纯文档变更按该节的文档检查要求验收。
3. 有界面变更时，用 Playwright 或真实浏览器验证本项及受影响流程，包括加载、空态、错误、成功四种状态；不默认遍历无关页面。
4. 变更节点运行时、渲染、Lua 或配置应用流程时，在真实 OpenResty 上验证相关行为（集成测试或获批虚拟机）；其他节点功能按实际影响验证相应 Agent/数据库/进程链路，不因属于节点模块就重复无关运行时矩阵。
5. 更新 `docs/progress.md`；有新的未知点时更新 `docs/UNKNOWN.md`。

### 17.2 安全检查（每个里程碑结束时）

- 越权测试：用户 A 访问用户 B 的网站、证书、订单、日志、下载任务、规则全部返回 404。
- 管理端接口用用户端令牌访问全部返回 401 或 403。
- 敏感字段在接口响应、日志、错误信息中都不出现。
- SSRF 测试：源站健康检查、WAF 订阅地址填写内网地址时被拒绝。

### 17.3 性能门禁（M7 之后每次发布）

项目所有者 2026-10-03 确认：节点性能目标与 CDNFly v6 公布的数据对齐。测试环境和方法必须照搬 CDNFly 的公开测试，否则数字没有可比性。压测脚本放在 `edge/bench/`，每次结果连同机器型号、系统、OpenResty 版本、worker 配置写入 `docs/bench/<日期>.md`。

**防 CC 测试**（对照 [防 CC 性能数据](https://doc.cdnfly.com/docs/xingnengshuju)）：

- 机器：节点 16 vCPU、16 GiB 内存（CDNFly 使用阿里云 ecs.u1-c1m1.4xlarge），Ubuntu 24.04。压测机与节点在同一内网，压测机配置不低于节点。
- 配置：关闭访问日志；网站规则为“5 秒内允许 999999999 次 JS 挑战”，即永不拉黑、每个请求都返回 JS 挑战页面。
- 命令：`wrk -t8 -c5000 -d30s --timeout 10s http://<节点IP>/`。

**WAF 测试**（对照 [WAF 性能数据](https://doc.cdnfly.com/docs/WAFxingnengshuju)）：

- 机器：压测机、节点、源站三台，均为 16 vCPU、14 GiB 以上。
- 节点：12 个 worker 绑定 CPU 4 到 15，CPU 0 到 3 留给系统和 Agent；`keepalive_requests 10000`，超时 30 秒；关闭缓存、gzip、限速、访问日志和 WAF 日志写出。
- WAF：10 个内置模块全部为“防护”，关闭自动封禁。
- 请求：每个请求带唯一编号。
  - 正常：`GET /waf-perf?id=<编号>`。
  - SQL 注入：`id=<编号>%27%20OR%20%271%27=%271%27--%20`。
  - XSS：JSON POST `{"comment":"<script>alert(<编号>)</script>"}`。
- 命令：`wrk -t8 -c5000 -d30s --timeout 30s --latency -s <脚本> http://<节点IP>/waf-perf`，先预热 15 秒，再正式运行 30 秒；四个场景分别单独测试。

**门禁目标：**

| 场景 | 目标（CDNFly 公布值） |
| --- | --- |
| 始终 JS 挑战 | 不低于 209,631 次请求每秒 |
| 正常小 GET，关闭 WAF | 不低于 144,023 次请求每秒 |
| 正常小 GET，开启 WAF | 不低于 129,598 次请求每秒，且相比关闭 WAF 的吞吐损失不超过 10.02% |
| SQL 注入，开启 WAF | 不低于 81,646 次请求每秒，全部被拦截且不回源 |
| XSS，开启 WAF | 不低于 80,775 次请求每秒，全部被拦截且不回源 |
| 所有场景 | 正式运行期间无 socket 错误、wrk 超时、listen 队列溢出或丢弃 |

延迟参考值（不作为门禁，但要记录）：正常小 GET 开启 WAF 时 P50 约 36 毫秒、P95 约 56 毫秒、P99 约 64 毫秒。

如果测试机型号与 CDNFly 不同，必须在同一台机器上同时测一次“未加载任何 Lua 模块的 OpenResty 直接返回 200”作为参照，并在报告中说明差异。不能以换了机器为由放宽门禁；未达标时先做性能优化，确实无法达到时写决策记录，说明差距和原因，由项目所有者决定是否接受。

**主控门禁**（CDNFly 未公布，本项目自定）：

| 场景 | 目标 |
| --- | --- |
| 主控管理端列表接口 | 10 万条网站数据下 P95 不超过 300 毫秒 |
| 配置发布 | 1 万个网站、20 个节点时，单次修改到全部节点应用不超过 30 秒 |

---

## 18. 参考资料对照

| 模块 | CDN-Rj 旧规格（行为参考） | CDNFly v6 文档 |
| --- | --- | --- |
| 总体、角色 | `01_site-map.md`、`04_role-differences.md` | [功能介绍](https://doc.cdnfly.com/docs/gongnengjieshao) |
| 管理端功能清单 | `02_admin-feature-inventory.md` 的模块矩阵 | [管理员文档](https://doc.cdnfly.com/docs/guanliyuanwendang) |
| 用户端功能清单 | `03_user-feature-inventory.md` 的模块矩阵与各功能小节 | [用户文档](https://doc.cdnfly.com/docs/yonghuwendang) |
| 数据模型 | `05_entities-data-model.md` 中 2026-07-31 之后的“最终模型”小节 | — |
| 业务规则 | `06_business-rules.md` 中 2026-07-30 之后的小节 | — |
| 接口语义 | `07_api-behavior.md` | [v6 API](https://doc.cdnfly.com/api/v6/) |
| 验收项 | `08_qa-checklist.md` | — |
| 节点与控制面 | `12_node-agent-control-plane-design.md`、`23_control-plane-reliability-remediation-20260830.md`、`24_agent-install-registration-hardening-20260830.md` | [节点安装](https://doc.cdnfly.com/docs/jiediananzhuang)、[节点管理](https://doc.cdnfly.com/docs/jiedianguanli) |
| 线路与 DNS | `27_public-attached-ip-dns-acceptance-20260904.md` | [线路分组](https://doc.cdnfly.com/docs/jiedianfenzu)、[DNS 设置](https://doc.cdnfly.com/docs/DNSshezhi) |
| 监控 | `26_node-monitoring-acceptance-20260901.md` | — |
| L2 | — | [如何配置 L2 节点](https://doc.cdnfly.com/docs/ruhepeizhiL2jiedian) |
| 网站与缓存 | `17_certificate-site-management-e2e-plan.md` | [新增网站](https://doc.cdnfly.com/docs/xinzengwangzhan)、[网站编辑](https://doc.cdnfly.com/docs/wangzhanbianji)、[缓存配置](https://doc.cdnfly.com/docs/huancunpeizhi) |
| 证书 | `28_public-acme-and-remaining-acceptance-20260904.md` | [证书管理](https://doc.cdnfly.com/docs/zhengshuguanli) |
| 套餐 | `06_business-rules.md` 套餐相关小节 | [快速开始](https://doc.cdnfly.com/docs/kuaisukaishi)、[套餐管理](https://doc.cdnfly.com/docs/taocanguanli) |
| CC | `31_cc-client-three-types-gap.md`、`33_cc-work-and-verification-handoff.md`、`36_cc-remaining-spec-and-public-acceptance-20261002.md` | [CC 规则](https://doc.cdnfly.com/docs/CCguize)、[CC 参数配置](https://doc.cdnfly.com/docs/CCcanshupeizhi) |
| ACL | — | [ACL 管理](https://doc.cdnfly.com/docs/v5.x/ACLguanli) |
| WAF | — | [WAF 介绍](https://doc.cdnfly.com/docs/WAFjieshao)、[WAF 防护](https://doc.cdnfly.com/docs/WAFfanghu)、[WAF 性能](https://doc.cdnfly.com/docs/WAFxingnengshuju) |
| 四层转发 | — | [四层转发](https://doc.cdnfly.com/docs/sicengzhuanfa)、[新增转发](https://doc.cdnfly.com/docs/xinzengzhuanfa)、[转发编辑](https://doc.cdnfly.com/docs/zhuanfabianji) |
| 刷新预热 | — | [刷新预热](https://doc.cdnfly.com/docs/shuaxinyure) |
| 全局配置 | `19_global-config-e2e-acceptance-plan.md`、`21_global-config-completion-audit.md` | [全局配置](https://doc.cdnfly.com/docs/quanjupeizhi) |
| 统计 | `18_overview-statistics-acceptance-plan.md` | — |
| 授权与商店 | `25_license-control-agent-acceptance-20260831.md`、`30_license-storefront-and-docker.md` | [更新授权](https://doc.cdnfly.com/docs/ruhegengxinshouquanxinxi)、[搬迁主控](https://doc.cdnfly.com/docs/ruhebanqianzhukong) |
| 安装与运维 | `29_public-test-environment-deployment-handoff-20260907.md`、`34_vm-install-node-acceptance-20261001.md` | [主控安装](https://doc.cdnfly.com/docs/anzhuangshuoming)、[初始化 ES](https://doc.cdnfly.com/docs/ruhechushihuaElasticsearch) |
| 性能参考 | — | [防 CC 性能](https://doc.cdnfly.com/docs/xingnengshuju) |

旧规格里涉及 Java、yudao、MySQL、Docker 交付、租户、旧客户过渡、旧 A 方式 HMAC 兼容的内容，在新项目中一律不适用。

---

## 19. 项目所有者已确认事项

2026-10-03 确认，已写入正文，实现时不再询问：

| 编号 | 问题 | 结论 | 正文位置 |
| --- | --- | --- | --- |
| Q1 | 套餐流量周期 | 按自然月重置，取代旧项目“整个有效期共用”的规则 | R-PKG-07、R-PKG-09 |
| Q2 | 是否支持套餐之间的升级和降级 | 支持，剩余价值按计费期折算，补差或退回余额 | R-PKG-16 到 R-PKG-20 |
| Q3 | 支付方式 | 只做 USDT/TRC20 人工审核 | 第 1.3 节、第 9.8 节 |
| Q4 | 性能目标 | 与 CDNFly 公布数据对齐 | 第 17.3 节 |

M3 执行计划于 2026-10-21 获项目所有者确认，Q1～Q9 均采用建议方案 1，已写入正文：

| 编号 | 确认结论 | 正文位置 |
| --- | --- | --- |
| M3 Q1 / U-030 | 保留原始节点凭据 HMAC；主控保存哈希及 keyring 加密验签密钥，绑定 AAD 并纳入校验/轮换 | §8.2、§10.4 |
| M3 Q2 / U-031 | Agent 首次联网前加密保存待注册原令牌及稳定身份，0600，确认注册后清除；主控仍只存令牌哈希，修复不换身份/令牌 | §8.2、§10.3 |
| M3 Q3 / U-032 | 心跳十五秒不变，长轮询携带期望配置版本并即时唤醒；十秒验收含两秒合并和应用回报 | §10.4/10.5、§16 M3 |
| M3 Q4 / U-033 | 安装意图不占名额，注册创建计数节点；删除完成软删释放名额、保留历史；替换不超额，启用发新 ES Key 后恢复 DNS | §8.2、§9.2、§10.3/10.10、R-LIC-06 |
| M3 Q5 / U-034 | 资源只做全局/区域覆盖；Nginx/错误页做三级；未定 schema 类型范围/默认值先提交字段表另行确认 | §8.12、§9.16、§16 M3-09 |
| M3-05 / U-043 | 共享字典、错误页、日志最低子表及计费/实际字节分离；请求及 Stream 会话按结束分钟计量、每秒并发采样已确认 | §8.13、§9.16.2、§10.6/10.9、§11.2 |
| M3-06 / U-044 | 未确认计量从分钟结束起保留 24 小时；到期停止补报、清理本地未确认数据并告警，主控已入账数据保持 | §10.9 |
| M3-04 / U-042 | 最低 worker/日志/策略字典字段范围、默认值及继承已确认；空节点 80/443，HTTP 404，HTTPS 拒绝未知/缺失 SNI，禁止 Host/SNI 跨网站路由 | §9.16.1、§10.5、§16 M3-04 |
| M3 Q6 / U-035 | 固定目标集及 20% 向上取整/最多二十台批次；五分钟健康超时与健康后五分钟观察分开，离线/失败阻断；M3 先交付 Agent 升级 | R-NODE-07、§10.4、§15.4、§16 M3-08 |
| M3 Q7 / U-036 | M3 初始化必要数据流及无删除阶段 ILM，不回填保留初值、不自动删除；M8 再接实际保留设置与删除阶段 | §8.1、§11.2 |
| M3 Q8 / U-037 | 按序交付最小前置及通用算法/真实已有领域；后续里程碑补真实业务验收，DNS 缺适配器有引用则阻塞，M3-10 才开放完整安装命令 | §9.2、§10.3、§16 M3 |
| M3 Q9 / U-038 | 安装令牌绑定发行/文件且仅在有效未消费时下载，注册后节点 HMAC；主控按既有授权中转，可信预置 CA/发行公钥后再下载脚本 | §8.2、§10.3/10.4、§14.5 |

上述确认本身不等于具体 schema 缺省数值已获批准，也不替代逐项实施授权。初次同步时 M0-11B 尚未完成；现其及 M3-01 均已获审查通过，本轮另获授权完成 M3-06，之后停止等待审查。实现过程中出现的新问题记入 `CDN-Go/docs/UNKNOWN.md`；会影响计费、授权、DNS 或数据删除的问题，需要先请项目所有者确认再实现。

M4 执行计划于 2026-10-24 获项目所有者确认；M4-01 启动后的以下两项均确认采用建议方案 1，已写入正文：

| 编号 | 确认结论 | 正文位置 |
| --- | --- | --- |
| U-054 | 保留原生记录/多值记录集；空 ID 只新建，有 ID 精确更新，删除确认覆盖完整对象；单记录不隐式启停权重组 | §9.5、§12.1 |
| U-055 | `Lines(ctx, zone)` 显式查询该域名实际线路/套餐权限；能力目录与当前可用线路分开，Provider 可并发复用 | §12.1/12.2 |
| U-056 | 固定任务 provider/zone 目标；账号有引用时不换 provider；凭据替换先核验全部绑定 zone，任务只用当前凭据、不保留或回退历史秘密 | §8.4、§9.5 |
| U-057 | 无 ID 不确定创建不重发/自动认领，跨代保护；M4-02 交付按任务固定目标、原生 ID/完整对象/摘要及代次的管理员确认恢复 | §8.4、§9.5 |
| U-058 | 无实际根域名引用可保存内部合法配置并明确待校验，不发布 DNS；实际引用创建和后续保存先逐 zone 严格校验，不新增人工绑定 | §9.3 |
| U-059 | 同 IP 的启用备用默认候选权重须一致，冲突整项拒绝；实际 DEFAULT 回退按 IP 去重只发布一次，未参与备用默认的成员可独立权重 | §9.3 |
| U-060 | 成员默认权重 1；无权重实际目标全部成员仅允许 1，按普通解析省略原生权重；有权重目标仍显式 1～100，能力不足整项拒绝 | §9.3 |
| U-061 | 禁用期间冻结该节点成员及相关组删除，实际未变行不阻挡同组其他节点；启用只恢复原快照一次后解冻，删除/替换走专用生命周期 | §9.2、§9.3 |
| U-062 | 确认覆盖仅限已有明确原生 ID 归属的托管对象漂移，绑定完整对象摘要/代次/目标并重查；外来同名对象只显示冲突，不认领或覆盖 | §9.5 |
| U-063 | 主控持久轮次/有效结果门槛与版本结算，真实 TX 节点级独立带宽阈值，期望/应用分离、总开关/配置撤销受守卫收敛，不重放中间效果 | §6.5、§8.3、§9.6、§10.12 |
| U-064 | 监控点普通卸载保留身份/配置/可信材料/pending 与清单，repair 复用原身份且不接受新令牌，本项不提供 purge；卸载不改变服务端或 DNS | §10.12、§15.3 |
| U-065 | L2 显式条件与有条件池优先、原 URL 加权哈希、共享缓存资格、网站入口 hop/真实来源校验及当次层级头 | §8.2、§9.4、§9.9、§10.11、§16 M4 |
