# 节点资料与安装意图（M3-01）

依据总体规格 §8.2/9.2/10.3/14.2/14.5、R-NODE-01/04/06、R-LIC-05/06，及已确认 U-030/033/037/038/039。

## 接口与边界

管理端 `/cdn/areas` 和 `/cdn/nodes` 使用真实管理 BFF；数值业务 ID、revision 和 64 位数量在 JSON/TypeScript 中均为十进制字符串，沿用的用户 ID 协议不变。

| 接口 | 用途 | 权限 |
| --- | --- | --- |
| `GET /api/admin/v1/areas`、`GET /api/admin/v1/areas/{id}` | 区域查询 | `cdn:area:view` |
| `POST /api/admin/v1/areas`、`PUT /api/admin/v1/areas/{id}`、`DELETE /api/admin/v1/areas/{id}` | 区域维护 | `cdn:area:manage` |
| `GET /api/admin/v1/nodes`、`GET /api/admin/v1/nodes/{id}` | 节点及其附加 IP、非敏感 Agent 摘要 | `cdn:node:view` |
| `PUT /api/admin/v1/nodes/{id}` | 只编辑规格允许的资料，必须携带 revision/FieldMask | `cdn:node:manage` |
| `POST /api/admin/v1/nodes/{node_id}/ips` | 一行一个 IPv4，批量规范化去重；携带节点 revision | `cdn:node:manage` |
| `PUT/DELETE /api/admin/v1/nodes/{node_id}/ips/{id}` | IP 元数据修改/删除；携带该 IP 的 revision | `cdn:node:manage` |
| `GET /api/admin/v1/node-releases` | 已验签本地节点制品目录 | `cdn:node:view` |
| `GET /api/admin/v1/install-tokens`、`GET /api/admin/v1/install-tokens/{id}` | 安装意图元数据，不返回哈希或原令牌 | `cdn:node:view` |
| `POST /api/admin/v1/install-tokens` | 选择区域和发行版本签发安装意图 | `cdn:node:install` |

super_admin/operator 可以维护，viewer 只能查询，finance/customer 不获得区域/节点接口或菜单。固定角色显式矩阵、接口登记及前端按钮权限同时生效；后端只读守卫覆盖 HTTP、service/usecase 和事务内数据写入。新权限沿用接口/权限同步与固定角色校准，不覆盖自定义角色授权。

区域默认启用、L2 探测端口 80；端口为 1–65535。更新必须显式列出允许字段并匹配 revision，未列字段保留。当前未删除节点和未到期未消费安装意图是真实引用，引用存在时返回 409；历史软删除节点/过期意图保留区域 ID 快照。线路/套餐的真实检查由后续里程碑接入 `NodeReferenceChecks`，不添加空成功 DNS 适配器。

节点主 IP、状态、Agent 身份、版本及心跳不属于通用 Update。安装意图不创建节点、不预占名额；注册与容量原子复核在 M3-02，初始化/启停/删除/替换状态机在 M3-07。尚未开放的动作不注册成功处理器，页面说明阶段状态。节点和 Agent 保持单机单身份，Agent 的 node_id/installation_id/registration_request_id 均唯一。

附加 IP 仅接受 IPv4，同节点唯一且不能等于主 IP；与节点共用 Agent，不增加节点数量。IP 地址本身不通过元数据 Update 改写，需要按新增/解除引用后删除处理。当前已有表由数据库事务及库存锁校验；未来线路/DNS 检查先于监控目标软删除，任何失败回滚本次 IP 变更。监控历史保留由 M4 的真实适配器完成，本项只测试接入契约。

节点缓存/日志路径和可选数量未配置时保留 NULL，不自行补充配置渲染默认值；带宽 0 沿用“不限”。路径必须为规范绝对路径，拒绝控制字符，数量拒绝负数、溢出。M3-04/09 仍保留已确认的配置字段表停点。

## U-039 可信本地制品目录

