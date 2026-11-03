# 监控控制面

本模块落实总体规格 §8.3、§9.6、§10.12、§11、§14.2、§15.3 与 R-MON-01～06；U-063、U-064 是已经确认的判定、收敛和安装边界。总体规格是唯一产品规格。本文件说明实现接口和持久事实，不引入旧项目探测初值。独立探测程序及安装归属见 [监控程序](monitor-agent.md)。

## 管理资源

七个 BFF 服务共 25 条管理路由，以 `/api/admin/v1/monitor-` 开头，读取统一要求 `cdn:monitor:view`，点、组、策略及安装签发/独立带宽参数变更要求 `cdn:monitor:manage`；部署总开关及通知配置变更要求既有 `cdn:settings:manage`。写入仍受部署许可和库存围栏保护。`operator` 不因具备监控管理权限取得部署设置权限；用户门户身份不能进入管理入口。

| 资源 | 路径后缀 | 写入契约 |
| --- | --- | --- |
| 监控点 | `points` | CRUD、显式启停、组关联及四个必填运行参数；更新 FieldMask + revision |
| 监控组 | `groups` | CRUD、任意组名、最小有效点数和失败比例；被点/策略引用时禁止删除 |
| 监控策略 | `policies` | GLOBAL / AREA / NODE / IP 四级作用域；显式协议、参数、间隔、连续阈值、动作和组；同作用域唯一 |
| 监控目标 | `targets` | 只读轮次、版本、有效组证据、计数、双原因、期望/应用/待收敛和 DNS 结果 |
| 切换日志 | `switch-logs` | 只读不可变判定快照、线路/DNS 任务及实际任务结果 |
| 部署设置 | `settings` | 可空总开关和显式通知规则，revision；初始 revision 字符串 `"0"` |
| 节点带宽参数 | `bandwidth/{node_id}` | 独立可空连续阈值，revision；清空仅撤销 BANDWIDTH 能力 |

所有 64 位对象 ID、版本、代次通过 Protobuf JSON 的字符串表示传输。字段掩码使用源字段名；未知、只读和越权字段拒绝。监控点凭据密文、注册 token 哈希不进入管理 DTO。

策略最具体的有效作用域优先，禁用策略允许回退到上一级。IP 作用域以 `(node_id,node_ip_id)` 定位，`node_ip_id=0` 表示主 IP；附加 IP 必须属于该节点。无有效策略时没有目标能力；选中组为空时明确显示 `UNCONFIGURED`，不暗选第一个组。PING 不携带端口/HTTP 参数，TCP 只携带有效端口，HTTP/HTTPS 显式端口、根相对路径和期望状态码；Host 可空表示按目标地址请求。超时必须为正且严格小于间隔。

## 轮次与结果

`MonitorRound` 保存 UTC 策略间隔槽、槽末截止、目标版本、策略版本、指派版本、完整组参数和分配点快照。创建后只在初始化轮次 ID、结算和证据字段中补充事实，不把重启后的内存状态当权威。结算采用固定分配集合；同一目标每轮至多结算一次。提前收齐全部指派结果时可以结算，否则等服务端截止。

只计入服务端截止前收到、属于当前指派、结算时仍启用且 60 秒内有心跳的结果。每组选中的有效结果数须达到该组最小值，分母就是这些有效结果数；任一组不足记 `INSUFFICIENT_POINTS`，冻结失败/恢复计数和监控 DNS 动作。任一组失败比例达到该组阈值即本轮失败。连续失败到阈值且动作为 PAUSE 时加上该 IP 的 AVAILABILITY，连续成功同样次数后移除；NONE 仍记录阈值故障/恢复并按配置可靠通知，没有 DNS 动作。

结果以 `(round_id,point_id)` 唯一。保存单项规范化摘要及原始 ProbeResult、服务端接收时间和接收状态，批次冲突整项拒绝。精确重报返回 DUPLICATE；迟到返回 LATE，旧指派返回 INVALIDATED，均保留明细但不推进计数。批次回执携带确定性 Protobuf 摘要和逐项状态，程序只有精确回执后才清除本地 pending。配置变化使旧轮失效、开始新计数序列，已有暂停原因保留。

