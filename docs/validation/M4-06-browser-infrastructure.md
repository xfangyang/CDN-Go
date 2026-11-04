# M4-06 默认浏览器门禁的专用依赖修复

整理日期：2026-11-04。本报告只登记默认浏览器门禁中 M3-09、M3-11、M4-02 三个专用文件的依赖修复，以及已实际完成的 **14/14 PASS、4.0 分钟、exit 0**。默认用例收集仍为 121 条、30 个文件；其余 107 条的实际执行结果和完整门禁状态由根任务另行记录，本文不把 collection、fixture 初始化或本轮 14 条通过计作整个 `make check` 已通过。

范围依据为总体规格 §6.7、§17.1 的受影响调用链、完整回归和失败处理要求。这是 M4-06 完整门禁中的工程依赖修复，没有新增产品规则或 UNKNOWN。对应实际原始命令、工作目录、日志和未执行项见 [检查清单](M4-06-browser-infrastructure-checks.txt)。本次文档整理只新增本报告及该清单，没有重跑测试、改动源码或启动服务。

**原失败与依赖缺口。** 默认 Playwright 首轮为 106 PASS、15 FAIL，其中 14 条来自这三个专用文件，另 1 条节点操作栏用例由前端任务单独处理。原 `master-auth` 项目使用通用 `https://localhost:7794/`，但 M3-09/M3-11 文件内的 `test.use` 硬编码了 7795，M4-02 硬编码了 7804；默认 startup 没有启动这些专用 HTTP API。7795 在通用夹具中还承担 SSE 用途，不能把它当成专用管理 API。

服务地址之外还有数据依赖：M3-11 固定读取 `.cache/review/M3-11-final/monitor.json`，假定已有真实 TLS ES、固定节点与修订样本；M4-02 的首条只读用例假定已经存在 1 账号、1 根域、3 条成功回读状态和原生效果，后续写入主链路却要求从 0 条 DNS 状态开始。仅换成通用 7794 无法同时满足这些初态，也会把授权、缓存和业务写入混入原通用用例。

**当前启动与身份边界。** 标准 startup 显式准备两个本轮专用组，通用夹具继续使用原有 API、配置、数据库与身份。两组都从空库执行迁移、初始密码流程、测试角色播种和真实本地假授权激活，分别拥有 PG、Redis、主控 API、授权 API、授权库、部署 UUID、HMAC 实例凭据、业务 keyring、JWT、配置签名和文件 URL 签名材料。这里没有从通用库或历史通过库克隆授权绑定。发行方验证公钥沿用已构建测试二进制对应的临时测试根；它不共享各组的运行身份、授权绑定、业务密钥和 Redis 状态。各组 TLS CA 和运行目录也分别生成。

| 专用组 | 主控库 | 专用依赖 | 与通用组的边界 |
| --- | --- | --- | --- |
| `scoped-monitor` | `cdn_go_e2e_scoped_monitor` | 独立 PG/Redis、授权库/API、主控 API、TLS ES、M3-11 时间范围收据 | 通用 API 不挂这套 ES，不新增 9311001/9311002 库存，不共享授权/缓存 |
| `dns` | `cdn_go_e2e_dns` | 独立 PG/Redis、授权库/API、主控 API/task、回环原生协议样本 | 通用二进制和通用数据库不承担该组 DNS 写入 |

每组授权库均名为 `cdn_go_e2e_license`，位于各自不同的 PG 容器中。运行收据记录了通用、scoped-monitor、DNS 三个不同部署 UUID。新增监听均为随机回环地址；库名、runId、父 runId、容器标签、目录、文件权限及 runtime 指针按组核对。运行时身份、DSN、密钥和激活材料均不写入本文。

**真实 ES 的准备顺序。** 镜像沿用 [现有锁文件](../../deploy/dev/es-probe/images.lock.json) 的 Elasticsearch 9.5.4 与当前架构 digest。新 ES 使用本轮独占容器、TLS CA、服务端证书和主控账号，保持 CA/主机名校验。先由现有 [esx.Ensure](../../backend/pkg/esx/templates.go) 建立 `cdn-node-metric`、`cdn-stat-minute` 两个 TSDS、对应模板和无删除 ILM；成功后才发布生产器使用的连接清单，并执行原 `TestM311RealPostgresAndES`。原修订、合并、峰值、离线与空样本断言全部保留，随后执行 6 条原浏览器用例。

