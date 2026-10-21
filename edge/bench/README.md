# M0-11 压测脚手架、机器准备与实测记录

状态：**M0-11A 脚手架完成；M0-11B 两项真实基线及恢复核验通过，完整 make check 退出 0；已完成，独立提交后停止等待审查**。
本轮本地构建、配置检查和离线包的结果及复用方法见[本地准备记录](../../docs/bench/M0-11B-local.md)。
当时未创建或连接云服务器、未启动压测，未报告性能数字；M0-11 当时未勾选。真实三机执行见下节及实测报告。
M0-11B 须在所有者提供三台机器并明确批准后执行，且必须在 M3 开始前完成。2026-10-21 已收到该项批准。

依据：[总体规格第 17.3 节](../../docs/00_master-plan.md)、[已确认计划第 6.4、6.7 节](../../docs/plans/M0.md)、
[决策 0007](../../docs/decisions/0007-benchmark-method.md)。每次真实结果使用
[`docs/bench/TEMPLATE.md`](../../docs/bench/TEMPLATE.md)，按实际日期保存。

## M0-11B 三机执行（2026-10-21）

所有者已明确批准真实三机执行，并确认 CSV 原始第 1/2/3 行分别为 load/edge/origin，三台均为
`root:22`、专供本轮且可独占；CC 两基线统一为 16 worker，逐个绑定 CPU 0–15。
批准记录、实测配置与结果见[前置记录](../../docs/bench/M0-11B-preflight.md)和
[性能报告](../../docs/bench/2026-10-21.md)。以下“本机/当前不执行”保留脚手架和本地制品阶段的历史限制；
默认预览及未来真实运行仍须按当次批准范围执行，不因已有报告自动对其他机器发请求。M3 不实施。

新增 `sample-host.py` 默认只预览；获准后通过 `--execute --interface <网卡> --output <全新绝对目录>`
每秒只读采集 `/proc`，记录各核 CPU/steal、内存、接口字节/包/错误/丢包、TCP 及实际 worker 亲和性。
`--seconds` 限制为 1–600 秒，默认 120 秒；在该采集目录创建 `STOP` 文件可提前结束并保存最后一次采样。
输出保留为 0700，采样本身不发送网络请求或改变系统参数。

