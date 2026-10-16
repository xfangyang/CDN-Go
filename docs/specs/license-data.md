# 授权中心数据模型（M1-01）

日期：2026-10-13。依据总体规格第 6.1–6.5、14 节以及已确认 U-008 至 U-013。本文件解释模型，不另立业务规则。激活、审核、自助变更等状态机分别在 M1-03/05/06 接入。

## 数据库及公共字段

授权中心只连接 `CDN_LICENSE_DATABASE_DSN` 指定的独立 PostgreSQL 库。全部 26 张模型表使用 `lic_` 前缀，主键和身份外键为正数 `bigint`，Go 类型 `uint64`；超过 PostgreSQL 有符号范围的值拒绝。外键 `ON DELETE RESTRICT`，没有级联删除客户业务记录。

每张表包含 `id`、`created_at`、`updated_at`；时间为 `timestamptz`，默认值使用 UTC。可编辑配置有 `revision`，绑定另外使用单调代次。可空字段表示尚未发生的事实，不用零时间或假 ID。金额使用 `money.Amount` 的 Scanner/Valuer，数据库 `NUMERIC(20,6)`，不经过浮点数；模型拒绝负售价/应付/实收金额。

## 表与字段

以下省略公共字段。`?` 表示可空，FK 表示本授权库外键。

| 表 | 字段与用途 | 索引及约束 |
| --- | --- | --- |
| `lic_customers` | name、email?、notes、revision | 客户归属，不按邮箱自动认领 |
| `lic_accounts` | kind（SELLER/STORE）、username、password_hash、totp_ciphertext?、enabled、must_change_password、revision | kind+username 唯一；身份域的令牌分离在 M1-04/05 实现 |
| `lic_store_accounts` | account_id FK、customer_id FK、email、email_verified_at? | account、customer、email 各唯一，确保账号与客户一对一；身份类别/邮箱验证在业务层检查 |
| `lic_roles` | code、name、description、revision | code 唯一 |
| `lic_permissions` | code、name、revision | code 唯一 |
| `lic_apis` | method、path、operation、portal、public | method+path 唯一；门户 admin/user/open/agent/public；绑定来源只能是登记表 |
| `lic_menus` | code、name、path、component、sort_order、parent_id? FK、revision | code 唯一；父菜单同库 FK |
| `lic_account_roles` | account_id、role_id FK | 关联组合唯一 |
| `lic_role_permissions` | role_id、permission_id FK | 关联组合唯一 |
| `lic_permission_apis` | permission_id、api_id FK | 关联组合唯一；M1-04 按登记表重建 |
| `lic_permission_menus` | permission_id、menu_id FK | 关联组合唯一 |
| `lic_templates` | name、duration_days、node_limit、grace_days、offline_lease_hours、features、enabled、revision | 天数/额度/租约为正，宽限非负；默认宽限 7 天、离线 72 小时 |
| `lic_licenses` | customer_id、template_id FK、status、模板字段快照、first_activated_at?、valid_from?、expires_at?、binding_generation、revision | 客户+状态索引；三项激活时间全部为空或全部存在且到期晚于开始；禁止通用删除 |
| `lic_activation_codes` | license_id FK、order_id? FK、purpose（INITIAL/REBIND）、code_hash、generation、expires_at、consumed_at?、revoked_at?、binding_id? FK、activation_request_hash?、activation_result? | 哈希唯一；每授权只一条未消费且未撤销的码；已消费必须有绑定及恢复材料；到期索引 |
| `lic_bindings` | license_id FK、deployment_id UUID、generation、bound_ip inet、pending_ip? inet、machine_code_hash?、credential_hash、credential_ciphertext?、released_at?、last_checked_at? | 未释放的 license 和 deployment 各唯一；license+generation 唯一；仍有效的绑定必须有密文凭据 |
| `lic_check_events` | license_id?、binding_id? FK、result、source_ip inet、master_version、node_count、site_count | 创建时间、授权+时间索引；只追加，允许后续保留期清理 |
| `lic_change_logs` | license_id?、customer_id? FK、action、actor_kind、actor_id、reason、details | 授权+动作+时间、客户+时间索引；Ent 禁止修改/删除；SYSTEM 操作者可为 0 |
| `lic_settings` | key、public_value JSON、secret_ciphertext?、revision | key 唯一；公开值不能放秘密，秘密单独加密 |
| `lic_payment_wallets` | name、currency（USDT）、network（TRC20）、address、enabled、revision | 网络+地址唯一；默认停用；只保存收款地址，无余额或链上私钥 |
| `lic_store_packages` | template_id FK、name、price、currency、enabled、revision | 精确非负售价；默认不发布 |
| `lic_orders` | number、kind、status、customer_id/template_id/store_package_id/payment_wallet_id FK、license_id?、reviewer_id? FK、模板快照、currency/network/wallet_address、amount_due、amount_received?、transaction_hash?、reason、reviewed_at?、expires_at | 编号唯一；APPROVED 的网络+规范化哈希唯一；客户+时间、状态+到期索引；审核金额、审核人/时间/授权齐备；驳回必须有原因 |
| `lic_releases` | version、channel（stable/trial）、published_at、minimum_upgrade_version、manifest、signature、signing_key_id | 版本+频道唯一；只存发行签名及 key ID，不存私钥 |
| `lic_release_files` | release_id FK、name、storage_path、sha256、size | 发行+名称唯一；SHA-256 小写十六进制；尺寸非负 |
| `lic_download_tokens` | activation_code_id、release_id FK、token_hash、expires_at、revoked_at? | token 哈希唯一；到期索引；M1-07 每次核对发行范围、码有效性/未消费、授权状态与期限，不依赖清理任务失效；明文不入库 |
| `lic_idempotency_records` | service、identity_kind、identity_id、key_hash、fingerprint、result、writer_xid、expires_at | 服务/身份/键哈希唯一、到期索引；结果不可 NULL；不存原始键或一次性码 |
| `lic_outbox` | topic、deduplication_key、payload_ciphertext、status、attempts、next_attempt_at、expires_at、last_error | 去重键唯一、状态+执行时间索引；负载加密；消费和清理在 M1-05 实现 |