`lastRoundId` 仍表示最新签发的轮次。实际准入读取当前目标、策略和指派版本的最近已结算判定；下一轮处于 OPEN 时不会抹掉已经成立的有效事实，最新已结算轮次若为不足则继续冻结，不能向前寻找更旧的健康结果。准入仍复核当前点有效性、每组结果门槛、总开关及重新开启后的新证据边界。

## 真实节点带宽

既有 Agent 心跳的 `network_sent_bps`、`boot_id`、`sampled_at`、采样间隔和 reset 标记，通过同一心跳事务中的窄观察回调进入监控。既有主机指标、分钟用量和计费解释不变。监控不从业务分钟或 ES 峰值构造样本，不以任务轮询次数增加计数。

以 `(node_id,boot_id,sampled_at)` 去重，缺失、非法、reset、冲突或迟到样本冻结；重复精确样本幂等。每个新的合法 TX 样本，严格大于节点上限记超限，小于等于记恢复。使用节点独立显式配置的连续阈值，两个方向相同；未配置显示 UNCONFIGURED，不从 IP 策略推断。该节点任一仍被监控目标的当轮有效结果不足，节点共享带宽计数和带宽 DNS 动作冻结。

PostgreSQL `timestamptz` 只有微秒精度，不能单靠该列重建样本身份。内部 `sample_digest` 使用版本化收据保存完整 UTC RFC3339Nano 时间、原始样本 SHA256，以及绑定节点/boot/时间/摘要的完整性校验；读取时校验其与真实时间列的精确或微秒存储表示一致，再重建完整 previous 时间，判定函数和入站时间不截断。管理读取也返回完整采样时刻。旧 64 位 hex 只兼容本轮明确保留的整秒身份；非整秒旧身份、损坏或未知版本收据返回 503，不猜时间、不清计数或原因。该表示没有增加字段、改变既有 0021 或外部协议。

BANDWIDTH 是节点级事实，作用于该节点所有仍被监控的 IP；AVAILABILITY 是单 IP 事实。恢复只解除对应原因，只有双原因均为空才期望恢复。节点上限变为 0 或显式清空带宽阈值时，仅撤销 BANDWIDTH，通过原总开关、许可和 DNS 围栏收敛，不假造健康结果或解除 AVAILABILITY。

## DNS 与任务

`desiredPaused` 来自双原因，`appliedPaused` 只在本次完整 DNS 计划实际回读后确认，`pending` 表示二者尚未收敛。线路普通投影读取 applied 事实；只有已通过守卫的监控计划在私有事务上下文中读取本次最终 desired，避免总开关关闭时普通线路保存提前应用监控期望。

MONITOR_CONVERGE、MONITOR_NOTICE、MONITOR_PROJECT 都与对应判定/明细在同一 PG 事务创建 outbox。消费者读取加密 payload，复用既有任务租约、revision、重试、24 小时失败窗口、取消和去敏日志。总开关未配置或关闭时，观察持续，但监控收敛在领取前等待；开关/证据在领取后变化也在效果前再拒绝。等待不消耗尝试或失败窗口。重新开启后需要新的有效证据，只收敛最终状态；旧配置/旧代任务取消，不重放中间状态。

总开关 DTO 的可编辑 bool 与持久实体独立，合并请求不改变用于识别状态转换的旧值。未配置或 false 变为 true 时记录新的 `enabledAt`，重复 true 保留原边界，显式清空配置同时清空该边界。MONITOR_PROJECT 的失败/到期归类为 ES_PROJECTION，MONITOR_CONVERGE 归类为 MONITOR_CONVERGE，MONITOR_NOTICE 保持通知分类；错误不暴露原始异常或秘密。

线路引用使用既有真实 `LineReferenceSource`，无真实套餐引用时返回生产空集合，并明确 NO_DNS_TARGET，不造演示绑定。开发验收注入仅编进 `development,m405_review`，使用带归属的公开 references.json，API 和 task 从同一固定事实解析本轮模拟 line→zone。真实发布仍逐 zone 核验全部线路/权重能力，生成完整原生对象期望；当前凭据、固定 zone、库存、取消、generation、许可和 monitor gate 均在外部效果前守卫。

