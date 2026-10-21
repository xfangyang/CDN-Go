# M3-05 OpenResty 基础 Lua

总体规格 §9.16.2、§10.6/10.9/11.2 及 U-043 是字段与计量依据。本项接在 M3-04 的签名包、不可变版本目录、原子指针、真实语法检查和失败回退之后。

## 策略与路由

`backend/pkg/configbundle/policy.go` 提供基础 `SitePolicy` / `StreamPolicy` / `LogOptions` 严格解析，拒绝未知字段、null、重复键、非法身份/域名/端口/日志限值。ID 保持规范 bigint 字符串，避免 Lua double 损失精度。`Bundle.Validate` 仍拒绝生产非空 sites/streams 等未接入领域；无真实网站时继续空集合，M6 再接 CRUD、证书和回源数据。错误页与已确认 Nginx 子表可进入真实签名包。

`cdn.init` 在主进程可读取 0600 目录时加载并预载所有模块；`cdn.policy` 校验基础策略、页面及区容量后安装本代不可变快照，旧 worker 始终使用自己的路由数据。新代加载失败不安装新策略；失败由 M3-04 协议探测/回退确认，不能把 `nginx -t` 当作 Lua 初始化的全部保障。

HTTP 路由同时校验实际 Host、请求行 authority 对应的 `$host`、协议、实际监听端口及 TLS SNI。精确域名优先于 `*.example.com`，通配符只匹配最左一个标签。未知 Host、缺失 Host、跨站 Host/SNI、端口不符均拒绝。未知/缺失 SNI 仍在握手阶段拒绝。`router.matches` 的 M3-04 入口保持；`router.access` 与 `router.stream` 是新基础策略入口。

Agent 渲染 `conf/hooks/http-access.conf` / `stream-preread.conf`，分别由实际网站 location/server 和 Stream server 包含。本项没有为生产空集合生成演示站点或额外端口；完整网站/回源渲染留 M6。真实测试通过本地夹具引用这两个同源片段，不放宽生产配置包入口。

## 字典与并发

HTTP 的 policy/metering/conn 区与 Stream 的 `cdn_stream_*` 独立，分别按 U-043 的 16/32/4 MiB 默认分配，共 104 MiB。只启用这三类，其余安全/挑战/L2 字典留对应任务。所有创建使用 safe_add / safe_set，不允许强制驱逐；数值增量只作用于已分配键，不用可驱逐的隐式初始化。

原子累计固定字段：requests、body_bytes_out、bytes_out、bytes_in、origin_bytes、cache_hits、四类 HTTP 状态数及 blocked。索引/全部字段先创建；部分失败或数值超过 Lua 精确整数上限时标记桶不可读取并显式报错，不用零值掩盖。写失败记录有界原因，不输出请求材料。

每次写入先进入短全局时钟屏障，再登记所属分钟的 writer/revision，之后释放全局屏障。读取只接受已结束 UTC 分钟，并检查时钟屏障、该分钟 writer 及读取前后 revision；不删除原值。新分钟持续写入不改变旧分钟 revision。采样和读取复用此约束；快照只扫描一次区键，再组合资源行，读取/重载不清空已结束分钟。

`metering.new(...):snapshot(minute)` 返回资源行、错误和修订号；这是内部非破坏性读取契约。M3-06 负责持久 spool、读取/确认释放、每 60 秒上报、最多 24 小时补报和 PG 覆盖写入；本项没有这些后续能力，也不承诺整进程崩溃后的共享内存持久性。

HTTP 活动请求与 Stream 活动会话按 worker PID 分开维护；worker 0 每秒汇总所有存活 worker 的活动数，死进程条目移除。重载重叠期间各采样进程分别保存峰值，快照取最大值，不将两个采样进程的峰值相加。HTTP/2 同一 TCP 连接上的并发请求分别计数；不足一秒的瞬时请求可以采样为零。

**在线变更任一共享字典容量在 Agent 切换前拒绝**，错误码 `CONFIG_SHARED_MEMORY_RESIZE_REQUIRES_RESTART`。实测 Nginx 可以接受 HUP 却为新容量建立空区；因此不能仅以重载成功判断计量安全。本项不自动停服重启，保留当前版本及累计值；首次应用可选合法容量。

## 计量口径

请求/会话在结束时取 UTC 分钟，跨分钟、跨计费月也不拆分中途字节；长会话的流量与额度可见性延后。HTTP 每次完成请求一次；Stream 每个完成 TCP 连接 / Nginx UDP 会话一次，不按 UDP 数据报计数。

- `body_bytes_out`：计费字节。正常 HTTP 取 `body_bytes_sent`，正常 Stream 取发送给客户端字节；停服/挑战/拦截/拒绝转发为零。
- `bytes_out` / `bytes_in` / `origin_bytes`：实际发送、接收及回源接收，保留拒绝页面实际传输。多次回源的字节求和。
- 正常源站 4xx/5xx 仍计响应体；只有明确的不计费上下文才能排除，不能依状态码一概排除。
- 拒绝仍计完成请求、blocked 及对应 HTTP 状态。Stream 没有 HTTP 状态或缓存命中，不伪造它们。
- 未知 Host/SNI 不归到真实站点，不创造虚拟计费资源；可用的 HTTP 拒绝仍写节点日志。

错误页 helper 设置不计费及拦截上下文。ACL/CC/WAF/挑战尚未实施，不返回“已防护”；受控拦截夹具只验证共享计量入口，不冒充 M7 业务。

## 错误页与日志

错误页键及 HTTP 状态按 U-043；HTML 每页至多 256 KiB。缺失或空串回退内嵌页，分层合并时空串明确回退，删除键才继承。页面作为数据，不注入模板指令；`{{request_id}}` 之类动态值进行 HTML 转义。页面管理界面留 M3-09。

日志由 Lua 在请求/响应头阶段准备脱敏字段，Nginx 在日志阶段写最终状态/实际字节，用原生 `log_format ... escape=json` 写 `access.json` / `stream.json`。文件复用 M3-04 安全目录检查，0600，和不可变版本目录分离。日轮转/采集部署仍留 M3-10，不在本项宣称 Filebeat 已接通。

可选头/体默认关闭，关闭时对应原始字段缺失；开启后仍递归脱敏认证头、Cookie、秘密键、URL 参数及结构化体，先脱敏再截断。无法安全解析的体省略；不会为了日志读取无界 chunked/超大正文。仅为记录读取有已知长度且至多 64 KiB 的内存正文，磁盘/无法解析正文省略；代理本身行为不改变。记录上限默认 4 KiB、允许 1～64 KiB，UTF-8 不截断在字符中间。

头对象在原始 JSON 行保存为 `req_headers_json` / `resp_headers_json` 的 JSON 字符串，使 Nginx 正确转义。M3-10 Filebeat 需要二次解码到 ES 的 `req_headers` / `resp_headers` flattened 字段；ES 类型仍按 §11.2。请求体 `req_body` 是脱敏后的截断文本，可以不是完整 JSON 文档。八种原生日志格式仅选择一份写入，不重复计数，未开启的字段不输出。地理库、指纹及 L2 尚未接入时不伪造值；地理字段显示“未知”。

[定向验证](../validation/M3-05.md)、[最终数据集复用](../validation/M3-05-dataset.md)。
