# 发行版本与受控下载（M1-07）

依据总体规格 §14.5、§15.7、U-010、U-018。本任务交付 trial 上传管理、共享发行验签协议和受控下载；完整主控整包、安装脚本业务及正式发布门禁在 M9。当前上传明确拒绝 stable；不能用临时测试文件开启正式渠道。自动化测试仅在临时目录和隔离库生成惰性小文件，不安装软件，不提交下载包。

## 发行协议与存储

`pkg/licenseproto.ReleaseManifest` 的 v1 JSON 固定字段：

| 字段 | 类型与约束 |
| --- | --- |
| `schema` | 固定 `v1` |
| `version`、`minimum_upgrade_version` | 1–128 位 ASCII 标识，首字符为字母/数字，其余允许字母、数字、点、下划线、加号、连字符；不含路径或 shell 元字符 |
| `channel` | `trial` 或 `stable`；协议能验签两者，当前服务只接受 trial |
| `published_at` | UTC RFC3339，秒精度，`Z` 后缀 |
| `files` | 1–32 项，名称唯一，数组顺序参与签名；上传要求至少包含安装脚本和一个程序文件 |
| 文件 `name` | 与版本相同的安全标识规则；只接受文件名，不接受目录或编码路径 |
| 文件 `sha256` | 64 位小写十六进制 |
| 文件 `size` | 大于零的 JSON 十进制整数，int64 范围；API 返回的 64 位数使用十进制字符串 |

规范化递归排序对象键、无多余空白、保留数组顺序，字符串转义沿用 M1-02 的 Go JSON 约定。拒绝重复键、未知字段、null、指数/小数数值和无效 Unicode。签名输入是 `cdn-go-release-manifest-v1\n` 加规范化清单，Ed25519 签名用无填充 base64url；外层只含 `manifest` 和 `signature`。签名目的前缀与授权凭据不同，部署还强制两把公钥不同。key ID 为发行公钥的完整 SHA-256，仅供识别；客户验签信任根仍由未来 M9 构建注入，不能信任随下载任意提供的公钥。

卖方上传由发行工具签好的清单与全部文件，不在页面填写私钥。共享 `SignRelease` 供后续发行工具使用；固定向量由 Python/OpenSSL 独立生成和复核：

```sh
python3 backend/pkg/licenseproto/testdata/release-reference.py
go -C backend test -race ./pkg/licenseproto
```

先校验销售方身份与 `cdn:license_release:upload`，再解析受大小限制的 multipart；字段仅 `manifest`（一个文本字段）和 `files`（多个文件）。路径由服务端随机目录生成，拒绝重复、额外、缺失文件以及原始文件名中的目录。文件先流式写入、核对大小/摘要并 Sync/Close，随后同一事务写入发行记录、文件记录及卖方审计。任何失败清理本次文件并回滚记录；同版本/渠道重复上传返回 409，不覆盖、删除或修改已有发行版本。进程在文件落盘和数据库提交之间崩溃时可能留下不可见孤立目录；本任务不自动删除这些目录。

存储与用户媒体隔离，使用 `os.Root` 限制访问范围，拒绝符号链接和非普通文件；文件只读保存。下载在授权后打开文件，重新校验已签名的大小/摘要，再对同一个文件描述符返回内容，篡改失败关闭访问。不解压上传包，不执行安装脚本。

## 接口与准入

| 方法与路径 | 准入/用途 |
| --- | --- |
| `GET /license/admin/v1/releases`、`GET /license/admin/v1/releases/{id}` | 卖方 `cdn:license_release:read`，不返回磁盘路径 |
| `POST /license/admin/v1/releases/upload` | 卖方 upload 权限，multipart 专用处理器 |
| `GET /license/store/v1/releases` | 已认证商店客户及 store access 权限；展示共同版本目录，不代表已获下载资格 |
| `POST /license/client/v1/download-token` | HTTPS、有效未消费激活码；正文 `releaseId`、`activationCode` |
| `GET /license/client/v1/releases` | 仅有效来源 IP（下载令牌只限单个发行，不能列出）；按发布时间倒序返回最多 50 个已复核签名的发行，供主控升级发现版本（M9-02） |
| `GET /license/client/v1/releases/{id}/manifest` | 有效来源 IP 或该发行的下载令牌 |
| `GET/HEAD /license/download/v1/releases/{id}/files/{name}` | `install-master.sh` 公开；其他文件按 IP 或下载令牌准入；支持 Range、ETag、HEAD |

