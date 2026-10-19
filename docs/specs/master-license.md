# 主控授权接入与只读守卫

M2-06；规则为总体规格 §14.2/14.3、R-LIC-01 至 R-LIC-05、R-LIC-08/10、U-022/023。协议的唯一实现仍为 `backend/pkg/licenseproto`，授权中心保留独立身份、数据库及部署。

## 身份、协议与构建

- `cdn_license_runtime` 只有 ID=1 一行，首次请求前保存 deployment UUID 与随机实例凭据。凭据通过已有 Keyring 加密，AAD 为 `master:license-instance:<deployment>`；API/task/重启复用，不保存激活码。单独的 `cdn_license_event` 只记录动作、稳定原因、revision 和是否接受，不包含激活码、机器码、实例凭据或签名原文。
- `LicenseUsecase.Contact` 先提交请求 revision，再发网络请求；响应用行锁及 revision 比较后接受，晚到响应不能覆盖较新的请求/拒绝。请求取消时仅持久化结果脱离请求上下文，超时 5 秒，不持有跨网络请求的数据库锁。
- 激活使用原有 POST 协议；校验用实例凭据对原始请求体签名，保留 deployment/timestamp/nonce/HMAC 头和既有防重放规则。节点数/网站数当前为 0，因为模块尚未建立；M3/M6 必须接真实仓储计数。
- 严格解码签名信封，验证 Ed25519、schema、所有时间/额度、deployment、机器码、license ID/绑定代次和 issued_at。校验可接受同一原实例追赶到更高代次，拒绝未来请求代次和解绑后的旧凭据；不能接受比已保存 issued_at 更早的凭据。
- 新可信凭据与事件同事务提交，事件失败不能恢复可写。明确拒绝即使遇到事件存储故障，也通过独立、有界且受同一 revision 栅栏保护的状态事务保留拒绝，仍向调用方返回故障；保留旧签名凭据不等于继续允许业务写。
- 构建输入 `CDN_LICENSE_VERIFY_KEY` 是 RawURL Base64 编码的 Ed25519 **公钥**，通过 `-X cdn-go/pkg/licenseclient.VerificationKey=…` 注入。运行时配置/环境变量不能替换信任公钥。缺少公钥的开发产物会明确提示且只能未激活/只读；真实发行必须提供对应授权中心公钥，不能用发行制品验签公钥替代。
- `make build` 始终输出 linux/amd64、production 标签产物；`scripts/build.sh --native` 仅供本地回归，主控使用 development 标签。production（含同时声明 development）忽略 HTTP 开关及机器标识测试目录。`scripts/check-build.sh` 验证三种标签组合。

## 连接配置

`B/configs/license.yaml`（B 为 `backend/app/admin/service`）使用 `license.center_url`、`timeout_seconds`、`ca_file`、`insecure_development_http`。默认 `https://license.invalid`、10 秒。非秘密环境覆盖为 `CDN_MASTER_LICENSE_URL`、`CDN_MASTER_LICENSE_CA_FILE`；没有实例凭据/激活码配置项。

生产只接受 HTTPS，拒绝带用户信息、查询参数、片段或子路径的中心地址；不跟随重定向、不关闭 TLS 校验。可把附加 CA PEM 加入系统根证书池，用于自建中心；临时 CA 只存在于测试夹具。development 构建还必须显式打开不安全开关才允许 HTTP。机器码严格复用 R-LIC-02 的 Linux 文件规则；本地原生回归的测试目录只在 development 编译分支存在。

## 模式与可信时间

`internal/biz/license_mode.go` 是纯函数。每次读取状态、进入写服务或任务检查时，用 UTC 当前时间动态计算，不能等待下一次周期校验才变更模式。

| 条件 | 模式/行为 |
| --- | --- |
| 无可信签名凭据 | UNACTIVATED，只读 |
| 尚在商业有效期且 lease 剩余至少 24 小时 | FULL，可写 |
| 商业已到期但未过凭据内 grace_days，或 lease 剩余不足 24 小时 | FULL_WARNING，可写且持续提示 |
| 商业宽限截止或 lease 截止（含恰好截止时刻） | READ_ONLY |
| 明确暂停/吊销/IP 或机器不符/过期，坏签名、主体/代次不符 | 锁定 READ_ONLY，仅后续有效在线凭据恢复 |
| 网络、超时、TLS 不可达、5xx | 仅记录稳定错误，保留原凭据及原截止时间；不延期 |

可信时间基线取已持久化 last_trusted_at 与已接受 issued_at 的较晚值。回退大于 5 分钟锁定只读，等于/小于 5 分钟不单凭回退拒绝；模式使用不低于基线的时间，避免重新开启已到期 lease 或宽限。重复小幅回退和重启不能降低基线。拒绝状态独立观察并保存，业务事务回滚不能撤销时钟拒绝。成功在线验签且身份一致后，以可信签发时间恢复，避免错误的未来本机时间永久锁死；断网或本机追平不清除锁定。该 5 分钟规则与 HMAC 时间窗分别实现。

## 三层守卫与例外