这次实际运行了真实 TLS ES 和监控查询链路。完整 ES/Filebeat 扩展矩阵以及六系统矩阵属于 `check-full` 范围，本报告没有登记其通过结果。

**DNS 的真实生产与同轮只读。** 新增 DNS 测试二进制只在明确的 `development,m402_review` 构建下包含回环 factory，普通交付二进制没有增加该注入。factory 限制为本机原生协议样本和显眼假凭据；[原生协议样本](../../scripts/tests/m402_dns_stub.py) 只监听回环地址。写入种子 helper 还核对当前库名、私有依赖文件、key 文件路径、runId、父组归属、实际容器标签与 PG 映射端口，保留“初始 DNS 状态为 0”断言。

默认顺序为：真实页面登录并创建/编辑账号、验证精确 zone、创建根域；受信测试 helper 入队 3 条 desired state；真实 task 进程调用本地原生协议；模拟一次已创建但丢失应答，由页面预览完整对象并人工确认归属，最终等待 3 条任务全部成功。然后才运行原名包含 `retained UI reuse` 的用例，只读核对这一轮刚产生的原记录、代次、成功状态和原生计数。后续列表加载/错误重试/空结果与角色隔离用例继续执行。4 条用例和原业务断言均保留。

这里的只读复验对象来自同一 fresh run 已成功的真实业务主链路，未导入或声称复用了历史通过数据。最终原生效果为 **创建 3、更新 0、删除 0**。额外只读观察器附着时三个创建已完成，仅保存了一个最终原生快照，不能把它描述为完整的 0→3 过程录制。

**模式与旧入口。** [选择策略](../../frontend/admin/vue-vben/e2e/browser-dependency-policy.ts) 和 [runtime/登录适配](../../frontend/admin/vue-vben/e2e/browser-dependencies.ts) 共同执行下表约束。

| 输入/上下文 | 行为 |
| --- | --- |
| `CDN_E2E_BROWSER_SUITES` 未设置或为 `all` | 默认准备 scoped-monitor 与 DNS 两组；完整门禁续验显式使用 `all` |
| 值为 `none` | 仅供明确只选通用用例的定向诊断；不准备专用组，不改变测试收集 |
| 未知值 | 在构建、建锁、启动服务之前失败 |
| 当前 runtime 有 runId，但所选专用指针缺失 | 明确失败；即使继承了旧 URL，也不退回历史目录，不 skip |
| 旧格式显式 review 入口 | 仅在没有当前 runId，且 `E2E_REUSE_SERVER=1`、显式 HTTPS 回环 `E2E_BASE_URL` 时兼容旧入口 |

旧专用脚本仍可按原流程使用旧格式 runtime、显式 URL、`CDN_M402_REPOSITORY`/`CDN_M402_UI_DEPENDENCIES`。M4-02 旧库/旧 key 路径的精确守卫仍在；`m402_dns_stub.start(path)` 原默认 7807 不变，新 CLI 的随机端口和 owner 参数用于新独占组。本报告没有启动这些旧组、重放其成功业务或接触 `M4-06-final`。

**自动化约束与实际检查。** 源码入口为 [默认生命周期](../../backend/tools/e2e/main.go)、[专用组准备](../../backend/tools/e2e/browser_dependencies.go)、[ES 准备](../../backend/tools/e2e/browser_monitor.go)、[fixture 守卫](../../backend/tools/e2e/browser_dependencies_test.go) 和 [DNS 写入归属守卫](../../backend/app/admin/service/internal/data/dns_browser_dependency_test.go)。

