# M0-11B 本地构建包与配置准备

日期：2026-10-21。范围：项目所有者本轮批准的本地构建、离线打包、配置检查、`make check` 和文档更新；单独提交后停止。三机信息仍待提供，未连接机器、未准备三机环境、未运行压测，也未实施 M3。M0-11 保持未完成。

依据：[总体规格 §16、§17.3](../00_master-plan.md)、[M0 计划 §6.8](../plans/M0.md)、[准备说明](../../edge/bench/README.md)、[决策 0007](../decisions/0007-benchmark-method.md)。真实基线结果将另按[模板](TEMPLATE.md)保存，本文件不提供性能数字。

## 后续三机执行记录

上述范围是本地准备提交的历史状态。所有者随后提供三机资料并明确批准 M0-11B，真实结果、
完整轮次和恢复情况见 [2026-10-21 报告](2026-10-21.md)。本文件的归档摘要、构建日志和历史门禁不改写。
原包的 manifest 中 performance_tested=false 也保持构建时事实，不回写已冻结包；实测证据由新报告关联。

原包的准备脚本未创建前缀 logs/，真实首次启动记录了非致命目录告警。本轮已修复仓库准备入口；
继续复用原包时，在本轮 prepared 目录内显式创建 logs/ 再启动，或复制并单独核验本提交的准备脚本。
新增有界采样与 done-only 辅助统计脚本也按独立摘要核验，不覆盖原包的 114 文件库存。

## 保留位置和内容

本机仓库：`/Users/ifangyang/develop/CDN-Go`。以下路径均相对仓库根目录；`dist/` 已忽略，不提交二进制、镜像或原始大日志，也不自动清理这些复用产物。

| 路径 | 内容 |
| --- | --- |
| `dist/edge/` | 已有 M0-09 正常运行包及输入缓存；本轮核验后复用 |
| `dist/bench/M0-11B-linux-amd64.tar.gz` | 可传输的三机共用离线包 |
| `dist/bench/M0-11B-linux-amd64.tar.gz.sha256` | 压缩包摘要 |
| `dist/bench/M0-11B/` | 已展开的同一份离线包；`manifest.json`、完整 `SHA256SUMS`、使用说明 |
| `dist/bench/M0-11B/runtime/` | 正常 OpenResty 运行包，供 edge/源站复用 |
| `dist/bench/M0-11B/no-lua/` | 独立 `nginx-no-lua`、依赖锁、编译/符号/链接/RPM 与许可记录 |
| `dist/bench/M0-11B/wrk/` | wrk 4.1.0、版本/链接/RPM、LICENSE/NOTICE、内含依赖许可及字节码构建说明 |
| `dist/bench/M0-11B/edge/bench/` | 参数化配置、挑战脚本、准备/采集/运行入口、版本锁与本地校验入口 |
| `dist/bench/M0-11B-local-20261021/no-lua/`、`wrk-final/` | 本次最终原始构建输出；不覆盖已有轮次 |
| `dist/bench/M0-11B-local-20261021/logs/` | 无 Lua、初次 wrk 失败、修复后 wrk 的完整构建日志 |
| `dist/bench/M0-11B-local-20261021/luajit-probe/` | 本地 MAP_32BIT/LuaJIT 问题的诊断材料，不是压测结果 |
| `dist/bench/M0-11B-local-20261021/ubuntu-check/` | 无网络 Ubuntu 配置夹具、版本/链接/完整性检查原始输出 |

正常包的输入散列为 `9b4913517197d2ef6d8dfd5b7a814143e7b803af2d204264a3ccf4efa97de879`。
核验的 builder 为 `sha256:3e4b3bfa3314a886eaa66c2903e51617548884732b405ecd04c7ea459a5e3c8b`，linux/amd64、glibc 2.28、GCC 8.5.0。正常包、无 Lua 和 wrk 的 `build-rpms.txt` 须逐字一致，打包器强制校验；源码与依赖版本未升级。

