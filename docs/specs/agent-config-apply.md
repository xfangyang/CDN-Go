# Agent 配置应用与恢复（M3-04）

依据总体规格 §9.16.1 / §10.1 / §10.5 / §10.6、R-AGENT-04、R-SITE-05，以及 U-041 / U-042。配置包仍使用 [M3-03 的 v1 契约](config-publication.md)，节点通讯仍使用 [已有 TLS/HMAC 协议](agent-protocol.md)。

## 最低配置和业务边界

主控与 Agent 共用 `backend/pkg/nginxsetting` 的严格解析，admin biz 入口位于 `biz/nginxsetting/schema.go`。最低字段、数值、空值及继承规则以总体规格 §9.16.1 为准：worker auto、4096 连接、65536 nofile、30 秒退出、日志 `/var/log/cdn-go`、16 MiB `cdn_policy`。`nginx: {}` 保持合法并展开缺省；未知字段、null/0/false/空串、非整数、路径/指令注入均拒绝。没有配置管理 API/页面、持久三级覆盖编辑或未确认资源限额；完整表仍留 M3-09。

生产空节点监听 `0.0.0.0:80` 和 `0.0.0.0:443`。HTTP 未知 Host/访问 IP 为 404、“域名未配置”HTML 及 UTF-8 内容类型；HTTPS 未知/缺失 SNI 直接拒绝握手。没有默认自签证书、演示网站、Stream 或源站。路由必须使用实际 Host，拒绝 SNI/默认 server 或请求行 authority 替代缺失/不一致的 Host；DNS 名大小写及 Host 端口规范化后比较。真实网站/证书输入仍关闭，M6 负责完整业务接入；集成夹具的已知 SNI / 另一 Host 只验证路由隔离，不作为生产建站能力。

最低 Lua 模块在主进程初始化时读取 0600 策略/页面，并预加载路由模块；worker 继承不可变策略快照，不需要用低权限 worker 读取 Agent 私有目录。共享字典保存有界的当前策略，写入不足时明确失败；旧 worker 不随新字典值改变路由。worker 使用系统 `nobody` 的真实主组，避免发行版组名差异，不以 root 处理请求；账号缺失明确失败。完整 Lua、防护、计量和结构化访问日志仍在后续任务，最低模板当前关闭 access log。

## 磁盘和目录切换

`root` 沿用 Agent 状态根目录；新增可选 `edge_root` 指定稳定应用入口，省略时为 `root` 的同级 `edge`。生产默认布局为 `/opt/cdn-go/agent` 与 `/opt/cdn-go/edge`。OpenResty 运行库依据可信安装二进制的真实路径定位，支持包内 `bin/openresty` 相对链接。

| 路径 | 内容及权限 |
| --- | --- |
| `agent/state/config-apply` | 用本地 keyring 和独立 `agent:config-apply` AAD 加密的应用 journal，0600 |
| `agent/state/identity.json` | 既有稳定身份及已确认版本，0600 |
| `agent/bundles/<version>/bundle.gz`、`metadata.json` | 经过签名、SHA、大小、节点/版本/schema 校验的原包及元数据，0600 |
| `agent/bundles/<version>/runtime/` | 不改变物理路径的已渲染版本目录，目录 0700、文件 0600；含 conf、Lua、策略、页面及证书位置 |
| `agent/bundles/<version>/plan.json`、`timing.json` | 实际监听探测计划及无秘密的阶段时间，0600 |
| `edge/conf/nginx.conf` | Agent 自己的固定 include 入口，0600；已有不同内容时拒绝接管 |
| `edge/current` | 同文件系统内 rename 的活动 symlink，指向已通过测试的物理版本目录 |
| `edge/run/nginx.pid` | 稳定 PID；目录 0700、启动后 PID 文件 0600 |

模板、最小 Lua 和默认页从 `edge/` 固定白名单生成进 Agent，不从网络拉模板。更新后执行 `go -C backend run ./tools/edgeassets`；`scripts/check-generated.sh` 已把源文件和 Agent 生成物加入一致性检查。

