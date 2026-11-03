# M4-05 独立监控点程序与安装器验证

日期：2026-11-02。范围：独立 `monitor/`、`backend/pkg/monitorproto/`、`deploy/monitor/`、本程序契约文档和新增 `scripts/check-monitor.sh`；后续明确委托的秘密库存和进程运行器见文末专项记录。未修改 Agent 语义、主控监控业务/源 proto/生成、根构建门禁或 M3-10 候选；协议生成和主控/前端集成由各自负责人验证。M4-05 整体完成状态以主任务记录为准。

## 已执行的本地定向检查

| 检查 | 实际范围及结果 | 日志 |
| --- | --- | --- |
| monitor 全模块竞态测试 | 初始 10 个真实测试全部通过；新增只读 snapshot 后，受影响 state/app/cmd 再跑 6 个测试通过，当前共 11 个模块测试。包括实际 TLS/HMAC/丢回包重启、不重复探测 pending；主控 CA 指纹/HTTPS/重定向和错误正文隔离；显式配置；实际 HTTP/HTTPS/TCP；状态/修复/权限/符号链接及 snapshot 在写锁持有时只读、缺材料不初始化 | `dist/validation/M4-05/monitor-tests-final.log`、`monitor-snapshot-tests.log` |
| wire/既有签名受影响回归 | 新 monitorproto 和未改变语义的 agentproto 包全部测试通过，含 300 秒边界、nonce 故障关闭、原始正文、跨路径/身份、精确 receipt 和版本边界 | `dist/validation/M4-05/monitorproto-tests-final.log` |
| Go 静态检查 | monitor 全模块、monitorproto/agentproto 的 `go vet` 通过；monitor 全模块和新增 monitorproto 的仓库 golangci-lint 配置均为 `0 issues` | `monitor-vet-final.log`、`monitorproto-vet.log`、`monitor-lint-final.log`、`monitorproto-lint-final.log`，均在本轮日志目录 |
| 安装器 | 7 项隔离文件系统/runner 用例通过；实际 OpenSSL Ed25519 验签；普通卸载保留材料逐字节不变、原身份 repair、新令牌/缺材料拒绝、主控保护、链接目标/外来文件保护、逐项失败汇总重试、维护锁及清单范围、验证先于执行 | `dist/validation/M4-05/monitor-install-tests-final.log` |
| Linux 交付构建 | Go 1.26.4、`CGO_ENABLED=0 GOOS=linux GOARCH=amd64` 静态构建通过，版本通过 `main.version` 显式注入 | `dist/validation/M4-05/monitor-linux-build.log` |
| Linux 原始 ICMP | 主任务用最终源码重新构建，在锁定 Alpine 3.23.2 amd64 镜像、`--network none --cap-drop ALL --cap-add NET_RAW --read-only` 中实际执行 IPv4/IPv6 回环，2/2、无跳过、退出 0；临时容器已移除 | `dist/validation/M4-05/linux-ping-final-build.log`、`linux-ping-final.log`、`linux-ping-receipt.json` |
| 生成/内容 | 两个 shell 脚本与 `generate.py` 输出逐字节一致；shell 语法、本人范围新文件换行/尾随空白检查及范围 `git diff --check` 通过 | `dist/validation/M4-05/monitor-generated-checks.log` |
| snapshot 增量 | state/app/cmd 的 `go vet` 和 golangci-lint `0 issues`，Linux 静态构建通过；其他协议、探测源及相关已过证据保持 | `monitor-snapshot-vet.log`、`monitor-snapshot-lint.log`、`monitor-snapshot-build.log`，均在本轮目录 |

完整覆盖率文件为 `monitor-cover.out` 和 `monitorproto-cover.out`；这不是整个后端 biz 的覆盖率，不能替代其 80% 门槛。macOS 普通包测试没有运行 Linux raw ICMP 集成路径，故 probe 包的原生覆盖率不表示已覆盖 ICMP 实际执行。

实际原始命令见 [命令清单](M4-05-monitor-checks.txt)。默认用户级 Go/sumdb/lint 缓存受沙箱写限制，后续使用本轮独立可写缓存；新模块先复用既有 `backend/go.sum` 的哈希再 `go mod tidy`，没有关闭 sumdb 校验或升级依赖。初次 state 测试编译变量及 ICMP `Close` 的 errcheck 问题已修，受影响范围复跑通过；lint 路径/缓存也已纠正。前次错误不冒作通过证据，最终结果以上述独立 `*-final.log` 为准。

## Linux 与联合运行交接

Linux 集成测试源为 `monitor/internal/probe/ping_linux_test.go`，入口 `TestM405LinuxPING`，仅在显式 `CDN_MONITOR_PING_LINUX=1` 的隔离 Linux 环境运行，要求真实 `CAP_NET_RAW`，实际探测 `127.0.0.1` 与 `::1`，不使用假 ping、不改 sysctl/防火墙。主任务已按最终源码执行，实际日志及收据已只读核对，两个地址均通过且无跳过；镜像为 `alpine@sha256:1882fa4569e0c591ea092d3766c4893e19b8901a8e649de7067188aba3cc0679`。

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C monitor test -c -tags=integration -o ../dist/validation/M4-05/monitor-probe-linux.test ./internal/probe
```

最终 ICMP 源 `probe.go` 哈希为 `f8f1992f7d8ec096573059b79ab11ff73cb78ff9b7477d0b1161c94035d02c74`，与主任务实际运行收据一致。后续任何该源变化都需要复核相关运行证据。独立 Linux 多点常驻程序与 fresh master TLS/PG/Redis/ES、合法本机私网 IP 的 HTTP/HTTPS/TCP/PING fixture，由主任务/前端/后端统一协调；本记录不先宣称完成这些联合运行。运行程序没有入站监听。

本地安装器检查不等同真实 systemd 或六系统虚拟机认证。此子任务没有连接真实 DNS/SSH/节点/授权服务，没有读写或迁移 M3/M4-01～04 历史通过数据，没有暂存或提交。真实 DNS 联动和 M4 总体验收仍按总体计划另行执行。未运行完整 `make check`/`make check-full`；本次新模块及相关签名原语调用方定向检查范围明确，主任务负责评估其余后端改动和里程碑门禁。

## 代码和复用材料

程序行为和使用方式见 [协议/程序契约](../specs/monitor-agent.md)、[安装说明](../../deploy/monitor/README.md)。本人范围最终源文件清单与 SHA-256 写在 `dist/validation/M4-05/monitor-files.json`；构建产物在同目录，不作为源码提交。程序单元使用临时目录，测试退出后由夹具清理；本子任务没有额外持久服务或需复用的数据卷。主任务的最终联合通过数据由统一数据集记录管理。

后续新增的主控 monitor 凭据资源沿用通用秘密库存/两钥轮换，窄增量与定向结果见 [凭据检查](M4-05-monitor-secrets.md)；真实 Linux 多点运行器与权限探测交接见 [进程检查](M4-05-monitor-process.md)。这些新增项的具体执行状态由各自记录说明，不借本表预先记为全部联合通过。
