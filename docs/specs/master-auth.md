# 主控双门户认证（M2-01）

总体规格 §7.1/7.2/7.3 是规则来源。本文记录已实现的协议、部署入口及测试落点，不取代总体规格。Q1 至 Q7 已按 2026-10-18 所有者确认同步，见 UNKNOWN U-019 至 U-025。

## 身份和会话

| 门户 | HTTP 前缀 | JWT aud | user_type | 刷新 Cookie | Cookie Path |
| --- | --- | --- | --- | --- | --- |
| 管理员 | `/api/admin/v1` | `cdn-admin` | `ADMIN` | `refresh_token` | `/api/admin/v1/refresh-token` |
| 终端用户 | `/api/user/v1` | `cdn-user` | `CUSTOMER` | `cdn_user_refresh` | `/api/user/v1/refresh-token` |
| 机器凭据 | 登记表中的 open 门户 | `cdn-open` | `MACHINE` | 无 | 无 |

R-AUTH-01/07/08：门户由路由登记表决定，客户端提交的 client_type 不改变门户。访问/刷新令牌的 purpose 分别为 access/refresh；缺少受众、多个受众、用途错误、身份类型不匹配或非零租户均被拒绝。security_version 为十进制字符串；GoWind 用户 ID 维持 uint32。每次访问重新读取账号状态、类型、角色及安全代次，不用 tenant=0 或平台管理员标志绕过门户边界。客户不能带管理员标志，且只能持有 cdn_customer 角色。

刷新 Cookie 是 HttpOnly、SameSite=Lax，在 HTTPS 上为 Secure；仅过期时间 Cookie 可读，名称分别是 refresh_exp 和 cdn_user_refresh_exp。图形验证码和失败限流缓存按门户隔离，错用门户不消费另一门户验证码。前端访问令牌、MFA/首次改密票据只保存在各应用内存。刷新请求合并，用户端会话清理可阻止在途刷新响应恢复旧会话。两门户退出互不撤销另一门户的会话。

密码验证前读取安全代次，完成登录时再比较；刷新同样保留旧令牌的代次进行比较。密码变更与代次递增在同一个数据库事务内提交，旧令牌及旧密码证明不能换成新代次的令牌。Redis 清理失败也不能恢复旧令牌效力。用户端个人信息和安全写入只按已验证的 user_id 查询/更新，不转调管理端 HTTP；改密 SQL 同时限定凭据的 user_id 和 tenant_id=0。

## 用户端接口与首次改密

| 路径（均在 `/api/user/v1`） | 认证要求 | 行为 |
| --- | --- | --- |
| POST `/login` | 密码、图形验证码、失败限流 | 复用 GoWind 哈希/密码策略；返回业务会话或下一步票据 |
| POST `/refresh-token` | 本门户刷新 Cookie | 验签、受众/用途/安全状态检查，原子轮换 |
| GET `/captcha` | 公开 | 验证码只通过一次性请求头回传 |
| POST `/mfa/verify` | 密码已验证的 MFA 操作票据、动态码 | 本门户单次消费 |
| POST `/initial-password` | 本门户首次改密票据、新密码 | 不签发业务令牌，成功后重新登录 |
| GET `/me` | 用户会话、cdn:account:view | 仅本人 ID、用户名、昵称、类型、角色 |
| POST `/me/password` | 用户会话、cdn:account:security | 当前密码校验、按本人修改、撤销旧会话 |
| GET `/mfa/status` | 用户会话、cdn:account:security | 忽略外部 userId，只查询本人 |
| POST `/mfa/enroll/start`、`/mfa/enroll/confirm` | 用户会话、cdn:account:security | 返回一次性注册材料并验证首码 |
| POST `/mfa/disable` | 用户会话、当前密码及有效动态码 | 仅本人 |
| POST `/logout` | 用户会话、cdn:account:security | 撤销用户门户会话、清除用户 Cookie |

管理端原登录、刷新和 MFA 路径保持；新增 POST `/api/admin/v1/initial-password`。GoWind 保留路由不批量改名或变更权限编码；CDN 新路由使用 cdn 权限点。注册/验证/找回和完整角色矩阵在 M2-02/03 实现。

