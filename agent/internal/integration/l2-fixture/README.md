# M4-06 受控两层 HTTP 夹具

本程序只供 `scripts/tests/m406_l2_edge_runtime.py` 调用，不安装到节点发行组件，不注册生产 HTTP 接口，也不连接主控、PG、Redis、ES、DNS 服务商或真实节点。网站策略由夹具显式构造后通过正常 `configbundle.Encode`、签名、Agent apply/render、真实 OpenResty `-t`/reload 和本机自检执行；不能替代 M6 的真实网站源。

一组数据包含两个 L1、两个 L2 和源站，各自使用独立容器 IP；网站入口同为 80/443，另验证 8081/8444。L2 的 18080 只承载可开关的 TCP 探测，源站在 8080/8443 观测实际协议、Host、SNI、方法、对端和请求头。CA、证书、私钥、签名密钥及稳定节点身份只在该组目录动态生成，文件权限受限，不在控制响应或日志中输出秘密材料。

从仓库根目录执行；下列命令不包含本机命令包装器。先准备独立 `BUILD`、尚不存在的 `WORK`、唯一 `GROUP` 和已经核验的锁定运行包 `ARCHIVE`、`ARCHIVE_SHA256`：

```sh
python3 scripts/tests/m406_l2_edge_runtime.py build --out "$BUILD"
python3 scripts/tests/m406_l2_edge_runtime.py create --work "$WORK" --group "$GROUP" \
  --runtime "$ARCHIVE" --runtime-sha "$ARCHIVE_SHA256" \
  --native "$BUILD/l2-fixture-native" --linux "$BUILD/l2-fixture-linux"
python3 scripts/tests/m406_l2_edge_runtime.py verify --work "$WORK"
python3 scripts/tests/m406_l2_edge_runtime.py stop --work "$WORK"
python3 scripts/tests/m406_l2_edge_runtime.py reuse --work "$WORK"
```

`create` 只接受新的 edge 子组，拒绝覆盖已有目录；它给网络/容器写入 `task=M4-06`、唯一 run ID 和角色归属，不操作其它组。控制端口只发布到主机 127.0.0.1，业务入口不发布到主机。`manifest.json` 记录原容器 ID、固定内网地址、当前控制端口、镜像、运行包和夹具摘要。运行包提供锁定 native ELF；实际 CDN Lua 与模板来自 Agent 为每个签名版本生成的私有文件。

`verify` 逐阶段记录证据和成功检查点。再次调用会保留成功阶段，只推进尚未通过的阶段；不能通过重建组或清空数据来获得通过。失败日志、稳定身份和当前/回退版本保留；Agent 本机沿用最新五版 GC，额外推进签名版本前须另外归档将出窗口的历史，不能把主控二十版窗口当成本机规则。每次恢复后先读取真实共享健康状态，未有健康结果时直源，三成功才入池。修改产品代码时须按受影响范围复验，不能用旧检查点声称新代码通过。

覆盖包括两 L1/worker 加权轮询及原 URL 哈希、条件池优先且不跨健康池回退、L1/L2 原生缓存、两模式、所有内部头覆盖与真实 peer/ID 拒绝、原访客 IPv4/IPv6 与 HEAD/变量缓存输入、不同入口/源站 TLS 参数和 CA 校验、全部 HTTPS 入口的缺失/未知 SNI 拒绝、三失败/三恢复与全不可用直源、Stream/递归拒绝、native 语法失败回退及 schema 1/2 切换。

`reuse` 必须有该组的 SUCCESS。它只启动原容器并恢复原状态，不调用 `/apply`、不重放业务场景；对照稳定身份、凭据/本地密钥、原签名包/元数据、动态可信材料、源站观测和夹具摘要，确认版本与 attempt 不变后再次停止全部五容器。`collect` 可单独只读收集本组日志。组资源不会自动删除；最终清理由根任务依据归属清单处理。

macOS Docker Desktop 的绑定目录不能对 Unix socket 执行 chmod。本夹具仅在派生 nginx.conf 中把两个计量监听路径改为容器原生 `/run/cdn-go-m406/<role>/`，建立并检查 root 拥有的 0700 目录；PID、EdgeRoot、生产模板、身份及签名配置语义不变。`GET /ipc` 调用真实 Go `LocalSource.Minutes` 分别通过 mh.sock 的 HTTP 和 ms.sock 的 Stream RPC，检查实际 socket、权限和可用性。旧组可用 `fix-sockets --work "$WORK"` 每节点只推进一个环境派生版本，保留原业务检查点；随后只做 IPC/默认自检和只读停启，并要求修复边界后的 error.log 零新增。

该组第一次 socket 修复后的只读停启仍被严格日志检查拒绝：同时启动全部容器使 L1 抢在 L2 专用探测监听就绪前连接，产生三条 connection refused。没有关闭 cosocket 日志或截断历史，而是修正 runner 的依赖顺序为源站、L2a 就绪、L2b 就绪、L1a、L1b。失败日志与原边界保留；每次复验另存开始前/停止后 error.log 的字节数和 SHA256，只有该次零新增才写 REUSE_SUCCESS。最终按此顺序的只读停启、八个真实 IPC、四节点版本/attempt/身份和七十五项保护文件均通过，四份 error.log 的大小与摘要完全不变。

本次 `m406-edge-final-20261103a` 的环境版推进前未先物理归档，是一次工程疏漏。正常最新五版 GC 删除了 l1a/11、l1b/10、l2a/8、l2b/6 的旧目录。经根任务确认，仅这四版的 bundle.gz、metadata.json 共八文件按原输入、挑战材料、证书和签名密钥确定性重建，逐字节匹配事前 SHA256，单独保存于 `evidence/history-reconstructed-after-gc/<role>/<version>/`。这些是哈希验证的重建归档，不能宣称原物理保留，未恢复进 Agent active store，也没有重放业务。独立 manifest、GC 前收据和旧错误日志均保留；当前/回退及全部仍在窗口内的版本另行验签与规范解码，稳定身份绑定和所有未 GC 的受保护文件完整核对。

`recover-history`、`verify-active-history` 是上述单组审计命令。恢复工具只接受明确的本组和八个原 SHA，全部候选与其余受保护文件先通过才写归档；任何不一致立即失败，不猜元数据、不写 active store，不构成产品数据迁移或通用恢复入口。
