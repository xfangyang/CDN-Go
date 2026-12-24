# M3-10 节点安装、修复、卸载与 Filebeat

状态（2026-10-24）：安装页完整命令及部署就绪判断已补齐，本地定向及两端 WSL 初始化/发布回退/Filebeat 三流与彻底卸载验证通过，见[联合证据](../validation/M3-10-wsl-joint.md)。两端仍为 WSL，双真实 VM 验收继续待办；M3-10 未完成、未勾选、未提交。总体规格 §10.3/10.10/15.1/15.3 和 U-049/U-050/U-053 为准。

## 入口与信任顺序

- `deploy/node/install.py` 是同源实现，`generate.py` 生成独立 `install.sh`、`uninstall.sh`、主控内嵌的相同安装脚本，以及 Agent 内嵌的相同卸载脚本（`agent/internal/uninstaller/uninstall.sh`）；`--check` 检查一致性。
- `GET /agent/install.sh` 只在节点通讯监听器显式登记，要求 TLS；不是门户静态兜底。引导脚本不携带凭据或发行私钥。
- 先通过独立可信渠道取得通讯 CA、预期 CA SHA-256 和销售方 Ed25519 公钥，核对 CA 后才下载执行脚本。安装令牌仅从 `CDN_AGENT_INSTALL_TOKEN` 环境变量读取，安装器在运行任何子进程前移除自己的环境副本；不会放入命令行、日志或安装清单。
- `GET /agent/v1/installation` 与制品接口共用令牌/HMAC 身份边界：有效未消费令牌只能读绑定发行的三组件；注册后必须使用本节点 HMAC。响应包含签名原文、签名、清单摘要和精确文件名/大小/SHA-256。

下面命令的地址/IP 是文档保留值。秘密由运维注入环境，不在示例中写值；CA/公钥文件须已预置，`CDN_CA_SHA256` 必须来自独立可信记录。

```bash
umask 077
actual_ca_sha256=$(openssl x509 -in /root/cdn-bootstrap/communication-ca.pem -outform DER | sha256sum | cut -d ' ' -f1)
test "$actual_ca_sha256" = "$CDN_CA_SHA256"
curl --fail --silent --show-error --proto '=https' --tlsv1.2 \
  --cacert /root/cdn-bootstrap/communication-ca.pem \
  --output /root/cdn-bootstrap/install.sh \
  https://master-comm.example.invalid:18443/agent/install.sh
export CDN_AGENT_INSTALL_TOKEN
sh /root/cdn-bootstrap/install.sh \
  --master https://master-comm.example.invalid:18443 \
  --ca-file /root/cdn-bootstrap/communication-ca.pem \
  --ca-sha256 "$CDN_CA_SHA256" \
  --release-public-key /root/cdn-bootstrap/release-public.pem \
  --main-ip 192.0.2.31
unset CDN_AGENT_INSTALL_TOKEN
```

安装页现已展示可复制的完整命令，并根据当前部署材料判断引导是否就绪，细节如下。这不表示真实 VM 安装验收或整个 M3-10 已经交付。

## 安装页与部署就绪

运维设置 `CDN_MASTER_COMMUNICATION_PUBLIC_URL`，例如文档保留地址 `https://master-comm.example.invalid:18443`；它必须指向独立通讯入口，不能用门户 Host、代理头或 `:18443` 推断。允许显式 NAT/转发地址，主控核对证书链/名称；本地就绪判断不代替节点侧网络可达性验收。

`Releases` 和 `Issue` 每次重新检查：有效 HTTPS 公开地址（拒绝用户信息、路径、查询串、空端口及通配地址）、实际通讯 TLS/单个 CA、配置签名材料、与目录验签根一致的发行公钥、内嵌脚本，以及目录内已验签/摘要的可安装发行。开发 HTTP 监听不能标为就绪。两个响应不缓存，新增 `installationReady` / `bootstrap` 只返回公开地址和 CA DER、公钥 PKIX DER、脚本 SHA-256；不返回主控文件路径、私钥或已有节点凭据。三组件目录不可用时仍拒绝签发；引导配置尚缺而制品有效时，沿用只签安装参数的边界，不生成完整命令。

复制的命令使用 Bash 和 `curl`/OpenSSL/`sha256sum` 等常用引导工具，以 root 执行。它先验证独立预置的 `/root/cdn-bootstrap/communication-ca.pem` 和 `release-public.pem`（均 0600），再下载到私有临时文件并核对脚本摘要。随后明确输入主 IPv4，从 TTY 静默读入一次性令牌，导出 `CDN_AGENT_INSTALL_TOKEN`，执行安装并在退出时清除环境变量/临时脚本。令牌本身不出现在可复制命令、进程参数或命令历史中。

