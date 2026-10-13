# 授权协议 v1（M1-02）

日期：2026-10-13。依据：总体规格 §6.2、§10.4、§14.2/14.3、已确认的 M1 执行计划。共用实现为 `backend/pkg/licenseproto`，仅依赖 Go 标准库。本节细化字节级编码；不修改授权状态、宽限、绑定、激活码或续费规则。

## 1. 接入边界

- 授权中心调用 `SignGrant`，主控调用 `DecodeSignedGrant` / `VerifyGrant`。传输/落盘格式为 `{"grant":{...},"signature":"..."}`，签名在凭据字段之外。读取不可信 JSON 必须经过严格解码入口，不能先用普通 `json.Unmarshal` 丢掉重复键再验签。
- `VerifyGrant` 返回可信的结构化签名载荷，不表示当前允许业务写入。主控仍必须核对本实例 deployment、机器码哈希、绑定代次、授权 IP、商业期限和离线租约；运行模式和守卫属于 M2-06。服务端授权状态校验属于 M1-03。
- 授权密钥由调用方显式注入。授权中心私钥须按规格从 0600 密钥文件装配；主控仅嵌入公钥。发行签名使用另一把密钥。本任务不新增密钥文件配置、HTTP 路由或数据库迁移。
- 校验请求调用 `SignRequest` / `VerifyRequest`。服务端从可信绑定取得实例凭据和预期 deployment，注入 `NonceStore`。真实 Redis、凭据解密、HTTP 头提取、可信来源 IP、HTTPS、激活事务均在 M1-03 接入。

## 2. 签名凭据字段

字段名称固定为总体规格 §14.3 的 snake_case；这是签名载荷，不通过 protojson 的字段名转换器。下面全部字段必填，不能是 `null`，不允许额外字段或大小写别名。

| 字段 | JSON 类型和约束 |
| --- | --- |
| `schema` | 字符串，只允许 `v1`；未知版本拒绝，不回退 |
| `license_id` | 无符号十进制字符串，`1..9223372036854775807`；不接受 JSON number、前导零、符号、小数或指数；与 PostgreSQL bigint 对齐 |
| `customer_name` | 非空、有效 Unicode 字符串；逐码点保留，不做 trim、大小写转换或 Unicode 归一化 |
| `deployment_id` | 非零 UUID 的小写 `8-4-4-4-12` 十六进制格式 |
| `bound_ip` | 单一 IP 字符串：IPv4 点分十进制或压缩小写 IPv6（Go `netip.Addr.Unmap().String()`）；不接受域名、CIDR、zone、IPv4-mapped IPv6 或其他等价拼写。真实性由连接来源验证，不信任请求上报 |
| `machine_code_hash` | 64 个小写十六进制字符；计算见第 5 节 |
| `node_limit` | JSON 整数，`1..2147483647`；不接受字符串、小数、指数或负零 |
| `features` | 必填字符串数组；允许 `[]`，不允许 `null`、空元素、重复元素或非字符串；保留数组顺序 |
| `valid_from` | UTC 秒精度字符串，格式 `YYYY-MM-DDTHH:MM:SSZ`，年份 `0001..9999` |
| `expires_at` | 同上，必须严格晚于 `valid_from` |
| `grace_days` | JSON 整数，`0..2147483647` |
| `offline_lease_until` | UTC 秒精度字符串，必须严格晚于 `issued_at` |
| `issued_at` | UTC 秒精度字符串，不得早于 `valid_from` |
| `binding_generation` | 与 `license_id` 相同的 bigint 十进制字符串约束，最小为 1 |

不自动接受或截断小数秒；调用方显式将数据库/时钟时间转换为 UTC 秒精度，再构造凭据。`+00:00`、非零时区、闰秒或 `.000Z` 均不属于 v1 编码。商业宽限内允许 `issued_at` 晚于 `expires_at`；不把商业到期错误地当作无法签名，也不把离线租约自动裁剪到商业到期日（U-009）。

## 3. 规范化和 Ed25519