原始文件和上传处理器与生成接口一并登记到真实 mux 清单；固定 OpenAPI 生成器不支持 custom HEAD，故在 proto 的文档注解中明确登记 HEAD，不手改生成文件。上传使用专用 multipart adapter，不调用生成客户端的 JSON Upload 方法。API 404/405 不回退到前端。

所有下载入口要求原生 HTTPS（开发开关仅在开发构建生效）、拒绝查询参数和编码路径；令牌仅从单个 `Authorization: Bearer ...` 头读取。Cookie、卖方/客户 JWT 不构成下载资格；有效 IP 本身仍可准入。默认取 TCP 对端，仅显式信任的反向代理可提供来源链，复用 M1-03 的统一解析器。

换令牌接受 24 位原码、激活协议的每 4 位六段格式，以及现有商店领取页的每 6 位四段格式；只去除结构正确的显示分组，再核对同一原码哈希，不修改既有激活协议解析器或商店显示规则。

U-010：随机令牌 32 字节，只存 SHA-256，不进入通用幂等缓存、日志或浏览器持久状态；proto 对激活码输入及令牌输出提供脱敏标注。限定发行 ID 及签名清单里的文件，默认 15 分钟且不超过激活码到期时间，允许重试和 Range。签发和每次使用均重新检查激活码未撤销、未消费、未到期、代次及用途有效、授权允许激活；激活消费、重领、暂停或吊销立即阻止后续请求，不靠定时清理维持安全。暂停/吊销还在同一状态变更事务中永久撤销已签发令牌，恢复授权不能复活旧令牌；审计或事务失败一并回滚，恢复后需重新提交有效码换取新令牌。授权/激活码使用与既有动作相同的锁顺序；已消费的码不能通过普通登录恢复下载令牌。

U-018：IP 准入要求 ACTIVE、已激活、未释放绑定、当前代次一致且尚未结束商业宽限；目标为 `pending_ip` 优先，否则 `bound_ip`。提交 A→B 后仅 B 获得该授权的来源资格；继续改 B→C 或改回 A 时立即采用最终目标。下载完全不写绑定、代次、机器码或激活结果；仍需原实例 HMAC 校验才能确认目标。旧 IP 若另有独立有效授权，可由另一授权准入，不做全局 IP 黑名单。解绑、暂停、吊销及宽限结束均拒绝。

## 配置与页面

| 环境变量 | 默认值/约束 |
| --- | --- |
| `CDN_LICENSE_RELEASE_KEY_FILE` | `/opt/cdn-go/conf/keys/release-signing.pem`；Ed25519 PKCS#8 PEM，0600 普通文件，与 `CDN_LICENSE_SIGNING_KEY_FILE` 不同公钥；缺失即启动失败 |
| `CDN_LICENSE_RELEASE_DIR` | `/opt/cdn-go/data/license-releases`，仅卖方本地存储，不能作为静态目录直接暴露 |
| `CDN_LICENSE_RELEASE_MAX_BYTES` | `2147483648`（2 GiB），所有文件总量，正整数、最大 1 TiB；HTTP 另留 1 MiB multipart 开销 |
| `CDN_LICENSE_DOWNLOAD_TOKEN_TTL` | `15m`，正 Go duration、最大 24h |

`/seller/releases` 管理上传与不可变版本目录；`/account/downloads` 提供校验信息、临时资格及文件下载。关闭抽屉或离开页面清除临时资格；激活码输入使用密码框，响应不进入查询缓存。下载 adapter 不自动附加普通会话，不把 token 放入 URL。复制命令固定 HTTPS 脚本地址、先校验脚本 SHA-256，再传版本参数；命令不含激活码、下载令牌或私钥。trial 风险明确展示，复制不代表已通过 M9 安装验收。

新增权限用版本化 Go seed 补齐，已有库升级不重置账号，也不在每次启动恢复被撤销的权限。接口/权限仍以路由登记表为唯一来源；菜单/API 同步沿用既有入口。
