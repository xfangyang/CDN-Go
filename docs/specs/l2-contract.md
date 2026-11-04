# M4-06 L2 配置与两层 HTTP 子契约

规格来源：总体规格 §8.2、§9.4、§9.9、§10.5、§10.11、R-L2-01～03，以及 2026-11-03 所有者整体确认的 U-065 方案 1。本文固定工程表示，不扩展 M5 套餐或 M6 正式建站范围。

## 版本、真实空集合与信任来源

`configbundle.SchemaVersion` 仍为 1。schema 1 的网站、证书、Stream 和 L2 继续保持原有严格空集合/空值，不接受新增节点元数据；没有实际 L2 资源时继续使用 `Empty`，历史规范 JSON、分段摘要、签名及回退包语义不变。

schema 2 使用 `L2SchemaVersion` 和能力 `l2-routing-v1`。仅报告 schema 2 或仅报告能力都不足以接收此配置。生产者对实际生成的 `Bundle.SchemaVersion` 和 `RequiredCapabilities(bundle)` 一起进行能力校验，不以构建前的 schema 1 预检代替。

schema 2 复用原顶层 `sites`、`certificates`、`l2` 分段。Go 的 sites/certificates 容器保留 `json.RawMessage` 以兼容历史调用者，但逐项强制调用 `ParseV2Site`、`ParseCertificate`；不接受任意 JSON。顶层 L2 使用严格的 `*L2Snapshot`，只允许 L1 节点具有非空值。Stream 仍为空，因此不能借本项获得 L2 能力。

节点新增 schema 2 专用的 `node.l2_policy`；schema 2 必须存在，schema 1 必须省略。其 `context` 只含 `area_id`、`is_overseas`、`labels`，与当前节点所属区域一致；`trusted_l1` 是启用 L1 节点的显式主 IP/启用附加 IP 和节点 ID，L1 节点自身此集合为空。`trusted_ca_pem` 是主控管理的受信 CA PEM，经配置包摘要及签名下发；运行时只消费已验签快照，不能由请求头、源站响应或测试代码注入信任。存在需要 HTTPS 校验的出站路径时必须提供有效 CA，不能关闭证书验证。M5/M6 正式生产资源的 CA 管理入口仍由对应任务接入；本项进程夹具动态生成短期 CA/证书，不把测试材料写成产品默认。

有真实 L2 配置的 L1 可以接收 schema 2 的 L2 元数据，实际无网站时 `sites: []`、`certificates: []` 仍为真实空集合。L2 节点通过 `node.l2_policy.trusted_l1` 接收真实来源白名单，顶层 `l2` 始终为空。此元数据不构造套餐、网站或生产引用。

## 条件 DSL v1

条件 JSON 外形为 `{"version":1,"match":<condition>}`。condition 是封闭 union，必须且只能包含下表一项；组合子节点仍是 condition，版本只在最外层。

| condition | 语义 |
| --- | --- |
| `{"area_id":{"eq":"12"}}` | L1 所属区域 ID 等于 12 |
| `{"area_id":{"in":["2","12"]}}` | L1 所属区域 ID 属于该非空集合 |
| `{"is_overseas":true}` | 区域显式海外标记相等，false 同样是有效条件 |
| `{"labels":{"any":["ssd","Asia"]}}` | L1 显式标签中至少包含一个 |
| `{"labels":{"all":["ssd","Asia"]}}` | L1 显式标签包含全部指定值 |
| `{"all":[<condition>,<condition>]}` | 非空子条件全部满足 |
| `{"any":[<condition>,<condition>]}` | 非空子条件至少一个满足 |

ID 为 1～2^63−1 的规范十进制字符串，无前导零。标签写入经 `NormalizeLabels` 去首尾空白、按原值去重并排序；匹配区分大小写。空白标签不构成有效标签。表达式内标签与区域集合不能重复，不能用空表达式表示无条件。没有条件引用的成员使用省略的 `condition` 字段。

拒绝未知字段/字段大小写变体、未知操作、null、重复 JSON 键、尾随 JSON、空组合、多个同时出现的操作、任意 Lua。工程上限制组合深度 16、节点总数 256，防止控制面或渲染时无界求值。内置海外条件的值固定为 `{"version":1,"match":{"is_overseas":true}}`；数据层保护其只读及不可删除。`Expression.AreaIDs()` 提取显式区域引用，供事务/revision 引用检查使用，不从区域名称、地理库或采集 IP 推断行为。

公共 API 位于 `backend/pkg/l2policy`：`ParseExpression`、`CanonicalExpression`、`BuiltinOverseas`、`Expression.Validate`、`Expression.Matches`、`Expression.AreaIDs`、`NormalizeLabels`。