1. 输入须为合法 UTF-8 JSON。拒绝重复键（包括转义后相同的键）、未知/遗漏字段、尾随第二个文档、非法数字、孤立 UTF-16 代理项；不允许由解码器悄悄替换为 U+FFFD。凭据/封套以及请求正文的解析预算各为最多 1 MiB；严格解析器嵌套深度最多 4。
2. 对已验证凭据，按字段键的 ASCII 字节升序输出，冒号/逗号两侧无空白，末尾无换行。数组保持原顺序。64 位字段输出为十进制字符串，其余整数以最短十进制形式输出。
3. 字符串使用 UTF-8；`"` 和 `\` 分别转义为 `\"` 和 `\\`。U+0008/0009/000A/000C/000D 使用 `\b/\t/\n/\f/\r`，其他 U+0000..001F 使用小写 `\u00xx`。`<`、`>`、`&`、U+2028、U+2029 固定转义为小写 `\u003c`、`\u003e`、`\u0026`、`\u2028`、`\u2029`；`/` 不转义。其余码点原样输出，不归一化组合字符。以上与 Go `encoding/json.Marshal` 的字符串输出一致，是本项目 v1 的明确格式，不宣称实现通用 JCS/RFC 8785。
4. Ed25519 的输入是 UTF-8 字节 `cdn-go-license-grant-v1\n` 紧接规范化 JSON；没有尾随换行，不预先 SHA-256 后再签名，不使用 Ed25519ph。
5. 签名为 64 字节，外层 `signature` 使用无填充 base64url（86 个字符），拒绝填充、换行、非规范尾部位和其他编码。公钥为原始 32 字节；Go 签名入口接收原始 64 字节私钥，并检查种子/公钥部分一致，错误长度不触发 panic。
6. 验签会重新规范化载荷，因此键顺序、无意义空白、等价 Unicode 转义不改变签名；字段值、数组顺序、组合字符序列以及签名用途变化都会使原签名失效。

## 4. 请求 HMAC 和 nonce

`POST /license/client/v1/check` 使用以下四个请求头，适配层必须拒绝缺失或重复的认证头，仅从请求头读取：

| 头 | 格式 |
| --- | --- |
| `X-License-Deployment` | 与凭据相同的 UUID 编码；必须映射到同一条可信绑定的凭据 |
| `X-Timestamp` | Unix 秒，无符号、无前导零的正十进制整数，范围不超过 int64 |
| `X-Nonce` | 16 个安全随机字节的小写 hex，共 32 字符；每次 HTTP 尝试生成新值 |
| `X-Signature` | HMAC-SHA256 的小写 hex，共 64 字符 |

实例凭据为每个实例独立生成的 32 个安全随机字节，HMAC 的 key 是原始字节，不能用 hex/base64 的文本字节或数据库凭据哈希替代。激活传输时用无填充 base64url 表示这 32 字节；数据库按 M1-01 keyring 加密存储。凭据不写日志、不入测试快照、不跨实例复用。

签名输入严格为下列五行，行分隔符为 LF，最后没有 LF：

```text
METHOD
PATH
TIMESTAMP
NONCE
hex(SHA256(BODY))
```

- METHOD 是实际大写 HTTP 方法；PATH 是实际请求的原始转义绝对路径（Go `URL.EscapedPath()`），不是路由模板或解码后的路径。
- 本客户端接口没有查询参数；适配层拒绝查询串/fragment，不可剥离后无声接受未签名参数。共用函数的 Path 参数也拒绝 `?`、`#`、绝对 URL、控制换行、相对路径和不合法转义。
- BODY 是收到的原始字节，含原有空白/换行。发送端序列化一次、签名该字节数组并原样发送；服务端验证前不得重编码。与凭据的规范化 JSON 签名不同，请求中的等价 JSON 重排也使 HMAC 不同。
- 不使用开放 API 的 QUERY 行，不使用授权 Ed25519 密钥作 HMAC。
- 先检查身份/格式，再用恒定时间比较 HMAC，再检查时差，然后原子占用 nonce。服务端时钟取 Unix 秒，差值 `<=300` 秒（正负边界都包含）。不合法身份、签名或过期时间不能消耗 nonce。
- nonce 以服务命名空间 + deployment + nonce 为键，用 Redis `SET NX EX 600` 的等价原子操作占用；从验签成功的占用时刻保留 10 分钟。占用失败返回重放；Redis 不可用时拒绝，不降级为允许。不能实现为先 GET 再 SET。
- nonce 占用后，即使后续 JSON/业务校验失败也不释放；重试须生成新 timestamp/nonce/signature，业务幂等另行判断。上下文取消传播到仓储；Redis 已执行但回复丢失时也应以新 nonce 重试。
- `X-License-Deployment` 不增加到规格规定的五行输入；因此调用方必须从该 deployment 对应的可信绑定加载其独立凭据，再传入预期 deployment。客户端不能自行指定服务端验签密钥。