| 环境变量 | 用途 |
| --- | --- |
| `CDN_MASTER_NODE_CATALOG_FILE` | 可信本地目录配置的 JSON 文件路径；各版本目录位于此文件的同级 |
| `CDN_MASTER_RELEASE_PUBLIC_KEY_FILE` | 运维预置的 Ed25519 PKIX `PUBLIC KEY` PEM，独立于授权验签公钥；不从请求/清单取信任根 |
| `CDN_MASTER_INSTALL_TOKEN_TTL` | 正 Go duration，默认 `24h`；到期瞬间即失效 |

前两项均未配置时其余管理功能可启动，发行目录返回 `configured=false`，签发被拒绝；只配置其中一项或配置/公钥非法时启动失败。密钥、目录配置、版本目录和制品不允许组/其他用户写入；清单和文件必须为普通文件，拒绝制品/版本目录符号链接。发行公钥是公开验证材料，销售方私钥绝不放入目录。

配置形状如下。以下文件名表示三个组件映射，不是可安装制品或生产发行；真实名称由可信部署配置指定，不能从门户请求指定。

```json
{
  "releases": [
    {
      "version": "0.0.0-test-only",
      "components": {
        "agent": "test-only-agent.txt",
        "openresty": "test-only-openresty.txt",
        "filebeat": "test-only-filebeat.txt"
      }
    }
  ]
}
```

目录形状为 `<配置所在目录>/<version>/manifest.json` 及清单中的平铺文件。`manifest.json` 是 `licenseproto.SignedRelease` 的 v1 包装，使用销售方发行私钥签名，签名目的及规范化规则沿用 [M1-07](license-download.md)。本地配置版本必须与节点清单中版本一致；它表示制品来源的所属主控发行版本，目录可保存多个发行。M3-10/M9 负责真实主控包同时携带对应节点清单与文件。

每次列举/签发均重新验签并流式核对三组件文件大小/SHA-256；缺少映射、重用组件文件名、缺失/篡改文件或不匹配版本均关闭签发。三个组件的实际文件名、大小、摘要由服务端生成白名单，额外清单文件不自动授予。绑定摘要是**已验签节点 manifest 的规范化 JSON 的 SHA-256**，不包含外层签名字符串；同一版本在进程内和已有签发记录中均不可改成另一个清单摘要。该目录不挂到静态路由；本项没有开放制品读取接口，M3-02 接入同一目录的受控读取。

令牌随机 32 字节，主控只保存 SHA-256 和元数据。签发响应标注日志脱敏及 `Cache-Control: no-store`，不进入查询缓存或浏览器持久存储；关闭抽屉清除临时显示及 mutation 状态，迟到响应不得重新显示。查询只返回范围/时间/消费节点等元数据。签发不消费，下载不消费；注册事务才消费，同身份重试契约由 M3-02 交付。

原令牌仅本次展示，页面当前仅展示安装参数及 `INSTALLATION_NOT_READY`，不能复制或执行完整安装命令。U-038 的可信 CA/发行公钥预置、先验 CA 再 HTTPS、限定制品读取及授权中心既有下载资格保持。

## 迁移、秘密和后续接入

追加生成迁移 `0009_m3_01_nodes.sql`，0001–0008 不改。新增五张业务表，ID 使用 bigint，时间为 UTC timestamptz；当前引用事务校验沿用既有 CDN 模型约定，历史 ID 快照不附加强制删除外键。所有库存写先锁可信授权状态（如已装配），再用统一 PostgreSQL 库存事务锁；M3-02 注册及 M4/M5 引用变更必须复用同一锁顺序。

`cdn_node_agent.credential_ciphertext` 绑定 `master:node-agent:<node_id>` AAD，纳入启动校验与持久轮换。保留 M2-08 已落库的 Redis 作用域编号 7，新节点作用域在其后，旧游标不会误用于节点表；不保存原始明文凭据。

自动化测试仅在隔离夹具中插入已有节点；没有新增生产建节点捷径。真实注册/下载/安装/生命周期分别留到计划对应任务，M3-01 不操作 M0-11B 云机器。保留审查数据库的记录随 [验证报告](../validation/M3-01.md) 提供；既有 M2-08 数据库/命名卷继续保留，不能用复用助手隐式迁移或重建。