1. `pkg/routepolicy` 每条路由显式声明 `LicenseAction`，缺少或非法类别不能构建登记表。HTTP 先认证/权限，再检查许可，再校验业务字段/执行处理器；上传认证授权和许可检查均在 multipart 解析之前。具体参数路径通过登记模板定位，不根据 HTTP 方法猜测写动作。
2. 活跃 GoWind/CDN service 写方法在实际效果前调用 `GuardBusiness`；仓储 Ent hook 再次防止直接写入绕过。CDN 业务事务首先锁定授权单例，变更和授权重载按同一锁顺序串行；事务内重查使用实际事务客户端。只读业务统一 403 `LICENSE_READ_ONLY`，不改变权限不可用的 503 `AUTHZ_UNAVAILABLE`。
3. task 从同一数据库读取模式，领取和每个外部效果前检查；运行时定期 checkpoint，切换只读后取消执行上下文，协作停止后续效果。不承诺撤销已成功的 SMTP 等外部效果。

业务写包括注册、客户/组/角色/权限/设置/公告、本人资料、消息已读、订阅、普通消息投递、任务取消，以及保留管理接口/上传。安全例外只允许登录/注销/刷新/验证码、首次/本人改密、TOTP、找回与会话撤销；安全上下文不能更新用户昵称、角色或业务资料。恢复邮件必须解密意图并找到实际 `RESET_PASSWORD` 验证记录；注册、绑定邮箱和 SMTP 测试邮件不享例外。非法密文也不享例外，并在许可恢复后由正常执行器记录失败，不能卡住整个扫描队列。

查询、授权激活/校验与状态落库、审计创建、已登记审计归档及幂等过期清理允许；新增通用数据删除不因此获准。Agent 心跳、日志/计量上报、监控和已发布配置读取只建立类别契约，M3 实现真实节点时接入。

## 后台与等待

只有 task 注册第六个固定系统周期任务 `cdn:license:check`，每 5 分钟运行，Asynq Unique 去重；API 不启动调度器，只响应显式激活/立即校验。无凭据时周期任务不会向中心发送无意义校验。

已排队写任务保持 PENDING/RETRY，并记录 `LICENSE_READ_ONLY` 与等待开始时间，不消耗尝试/失败次数。恢复领取后累计等待纳秒数；首次失败后的只读等待从原 24 小时失败窗口中扣除，首次失败以前的等待不延长新窗口。已启动的许可执行仍保留原尝试次数，暂停不新增失败；恢复后无需重启 API/task。元数据生命周期上下文只允许白名单字段，不能用它创建业务记录。

## HTTP 与页面

- `GET /api/admin/v1/license-runtime`：`cdn:license:view`，所有预置管理角色可看状态、到期/lease、额度/功能、绑定与最后结果，时间按系统站点时区显示。返回值不含激活码、实例凭据、机器码或签名原文。
- `POST /api/admin/v1/license-runtime/activate`、`/check`：`cdn:license:manage`，预置超级管理员可操作；输入不写入审计正文，激活表单提交前清空，mutation 不保留激活码。
- `GET /api/user/v1/license-mode`：客户仅得 mode、writable 与通用 `LICENSE_READ_ONLY`/`LICENSE_WARNING`，不得获得授权中心、绑定、客户或错误内部细节。
- 两门户布局持续显示只读/告警；管理状态页支持加载、错误重试、激活与立即校验。状态获取失败显示不可用，不伪造 FULL；服务端守卫始终是权威。

## 迁移及回归入口

追加 0006 授权状态/事件、0007 任务等待字段；历史 SQL 不变。Ent、Go/TS、OpenAPI 仅用现有生成器产生。完整命令和结果保存至 `docs/validation/M2-06.md`。

本地真实主控按实际回环来源激活；授权中心浏览器项目使用独立文档保留来源 IP（仅隔离夹具信任回环代理头），防止主控新增的 IP 下载资格影响 M1 无凭据/已消费令牌负向用例。生产来源 IP 判定和原下载断言均不变。

| 测试 | 覆盖 |
| --- | --- |
| `TestM206Modes_R_LIC_04_U023` | 商业/宽限/lease/24 小时、时钟容差及不延长到期 |
| `TestM206ClockRollbackAcrossRestart_U023`、`TestM206TaskOnlyTimeAndRollbackLatch_U023` | 连续回退、重启、task 独立时间观察、失败回滚与在线恢复 |
| `TestM206PersistenceDenialAndRecovery_R_LIC_01_04` | 持久身份、明确拒绝、离线不恢复、旧响应被拒 |
| `TestM206CancelledCallerPersistsWithoutLocking_R_LIC_03` | 请求取消后的有界持久化与再次恢复 |
| `TestM206PostgresTransactionFenceAndRollback_R_LIC_05` | PostgreSQL 锁栅栏与事件故障整批回滚 |
| `TestM206DirectServiceWrites_R_LIC_05` 与 HTTP/Ent 代表写测试 | 直接服务调用、上传、参数路径及三层拒绝 |
| `TestM206SelfPasswordRecoveryWithoutHTTP_R_LIC_05` | 无 HTTP 上下文时两门户本人改密仍可用，业务写继续拒绝 |
| `TestM206RecoveryMailExemption_R_LIC_05` 与 U022 等待测试 | 恢复邮件精确例外、坏意图、计数/失败窗口 |
| `TestM206RuntimeLicenseCrossProcess_R_LIC_03_05` | 本地真实 HTTPS 授权中心、独立 API/task、暂停/恢复/多代追赶/解绑拒绝 |
| Playwright `M2-06` | 实际页面加载/失败重试、激活、只读代表接口、安全例外和客户信息隔离 |