页面区分加载、制品未配置、无发行、部署未就绪、读取失败与重试、签发成功及令牌过期。离开/关闭/重开时清除原令牌和命令，不接受上次请求的迟到响应；到期后删除原令牌，隐藏命令和复制按钮。一次性响应的 Vue Query mutation 不持久化、`gcTime=0`，签发后及关闭时 reset；安装意图历史继续只返回元数据。端口、系统、令牌消费等安装准入仍由实际安装器和注册端复核。

## U-053 发行版与能力准入

目标为 Ubuntu 22.04+、Debian 12+、RHEL/Rocky/AlmaLinux/Oracle Linux 8+、CentOS Stream 9+、维护期 Fedora 正式版和 openSUSE Leap 16+；精确策略集中在 `supported` / `capabilities` / `preflight`，不根据 `ID_LIKE` 自动认可未知衍生版。预发布、低于下限和非 x86_64 拒绝。Fedora 的维护版本下限随发行维护快照更新，本次快照日期为 2026-10-24。

实际检查 glibc 2.28、Python 3.9、可用 systemd、至少 1 GiB 内存、所需工具、Ed25519 签名/验签能力、内核 ipset 可用性及首次安装的 80/443 监听冲突。IPv6 栈不存在时检查实际 IPv4 监听，不能把“未开放 IPv6”当成 IPv4 端口空闲的证据。安装文件系统另测原子替换/fsync、Unix socket 权限和 flock；程序发布后执行 Agent/OpenResty/Filebeat 的真实版本命令。

安装清单记录系统、内核、工具版本及 `NOT_VERIFIED` 准入状态。准入不等于认证；新增家族的单元测试不证明真实实装兼容，M9 按总体规格的分组件矩阵补齐认证。节点安装不调用包管理器、不隐式替换宿主库，也不扩大授权中心既有原生依赖包范围。

## 首次安装、中断与修复

- 三组件制品先验销售方签名和 SHA-256；有界下载可续传，拒绝错误 Range、重定向、大小/摘要不符和目录逃逸归档。只发布已验证的文件，归档链接不向目标树外逃逸。
- 首次联网前由 Agent 原子保存同一安装 ID、注册请求 ID、凭据及加密待注册原令牌。安装器先 `--prepare-only`，再 `--register-only --repair`，确认注册后部署三个 systemd 服务；新节点仍需管理员初始化。
- 已有身份拒绝全新安装。`--repair` 拒绝新令牌和新部署参数，只恢复 `components.json` 中已确认的精确组合；每次重新验签，并与 HMAC 元数据核对，不选择最新或初始发行代替当前版本。
- 本地精确制品优先，缺失才通过当前绑定的 HMAC 资格下载。注册确认丢失时，若已有 Agent/运行包及原安装提取记录可验证，先重放原注册，再用 HMAC 补缺失制品；不因缺少 Filebeat 缓存而使用已消费令牌下载。
- 独立升级恢复未收敛时拒绝修复。逐节点成功/回退得到终态确认后，Agent 重新验证主控证明和实际二进制摘要，原子保存新的 Agent 修复绑定及缓存，OpenResty/Filebeat 绑定保持。
- 元数据同时返回 `upgrade_pending`。修复必须据此拒绝；已获得本节点终态回执的独立恢复器仍可保存“当前已确认组合”，从而结束上一份本地日志，不被随后排队的新升级卡死。读取证明不授予旧版或其他节点制品下载资格。

```bash
sh /root/cdn-bootstrap/install.sh --repair
```

## 更换发布公钥（R-NODE-08）

项目所有者 2026-12-24 要求补齐。发布私钥丢失或泄露时，先用新私钥在主控重新发布节点组件（版本和内容不变，只换签名），把新公钥按首次安装同样的可信方式放到节点上，然后执行：

```sh
sh /root/cdn-bootstrap/install.sh --rotate-release-key --release-public-key /root/cdn-bootstrap/release-public.pem
```

安装器用节点现有身份向主控取组件签名，逐项用新公钥验签，并要求组件名、版本、摘要、大小与节点现有记录完全一致；任何一项不符都不改动任何文件。通过后写入新公钥和组件记录并重启 Agent。有未完成升级时拒绝。

## 归属、普通卸载与彻底清理

`agent/install/ownership.json` 保存安装 owner、文件/目录的设备号与 inode、部署/保留分类、提取摘要和网络资源记录。Python 与 Agent 使用相同 sidecar flock，原子写状态的调用方记录自己产生的资源，不扫描父目录后批量认领。配置版本链接只记录链接自身，不递归删除其目标。