wrk 仍为 `edge/bench/versions.lock` 中的 4.1.0 固定提交和归档，自带 LuaJIT 2.1.0-beta3、OpenSSL 1.1.0g；它们与节点包的 LuaJIT 2.1-20260415、OpenSSL 3.5.9 分开记录。许可随包保留，未修改 wrk 上游源码。

## 复现本地构建与打包

下面示例使用本次已核验的不可变 builder ID 和**全新**输出目录。其他开发机若没有该 builder 或正常缓存，应先按 M0-09 固定构建机制生成正常包、核验当前输入及对应 ImageID，再替换 ID；不能使用浮动镜像或宿主编译器。

```sh
python3 edge/build/runtime.py --cached-only
mkdir -p /absolute/new-build/no-lua /absolute/new-build/wrk
edge/bench/build-no-lua.sh --execute sha256:3e4b3bfa3314a886eaa66c2903e51617548884732b405ecd04c7ea459a5e3c8b /absolute/new-build/no-lua
edge/bench/build-wrk.sh --execute sha256:3e4b3bfa3314a886eaa66c2903e51617548884732b405ecd04c7ea459a5e3c8b /absolute/wrk-4.1.0.tar.gz /absolute/new-build/wrk
python3 edge/bench/package-local.py --execute --builder-image sha256:3e4b3bfa3314a886eaa66c2903e51617548884732b405ecd04c7ea459a5e3c8b --no-lua-dir /absolute/new-build/no-lua --wrk-dir /absolute/new-build/wrk --output /absolute/new-kit
python3 edge/bench/package-local.py --verify /absolute/new-kit
edge/bench/check-local.sh --execute /absolute/new-kit /absolute/new-evidence
```

wrk 源码 URL/SHA256 取自 `edge/bench/versions.lock`；本次已核验的源码留在 `edge/.work/sources/wrk-4.1.0.tar.gz`，后续可复用。输出目录必须独立，不覆盖旧包或日志。打包归档的排序、权限、属主及时间规范化；相同输入文件产生稳定归档。二进制重建的逐字可复现性本轮未另测，不据此宣称已验证。

`package-local.py` 默认预览；`--execute` 仅复制已构建制品并打包，不编译、不启动服务、不连接机器。它核验正常包输入缓存、builder 身份、两个变体的完整摘要、依赖锁和 RPM 一致性。包内 `manifest.json` 冻结源码与二进制摘要；只读 `--verify` 不需要 Docker，可在收到包后先校验。

## 配置与本地检查边界

实际机器地址、测试端口、源站计数客户端、CC worker/CPU 和采集网卡仍待所有者提供；使用[三机模板](M0-11B-preflight.md)补齐。两项 CC 基线使用相同的显式 worker/CPU 参数，不从 WAF 的配置推定。

三机模板和最简挑战脚本已经随离线包准备好；获准后的 `prepare.sh` 使用实际参数生成最终配置和启动/停止命令，先做版本/摘要与 `nginx -t` 核验，不自动启动服务。配置阶段须在新目录内解包，不能覆盖既有服务或旧轮次。

`check-local.sh` 仅在锁定的 Ubuntu 24.04 amd64 容器中运行，使用 `--network none`、无端口映射、只读包挂载和独立临时目录。只执行版本/链接检查及无 Lua、JS、源站三份配置的 `nginx -t`，不启动 NGINX、不向目标发请求。

本地配置夹具使用回环地址 `127.0.0.1`、18080、单 CC worker/CPU 0，仅验证语法和指令可用性，不作为真实机器参数或 CC 默认值。包内保持未替换的配置模板；完整 M7 WAF 执行入口仍拒绝。

压测模板显式采用 Ubuntu 24.04 的 `nobody:nogroup`，修复默认组名 `nobody` 不存在导致的 `nginx -t` 失败。后续三机准备时仍核验系统账号/组和目录可读/遍历权限。本地检查的临时文件系统明确允许执行解包后的程序，整个容器仍禁用网络、根文件系统只读；`nginx -t` 可能创建用于权限检查的空 PID 文件，不能把空文件误判为服务启动。