每个新版本先在未激活的最终物理目录渲染，执行 `openresty -t -p <该目录>/ -c conf/nginx.conf`。配置内的模块、策略、证书路径均指向该保留目录；测试后不改名，也不删除 staging 目标。正式 master 始终使用稳定 `edge` prefix 和 `conf/nginx.conf` 入口，原子切换 `edge/current` 后 HUP，因此后续重载不会重新读取最初启动时的旧版本入口。语法测试和正式加载读同一份配置。

日志目录逐层拒绝符号链接和可被其他用户写入的目录，日志文件不得是链接/非普通文件或宽权限文件。nofile 硬限制不满足时明确失败，不静默降级。恢复时重新测试已有配置并准备日志目录，支持运行目录保留、日志目录缺失的冷启动。`-t` 留下的空 PID 文件不代表已有 master；非空非法 PID 仍拒绝。

HUP/停止前读取 `/proc`，核验 master 的实际二进制和 prefix，拒绝向无关进程发信号。Rosetta/binfmt 只暴露翻译器和原始 argv 时，要求受信 ELF 的可执行映射、精确参数以及不属于同二进制的父进程，排除 worker；没有按进程名放行或测试专用跳过。HUP 后等待新 worker 代际出现，再做连续至少 160 毫秒的版本响应检查，避免异步回退与下一次 HUP 合并、旧 worker 的短暂响应造成误判。首次夹具应用可启动该自带 master，后续 systemd 安装由 M3-10 衔接。

## 应用状态和回报

| 阶段 | 持久状态及效果 |
| --- | --- |
| DOWNLOADING | 先落盘本次版本与最后正常版本，再认证下载、验签、解压、严格校验；秘密只在 0600 文件和进程内存 |
| STAGED | 完成全部文件及实际 `-t`，当前版本仍为旧版本 |
| SWITCHED | 原子目录指针已切换，HUP 后逐监听探测；尚不推进已应用版本 |
| ROLLING_BACK | 恢复最后正常指针并 HUP/自检；无法确认恢复时保持未完成流程，后续先恢复再处理新版本 |
| 完成 APPLIED | 探测通过后原子持久化 current/previous 与待回报，再同步身份版本及心跳读数，最后认证 POST |
| 完成 FAILED | 语法失败等未切换路径保留旧版本；切换后失败必须确认恢复。回报稳定错误码、去敏摘要及已确认的回退版本 |

HTTP 自检核对 404、页面、当前版本及 SHA，拒绝旧 worker 的成功响应；TLS 自检要求真实 fatal `unrecognized_name` alert，连接拒绝、reset、超时不算成功。Stream 适配器发送 TCP/UDP 应用数据并核对回复，空 Stream 不开放端口，也不额外开放公开健康端口。重载后最多等待 3 秒让新 worker 就绪；回退使用独立有限上下文，即使本次请求取消也尽力完成恢复。

journal 在身份文件和网络回报之前持久化。进程中断后，任何未完成流程恢复旧版本并保存 `CONFIG_INTERRUPTED` 的精确失败回报；已经确认 APPLIED 的流程继续使用新版本并补齐身份/待回报。恢复不依赖主控可用。主控无法接收回报时保留完全相同的终态结果，以新 nonce 重试，避免重复应用或改写同一版本的终态。配置处理串行，心跳从并发安全的已确认版本读数取值。

命令失败的摘要仅包含安全分类、输出长度和 SHA；保留原错误链，不把配置内容、凭据或 PEM 输出到日志。成功路径持久记录下载、渲染、测试、切换、HUP、自检和结果 POST 的时间，配合主控 DB 写入时间验证包含实际两秒合并的发布链路。

## 保留与验证范围

按 U-041 保留最近 5 个版本目录，额外保护 current、previous 及未完成流程引用；允许临时超过 5，引用解除后收敛。仅清理状态根下名称规范、目录安全的本 Agent 版本，发现异常入口即报错，不跟随链接删除外部内容。

本项定向验证包含共享 schema/签名消费者、Agent 状态/通讯及既有直接调用链、真实锁定 OpenResty、真实 PG/Redis 与生产 TLS/HMAC 处理器。受控的语法/端口故障只存在 `_test.go` 夹具，不开放生产参数绕过校验。没有数据库 schema/proto 或页面变更，不增加迁移，不重复无关浏览器/ES/六系统矩阵；M3 总体验收仍按总体规格执行。