## 候选池、主 IP 与选择

`L2Snapshot` 含 `configs`、`nodes` 两个显式数组。配置含 ID、CACHE_ONLY/GLOBAL、ROUND_ROBIN/URL_HASH 和全部条件成员；成员含字符串 `node_id`、1～100 的权重和可省略的条件。写入层负责应用默认权重 1。相同节点在多个成员中必须权重一致，包括当前尚未同时命中的条件。

节点快照只含权威主 IP、区域 TCP 探测端口和 `available`。`available` 仅表示主控侧的启用/非删除/生命周期资格，不能代替本地 TCP 健康。不可用成员及其节点仍保留在快照，以免删去条件池后改变优先级。附加 IP 不构成 L2 代理目标。

`Candidates(members, context)` 先求所有匹配的有条件成员；存在匹配时只保留这组，没有匹配才使用无条件成员。同节点去重，结果按 ID 数值排序。随后调用方才过滤 `available` 和本地 TCP 健康；全部不可用直接回源，不能再次求无条件池。Agent 渲染可以把这一纯函数的结果写成派生运行时文件，签名配置保持原样；Lua 不重复维护一套条件解释器。

TCP 探测按 R-L2-01 每 10 秒、连续三失败停用和连续三成功恢复执行。探测端口是区域设置（默认 80），不是请求代理端口。

运行时由 HTTP worker 0 进行并发 TCP 探测，结果放跨 worker 共享字典；旧配置 generation 的 timer 停止继续工作。连接超时是独立的 1000ms 工程常量，不改变 10 秒周期和三次阈值。没有本地健康结果时保守直源，启动立即探测，连续三成功后入池；主控 `available=false` 仍在条件池内，但不能因 TCP 成功变为可选。

ROUND_ROBIN 使用跨 worker 共享的零基递增计数，对数值排序候选的权重总和取模，再按累加区间选择。URL_HASH 使用下节算法。空池不能选择任何成员。

Agent 通过共享 `Candidates` 预先生成 `policy/l2-runtime.json`，只包含已选条件池和权威节点快照。实际目标选择及 RR 递增在 Nginx 的 `balancer_by_lua` 执行，本地缓存 HIT 不进入 balancer，不消耗 RR 位置，也不形成 L2 层级事实。

## 原 URL 身份与固定向量

`URLIdentity(scheme, host, entryPort, rawURI)` 的格式为四项长度前缀直接拼接：`len:scheme`、`len:canonicalHost`、`len:decimalEntryPort`、`len:rawURI`。长度按 UTF-8 字节计算。协议为 http/https；Host 去端口、ASCII 小写并去最终一个点；入口端口来自实际网站监听入口。rawURI 为原始 path+query，不解码转义、不改转义大小写、不重排参数。

`Hash52` 取 SHA-256 前 13 个十六进制数位的数值，共 52 位，在 LuaJIT double 中精确表示。对权重和取模，按数值排序的 ID 累加区间选择。相同 URL、候选、权重在不同 L1/worker 上一致；候选变化后不承诺原映射。缓存忽略参数只改变缓存键，不改变此身份。

以下固定向量使用候选 node 2 权重 1、node 10 权重 2、node 9007199254740993 权重 5，总权重 8；Go 和 Lua 均应执行。

| 输入 | 规范身份 | SHA 前 13 hex | 模 8 | 节点 |
| --- | --- | --- | --- | --- |
| http、Example.TEST.invalid.:8080、8080、`/a%2Fb?b=2&a=1` | `4:http20:example.test.invalid4:808014:/a%2Fb?b=2&a=1` | c02e6fe895464 | 4 | 9007199254740993 |
| https、example.test.invalid、443、`/a%2fb?a=1&b=2` | `5:https20:example.test.invalid3:44314:/a%2fb?a=1&b=2` | e944b28f3025a | 2 | 10 |
| http、example.test.invalid、80、`/` | `4:http20:example.test.invalid2:801:/` | be38bead933a3 | 3 | 9007199254740993 |

## 网站缓存与回源的最小子契约

`HTTPSitePolicy` 嵌入原 `SitePolicy` 的域名/端口/禁用原因/日志规则，并增加 `origin`、`cache`、`l2_config_id`、`certificate_id`。旧 `ParseSite` 继续拒绝这些扩展字段，原 M3 夹具不受影响。