本机为 arm64，amd64 容器检查只证明制品可加载、依赖可解析及配置可解析，不能换算 RPS、延迟、5000 连接容量或三机网络表现。

## 构建修复与门禁记录

初次 wrk 编译在生成 `bytecode.o` 时出现 `luajit: cannot create state: not enough memory`。本地探针确认模拟环境将 `MAP_32BIT` 请求映射到高地址，低地址 hint 则可用；当时可用物理内存充足。

新增独立构建辅助程序 `bytecode-mmap32.c`：仅在同一份 LuaJIT 2.1.0-beta3 生成字节码的进程中通过 `LD_PRELOAD` 修正被忽略的低地址要求，使用普通 hint，不使用 `MAP_FIXED` 覆盖已有映射。交付的 wrk、LuaJIT/SSL 库源码和目标编译参数未修改，辅助共享库不随交付程序链接或预加载。源码摘要已加入 bench 锁和版本库存；不引入新的依赖版本。原始失败构建日志保留。

第二次 wrk 容器已生成完整候选，但执行期间修改外层包装脚本造成收尾解析错误；该日志和候选保留，冻结脚本后重新完整构建，最终使用 `wrk-final/`。Ubuntu 中间检查的默认组、临时目录执行权限及空 PID 文件误判均已修复；失败记录保存在 `ubuntu-candidate-check*`，中间候选包 `M0-11B-candidate*` 只作排错，不作为最终复用包。

日常门禁最初因系统 PATH 选中 Go 1.26.2、默认 Go/lint 缓存不可写而失败。后续使用仓库要求的 Go 1.26.4、Node 24.12.0、pnpm 11.18.0 和独立可写缓存，不改版本约束、规则或断言；各次失败输出保留在 `docs/validation/M0-11B-local-make-check-{first,second,third}.txt`，最终完整输出为 [`M0-11B-local-make-check.txt`](../validation/M0-11B-local-make-check.txt)。

随后一轮到浏览器阶段时，macOS 沙箱以 `bootstrap_check_in ... Permission denied (1100)` 拒绝 Chromium 的 Mach 端口；原始输出留在 `logs/make-check-browser-sandbox.txt`。最终完整门禁使用允许启动本地 Chromium 的环境重跑，没有跳过浏览器测试或修改断言。

验证命令：

```sh
python3 -m unittest discover -s edge/test/python -v
edge/bench/check-syntax.sh
python3 edge/bench/package-local.py --verify /absolute/M0-11B
edge/bench/check-local.sh --execute /absolute/M0-11B /absolute/new-evidence
make check
git diff --check
```

执行 `make check` 前须按版本库存选用工具链，并将 `GOCACHE`、`GOLANGCI_LINT_CACHE`、`BUF_CACHE_DIR` 指向可写目录；本机沿用 `/private/tmp/cdn-go-m207/` 下对应缓存，不清理既有测试数据库、Redis 命名卷或私有材料。后续继续复用既有[M2-08 本地数据库](../validation/M2-08-database.md)。

本开发机的复用环境如下；其他机器按版本库存配置自己的工具链路径：

```sh
export PATH="/Users/ifangyang/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.26.4.darwin-arm64/bin:/Users/ifangyang/.nvm/versions/node/v24.12.0/bin:/private/tmp/cdn-go-m207-toolchain/node_modules/.bin:$PATH"
export GOCACHE=/private/tmp/cdn-go-m207/gocache
export GOLANGCI_LINT_CACHE=/private/tmp/cdn-go-m207/lintcache
export XDG_CACHE_HOME=/private/tmp/cdn-go-m207
export BUF_CACHE_DIR=/private/tmp/cdn-go-m207/buf-cache
make check
```