已跨外部效果边界的可能效果继续按 U-057 和既有精确 ID 回读恢复，总开关关闭不抹意图，不把未知创建当无效果重发。旧代事实不代表新代成功。一次 DNS 计划的全部当前对象确认后，才能更新 applied；后继判定可能已变化，因此确认原事实后重新计算 pending。来源切换日志的 VERIFIED 是该完整计划已经消费回读的持久收据；即使后继以 NO_DNS_MEMBERSHIP 完成而没有新 DNS generation，重复旧回读也不能回退后继终态。失败/取消/等待的实际 outbox 状态和错误由只读视图返回，不把入队当成功。

完全撤销有效监控策略与普通回退不同：回退重新判定并保留原因；完全撤销仅清本模块自有原因、保留受守卫恢复意图，不等待不存在的探测结果。节点进入 DELETING 后观察 sweep 不复活目标；节点/附加 IP 的已有删除、替换和引用保护先核验真实 DNS/成员，再软删除对应监控目标和作用域策略，历史轮次/结果/日志保留。

## 通知与 Elasticsearch

通知规则只允许 FAILED、RECOVERED、BANDWIDTH，收件人必须是当前正常的部署管理员。邮件要求显式主题/内容，短信要求模板；未配置通道、缺失联系方式或尚未接入的 SMS 可靠记录明确取消原因，不伪报送达。每个阈值日志、管理员和通道生成唯一键，重试复用同一 outbox。投递前复核当前收件人、联系方式、规则是否仍授权以及许可；调用既有邮件通道，不建立独立不可靠发送旁路。

日志 FAILED/RECOVERED 表示可用性阈值事件；BANDWIDTH/BANDWIDTH_RECOVERED 表示带宽事件，后者映射已有 RECOVERED 通知。CONFIGURATION_WITHDRAWN、BANDWIDTH_WITHDRAWN 表示明确撤销，RECONCILE 表示最终状态收敛。NONE 或无路由状态变化的事件记 OBSERVED，不创建 DNS 收敛任务。

每条持久结果明细生成 MONITOR_PROJECT，目标为严格独立的 `cdn-monitor-result` 数据流，包含迟到/失效明细。首次读取当前 backing index 后，先在 PG CAS 固定 `es_index`；随后按十进制 PG 行 ID 使用完整 upsert 与固定 noop 脚本，仅在不存在时插入，已存在时不修改，并完整 GET 回读。201 created、200 noop 或并发 409 均须原索引/ID/全文一致才成功，重试保持固定 index，rollover 不生成第二份，历史 index 消失明确失败。锁定 ES 9.5.4 的真实写读/并发/rollover 证据与主控专用权限见 [monitor-es.md](monitor-es.md)。该资源不改变 Agent API Key、已有分钟计费流、遥测 Ensure 或保留设置，没有新增自动删除阶段。

## 身份、安装与只读观察

监控程序使用独立 `/monitor/v1`、`X-Monitor-Id` 和凭据 AAD `master:monitor-point:<id>:credential`，签名为原始 body 的五行 HMAC 协议。Redis nonce 命名空间 `cdn:monitor:nonce:` 与 Agent 分离，缓存失败关闭认证并返回 503；不存在跨身份令牌、跨路由签名或节点协议旁路。

点的 GET installation 只做无副作用预览，返回已验证可用版本和阻断原因；停用点包含 POINT_DISABLED。显式 POST 才以当前 revision、版本及有效秒签发一次性 token，仅此次响应返回，数据库只存哈希。token 绑定点、明确 runtime 和签名 raw monitor artifact 发行证明；注册用稳定 installation/registration UUID 和新随机凭据。消耗后只有完全相同注册请求可以重取原回执，不重新创建身份或覆盖凭据。

只读许可允许已知监控点心跳、轮次、结果和投影等观察事实，不授予新注册、CRUD、总开关、带宽参数或 DNS 写。观察及投影采用私有上下文 scope、明确资源/操作/字段白名单；节点库存、点凭据、策略/组参数、gate、applied 路由和任意 outbox 均不在例外中。监控凭据纳入既有启动可解密检查与 secret-store keyring 全量重加密，精确 AAD、软删历史和 NULL 行沿用既有规则。

普通卸载保留身份、配置、可信材料、注册意图和 pending 结果，repair 复用原身份，不接受新 token。本项无 purge；具体所有权清单、签名 artifact 验证和服务维护锁由独立 [监控安装程序](monitor-agent.md) 实现。