节点上的 `agent/bin/uninstall.sh` 随 Agent 版本走（R-NODE-07，在线升级只换 Agent）。卸载脚本编进 Agent 二进制，与它受同一份发行签名保护，不在节点上另行下载。托管安装的 Agent 启动后，在没有未完成升级时（即版本已确认或已回退完毕）用内嵌内容原子替换该文件并更新归属记录；清单里没有该路径、磁盘上的文件不是记录的那一个、是链接，或目录可被他人写入时不改动并记错误日志。替换后、写清单前中断的，下次启动按内容完全一致补记。因此主控的安装脚本比节点 Agent 新时，`--repair` 写入的卸载脚本会被换回该 Agent 版本自带的那份。从更早版本升级的节点，在升到带本功能的 Agent 版本后生效。

OpenResty 的版本校验前缀和实际启动前缀会在执行前创建并登记默认 `logs/error.log` 及五类临时目录；语法检查失败也能保持可清理的归属记录。重试不截断已有日志、不认领既有文件，符号链接或非私有日志直接拒绝，卸载阶段仍不按名称收编未知资源。

普通卸载移除本安装的服务、程序/部署文件、轮转配置和有确切 owner 的网络规则；保留身份、可信材料、配置/回退、计量 spool、Filebeat 配置/游标、缓存、日志及归属清单。卸载不会调用远端节点删除、DNS 或释放授权名额。

```bash
sh /opt/cdn-go/agent/bin/uninstall.sh
# 明确选择删除本安装保留数据；真实节点仍以所有者当轮授权为准。
sh /root/cdn-bootstrap/uninstall.sh --purge-data
```

彻底清理在删除前列出类别/路径，停止写入者并取得身份/恢复锁；未过“分钟结束 + 24 小时”的未确认计量阻止清理，无强制丢弃选项。Python 的保守预检之后，还会重新验签/验摘要并临时执行精确缓存 Agent 的只读 `--purge-check`，复用 spool 的身份、checksum 和 U-044 截止点；普通卸载移除程序后仍可使用保留的签名制品完成这项检查。

- 检测到主控文件或单元时拒绝卸载；单项服务/文件/网络失败继续尝试其他项，最后汇总非零退出并保留重试清单。
- 只删除 inode 仍匹配的记录；共享/外来文件、被替换的对象、无法证明归属的缓存内容保留并报告部分失败，不递归清空目录。
- Filebeat 的 UUID 先由 Agent 绑定到清单；停止后只认可该 UUID 的已拥有 data 根及固定格式的内部 registry 文件，其他文件不认领。`active.dat` 是检查点路径文本，检查点/事务日志分别按各自格式校验；不跟随越界指针或符号链接。格式依据 [Beats 9.5.4 memlog 定义](https://github.com/elastic/beats/blob/v9.5.4/libbeat/statestore/backend/memlog/diskstore.go)。
- 网络清理只接受本 owner 的精确 rule/comment 与带安装 UUID 前缀的 ipset；不 flush 表，不按通用 `cdn-*` 前缀删除。M3 当前尚未创建业务 ipset/防火墙规则，实际创建方后续须写入同一归属格式。

## Filebeat 与每日日志轮转

Agent 根据实际已应用的日志目录、历史目录和节点 ES Key 生成 0600 配置；只读取三类受控日志及其轮转文件，二次解码 `req_headers_json` / `resp_headers_json` 为 flattened 字段，并去掉空的可选 ID。禁用 setup/template/ILM/dashboard，完整校验 ES TLS；Key 权限沿用 U-007 的 `monitor` 与三个精确预建流的 `create_doc`，不加索引读取、管理或 `auto_configure`。

配置/Key 变化通过真实 `filebeat test config` 后发布并重启，保留 registry；重启失败会在下一轮继续尝试。没有变化仅确保服务启动。新的日志目录会加入保留列表，旧目录仍继续采集及轮转。

轮转为 daily、`rotate -1`、不压缩、不 copytruncate、不按天数/数量删除；创建 0600 新日志，调用验证过 PID/可执行文件/前缀的 Agent 发送 USR1。新建日志目录使用 0711 以便 worker 重新打开日志，日志文件和所有身份/密钥/配置仍保持受限权限；既有共享目录不被静默 chmod。

## 验证及剩余完成条件

本轮范围与结果见 [M3-10 本地验证](../validation/M3-10-local.md)，只保留 [最终通过数据](../validation/M3-10-dataset.md)。脚本保护分支、真实 PostgreSQL、真实 OpenResty 和 Filebeat/TLS ES 各有独立证据；容器进程夹具不作为 systemd 或真实 VM 安装证据。

M3-10 仍待两台受支持真实 VM 的完整安装/注册、三服务、真实配置、Filebeat、修复及获批卸载。安装页的本地引导就绪不关闭这项待办；未达到总体规格 §17.1 前不得勾选、作完成提交或宣称 M3 总体验收通过。