R-AUTH-05：首次安装只创建一个随机密码管理员，账号、角色、凭据及 cdn_account_security 的 must_change_password=true 同事务写入。登录后只返回 initialPasswordTicket/mustChangePassword，无访问或刷新令牌；改密事务锁定安全状态，并比较票据代次及原凭据哈希，失败全部回滚，并发只有一个成功。票据不能访问其他接口或跨门户改密。已有账号增加 ADMIN 类型，不重置密码；旧种子 admin 一次性关联 super_admin，保留原 ID 和兼容角色，不在重启时重新授予已撤除的角色。

## TOTP 与秘密存储

R-AUTH-02：TOTP 固定 SHA1、30 秒、6 位、±1 窗口。登录票据 5 分钟、最多 5 次失败，成功原子消费；错用门户不消费正确门户的票据。密码/账号变化后，旧二次验证票据失效。关闭 TOTP 和撤销设备两个入口均要求当前密码加有效动态码，管理员没有免校验的他人解绑入口。管理端原救援按钮已删除。

主控显式注入 AES-256-GCM Keyring：长期 TOTP 使用 master:totp:租户号:用户号 AAD；Redis 中的注册材料使用 master:mfa-enroll:受众:租户号:用户号:操作号 AAD。缺钥拒绝，正常读写不明文降级。启动时分批转换旧 TOTP 行；旧 enc: 密文需要原 CDN_GO_CRYPTO_KEY，旧明文须为合法 TOTP 材料，转成新密文后不再调用旧解密器。转换可重试，不重置密码或关闭 MFA；密文不能跨用户替换。

认证、改密、TOTP、注册材料和初始票据请求的传输日志及 API 审计正文均省略。审计 URL 的敏感参数脱敏；multipart 不被审计读取，上传认证/授权仍先于解析。接口返回秘密/会话的响应使用 no-store；测试关闭截图、视频、trace，不保存令牌或二维码快照。

## 主控启动配置

- CDN_MASTER_KEYS_FILE：必需的 0600 Keyring JSON 文件，默认 `/opt/cdn-go/conf/keys/master-data.json`；独立于授权中心数据密钥及 JWT 签名密钥。格式沿用 pkg/crypto.Keyring 的 active/keys，最多两把独立 32 字节密钥。
- CDN_MASTER_INITIAL_ADMIN_FILE：首次随机密码文件，按总体规格 §15.2 默认 `/opt/cdn-go/conf/initial-admin.txt`。目录 0700、文件 0600；不输出密码。失败重试可读取已有合规文件，不覆盖已有文件。已有完整账号不读取此文件或修改其密码。
- 原 CDN_GO_CRYPTO_KEY 继续用于既有数据和派生文件 URL 签名；转换旧加密 TOTP 时须保留原值。新增 TOTP 不使用该全局加密器。

开发时在本机私有目录生成密钥，只输出文件位置，文件本身不提交：

```sh
python3 - <<'PY'
import base64, json, os, secrets
from pathlib import Path
directory = Path.home() / '.config' / 'cdn-go' / 'keys'
directory.mkdir(mode=0o700, parents=True, exist_ok=True)
path = directory / 'master-data.json'
with open(path, 'x', opener=lambda name, flags: os.open(name, flags, 0o600)) as file:
    json.dump({'active': 'master-v1', 'keys': {'master-v1': base64.b64encode(secrets.token_bytes(32)).decode()}}, file)
print(path)
PY
```

通过环境变量指定该文件及同目录的初始密码文件，先执行 cdn-master migrate，再启动 api/task。迁移 0002_m2_01_identity.sql 仅追加 sys_users.user_type 和 cdn_account_security，未改授权中心迁移。生产 HTTPS、域名及独立通讯端口边界在 M2-08 接入；本项使用临时本地证书在 HTTPS 上验证认证和 Cookie。

自动化验证包括：逐条真实路由的匿名/无权限/跨门户拒绝（含参数路径、上传、SSE/前缀完整性）、JWT 声明、TOTP 窗口/5 次/TTL/并发消费、本人 SQL 归属、旧秘密转换、旧证明失效，以及 PostgreSQL 改密回滚/并发/角色接续。浏览器经过真实 PostgreSQL、Redis 和 HTTPS 进程验证双门户、首次改密及 TOTP 页面，未使用业务响应桩。