M1-03 的客户端请求正文沿用 §6.2 protojson 驼峰字段。固定向量正文只证明字节级签名，不新增 HTTP 契约；激活请求的参数校验、24 位一次性码及精确重试在 M1-03/05 按已确认规则实现。

## 5. 机器码（R-LIC-02）

通过注入的 `readFile` 顺序读取 `/etc/machine-id` 和 `/sys/class/dmi/id/product_uuid`。不在测试中读取开发机真实身份。

- machine-id 读取失败或为空时返回错误，不以空机器身份继续。
- product_uuid 能读取：`machine_code = hex(SHA256(machine_id原始字节 + "|" + product_uuid原始字节))`。
- product_uuid 读取失败（不存在、权限等）：`machine_code = hex(SHA256(machine_id原始字节))`，没有末尾分隔符。
- 文件中的换行、大小写等逐字节参与计算，不 trim。可读但空的 product_uuid 属于能读取的情况，仍包含分隔符。
- 客户端在激活/校验中传 `machine_code`（64 个小写 hex）。依据“授权中心只保存机器码的哈希”，`HashMachineCode` 再对该机器码的 ASCII 文本计算 SHA-256；`lic_bindings.machine_code_hash` 和签名凭据的同名字段使用该结果。原始文件和客户端机器码均不落入授权库。主控核对凭据时使用相同的两步函数。

## 6. 错误与后续适配

共用包返回可由 `errors.Is` 判定的稳定错误，不包含输入值。M1-03 将其映射为 Kratos 的 code/reason；内部仓储/文件错误保留错误链供服务日志追踪，不能把底层错误文本直接发给客户端。

| 包错误 | reason | 适配边界 |
| --- | --- | --- |
| `ErrInvalid` | `LICENSE_PROTOCOL_INVALID` | 不合法载荷/格式，HTTP 400 |
| `ErrSchema` | `LICENSE_SCHEMA_UNSUPPORTED` | 未知签名协议版本，HTTP 400；主控拒绝凭据 |
| `ErrSignature` | `LICENSE_SIGNATURE_INVALID` | HMAC/Ed25519/部署身份不符，HTTP 401；主控拒绝凭据 |
| `ErrTimestamp` | `LICENSE_TIMESTAMP_INVALID` | 请求时间格式/窗口错误，HTTP 401 |
| `ErrReplay` | `LICENSE_NONCE_REPLAY` | 重复 nonce，HTTP 401 |
| `ErrNonceStore` | `LICENSE_NONCE_UNAVAILABLE` | 防重放基础设施失败，HTTP 503，不放行 |
| `ErrKey` | `LICENSE_KEY_INVALID` | 装配/凭据长度错误，启动或操作失败；不能当客户端参数错误泄漏配置 |
| `ErrMachineID` | `LICENSE_MACHINE_ID_UNAVAILABLE` | 本机身份无法生成，激活/校验失败 |

业务状态 `SUSPENDED`、`REVOKED`、`IP_MISMATCH`、`MACHINE_MISMATCH`、`EXPIRED` 继续由 M1-03 的 biz 判定；本包不依据验签成功伪造这些状态。

## 7. 固定向量与验证

`backend/pkg/licenseproto/testdata/v1-vectors.json` 保存规范化字节、带用途前缀输入、输入 SHA-256、Ed25519 公钥/签名、原始请求正文/摘要/HMAC，以及正常/降级机器码和存储哈希。测试密钥仅从明确的 `CDN-GO TEST ONLY ... NEVER USE IN PRODUCTION` 标签派生，所有机器身份和 IP 均为测试数据。

独立复核程序 `testdata/reference.py` 使用 Python 标准库完成 JSON/SHA/HMAC、OpenSSL 3.x 完成 Ed25519 签名和公钥验签；不调用 Go 被测实现。默认只核对，`--write` 才有意重建向量。Go 单测直接断言提交的固定期望值；不能在单测中用被测算法生成期望签名。

```sh
python3 backend/pkg/licenseproto/testdata/reference.py
go -C backend test -race -cover ./pkg/licenseproto
go -C backend test ./pkg/licenseproto -run 'TestM102|TestRLIC02'
go -C backend test ./pkg/licenseproto -run '^$' -fuzz=FuzzM102CanonicalGrant -fuzztime=20s -parallel=4
make check
```