| 约束 | 自动化入口/证据 |
| --- | --- |
| 默认准备两组，未知值立即失败，当前缺 runtime 不回退 | `TestBrowserDependencyDefaultAlwaysPreparesBothSuites`、`TestBrowserDependencyInvalidSelectionStartsNothing`；浏览器 policy 的 3 个单测 |
| 库、容器、父子 namespace 和材料隔离 | `TestBrowserDependencyOwnerNamespaces`、`TestBrowserDependencyIndependentIdentityAndConfiguration`；本轮三个不同部署 UUID 收据 |
| TLS 根与主机名校验 | `TestBrowserDependencyESCertificateVerification`；真实 TLS ES 与 API 浏览器链路 |
| TSDS/模板/无删除 ILM 成功后才发布生产器连接 | `TestBrowserDependencyTelemetryInitializationGatesProducerReadiness`：顺序、Ensure 失败、取消和发布失败；原真实 M3-11 生产器 |
| DNS 写入只落当前本机样本 | `TestM402DailyBrowserDependencyOwnership`：历史库/key、外网地址、外来 run/标签、错端口、权限/符号链接拒绝；Python owner 单测 |
| 拒绝清理外来资源，保留诊断 | `TestBrowserDependencyCleanupChecksLabelsAndFiles`、`TestBrowserDependencyOwnerFileCannotBeReplacedBySymlink`、`TestBrowserDependencyParentKeepsRejectedChildReceipt` |
| 启动失败、进程退出、信号和重试清理 | 受影响既有 M005/M007/M008/M105 守卫；`TestBrowserDependencyFailedProducerKeepsOnlyDiagnosticLog`；本轮资源实际清理收据 |
| 同轮 DNS 只读不改变原对象/代次/效果 | 真实 DNS 主链路先通过，再执行 `retained UI reuse`；原成功状态、代次、归属和计数断言 |

| 实际检查 | 结果 |
| --- | --- |
| 专用浏览器 | M3-11 6 条、M3-09 4 条、M4-02 4 条，**14/14 PASS，4.0m，exit 0** |
| 最终 fixture 与直接受影响既有守卫 race | PASS，1.419s；按完整实际 selector 执行，不宣称日志未给出的逐项单测数量 |
| DNS 新 namespace 守卫 race | PASS，2.378s；不写真实业务库 |
| 浏览器依赖 policy | 3 tests PASS |
| Python owner 守卫 | 1 test 及子场景 PASS |
| 定向 TypeScript、ESLint、8 文件 Prettier | PASS；既有 pnpm 依赖状态 warning 原样保留 |
| data/tools 静态检查及最终 tools 复验 | vet PASS，golangci `0 issues.` |
| 用例收集 | 121 条/30 文件；14 与 107 逐项互斥且完整 |

**失败与修复事实。** 以下原始失败均保留，最终通过没有覆盖其历史记录。

| 失败 | 实际原因、修复边界与日志 |
| --- | --- |
| 首次 harness 无法启动 | 固定 PATH 漏掉 nvm/pnpm，`FileNotFoundError`；当时没有服务或测试启动。补真实 Node 路径。[原 PATH 失败日志](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-target-runner-missing-node-path.log) |
| macOS 路径守卫单测 | 单测使用 `/var` 别名，实际规范路径为 `/private`；生产 run 已 canonicalize。修正单测真实目录并保留符号链接拒绝守卫。[路径守卫原失败日志](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-fixture-guards-final.log) |
| 两次 fresh ES startup | 未先建立 TSDS，旧 M3-11 生产器首条 bulk 写被自动普通索引身份触发 `ES_BULK_IDENTITY_INVALID`。通过现有 Ensure 修正 fresh 准备，不删除/重建错误索引来掩盖失败；失败组按本轮归属清理后再开新组。第一次临时 producer 日志随原 cleanup 删除，仅保留 webserver 失败；第二次保留完整 producer 诊断，随后补诊断持久化守卫。[首次启动失败](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-target-14-startup-producer-before-diagnostics.log)、[缺 TSDS 的诊断轮](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-target-14-startup-missing-tsds.log)；[原 producer 诊断](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/candidate/frontend/admin/vue-vben/.cache/m0-02/fixture-failures/c1af02ddabfc0d6ca188cbf7/monitor-seed.log) |
| Chromium 页面创建前失败 | 沙箱内 macOS MachPortRendezvous `bootstrap_check_in Permission denied (1100)`，14 次 launch 均失败，未执行浏览器业务及 DNS 创建。同轮 harness 的 `ps` 审计也被沙箱拒绝；随后通过已授权的本机只读执行补足清理核验并归档收据。最终用 `require_escalated` 重跑，未更改启动/TLS 设置。[浏览器原失败日志](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-target-14-sandbox-chromium-denied.log)、[harness 权限原失败日志](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-target-runner-sandbox-chromium-denied.log)、[失败轮补核收据](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-target-evidence-sandbox-chromium-denied.json) |
| 定向 TS/lint 初次失败 | 直接 E2E 类型检查发现旧 status/body helper 同时消费 `APIResponse` 与浏览器 `Response`；补齐类型联合。新 helper 的空解构、await-member 和 alias import 排序按规则修正，原断言保留。[原 TS 检查](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-frontend-type.log)、[原 helper lint](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-frontend-lint.log)、[原 import lint](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-frontend-lint-final-2.log) |