`OriginPolicy` 仅提供本项真实两层链路所需的单一源站地址；协议为 HTTP、HTTPS、FOLLOW_SCHEME、FOLLOW_SCHEME_PORT，HTTP/HTTPS 端口显式提供。Host 模式为 REQUEST_HOST、REQUEST_HOST_PORT、FIXED；固定 Host 可以带规范端口，SNI 去端口。多源站/备用/完整健康策略仍由 M6 扩展。`CertificatePolicy` 包含 ID、证书链 PEM 和配对私钥 PEM，只在实际 HTTPS 网站引用时消费；测试私钥动态生成，不持久化到仓库或日志。

`CachePolicy.rules` 是显式数组，空数组表示没有缓存资格。每条规则有 scope、value、正数 ttl_seconds、ignore_query、bypass 数组；TTL 无默认。scope 为 ALL、HOME、DIRECTORY、SUFFIX、PATH。ALL/HOME 的 value 为空，DIRECTORY 是以 `/` 开始且结束的路径，SUFFIX 包含前导点。范围匹配使用服务器提供的 normalized URI；请求原 URI 单独保留给 URL_HASH。

`DecideCache` 只为 GET/HEAD 计算缓存资格。首个范围命中的规则立即决定结果；该规则任一请求绕过条件命中时不缓存，也不扫描下一条规则。绕过字段为 REQUEST_URI、URI、IP、PROTOCOL、ARG、HOST、VARIABLE。ARG 多值任一命中即绕过，不存在的参数不触发；Name 为字母/数字/下划线/点/连字符。VARIABLE 的本项白名单为 request_method、request_uri、uri、host、scheme、remote_addr、http_user_agent、http_referer、http_cookie、http_authorization，不开放任意 Nginx 变量。

正则是 Go RE2 与 PCRE 的明确交集：printable ASCII 模式、普通分组/字符类/量词/或运算，反斜杠仅允许转义标点；拒绝 `(?...)` 扩展、字母/数字转义。Go 编译必须通过；PCRE 使用 UTF-8 匹配，含控制字符/DEL 或无效 UTF-8 的值不参与匹配，以免 `$` 等引擎边界产生不同结果。这是本项严格子契约的输入限制，M6 扩展须同时更新生产者及全部消费者。

缓存键使用包含规范 Host 的长度前缀身份，GET/HEAD 共享缓存。ignore_query 只在该缓存键中去 query。`UseL2` 在既有权限/安全判断通过后调用：GLOBAL 处理所有需要代理的请求；CACHE_ONLY 还要求同一缓存决策 Eligible。L1 本地 HIT 直接返回。响应后发现不可缓存不能回改已发生的选路。

原生缓存键另外包含站点 ID 和首个规则序号的长度前缀，避免不同站点或规则共享对象。每个正向规则渲染独立 named location 及显式 TTL，未命中/绕过走关闭缓存的 location；两者复用同一个请求决策。即使规则数组为空，缓存键与绕过变量也显式初始化为可赋值的 Nginx 索引变量。

`L2Hop` 只接收 L2 主 IP 和原网站入口协议、实际端口、原 Host/SNI；探测端口不是此函数参数。`OriginHop` 只由实际连接源站的一层应用最终源站协议/端口/固定 Host。L2 网站的 L2 引用必须为空，不能再转 L2。

schema 2 对所有实际 HTTPS 网站监听的 IP/端口去重生成 `ssl_reject_handshake on` 的默认 server，包括非标准端口；不允许未知或缺失 SNI 在首个真实站点上先完成握手。HTTP 和 HTTPS 各自沿用其监听 IP，原 schema 1 的 80/443 空节点模板保持原语义。

## 来源与层级头

`TrustedL1` 要求真实 TCP 对端 IP 与 `X-CDN-L1` 的规范节点 ID 同时匹配已验签的白名单。采集 NIC、XFF、访客自带头不进入授权来源。L1 覆盖内部身份头，最终连接源站的一层删除内部身份头。

schema 2 的内部 HTTP hop 使用下列四个严格单值头。它们是已验签配置的运行时工程表示，不增加网站或套餐资源，也不把访客输入变成来源授权：

| 内部头 | L1 生成与 L2 消费规则 |
| --- | --- |
| `X-CDN-L1` | 当前 L1 的规范节点 ID；必须与真实 TCP 对端的主/启用附加 IPv4 白名单同时匹配。realip 改写客户端地址时仍取保留的真实 socket peer，忽略 XFF。 |
| `X-CDN-Client-IP` | 当前访客的规范 IPv4 或 IPv6。L2 必须先通过上一行的 peer/ID 校验，才读取此单值；用原生 inet_pton/inet_ntop 检查规范形式。只作为缓存 IP/VARIABLE remote_addr 的原输入，不扩大 L2 授权来源。 |
| `X-CDN-Request-Method` | L1 在原生缓存可能将上游 HEAD 转为 GET 之前保存的原方法，必须为非空 HTTP token。L2 的缓存方法及 VARIABLE request_method 读取此值，保持 HEAD 请求判定一致；不改变正常原生代理方法转换。 |
| `X-CDN-Cache-Bypass` | 仅为 `0` 或 `1`；`1` 是 L1 已确定不缓存的上限，L2 在原生缓存查找前也必须绕过。`0` 不强制缓存，仍执行 L2 自身的首规则和请求绕过条件。 |