## 状态与不变量

- 授权管理状态 ACTIVE/SUSPENDED/REVOKED；未激活、已到期和宽限由时间推导，不另存会漂移的布尔值。绑定唯一条件仅为 `released_at IS NULL`，暂停、吊销或到期不会自动释放部署占用（R-LIC-08、U-009）。
- 码只存哈希；重领先原子撤销旧码。已消费记录保留原请求指纹和原授权结果，用于 U-008 的精确恢复；恢复结果不含明文激活码或实例凭据，原实例凭据只在绑定密文字段保存。请求指纹编码与完整身份核验在 M1-02/03 定义，不用本任务猜测协议。
- 订单为 AWAITING_TRANSFER → PENDING_REVIEW → APPROVED/REJECTED，未提交可 CANCELLED；超时仅作用于 AWAITING_TRANSFER。数据库保证终态审核资料和哈希唯一性；Ent 钩子阻止终态回退、批量更新、删除和修改下单快照（包括数值增量和 JSON 数组追加更新），并在写入时比较先前状态，避免检查后被并发改成终态。各动作的事务锁和完整前置条件在 M1-05 实现。
- 商店直接付款购买/续费授权；本库不设余额表或余额流水。订单快照不会跟随在售套餐或模板更新。未激活续费累计天数；已激活延期按已确认公式，具体动作尚不在本任务实现。
- 变更日志只追加，不随校验事件的 90 天清理一起删除。校验事件、幂等记录、订单到期和 outbox 的实际任务在 M1-05 注册。本任务不增加通用业务删除 API，不自动播种销售方账号。

## 密钥及事务接入

`api/task` 在迁移检查通过后加载 `CDN_LICENSE_KEYS_FILE`，默认 `/opt/cdn-go/conf/keys/license-data.json`。文件必须为不超过 16 KiB 的 0600 普通文件，拒绝符号链接；内容为 `active` 和 `keys` 两个 JSON 字段，后者是 key ID 到 base64 编码 32 字节密钥的映射，恰好一或两把。仓库不提供真实密钥或可直接用于生产的默认密钥。`migrate` 只执行 DDL，不需要数据密钥。

`pkg/crypto.Keyring` 只用 active 密钥写入，允许旧钥解密。格式 `enc:v1:<key_id>:<nonce+ciphertext+tag 的 base64url>`；AES-256-GCM 随机 nonce，AAD 绑定服务、用途、64 位归属和格式版本。`biz.SecretStore` 由 data 注入，实例凭据、TOTP、设置秘密和 outbox 使用不同用途。数据库密文字段拒绝明文格式；缺钥、未知钥、损坏密文或跨归属解密均失败，不能透传明文。轮换时先以两把钥部署、迁移旧密文，再移除旧钥；批量重加密操作不属于 M1-01。

后续仓储创建带必填密文的绑定/outbox 时，需要在业务事务内先从对应 PostgreSQL identity 序列分配 ID，再用该 ID 加密并插入；不得用占位明文换取 ID。序列允许事务回滚留下空号，不承诺 ID 连续。

`biz.UnitOfWork.WithinTransaction` 固定 READ COMMITTED，使用同一 Ent 事务构造授权库 `IdempotencyRepo`；业务错误、取消、panic 回滚，提交前不能响应成功。仓储可在回调内扩展业务模型接口，biz 不依赖 Ent。共享 `pkg/idempotency` 的重新授权、24 小时、v1 指纹、锁竞争和空结果规则沿用；没有将幂等变成 HTTP 响应缓存。

## 迁移和验证入口

初始迁移位于 `backend/app/license/service/migrations/0001_initial.sql`，Atlas 校验和一并内嵌；可从 M0 合法空历史升级。历史表 `lic_schema_migrations` 与主控隔离，启动只检查，不自动建表。错误 SQL 的整批回滚、重复迁移、误用主控库以及无密钥启动拒绝均由真实 PostgreSQL/二进制测试覆盖。

```sh
make -C backend/app/license/service ent
scripts/generate-migration.sh --service license initial
make migrate-check
go -C backend test ./pkg/money ./pkg/crypto ./pkg/migrategen ./app/license/service/migrations
go -C backend test -tags=integration -count=1 ./app/license/service/internal/data
go -C backend test -tags=integration -count=1 ./app/license/service/cmd/server
go -C backend test -tags=integration -count=1 ./app/license/service/cmd/migrategen
bash scripts/check-generated.sh
make check
```

首次生成命令只用于创建尚未存在的初始迁移；后续用 `make migrate-diff SERVICE=license NAME=<变更名>` 追加。默认 `SERVICE=admin` 保持原入口兼容；`make migrate-check` 同时重放两库。生成器共享开发逻辑，各服务薄入口提供各自完整 Ent 表集。没有变更已提交的主控 SQL，也不把开发生成器放入发行二进制。
