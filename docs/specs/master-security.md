# 主控敏感数据与通讯隔离（M2-08）

依据总体规格 §6.2.12、§6.3、§7.4、R-SEC-01、R-LIC-10 及 U-022、U-025、U-029。本节覆盖已实现的主控资源；节点注册、心跳、监控点认证与 Agent 固定 CA 指纹留给 M3。

## 秘密存储清单

API 和 task 都在装配业务仓储前加载显式 keyring，并核验已有密文。缺文件、非 0600 普通文件、未知 key_id、错误 AAD、损坏密文、明文和未知历史格式均拒绝启动，不自动转换旧数据或重置账号。

| 存储位置 | AAD / 归属 | 读视图 |
| --- | --- | --- |
| `sys_user_mfa_factors.secret_hash`（已实现的 TOTP） | `master:totp:<tenant>:<user>` | MFA 状态；不回显种子 |
| `sys_notification_channels.smtp_password` | `master:notification-channel:<id>:smtp` | 已设置、末四位 |
| `sys_notification_channels.webhook_secret` | `master:notification-channel:<id>:webhook` | 已设置、末四位 |
| `sys_notification_channels.webhook_url`（URL 可携带令牌） | `master:notification-channel:<id>:url` | 已设置、末四位；URL 字段只写 |
| `cdn_setting.secret_ciphertext`（SMTP） | `master:settings:mail:smtp:password` | 已设置、末四位 |
| `cdn_setting.secret_ciphertext`（短信） | `master:settings:sms:secret` | 已设置、末四位 |
| `cdn_license_runtime.credential_ciphertext` | `master:license-instance:<deployment>` | 许可元数据；不回显实例凭据 |
| `cdn_outbox.payload_ciphertext`（邮件） | `master:mail-outbox:<event_key>` | 任务元数据和脱敏目标 |
| `cdn_outbox.payload_ciphertext`（系统通知/广播/保留通知） | `master:system-outbox:<event_key>` | 任务元数据和脱敏目标 |
| Redis `mfa:enroll:*` 的待绑定种子 | `master:mfa-enroll:<audience>:<tenant>:<user>:<operation>` | 一次性绑定流程；查询不外传种子 |

通知渠道新建先在同一事务中获得 ID，再按用途密封三个字段；任一密封失败全部回滚。修改时未提交 URL、空密码或空签名密钥保持原值，读接口和导出只含配置标识及末四位。系统 SMTP 的托管渠道仍使用既有设置仓储作为唯一秘密来源。

密码保持既有单向散列；保留的 GoWind AccessKey 只存 Secret 摘要；验证码/初始改密票据保存摘要或非秘密状态。这些不可逆材料不参与重加密。JWT、授权验签公钥、授权中心发行密钥及文件 URL 签名根材料各自管理；未实现的 DNS、证书和开放 API 业务不在这里预建。

含凭据的通知写请求和测试投递请求不进入传输/审计正文。SMTP、Webhook 的对端响应、URL、签名、模板渲染结果不会写入日志或 `last_error`；发送器只返回渠道 ID、稳定错误码和可用的 HTTP 数字状态，内部错误链继续支持失败分类。前端只记录清理后的错误消息，避免请求配置携带凭据进入控制台。

## 运维重加密

数据 keyring 路径由 `CDN_MASTER_KEYS_FILE` 指定，默认 `/opt/cdn-go/conf/keys/master-data.json`。沿用 M1 格式：`active` 为公开 key_id，`keys` 包含一至两把独立的 32 字节 AES 密钥（JSON 值为 base64）。密钥文件只由运维在仓库之外提供；应用不打印、导出或删除密钥。

1. 备份数据库和现有密钥文件。在所有 API/task 进程部署同一双钥文件，保留旧钥读、切换新钥写，重启所有写进程后再轮换。不要让仍用旧 active 的进程继续写入。
2. 在完成追加迁移后运行：

   ```sh
   cdn-master keys status --conf /opt/cdn-go/conf/master
   cdn-master keys reencrypt --conf /opt/cdn-go/conf/master --batch-size 100
   ```

   `--batch-size` 范围 1–1000。`--max-batches 1` 可有界运行一批；默认 0 表示持续到完成核验。SIGINT/SIGTERM 取消后或进程崩溃后，用同一 active key_id 再运行即可续做。未完成时切换目标 key_id 会拒绝。
3. 进度只写单例 `cdn_secret_rotation`：目标 key_id、scope、cursor、累计扫描/重写数、核验阶段及 revision。每批数据库写入与进度在同一事务提交，单例行锁串行化并发命令；每行按原密文及原 AAD 做 CAS，只改密文字段，保留业务 revision 和并发修改。CAS 冲突回滚该批，可重新执行。
4. Redis 使用 SCAN 和 Lua CAS，`KEEPTTL` 保留剩余寿命；已消费或过期的绑定票据不会重建。Redis 与 PostgreSQL 没有跨库事务，崩溃后的同批重扫是幂等的，累计数仅作运维进度，不作计费或审计精确次数。
5. 扫描结束后再进行全范围核验；核验发现仍用旧钥的记录会重写并重新扫描。`complete: true` 表示本次核验已完成；之后显式再运行仍会重新核验。确认全部写进程已切换、备份恢复所需旧钥已另行保管，再由运维决定移除在线旧钥。命令不会自动删除旧文件或数据库记录。