剩余工作：机器信息、连接与三机准备/压测批准、真实 worker/CPU 与网络容量核验、两项正式基线、全部轮次留证及恢复核验。以上未完成前不勾选 M0-11，也不实施 M3。本轮没有新增规格歧义。

## 制品与证据摘要

最终压缩包 41,362,964 字节，归档 SHA256 已核验；实际解包至 `dist/bench/M0-11B-local-20261021/extract-check/M0-11B/` 后执行包内校验器，114 个受校验文件全部一致，未生成 `__pycache__` 或改变包内容。该解包副本也通过 Ubuntu 24.04 amd64 的三份配置、版本和链接检查。

| 对象 | SHA256 |
| --- | --- |
| 正常运行包 | `a4c40e75169223a74dc3a2b6e372e4aca2bff48ac28d5f6c0f8996283d0b0889` |
| `no-lua/nginx-no-lua` | `b306b52c17f658f285545c88db42a3dc8a346805d3512d6efa2f33c0c81ad35f` |
| `wrk/wrk` | `bd0d1348cff90f169a99cd492c84196767711c2b65304119a928fcbba975ede0` |
| 包内 `manifest.json` | `b2ede3f66340deae277a18b938b1db5a297fd60ab7dc0acc21f25e11afb8f22d` |
| `edge/bench/versions.lock` | `fcfb381231abb76e981e84c554235316f8a4c7583f2150a2dc4f517e1a63b8b4` |
| `M0-11B-linux-amd64.tar.gz` | `c51d34845152baa3a3bc29fa877384299997c085d39a1f2cf98474ac80fb92a3` |
| `EVIDENCE-SHA256SUMS` | `6b6ba03ccc7e621e68b542186bf6c3c5273fed043e4b72cd68826c69d53bb024` |

构建、浏览器沙箱失败及全部 Ubuntu 中间检查的原始输出均保留在上文目录；本地 `EVIDENCE-SHA256SUMS` 冻结这些记录，表中同时登记该清单摘要。其后不会改写旧轮次记录。

## 本地准备提交的验收结论（历史）

- [x] M0-09 正常运行包及不可变 builder 核验，依赖/编译器版本保持原值。
- [x] 独立无 Lua 程序和 wrk 4.1.0 完整构建退出 0，许可与模块/链接/RPM 证据保留。
- [x] 正式离线包生成、114 文件完整性校验和实际解包验证通过；包内校验器保持只读。
- [x] 锁定 Ubuntu 24.04 amd64 的版本、链接和三份 `nginx -t` 检查通过，无网络、无服务启动或压测。
- [x] edge Python 8/8（本轮新增 6 项）；Lua 语法/luacheck 0 warnings、0 errors；busted 6/6。
- [x] `make check` 完整退出 0：Go lint 0 issues，迁移/生成一致，前端单测 376/376、浏览器 87/87。
- [ ] 真实三机基线、机器与网络容量核验及恢复验收，等待资料与另行批准；M0-11 不勾选，M3 不实施。

最终完整门禁原始输出 SHA256：`1b88fe89747a3982a6a36fa3de388120b19f66f6e15d5b6cdcf3955f801d4dc9`。本轮只做日常门禁及上述本地制品验证，六系统矩阵/ES/Filebeat 不在本次执行范围；没有虚构性能结果。已更新进度，单独提交后停止等待审查和机器信息。

提交的四份门禁文本仅去除行尾空白以通过 `git diff --check`，不删改命令、结果或错误。原始字节另存于 `dist/bench/M0-11B-local-20261021/logs/M0-11B-local-make-check*.txt`，由独立 `MAKE-CHECK-SHA256SUMS` 冻结（清单 SHA256：`862c8bdbf06b244812ed3357a0b316f286b9ea30535f3c0fcb18a7853c895bb2`）；上文原始输出摘要保持不变。Git 中规范化后的最终门禁文本 SHA256 为 `42a01919a5b5d3edf696c32792a1788dfb7787b5c75a5ab438e132759dcd5b37`。