L1 不消费访客伪造的这些头，而是覆盖生成。L2 对缺失、重复、非规范 IP、非法方法或绕过标记拒绝请求；未通过真实来源校验时不读取访客元数据。直连源站及最终源站 hop 删除全部四头，响应也删除全部四头。其它受支持缓存变量（如 http_authorization）仍来自原请求对应字段，不能借内部身份替代。该机制保持缓存判断输入，不参与真实 peer 授权或原 URL 哈希身份。

`LayerHeaders` 只接收本次实际经过的层级、节点 ID 和 HIT/MISS，重建 `X-Cache-Status`、`Via`。示例两层路径生成 `HIT from L2:8, MISS from L1:7` 和 `L1:7, L2:8`；L1 本地 HIT 只生成 `HIT from L1:7` 和 `L1:7`，缓存对象中的旧 L2 路径及上游/访客伪造头不能续用。

## 定向验证

`backend/pkg/l2policy/policy_test.go` 覆盖条件字段/操作/深宽限制、显式海外/大小写标签、区域引用、条件优先后健康过滤、去重/冲突权重、52 位固定向量与加权轮询。`backend/pkg/configbundle/{l2,cache}_test.go` 覆盖新旧 schema、能力与签名绑定、严格类型与规范化不修改调用方、真实空集合、HTTPS 信任与证书引用、禁止 Stream/L2 二次转发、真实 peer+ID、当次层级头、共享缓存资格/所有请求绕过字段、首规则停止、本地 HIT、忽略参数与 URL_HASH 独立、入口与最终源站协议/端口/Host 分离。

包级验证命令：`go test -race -cover ./pkg/configbundle ./pkg/l2policy`、`go vet ./pkg/configbundle ./pkg/l2policy`、`golangci-lint run --config .golangci.yml ./pkg/configbundle/... ./pkg/l2policy/...`。完整日志位于 M4-06 验证目录；实际命令/结果及完整共享契约门禁由根任务统一登记。此文件不声明尚未执行的 OpenResty、数据库、页面或完整回归通过。

运行时规则测试位于 `edge/test/unit/l2_spec.lua`、`agent/internal/render/l2_test.go`；自包含受控网站联调由 `scripts/tests/m406_l2_edge_runtime.py` 和 `agent/internal/integration/l2-fixture/` 执行。夹具使用动态短期 CA/证书、两个 L1、两个 L2 与源站，保留成功检查点和原身份/签名版本；它不接入或伪造 M6 生产网站源。

本地环境记录须区分锁定 native 运行包与 Agent 生成的 Lua/模板。macOS Docker 绑定目录产生的计量 Unix socket chmod EINVAL 不能忽略成通过；本夹具仅将两条派生监听路径放到容器原生私有 `/run/cdn-go-m406/<role>`，生产模板/PID/EdgeRoot不变，另验实际 mh/ms RPC 和停启后零新增错误。环境版每节点签名版本加一，既有十一组业务证据不重放。

此次环境推进前未先物理归档，Agent 既有本机最新五版 GC 移除了四个旧目录；它与主控二十版保留窗口不同，未修改任何保留规则。根任务批准仅以原材料重建其中八个已有事前 SHA 的签名包/元数据，并严格逐字节匹配，放在独立 `history-reconstructed-after-gc` 归档。必须如实标注重建而非原物理保留，不放回 active store；旧收据/日志、仍保留版本、当前/回退、身份/密钥与源站观测的核对记录共同保留。具体范围及审计命令见夹具 README 和本轮验证记录。

首次修复后复用还捕获了 runner 同时启动依赖导致的三次 L1 启动 TCP 拒绝；该失败未宣告成功，也未关闭错误日志。按源站和两 L2 完全就绪后再启动 L1 的顺序重做该次只读复验，保留原容器/数据及十一组业务检查点，不再次代理业务流量；最终八个 IPC、四节点版本/attempt/身份、七十五项保护文件和四份 error.log 的前后字节数/摘要全部一致。原失败与最终干净范围必须分别记录。
