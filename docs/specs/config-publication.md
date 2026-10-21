# 配置构建、版本和发布状态（M3-03）

依据总体规格 §4.3/6.5/8.2/10.5，R-CFG-02～05、R-CC-07、R-PKG-20、U-032/037/041。M3-03 接通主控构建、通知、受控下载和结果记录；M3-04 已接入 Agent 的真实渲染/应用、默认拒绝和回退，见 [应用契约](agent-config-apply.md)；最低 Nginx 子表按 U-042 确认，M3-09 完整字段表仍保留 U-034 停点。

## 持久链路

区域编辑、节点编辑、附加 IP 新增/编辑/删除与 `cdn_change_outbox`、节点待发布投影在同一事务；失败全部回滚。现有节点库存锁与许可行锁保护这些写入及构建快照，能力/schema 行在发布期间加锁，不从采集 IP 元数据推断服务地址。

`cdn-master task` 复用两秒调度：从首条已提交变更固定两秒窗口，合并窗口内节点并去重，不因持续编辑无限防抖。合并事件和 `CONFIG_BUILD` 的 outbox/SystemTask 同事务持久化，队列仅唤醒扫描；API 不构建配置。初始化未完成、禁用、删除节点不领取新构建；M3-07 在初始化/启用时显式生成首版变更。现有心跳不初始化节点。

构建重新检查许可、任务租约/revision/取消、节点状态、签名钥和支持能力；序列化后再检查取消上下文及租约。每节点版本在事务内递增，`(node_id, version)`、`(node_id, generation)` 唯一。旧 generation 不再增版；发布提交后、任务完成或通知前崩溃，重投递读取原结果并再次通知。沿用现有重试、只读等待、取消和一次失败告警机制；取消未构建的任务在发布页显示失败原因，可重新发布。

版本与期望状态一起提交，然后唤醒 Agent 的任务长轮询。Redis 通知丢失可从数据库每秒复核；不依赖十五秒心跳达到通知目标。只读不合并/构建新版本，已发布配置仍可下载和上报结果。

## 包和信任

共享契约在 `backend/pkg/configbundle/`。规范 JSON 字段顺序由固定结构体决定，map 键排序；gzip 无主机名、文件名或时间戳。SHA-256 对实际传输的 gzip 字节计算，各段摘要对相应 JSON 计算。当前完整 envelope 的十二段为 node/nginx/firewall/error_pages/sites/streams/certificates/cc/acl/waf_libraries/l2/keys；另有 `schema_version=1` 与 `digests`。

M3-03 的生产快照接入真实节点 ID、名称、类型、区域及启用的主/附加 IPv4；挑战钥为每节点随机 32 字节、按 UTC 日轮换，保留前一把，日期变更经同一 outbox 链路发布。其他未实施领域输出真实空集合（L2 无配置为 null），严格拒绝非空未知策略；不生成演示网站、Nginx 默认值或假 DNS 成功。后续任务先确认字段表，扩展类型、校验与所需能力，再接真实来源。资源限额执行与配置继承不在本项虚报完成。

`SelectConfigNodes` 的独立契约覆盖套餐主/备用线路、节点去重、PUBLISHING/SWITCHING_DNS/DRAINING 的旧线路双发和匹配 L2 节点；在线不是选择条件。`AggregatePublication` 对无目标返回 SAVED，全部 SYNCED 返回已生效，PENDING/APPLYING 为发布中，有 FAILED 时显示失败节点及原因。M4～M7 尚无真实线路/套餐/网站等表，因此这些跨领域部分当前为严格契约验证，后续在所属里程碑补完整端到端。

配置签名使用独立 0600 Ed25519 PKCS8 文件 `CDN_MASTER_CONFIG_SIGNING_KEY_FILE`，沿用注册的受信公钥；不借用发行、授权验证或文件 URL 根。签名输入为以下六行，无末尾换行，大小为传输字节数：

```text
cdn-go/config/v1
NODE_ID
VERSION
SCHEMA_VERSION
LOWERCASE_SHA256
COMPRESSED_SIZE
```

下载响应为 `application/gzip`，不使用会自动解码的 Content-Encoding；带 Content-Length、X-Config-SHA256、X-Config-Signature（无 padding base64url）、X-Config-Schema-Version，Cache-Control 为 no-store。Agent 按自身 ID/所请求版本验证全部签名输入、实际大小与 SHA，再严格解码 JSON/各段摘要并核对正文节点/schema。拒绝未知/重复字段、非规范 JSON、多段 gzip、尾随内容和超过限制的内容；压缩上限 64 MiB，JSON 上限 256 MiB。JSON 不含压缩归档路径，不解包或执行内容。

## 加密与版本保留

追加迁移 0011，新增四张表及轮换文本游标，历史迁移不改：

- `cdn_node_config_state`：当前期望/已应用版本、状态、请求/已构建 generation、日钥密文。
- `cdn_node_config_version`：不可变的节点/版本/blob/schema/签名，另保存历史状态、回退引用、结果哈希和密文。
- `cdn_config_blob`：实际主键为 `sha256`，size 是压缩明文大小，`content_ciphertext` 是 keyring 密文；相同字节仅存一份。
- `cdn_change_outbox`：业务资源、原因、目标节点及合并到的共享任务 ID；不重复维护任务生命周期。

AAD 分别为 `master:config-blob:<sha256>`、`master:config-keys:<node_id>`、`master:config-result:<node_id>:<version>`。启动校验和旧/新钥轮换覆盖三者；保留原有 scope 7 的 Redis 含义、8 的节点凭据、9 的节点任务结果，追加 10 blob、11 日钥、12 配置结果。blob 使用独立 `cursor_key` 按 SHA 排序续做，原 uint64 cursor 不变；写入 CAS 同时核对主键、原密文和 AAD，冲突不前移游标，完成仍做校验扫描。

按 U-041：每节点最近 20 版加窗口外受保护引用；保护期望、已应用、未完成 APPLYING 的版本/回退引用及已有应用报告，不为数量上限删除在用数据或阻塞发布。引用解除后在后续构建清理中收敛；只有无任何保留版本引用时才回收 blob，跨节点检查在同一库存事务栅栏内。M3-04 Agent 按最近 5 包加当前/回退及未完成流程引用执行同样的本地保留原则。

## 管理页与回报

管理端节点行打开发布状态抽屉；GET `/api/admin/v1/nodes/{node_id}/publication` 使用 `cdn:node:view`，POST 同路径 `/retry` 使用 `cdn:node:manage`，沿用既有角色矩阵，不新增用户端设施入口。页面显示加载、无版本、失败/重试、离线待同步、期望/已应用版本和安全错误码；proto JSON 省略的零版本在 UI 规范化为字符串 0。后台任务页继续显示共享构建任务。

节点以 HMAC 下载自己的已发布版本，无通过 SHA 或其他节点 ID 下载的入口。POST `/agent/v1/configs/{version}/result` 的 version 必须与路径一致，status 为 APPLIED 或 FAILED；失败可附本节点已确认的回退版本、安全错误码和最多 4096 字节摘要。摘要加密，不出现在日志、发布状态、任务错误或快照。相同终态结果可精确重试，冲突返回 409，重新执行通过新发布版本进行。

旧版本回报只更新历史，不改新期望的当前状态。当前 APPLIED 更新已应用版本，尚有未合并的新变更时继续显示发布中；FAILED 保留失败及回退版本。心跳的已应用值仍为采集报告，不代替配置结果。浏览器受控 APPLIED/FAILED 仅验证本项协议及状态投影，不证明 OpenResty 已完成重载或十秒 SLA。