正式 CC 命令不增加选项，继续保持第 17.3 节原样。为了补齐 P50/P95/P99，另开两项明确标记为辅助统计的
基线轮次：`run-baseline.sh` 额外传 `--aux-latency`，仅给 wrk 增加 `-s latency.lua`。该自编脚本只有
结束后的 `done` 回调，输出微秒分位数，不定义 request/response/init，也不改变请求载荷。
正式验收的 RPS 继续取原命令结果，辅助轮的吞吐和分位数分别记录，不能混用或替代失败轮。
API 和单位依据 [wrk 4.1.0 SCRIPTING](https://github.com/wg/wrk/blob/4.1.0/SCRIPTING)。

准备脚本会创建独立前缀的 `logs/`，避免 NGINX 读取配置前尝试打开默认错误日志时出现目录不存在告警。
先前离线包保留原摘要；复用该包时在启动前显式创建本轮 `prepared/logs/`，或使用本提交的准备脚本。

## 本机允许的检查

```sh
sh -n edge/bench/prepare.sh edge/bench/collect-host.sh edge/bench/run-baseline.sh edge/bench/run-waf.sh edge/bench/check-syntax.sh
sh -n edge/bench/build-no-lua.sh edge/bench/build-no-lua-container.sh edge/bench/build-wrk.sh edge/bench/build-wrk-container.sh
edge/bench/check-syntax.sh
make check
git diff --check
```

语法检查只解析 shell/Lua 和静态核对配置模板；Lua 使用固定的 LuaJIT `loadfile`，不执行脚本。
不会启动 NGINX、编译无 Lua 对照包、运行 wrk 或发送请求。`make check` 仍执行原有工程门禁，
新增的 bench 项只做上述检查。`make check-full` 的六系统 FFI/JA3 是功能验证，也不能当作性能结果。

## M0-11B 已批准的本地准备

2026-10-21 项目所有者批准在开发机复用已核验的 M0-09 正常包和固定 builder，构建无 Lua 对照程序及
wrk 4.1.0、准备配置和离线包，完成 `make check` 后单独提交并停止。这项批准覆盖 M0-11A 时的本地
构建限制；未批准连接机器、修改三机环境、启动服务、发送测试请求或实施 M3。

| 入口 | 本轮作用 | 默认行为 |
| --- | --- | --- |
| `build-no-lua.sh` / `build-wrk.sh` | 在同一个已核验的不可变 M0-09 builder 中构建两个候选程序 | 预览，构建须加 `--execute` |
| `package-local.py` | 核验正常包缓存、builder、两个候选目录的完整摘要、依赖锁和 RPM 一致性，生成离线包 | 预览，打包须加 `--execute`；`--verify` 只读 |
| `check-local.sh` | 在锁定 Ubuntu 24.04 amd64 容器中做版本、链接及三种配置的 `nginx -t` | 预览；`--execute` 后使用 `--network none`、无端口映射，不启动 NGINX |

离线包位于 `dist/bench/M0-11B-linux-amd64.tar.gz`，旁边保留压缩包摘要及已展开的 `dist/bench/M0-11B/`。
包内含正常运行包、`no-lua/nginx-no-lua`、`wrk/wrk`、许可、构建记录、三机模板、挑战脚本、
`manifest.json` 和完整 `SHA256SUMS`。大包、原始构建/检查日志留在本地忽略目录，不提交 Git。

```sh
python3 edge/bench/package-local.py --verify /absolute/M0-11B
```

复用时先校验压缩包和展开目录，再根据 `manifest.json` 中的实际摘要填写现有 `prepare.sh` 参数；
获准后的三台机器直接使用预构建包，不需要现场重新编译。实际 IP、端口、CC worker/CPU 和采集接口
仍待提供，`conf/*.conf.in` 保留参数化模板；本地配置夹具的 `127.0.0.1`、18080、1 worker/CPU 0
仅用于 `nginx -t`，不作为部署缺省或 CC 已确认参数。完整复现命令及剩余输入见本地准备记录和
[三机信息模板](../../docs/bench/M0-11B-preflight.md)。

## 脚本与产物

| 入口或文件 | 用途 | M0-11A 是否运行 |
| --- | --- | --- |
| `prepare.sh` | 将来在当前主机按 load / edge / origin 角色准备独立目录和配置；默认预览 | 不运行 |
| `collect-host.sh` | 将来记录当前主机硬件、系统、网卡、连接及队列计数；默认预览 | 不运行 |
| `run-baseline.sh` | 将来运行无 Lua / 最简 JS 两个独立基线；默认预览 | 不运行 |
| `run-waf.sh` | 保留 M7 四个 WAF 场景的方法；完整 10 模块未实现时拒绝真实运行 | 不运行 |
| `normal.lua`、`sqli.lua`、`xss.lua` | wrk 请求生成，跨线程与场景的请求编号不重复 | 仅解析 |
| `js-challenge.lua` | 每请求返回挑战页面的自编最简原型 | 仅解析 |
| `conf/*.conf.in` | 源站、无 Lua、JS、WAF 的独立配置模板 | 仅静态检查 |
| `versions.lock` | wrk 与无 Lua 构建输入的固定来源、版本和摘要 | 仅静态核对 |
| `build-no-lua.sh`、`build-no-lua-container.sh` | 获批后用已核对的本地 M0-09 builder 镜像构建无 Lua 对照包 | 仅语法检查 |
| `build-wrk.sh`、`build-wrk-container.sh` | 获批后用同一固定 builder 编译 wrk，不依赖宿主浮动编译器 | 仅语法检查 |

脚本只操作运行它的当前主机，不含云资源申请、自动 SSH 或远端扫描。填写 IP 不会自动发请求。
真实运行必须同时具备项目所有者针对本轮的批准和显式执行参数；参数开关不能代替批准。
不自动改写系统 sysctl、防火墙或现有服务配置。凭据不放命令行、配置样例、报告或仓库。

大二进制、镜像、原始大日志与机器完整信息保存在获批的产物目录，不提交 Git。提交去敏报告、
原始命令、版本/脚本/配置散列和原始日志 SHA256；失败轮次同样保留，不挑选最好的一轮替代全记录。

## 批准后的本机 CLI

以下是三机入口的参数说明，当前不执行三机准备、采集或压测入口。每条 shell 入口的默认行为是
输出计划；`--execute` 只在项目所有者批准后添加。地址和目录全部使用本轮获批值，不能照抄公开
参照环境的 IP。脚本使用本机参数，不会替操作者登录另一台机器。

| 入口 | 必填参数 | 行为 |
| --- | --- | --- |
| `prepare.sh --role load` | `--output` 全新绝对目录；`--wrk` 绝对路径；`--wrk-sha256` 实际二进制 SHA256 | 核验已有压测程序，保存准备信息 |
| `prepare.sh --role edge` | `--output` 全新绝对目录；`--runtime-archive`、`--runtime-sha256`；`--no-lua-bin`、`--no-lua-sha256`；`--listen-ip`、`--listen-port`；`--cc-workers`、`--cc-cpus` | 校验解包正常包，校验无 Lua 对照程序，生成基线配置 |
| `prepare.sh --role origin` | `--output` 全新绝对目录；`--runtime-archive`、`--runtime-sha256`；`--listen-ip`、`--listen-port`；`--counter-client-ip` | 生成固定小响应源站配置，计数端点仅允许指定客户端 |
| `collect-host.sh` | `--output` 全新绝对目录；`--interface` 网卡名；`--role load\|edge\|origin` | 只在当前主机采集，前后分别使用新目录 |
| `run-baseline.sh` | `--scenario no-lua\|js`；`--target http://IPv4:PORT/`；`--wrk`、`--wrk-sha256`；`--output` 全新绝对目录；`--cc-workers`、`--cc-cpus` | 在压测机调用已核验 wrk，分别保存预热及正式输出 |
| `run-waf.sh` | `--scenario normal-off\|normal-on\|sqli\|xss`；`--target http://IPv4:PORT/waf-perf`；`--wrk`、`--wrk-sha256`；`--output` 全新绝对目录 | 当前仅计划，`--execute` 一律拒绝，等待 M7 |

edge 可成对提供 `--origin-ip`、`--origin-port`，只生成不可激活的 `waf.conf.pending`。
`--cc-workers` 是批准的 1–16 整数，`--cc-cpus` 是对应数量的逗号分隔 CPU 编号（0–15、不重复，
不写空格或范围）；prepare 与两个 baseline 运行时声明必须一致。源站的 `--counter-client-ip`
指定唯一可读取 `/__bench_count` 的客户端 IPv4，并与本轮批准的计数采集机一致。

`prepare.sh` 不启动 NGINX；执行模式会运行 `nginx -V` 和 `-t`，在 `preparation.json` 写入启动/停止
命令、配置及脚本散列。操作者随后在对应机器上按记录执行。`--wrk-sha256` 是获批环境实际
构建出的 wrk 二进制摘要，与锁文件中的源码归档摘要不同。结果目录必须独立，不覆盖旧轮次。
路径使用不带空格或 `..` 的绝对路径。配置目录为 0755、配置和 Lua 文件为 0644，均不含凭据，
以便 NGINX 降权后的 worker 读取；既有父目录也须允许 worker 遍历，或以同一非 root 用户启动。
压测模板针对规定的 Ubuntu 24.04，显式使用 `user nobody nogroup;`，避免默认 `nobody` 组不存在而使
`nginx -t` 失败；获准后三机准备时核验该系统账号/组及目录权限。
主机采集与压测报告目录仍为 0700。

固定 wrk 4.1.0 在不提供 URL 的 `--version` 探测中先打印版本再退出 1，这是已核对的上游行为。
脚本只对这个严格版本探测接受该退出码；不要为得到退出 0 添加目标 URL，否则会产生压测流量。
正式运行失败仍原样报错，脚本不会自动宣布性能达标。

`versions.lock` 固定 wrk **4.1.0**，提交 `7594a95186ebdfa7cb35477a8a811f84e2a31b62`，
源码 SHA256 `6fa1020494de8c337913fd139d7aa1acb9a020de6f7eb9190753aa4b1e74271e`。
源码内置 LuaJIT **2.1.0-beta3**、OpenSSL **1.1.0g**，各自归档摘要已锁定；这些是压测工具依赖，
不能记成节点的 LuaJIT/OpenSSL 版本。M0-11A 只下载、读取并校验源码，未编译 wrk。

wrk 实物许可为 **Modified Apache 2.0 License 2.0.1**，第 4(e) 项要求重大修改时改名，
不得简称普通 Apache-2.0。许可文件与 SHA256、内置依赖许可见 `versions.lock`；本次不修改 wrk 源码。

本地 amd64 模拟环境会忽略旧 LuaJIT 的 `MAP_32BIT` 请求；构建入口仅在生成 `bytecode.o` 的进程中
预加载独立 `bytecode-mmap32.c` 辅助程序。辅助源码摘要锁定且在启动 Docker 前核验，原始目标源码、
依赖版本及编译参数不变，辅助共享库不进入交付程序。诊断、修复和检查记录见本地准备记录。

`build-wrk.sh` 默认只展示计划。将来批准后使用以下参数形式：`--execute`、已核对的 M0-09 builder
本地 `sha256:<ImageID>`、`/abs/wrk-4.1.0.tar.gz`、已存在的空绝对输出目录。脚本先核验源码归档
与内含依赖摘要，再在固定 GCC 镜像中执行 `make -j2 VER=4.1.0`；输出 wrk、许可/NOTICE、版本、
RPM/`readelf` 记录与 `SHA256SUMS`。不使用宿主浮动编译器。此入口在 M0-11A 仅做 `sh -n`，不执行构建。

## 未来窗口需核对的信息（本轮实值见前置记录）

三台均为 **Linux x86_64、16 vCPU、至少 16 GiB、Ubuntu 24.04，同一内网**；压测机不能低于节点。
WAF 原规格要求至少 14 GiB，本计划统一至少 16 GiB，同时覆盖 CC。M0 本机的 arm64 模拟环境
不能用于折算这些目标。CC 公开参照机型为阿里云 `ecs.u1-c1m1.4xlarge`，不同机型必须如实记录。

| 信息 | 压测机 load | 节点 edge | 源站 origin |
| --- | --- | --- | --- |
| 云厂商、地区、可用区、实例型号、是否独占 | 待提供 | 待提供 | 待提供 |
| CPU 厂商/型号/代际、基频/实际频率、vCPU、SMT、NUMA | 待提供 | 待提供；确认 CPU 0–15 可用及 4–15 可绑定 | 待提供 |
| 物理内存、可用内存、swap、虚拟化及宿主争用 | 待提供 | 待提供 | 待提供 |
| Ubuntu 小版本、内核、架构、时钟同步方式 | 待提供 | 待提供 | 待提供 |
| 内网 IP、网段、路由、三机路径与预期延迟 | 待提供 | 待提供 | 待提供 |
| 网卡名、带宽、PPS、MTU、限流/突发限制 | 待提供 | 待提供 | 待提供 |
| 磁盘介质、容量、空闲空间、产物目录 | 待提供 | 待提供 | 待提供 |
| 空闲监听端口和防火墙放行范围 | 确认出站路径和临时端口资源 | 待提供测试端口 | 待提供源站端口 |
| 现有负载、能否独占测试窗口 | 待提供 | 待提供 | 待提供 |

还需确认：具体时间窗及维护联系人、允许的并发连接数、内网流量/费用上限、受控访问方式与
sudo 权限、是否允许调整哪些内核/网络参数、修改前配置备份位置、恢复责任人及清理范围。
CC 两个基线使用的 worker 数量与 CPU 亲和配置也由项目所有者在批准 M0-11B 时明确提供，
两基线必须相同且写入报告。CC 公开资料没有给出这两项，不能把 WAF 的 12 worker / CPU 4–15
套作 CC 的公开要求；当前只将它们列为准备参数，不阻塞本地脚手架语法检查。
这里只接收规格与访问流程，不要求把密码、私钥或令牌发到聊天或写进报告。

## 批准后的准备顺序（当前不执行）

1. **冻结输入与授权范围。** 记录本轮批准、三台机器信息、Git 提交、`versions.lock` 及 M0-09
   运行包散列。确定各机独立目录、端口、网卡和结果目录；先看脚本预览，再按批准范围执行。
2. **分别采集三机基线。** 读取 `/etc/os-release`、`uname -a`、`lscpu`、`free -b`、`ip -details link`、
   网卡带宽/PPS 限制、时钟状态、`ulimit -n`、`ss -s` 和 `/proc/net/netstat`。记录工具实际版本。
   先保存 sysctl、ulimit、防火墙与现有服务状态，不自动套用外部“优化”参数。
3. **准备源站。** 在批准的独立端口提供固定小响应，保留该端口的回源请求计数；先记录空载值，
   证明计数可用。正式测试以请求计数差值确认攻击未回源，不能仅以源站 CPU 较低作证明。
4. **准备节点。** 核验正常包及独立无 Lua 包的 SHA256、`nginx -V`、模块/链接清单；生成当前
   场景的独立配置并校验。记录 worker、CPU 亲和性、响应状态与体积，保存完整配置散列。
5. **准备压测机。** 校验并复用本地离线包中的 wrk 4.1.0；需要重建时仅用 `build-wrk.sh` 和已核对的
   固定 M0-09 builder，不使用宿主浮动编译器。保留源码/编译器/依赖/二进制摘要，特别记录它自带的
   LuaJIT 与节点 LuaJIT 的区别。核验文件描述符、临时端口及连接资源足以支持 5000 连接。
6. **经批准检查网络和容量。** 从压测机检查节点、从节点检查源站，验证路由/端口、固定响应及
   计数器；观察三机 CPU/网络，确保压测机和源站不会先成为瓶颈。当前 M0-11A 不执行这些请求。
7. **逐场景运行与采集。** 正式前后保存 socket/队列计数；同时记录三机 CPU、内存、网络及
   源站计数。场景隔离，避免另一轮流量、旧连接或重试混入。全部原始命令与输出写产物目录。
8. **恢复与核验。** 停止本轮进程，按批准的变更清单逐项恢复配置；只清理本轮目录和资源。
   确认原服务、端口、sysctl、防火墙恢复，并记录失败/中断时已完成和未完成的恢复项。

## M0-11B 的两个基线

两个基线在**同一台 16 vCPU 节点**上分别测量，使用相同机器、测试链路与固定构建输入。
worker 数量和 CPU 亲和性使用本轮批准的显式配置，两个基线一致；不从 WAF 参数推定 CC 配置。

| 基线 | 实现与证明 | 结果状态 |
| --- | --- | --- |
| 无 Lua 直接返回 200 | 独立构建时禁用 HTTP 与 stream Lua 模块，校验模块与链接清单；只在配置里不调用 Lua 不满足要求 | 本轮已通过，详见实测报告 |
| 最简 JS 挑战 | 正常运行包加载自编原型，关闭访问日志，每请求返回非空挑战页，不自动拉黑；记录页面字节数与生成路径 | 本轮已通过，详见实测报告 |

无 Lua 包沿用 M0-09 的 OpenResty、C 依赖、补丁、编译器及优化参数，单独记录为去掉 Lua 模块的
对照变体；不能复用正常包后声称“无 Lua”。原本地准备轮只批准构建和配置检查；本次真实运行的明确批准和结果见本页三机执行节。

构建入口 `build-no-lua.sh` 默认只展示计划。获批后在构建机传入 `--execute`、已核对的 M0-09
builder 本地不可变 `sha256:<ImageID>` 和已存在的空绝对输出目录。容器使用镜像中同一套锁定源码、
编译器与优化，禁用 HTTP Lua、Lua upstream 和 stream Lua，显式保留 `--with-stream`，
使其他模块选择与正常包一致；通过 `nm`、`readelf`、`nginx -V`
检查模块、符号及链接，证明没有加载 Lua。不要传浮动镜像标签，也不把运行镜像当作 builder。

JS 原型只验证挑战页面生成路径的硬件基线，不声称实现完整 M7 CC 挑战、令牌校验或防绕过。
语义对应“5 秒内允许 999999999 次 JS 挑战”，每次都返回挑战且不封禁，不能用空 200 代替挑战页。
CC 正式命令保持第 17.3 节：

```sh
wrk -t8 -c5000 -d30s --timeout 10s http://<节点IP>/
```

本机不执行该命令。未来执行时替换为获批节点地址，保留完整实际命令、响应验证及 wrk 输出。

## M7 WAF 四场景预留

当前完整 WAF 尚未实现，真实 WAF 执行入口必须拒绝。FFI 示例、单独 libinjection 或配置模板不能
冒充 10 模块 WAF。M7 完成后再按实际实现接通四个场景，并按第 17.3 节验收。

节点固定 12 个 worker，分别绑定 CPU 4–15，CPU 0–3 留给系统/Agent；
`keepalive_requests 10000`、超时 30s；关闭缓存、gzip、限速、访问日志和 WAF 日志写出。
开启 WAF 的三场景中，10 个内置模块全部为“防护”，自动封禁关闭。

| 场景 | 请求 | 源站预期 |
| --- | --- | --- |
| 正常，WAF 关闭 | `GET /waf-perf?id=<唯一编号>` | 正常到达，记录计数 |
| 正常，WAF 开启 | 相同正常请求 | 正常到达，记录计数 |
| SQLi，WAF 开启 | `id=<唯一编号>%27%20OR%20%271%27=%271%27--%20` | 全部被拦截，计数增量 0 |
| XSS，WAF 开启 | JSON POST `{"comment":"<script>alert(<唯一编号>)</script>"}` | 全部被拦截，计数增量 0 |

请求编号需跨线程、预热与正式轮以及不同场景不重复。每个场景分别预热 15s，再正式运行 30s，
不能将四类流量混在同一轮。正式命令为：

```sh
wrk -t8 -c5000 -d30s --timeout 30s --latency -s edge/bench/normal.lua http://<节点IP>/waf-perf
wrk -t8 -c5000 -d30s --timeout 30s --latency -s edge/bench/sqli.lua http://<节点IP>/waf-perf
wrk -t8 -c5000 -d30s --timeout 30s --latency -s edge/bench/xss.lua http://<节点IP>/waf-perf
```

正常脚本分别用于 WAF 关闭、开启两轮；预热同样参数，将 `-d30s` 改为 `-d15s`，分别保留输出。
上述命令展示规格中的负载参数；本项目 Lua 脚本还要求独立的数字运行/阶段编号。将来通过
`run-waf.sh` 生成包含该编号的实际命令，不能省略编号直接运行命令骨架。
命令尾部追加 `-- <39位数字运行ID><01预热或02正式>`；每线程再附 2 位线程号和 12 位序列号，
不把长编号转换为 Lua 浮点数。报告保存打印出的完整命令。

## 判定与记录

以下是规格门禁目标，**不是本项目测量结果**：

| 场景 | 目标 RPS | 附加要求 |
| --- | ---: | --- |
| 始终 JS 挑战 | ≥ 209631 | 每请求返回挑战，不封禁 |
| 正常，WAF 关闭 | ≥ 144023 | 无错误 |
| 正常，WAF 开启 | ≥ 129598 | 对关闭 WAF 的吞吐损失 ≤ 10.02% |
| SQLi，WAF 开启 | ≥ 81646 | 全部拦截，源站计数增量 0 |
| XSS，WAF 开启 | ≥ 80775 | 全部拦截，源站计数增量 0 |

所有正式轮都必须无 socket 错误、wrk timeout、ListenOverflows 或 ListenDrops 增量。
记录 P50/P95/P99；正常开启 WAF 的 36/56/64ms 仅为参考，不是独立门禁。
吞吐损失计算为 `(关闭 RPS - 开启 RPS) / 关闭 RPS × 100%`。

报告保留原始 wrk 输出、RPS、延迟、socket 错误/超时、三机 CPU/内存/网络、队列计数前后值、
源站请求计数前后值、配置/二进制/脚本/日志摘要、实际命令和测试期间变更。目标未达时如实记录原因，
性能优化后增加新的完整轮次；不能改低门禁或删掉失败轮次。机型不同要附同机无 Lua 对照，
差距仍由项目所有者审查，不自动豁免。

公开方法参考：[CC 性能数据](https://doc.cdnfly.com/docs/xingnengshuju/)、
[WAF 性能数据](https://doc.cdnfly.com/docs/WAFxingnengshuju/)。仅使用公开方法和数值；不访问演示站，
不复制源码、文案、图片或品牌。最终判定以本仓库总体规格为准。