测试覆盖超过 JS 安全整数的 ID、bigint 上界、Unicode/代理项/转义/键序、非法数字/缺字段/重复键、所有签名字段篡改、错钥/用途隔离、请求原始正文变化、±300/301 秒、599/600 秒 nonce、32 路并发占用、Redis 接口错误/取消传播和机器码降级。M1-02 使用原子内存 nonce 仓储测试协议契约；真实 Redis 不是本项验收结果，保留 M1-03 集成验证。


## 8. M1-03 HTTP 适配与部署

真实入口是 `POST /license/client/v1/activate` 和 `POST /license/client/v1/check`，门户登记为 open，显式使用激活码/实例签名认证，不接受主控 JWT 代替。返回 `Cache-Control: no-store`；签名响应仍严格为本规范的 `{grant, signature}`，包括空 features 和零 grace_days，不能省略签名字段。

激活 JSON 请求使用 `activationCode`、`deploymentId`、`machineCode`、`masterVersion`、`instanceCredential`。激活码接受 24 位大写 ASCII 字母/数字或每 4 位一组的六段连字符格式；规范化后只存 SHA-256。实例凭据必须是原始 32 字节的无填充 base64url。首次激活在授权行锁事务内起算、保存加密凭据、创建绑定、消费激活码并保存签名响应。响应丢失后，只有激活码、deployment、机器码、实例凭据、来源 IP 完全相同且绑定仍有效时才能恢复原响应；不会重新起算。重绑保持原起止时间。

校验 JSON 使用 `bindingGeneration`（十进制字符串）、`machineCode`、`nodeCount`、`siteCount`（均为十进制字符串）及 `masterVersion`。四个签名头和 HMAC 仍按第 4 节；服务先读取受限原始正文并校验 HMAC，之后解析 JSON。nonce 使用授权中心独立 Redis 键空间 `cdn-license:client:nonce:v1:`，原子 SET NX、600 秒过期；Redis 错误返回 503。无论后续业务成功与否，已占用 nonce 不释放。

U-014：同一未解除绑定、原凭据、当前 IP/机器条件均成立时，接受 1 到当前代次，返回当前代次且不推进代次；0 或未来代次返回 409 `BINDING_GENERATION_MISMATCH`。解绑后旧凭据失效；即使相同 deployment 已重绑也不能进入新绑定。业务事务重新核对认证时的绑定 ID 和凭据哈希，关闭认证后解绑的竞态。暂停、吊销、IP、机器码、宽限结束分别返回 403 的稳定 reason；当前绑定不存在返回 401。校验事件和绑定更新同事务，事件写入失败不签发成功结果。

API 进程从 `CDN_LICENSE_SIGNING_KEY_FILE` 读取授权 Ed25519 PKCS#8 PEM 私钥，默认 `/opt/cdn-go/conf/keys/license-signing.pem`；文件必须是 0600 普通文件且非符号链接。文件缺失、权限错误或非 Ed25519 会在监听前退出。数据加密 keyring 仍独立使用 `CDN_LICENSE_KEYS_FILE`；私钥不入库。task 与 migrate 不加载签名私钥。Redis 使用已有 `data.redis` 配置及 `CDN_LICENSE_REDIS_ADDR` 等独立覆盖项。

客户端接口必须在授权服务上终止 TLS：沿用 `server.rest.tls.file.cert_path`、`key_path` 配置证书文件（不提交私钥）。未配置 TLS 时健康页/门户可运行，但两个客户端 POST 一律返回 403 `HTTPS_REQUIRED`，`X-Forwarded-Proto` 不作为 TLS 证据。`scripts/build.sh` 明确以 `production` 标签构建；发布构建不接受明文开关。仅 `go build -tags=development` 且 `CDN_LICENSE_ENV=development`、`CDN_LICENSE_ALLOW_INSECURE_HTTP=true` 同时成立时允许开发 HTTP；同时存在 production 标签仍拒绝。

默认仅以 TCP 连接地址作为来源，完全忽略转发头。确需代理时用 `CDN_LICENSE_TRUSTED_PROXIES` 显式配置逗号分隔 CIDR；仅连接对端属于可信段时读取单个 X-Forwarded-For，从右向左跳过可信代理并在首个不可信地址停止，不信任更左的客户端伪造部分。代理必须覆盖或正确追加 X-Forwarded-For；X-Real-IP、Forwarded 不参与授权 IP 判定。可信代理配置不豁免原生 TLS。

本阶段用真实 PostgreSQL/Redis/本地 HTTPS 模拟主控验证；主控定时调度与离线模式仍属于 M2-06。