**拒绝清理与最终源冻结。** 正常和失败/信号退出都由统一生命周期停止托管进程，按本轮 runId/标签回收自身容器，并检查 owner 文件、目录及文件类型/权限。遇外来标签或被替换的 owner 文件时拒绝删除并返回错误。最后复核补强了父层传播：子 cleanup 拒绝时，父层也保留其 temp，避免父 `RemoveAll` 随后抹去已保留的收据。该单一失败分支在 B14 通过后补入，随后只复跑相关 race/vet/lint；成功路径不变，已通过 DNS 业务没有重放。

最终冻结并同步 composite 的 17 个手写基础设施文件 aggregate SHA256 为：

```text
29f4391dc07724e7a9c0ca567f364408dbe09d16ca2f5d21a3be9e72efb30b53
```

此摘要不包含本次新增的两份文档。逐文件 SHA256、字节数及 candidate/composite 路径见 [源码冻结清单](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-infrastructure-source-freeze.json)。17 个手写文件不含产品 UI 或 API/Ent/OpenAPI/TS 生成产物；B 的正常 startup 使用既有 `make build`/native build 流程准备内嵌资产。本次文档整理没有运行构建，总体规格、计划、进度和 Git 元数据没有在本子项改动。

**本轮归属与清理。** 成功运行父 runId 为 `3b47910039daaf9645c9d907`。下表只统计新增专用两组；所有容器完整名、卷名、PID、目录和逐项布尔结果见 [运行身份与资源收据](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-target-evidence.json) 与 [最终清理核验](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-cleanup-final.json)。

| 专用组/runId | 已移除容器 | 已移除匿名卷 | 已退出专用进程 |
| --- | --- | --- | --- |
| scoped-monitor / `30d00126cc1131ecf725d0f0` | PG、Redis、ES，共 3 | 1 | 授权 API 46069、主控 API 46082，共 2 |
| DNS / `ada0b2c350b268ce8f49c14b` | PG、Redis，共 2 | 1 | 授权 API 46368、原生样本 46371、API 46372、task 46374，共 4 |
| 合计 | **5** | **2** | **6** |

两组 label 检索成功且剩余资源为空；容器与卷不存在、PID 已退出、专用目录已删除，当前 runtime 与 run.lock 已删除。7788–7794、15666–15668 共 10 个标准端口已核验无监听。保留的失败诊断和结果日志属于忽略目录中的审计材料，不是可复用成功业务组；本项没有清理或改动历史通过组及 M4-06 保留数据。

**分段门禁的边界。** 已完成的 B14 selector 与实际命令见清单。根任务继续的 107 条 collection 为 master-auth 60、license-seller 19、admin 9、user 3、license 3、embedded-admin 9、embedded-portals 4；其 selector 为 `--grep-invert 'M3-09 |M3-11 |M4-02 '`，startup 显式 `all`。本文只证明 collection 分区完整，并记录 B14 已通过，不把分段结果写成单次 121/121 exit 0，也不登记根任务正在汇总的其他 UI 或完整门禁结果。

本机完整材料位于主项目 `dist/validation/M4-06/`，下列链接保留本轮实际绝对路径：[结构化实际结果](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-infrastructure-results.json)；[14/107逐项分区](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-case-partition.json)；[14例完整日志](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-target-14.log)；[原生效果只读观察](/Users/ifangyang/develop/CDN-Go/dist/validation/M4-06/backend-browser-dns-effects-observed.json)。源码与检查清单使用项目内相对链接；临时连接和身份文件已随当前组清理，未来执行由标准 startup 重新生成本轮依赖，不能拿本报告的已删除临时路径当作历史复用入口。