遇到明文、未知格式、错误 AAD 或缺旧钥，只报告 scope、记录 ID 和稳定错误码，停止当前批次，不猜测转换。先恢复正确的密钥材料或按独立审查过的数据修复流程处理，再重试。不要把原值贴进日志或工单。

这是 U-022 允许的运维维护命令：不启动门户、worker、业务初始化或定时任务，不依赖商业许可为可写状态；只读状态仍能完成密文维护。

## 文件 URL 签名独立管理

`CDN_MASTER_FILE_SIGNING_KEY_FILE` 指向独立的 0600 普通文件，默认 `/opt/cdn-go/conf/keys/file-url.key`，内容严格为 32 字节原始根材料。通过 HKDF-SHA256、用途 `cdn-go/file-url-sign/v1` 派生 HMAC 密钥。主控上传/签发和图片校验使用同一个显式签名器；缺材料启动失败，不从数据 active key 或旧全局环境项回退。

数据重加密及重启不改变此根材料，因此不撤销尚未到期的链接。已有部署接续时须保留原文件签名根材料并单独配置；若从旧全局签名器接续，保存的是原口令经 SHA-256 得到的 32 字节根材料，不能直接把口令文本写作新根文件；更换该根材料会改变签名结果，应按独立维护流程处理。本命令不轮换它。

## 门户域名和三个监听器

本地 `portal.yaml` 是有效门户域名的唯一来源（U-029），例如仓库提供的 `example.invalid` 假域名配置；运维须替换为覆盖两个域名的真实或本地证书。`server.rest.addr` 是门户 HTTPS 地址（默认 `:443`），另有：

| 配置项 | 用途 |
| --- | --- |
| `portal.admin_domain` / `portal.user_domain` | 规范化后的管理/用户域名，不含协议、路径、端口、通配符或 IP |
| `portal.http_address` | HTTP 跳转口，默认 `:80` |
| `portal.tls_cert_file` / `portal.tls_key_file` | 覆盖两个门户域名的证书及匹配私钥 |
| `portal.communication.address` | 独立节点/监控通讯口，默认 `:18443` |
| `portal.communication.ca_file` / `cert_file` / `key_file` | 主控专用 CA、其签发的通讯服务端证书及私钥 |

全部 TLS 文件均须为有界的 0600 普通文件，不接受符号链接。启动检查有效期、服务端用途、证书/私钥匹配；通讯证书须通过指定 CA 链验证。三个 TCP 端口必须互不相同，全部绑定成功后才开始处理请求；任一绑定失败释放已绑定端口并返回错误。task 不装配这些监听器。

门户使用 HTTP/1.1，避免 HTTP/2 跨域连接合并与严格 SNI 绑定冲突。门户只接受实际 TLS、原始 Host、SNI 和所配置端口一致的请求。管理域名仅服务 `/admin/`、`/api/admin/` 和实际 SSE 路径；用户域名服务用户门户和 `/api/user/`。同域名部署可以保留两组路径隔离。IP、未知域名、错误端口、跨域名路径、伪造 Forwarded/X-Forwarded-* 均不能取得入口。HTTP 对合法门户地址返回 308 到规范 HTTPS 地址，未知 Host 返回 404，没有请求 Host 任意拼接的开放跳转。

系统设置只读展示规范化后实际生效的两个域名；普通设置 API 拒绝修改它们，站点名称、Logo、时区继续可编辑。旧数据库域名保留且不参与路由。更换域名须先准备证书、修改本地配置并重启 API。不申请证书、不写 DNS、不开放公网 IP 引导窗口；本地无 DNS 时配置 hosts 或使用 SSH 隧道访问 HTTPS（U-025）。

门户 handler 清单不得出现 `/agent/`、`/monitor/`、`/debug/`。通讯口目前清单为空，所有路径/方法返回 404，包括门户 API、SPA、SSE、资产和未实现的节点接口；持有门户 JWT 也不会获得节点入口。pprof 沿用原有默认关闭、独立回环监听器及完整性检查。

仅 `development` 且不含 `production` 构建可通过显式 `portal.communication.insecure_development_http` 使用本地通讯 HTTP；门户 HTTPS 始终强制。默认构建、`production` 及 `development,production` 均忽略此开关。

按项目所有者要求，本地联调数据库可保留并接续使用，见 [数据库复用说明](e2e-database-reuse.md)。

验证证据见 [M2-08 验证记录](../validation/M2-08.md)。主控与授权中心测试使用独立临时 CA，Node 显式信任组合 CA 包，浏览器仅固定测试叶证书 SPKI；全部浏览器/API 测试上下文移除 TLS 跳过选项。真实节点/监控点和生产证书不在本轮测试中。
