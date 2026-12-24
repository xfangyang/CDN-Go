# 0002：M0 组件版本、来源与许可证

- 日期：2026-10-04 至 2026-10-05
- 状态：已采用，M0-12 两档门禁通过；本轮门禁结论见 `docs/validation/M0-12.md`。
- 依据：总体规格第 3、6.8、10.6、15.8 节，执行计划第 6.5、6.7 节；延续决策 0001、0004、0005、0006、0007。

## 1. 决定与范围

固定当前已经验证的实现和构建输入，不借版本清单升级依赖。机器入口为 `docs/versions.lock.json`，底层模块、包、镜像和源码锁仍各自负责完整性。本文解释用途、许可与边界；精确散列、平台子清单和全部传递依赖保存在相应机器清单中。下载必须核对锁值，失败退出，不能自动换版本。

必须区分：服务依赖可达、仅生成/开发测试、运行包携带、宿主提供、后续接入。`go list -m all` 中出现不等于进入发行二进制；OpenResty 源码包含某模块也不等于 configure 启用了它。生产 `make build` 输出服务二进制，开发生成器（包括 migrategen）不进入发行清单。M9 仍须生成实际发行产物的许可证/NOTICE、安装依赖和 SBOM；本清单不把尚未发生的发行、真实三机压测或 systemd 安装验收记为完成。

GoWind 基线为 [tx7do/go-wind-admin](https://github.com/tx7do/go-wind-admin/tree/39e5b244ea51c04cd20b089529b173776398676d)，提交 `39e5b244ea51c04cd20b089529b173776398676d`，MIT，许可副本见 `third_party/licenses/go-wind-admin-MIT.txt`；Vben 工作区版本 `5.4.8`。裁剪和后续修改由本仓库提交追踪，不能将上游 tag 当作本项目完整源码标识。

## 2. 宿主和构建工具

| 组件 | 固定/实测版本 | 用途、平台与许可证/来源 |
| --- | --- | --- |
| Go | `1.26.4` | 后端和生成器构建；本机 darwin/arm64、发行 linux/amd64；[官方发布](https://go.dev/dl/)、[BSD-3-Clause](https://go.googlesource.com/go/+/refs/tags/go1.26.4/LICENSE)。`backend/go.mod` 与工具检查一致 |
| Node.js | `24.12.0` | 前端构建/测试，开发机和 CI；[官方版本目录](https://nodejs.org/dist/v24.12.0/)、[LICENSE](https://github.com/nodejs/node/blob/v24.12.0/LICENSE) 为 MIT 加所捆绑组件许可，不能把全部内含依赖统称 MIT |
| pnpm | `11.18.0` | 工作区依赖安装；packageManager 固定；[官方仓库](https://github.com/pnpm/pnpm)、包内 MIT LICENSE；以冻结锁文件安装 |
| 宿主 Python | 最低 `3.10`，本机实测 `3.14.3` | `edge/build/runtime.py`、ES/版本/bench 编排，标准库，无 pip 运行依赖；[CPython](https://www.python.org/downloads/release/python-3143/)、[PSF 许可及内含许可](https://docs.python.org/3/license.html)。不是客户服务运行前提 |
| 固定构建容器 Python | `3.6.8` | AlmaLinux 8.10 内部下载/RPM/归档辅助脚本；`platform-python 3.6.8-78.el8_10.alma.1`、`python36 3.6.8-39.module_el8.10.0+3769+3838165b`。容器脚本与宿主编排分开，不据此降低宿主 3.10 要求 |
| Docker Desktop | `4.91.0 (239619)` | 本地容器验证工具，遵循 [Docker Desktop 订阅条款](https://www.docker.com/legal/docker-subscription-service-agreement/)，不随服务发行 |
| Docker Engine/API | `29.8.0` / `1.56` | 本地实测；[Moby](https://github.com/moby/moby) Apache-2.0；镜像必须指定平台与摘要 |
| Buildx / Compose | `0.37.0` / `5.5.1` | 构建与开发编排；[Buildx](https://github.com/docker/buildx)、[Compose](https://github.com/docker/compose)，Apache-2.0 |
| 容器底层 | containerd `2.3.4`、runc `1.4.3`、init `0.19.0` | Docker Desktop 捆绑实物版本；[containerd](https://github.com/containerd/containerd) Apache-2.0、[runc](https://github.com/opencontainers/runc) Apache-2.0、[tini](https://github.com/krallin/tini) MIT |
| 本机 VM | Linux `7.0.12-linuxkit` | Docker Desktop 捆绑内核，Linux GPL-2.0-only；amd64 容器实测 `uname=x86_64`。未独立确认 QEMU/Rosetta 的实现和版本，不声明一个猜测值；使用该 Desktop 提供的模拟环境，CI 使用原生 amd64 |

Shell 入口遵循 POSIX `sh`，Python 入口须满足 3.10；命令依赖为 Git、make、curl、tar、gzip、unzip、SHA-256 工具（GNU sha256sum 或 macOS shasum）及 Docker。固定原生构建容器为 AlmaLinux 8.10、glibc `2.28-251.el8_10.40`、GCC/libgcc `8.5.0-29.el8_10.alma.1`、binutils `2.30-128.el8_10`、GNU make `4.2.1-11.el8`、Perl `5.26.3-423.el8_10.1`；全部额外 RPM 版本/下载散列由 `edge/build/rpms.lock.json` 锁定，实物 RPM 列表见 `docs/validation/M0-09-build-rpms.txt`。GCC 为 GPL-3.0-or-later，libgcc 携 GCC Runtime Library Exception，binutils/make 为 GPL，Perl 为 Artistic/GPL 双许可；许可证副本由构建包收集。宿主工具不会代替容器内固定编译器。

## 3. 后端直接模块

`backend/go.mod` 的 63 个直接模块逐项如下，精确版本和 `go.sum` 均保留。来源链接取模块缓存 `.info` 的上游仓库/提交；许可结论来自该固定模块的 LICENSE 实物，而非凭仓库名称推断。`服务` 表示从主控或授权中心服务入口依赖可达，不等于每个包/函数均进入最终 ELF；`开发/辅助` 的六项另见表后说明。

| 模块（官方源码） | 精确版本 | 用途 | 许可 | 当前状态 |
| --- | --- | --- | --- | --- |
| [ariga.io/atlas](https://github.com/ariga/atlas/tree/9a6bc601212130aaaefcbc8dd36c710baf9716ff) | `v1.3.0` | Atlas SQL 差异与内嵌迁移执行 | Apache-2.0 | 服务 |
| [entgo.io/ent](https://github.com/ent/ent/tree/e0ba79d911cca949468293d4e2899d4c61cfc823) | `v0.14.6` | Ent schema、实体与仓储生成/运行时 | Apache-2.0 | 服务 |
| [github.com/alicebob/miniredis/v2](https://github.com/alicebob/miniredis/tree/a8d2cd285c7fdc958a0a4b0b50b639a0170e95c4) | `v2.39.0` | Redis 单元测试夹具 | MIT | 开发/辅助 |
| [github.com/casbin/casbin/v2](https://github.com/casbin/casbin/tree/5fc9fd80389499ebc0603c136db5ac98a357bff2) | `v2.135.0` | 默认拒绝授权策略引擎 | Apache-2.0 | 服务 |
| [github.com/envoyproxy/protoc-gen-validate](https://github.com/envoyproxy/protoc-gen-validate/tree/92b9a7df69ca9f71bfc492f7a90adf4d36eab569) | `v1.3.3` | 生成请求 Validate 方法及校验运行时 | Apache-2.0 | 服务 |
| [github.com/getkin/kin-openapi](https://github.com/getkin/kin-openapi/tree/1a812b4b73ede7fa295c63a5c89d1ca7250dcc07) | `v0.149.0` | 内嵌 OpenAPI 解析与接口同步 | MIT | 服务 |
| [github.com/go-kratos/kratos/v2](https://github.com/go-kratos/kratos/tree/b9fab9a5a5ab76268bafaebc68eefcd558c20119) | `v2.9.2` | 服务/配置/HTTP/gRPC 基础框架 | MIT | 服务 |
| [github.com/golang-jwt/jwt/v5](https://github.com/golang-jwt/jwt/tree/7ceae619e739dc8a7bf577214aa8ebf26668e9db) | `v5.3.1` | JWT 签发与校验 | MIT | 服务 |
| [github.com/google/gnostic](https://github.com/google/gnostic/tree/39aedcfe9f00c4336420c8ed927fb0f803f921f2) | `v0.7.1` | OpenAPI/protobuf 文档模型 | Apache-2.0 | 服务 |
| [github.com/gorilla/handlers](https://github.com/gorilla/handlers/tree/02b3ca3432ded5ecc34ba10c90017113835a1ec0) | `v1.5.2` | HTTP CORS 等处理器 | BSD-3-Clause | 服务 |
| [github.com/gorilla/mux](https://github.com/gorilla/mux/tree/b4617d0b9670ad14039b2739167fd35a60f557c5) | `v1.8.1` | HTTP 路由匹配 | BSD-3-Clause | 服务 |
| [github.com/hibiken/asynq](https://github.com/hibiken/asynq/tree/d704b68a426d1d3a6c707f9661d29296e1350775) | `v0.26.0` | Redis 异步队列与周期任务 | MIT | 服务 |
| [github.com/jackc/pgx/v5](https://github.com/jackc/pgx/tree/5e583fa7aabfa88b796292f849fc9d7d75ac159d) | `v5.11.0` | PostgreSQL 驱动与迁移连接 | MIT | 服务 |
| [github.com/jinzhu/copier](https://github.com/jinzhu/copier/tree/70b1d4e41a98ca3ef7f468ade5c515e4193405df) | `v0.4.0` | 结构体值复制 | MIT | 服务 |
| [github.com/jinzhu/inflection](https://github.com/jinzhu/inflection/tree/v1.0.0) | `v1.0.0` | 模型名称单复数转换 | MIT | 服务 |
| [github.com/lib/pq](https://github.com/lib/pq/tree/1f3e3d92865dd313b4e146968684d7e3836c76e8) | `v1.12.3` | GoWind 保留 PostgreSQL SQL 驱动 | MIT | 服务 |
| [github.com/mileusna/useragent](https://github.com/mileusna/useragent/tree/8bf5b3ac2462bfc85897fa8c1afcf81d90eda947) | `v1.3.5` | 审计日志 User-Agent 解析 | MIT | 服务 |
| [github.com/moby/moby/api](https://github.com/moby/moby/tree/b6c53c270450e3a0fd47c276ce1008f525e76884/api) | `v1.55.0` | 集成测试 Docker API | Apache-2.0 | 开发/辅助 |
| [github.com/pquerna/otp](https://github.com/pquerna/otp/tree/5971b1ef1d6652fec2caed37f11e5cacd9249f78) | `v1.5.0` | TOTP 验证 | Apache-2.0 | 服务 |
| [github.com/redis/go-redis/v9](https://github.com/redis/go-redis/tree/c7f59a2a950eb5131cc27bfff716d6d3382e4490) | `v9.22.0` | Redis 缓存/队列访问 | BSD-2-Clause | 服务 |
| [github.com/shopspring/decimal](https://github.com/shopspring/decimal/tree/a2e78c6cff3451d68a784428ce443e5a9021a89f) | `v1.4.0` | pkg/money 精确金额辅助库 | MIT | 开发/辅助 |
| [github.com/spf13/cobra](https://github.com/spf13/cobra/tree/88b30ab89da2d0d0abb153818746c5a2d30eccec) | `v1.10.2` | 服务命令行入口 | Apache-2.0 | 服务 |
| [github.com/stretchr/testify](https://github.com/stretchr/testify/tree/959dbdacf1533e155162811ea90c90117a420463) | `v1.12.1` | 单元测试断言 | MIT | 开发/辅助 |
| [github.com/testcontainers/testcontainers-go](https://github.com/testcontainers/testcontainers-go/tree/007bd6b1407fe3f2ab9487479e8bd841e16a1c97) | `v0.44.0` | PostgreSQL/Redis/运行包容器集成测试 | MIT | 开发/辅助 |
| [github.com/tx7do/go-crud/api](https://github.com/tx7do/go-crud/tree/d84f6345d20e7485c48cf4a716878a6ca418fad6/api) | `v0.0.7` | GoWind 通用 CRUD API 消息 | MIT | 服务 |
| [github.com/tx7do/go-crud/entgo](https://github.com/tx7do/go-crud/tree/a66fd69dd30411bf14de28a6f0ea3d8af8efee78/entgo) | `v0.0.55` | GoWind Ent CRUD/过滤适配 | MIT | 服务 |
| [github.com/tx7do/go-crud/pagination](https://github.com/tx7do/go-crud/tree/6da211be12b0469b9deec2607ac44944d064a099/pagination) | `v0.0.16` | 分页请求与结果 | MIT | 服务 |
| [github.com/tx7do/go-crud/viewer](https://github.com/tx7do/go-crud/tree/6da211be12b0469b9deec2607ac44944d064a099/viewer) | `v0.0.7` | 请求身份/Ent viewer | MIT | 服务 |
| [github.com/tx7do/go-utils](https://github.com/tx7do/go-utils/tree/67ec3305fb0494389482534a6692b71d4e388786) | `v1.1.40` | GoWind 通用辅助函数 | MIT | 服务 |
| [github.com/tx7do/go-utils/aggregator](https://github.com/tx7do/go-utils/tree/4a2babed0b180ce3a85ff48273091e0194f43b10/aggregator) | `v0.0.5` | 聚合辅助函数 | MIT | 服务 |
| [github.com/tx7do/go-utils/captcha](https://github.com/tx7do/go-utils/tree/a1a84eebc62e89d0f73de155a877b083b8ec2aeb/captcha) | `v0.0.4` | 验证码生成 | MIT | 服务 |
| [github.com/tx7do/go-utils/copierutil](https://github.com/tx7do/go-utils/tree/7f5a9eca30e7539603c56c35aee9aa60b3901b67/copierutil) | `v0.0.8` | GoWind 字段复制封装 | MIT | 服务 |
| [github.com/tx7do/go-utils/crypto](https://github.com/tx7do/go-utils/tree/066d16cc611cec9eb50ac64806f3ceb227a4bd59/crypto) | `v0.0.2` | GoWind 保留加密辅助 | MIT | 服务 |
| [github.com/tx7do/go-utils/geoip](https://github.com/tx7do/go-utils/tree/10875a0265c91f84566dd11a6abdf291dc6458af/geoip) | `v1.1.8` | GoWind 保留 IP 归属辅助 | MIT | 服务 |
| [github.com/tx7do/go-utils/id](https://github.com/tx7do/go-utils/tree/594122bfb61f0f3d7ac01e006e3417fa436d6e1c/id) | `v0.0.6` | ID 辅助 | MIT | 服务 |
| [github.com/tx7do/go-utils/jwtutil](https://github.com/tx7do/go-utils/tree/4edbad8908f9f4a8a845741712559f87782d07d4/jwtutil) | `v0.0.3` | JWT 辅助 | MIT | 服务 |
| [github.com/tx7do/go-utils/mapper](https://github.com/tx7do/go-utils/tree/de36ab695dda6a8a3b1adcb0830518d302f78cc6/mapper) | `v0.0.3` | 模型映射 | MIT | 服务 |
| [github.com/tx7do/go-utils/password](https://github.com/tx7do/go-utils/tree/16b6a884f7f3cd1a0e529b4db7a2eccd354af020/password) | `v0.0.2` | 密码散列 | MIT | 服务 |
| [github.com/tx7do/go-wind-toolkit/protoc-gen-go-redact](https://github.com/tx7do/go-wind-toolkit/tree/5bb4931991b2f4f559cede7ff534227624835a95/protoc-gen-go-redact) | `v0.0.0-20260831125122-5bb4931991b2` | 生成敏感字段脱敏方法及其运行时 | Apache-2.0 | 服务 |
| [github.com/tx7do/kratos-authn](https://github.com/tx7do/kratos-authn/tree/356e3365ccc057795608c81e7b8bb2bf9092ada9) | `v1.1.11` | 认证身份抽象 | MIT | 服务 |
| [github.com/tx7do/kratos-authn/engine/jwt](https://github.com/tx7do/kratos-authn/tree/8dbdb1d9bf393efd543b7069d632700dbb2d152e/engine/jwt) | `v1.1.11` | JWT 认证引擎 | MIT | 服务 |
| [github.com/tx7do/kratos-authz](https://github.com/tx7do/kratos-authz/tree/1248d2f2b0b312f2de53dc3a0f0538acd5fdf875) | `v1.1.8` | 授权抽象 | MIT | 服务 |
| [github.com/tx7do/kratos-authz/engine/casbin](https://github.com/tx7do/kratos-authz/tree/dbf7f130fd464a13a036a578c5038aad4d0f610c/engine/casbin) | `v1.1.12` | Casbin 授权适配 | MIT | 服务 |
| [github.com/tx7do/kratos-authz/middleware](https://github.com/tx7do/kratos-authz/tree/dbf7f130fd464a13a036a578c5038aad4d0f610c/middleware) | `v1.1.13` | 授权中间件 | MIT | 服务 |
| [github.com/tx7do/kratos-bootstrap/api](https://github.com/tx7do/kratos-bootstrap/tree/73c769acfaf7d22fbf4c3d17bdb4525e35a0d980/api) | `v0.0.45` | 启动配置 protobuf 模型 | MIT | 服务 |
| [github.com/tx7do/kratos-bootstrap/bootstrap](https://github.com/tx7do/kratos-bootstrap/tree/f9a881a1e0b7d577aa7e998c481d133750d3145e/bootstrap) | `v0.1.17` | 服务启动与依赖装配 | MIT | 服务 |
| [github.com/tx7do/kratos-bootstrap/cache/redis](https://github.com/tx7do/kratos-bootstrap/tree/28be66c6172f15d08a1f5a50463a6fe2522ae7c8/cache/redis) | `v0.1.2` | Redis 客户端装配 | MIT | 服务 |
| [github.com/tx7do/kratos-bootstrap/logger](https://github.com/tx7do/kratos-bootstrap/tree/28be66c6172f15d08a1f5a50463a6fe2522ae7c8/logger) | `v0.1.3` | 日志装配 | MIT | 服务 |
| [github.com/tx7do/kratos-bootstrap/rpc](https://github.com/tx7do/kratos-bootstrap/tree/d20307d6dd914043c261d37a132e71b21b9acffd/rpc) | `v0.1.3` | RPC 客户端装配 | MIT | 服务 |
| [github.com/tx7do/kratos-bootstrap/transport/asynq](https://github.com/tx7do/kratos-bootstrap/tree/28be66c6172f15d08a1f5a50463a6fe2522ae7c8/transport/asynq) | `v0.0.7` | Asynq 启动配置 | MIT | 服务 |
| [github.com/tx7do/kratos-bootstrap/transport/sse](https://github.com/tx7do/kratos-bootstrap/tree/28be66c6172f15d08a1f5a50463a6fe2522ae7c8/transport/sse) | `v0.0.5` | SSE 启动配置 | MIT | 服务 |
| [github.com/tx7do/kratos-transport/broker](https://github.com/tx7do/kratos-transport/tree/f3c8d16d098db53f0b55601d5537c76beb51364d/broker) | `v1.3.3` | 消息 broker 抽象 | MIT | 服务 |
| [github.com/tx7do/kratos-transport/transport/asynq](https://github.com/tx7do/kratos-transport/tree/035b95cc82b583141c560a093f422f3509a8d183/transport/asynq) | `v1.3.14` | Asynq transport | MIT | 服务 |
| [github.com/tx7do/kratos-transport/transport/sse](https://github.com/tx7do/kratos-transport/tree/a695baf9a4babfee13a057072fb2b1fed4842d62/transport/sse) | `v1.3.8` | SSE transport | MIT | 服务 |
| [go.einride.tech/aip](https://github.com/einride/aip-go/tree/688b95e81d68b5cadd41fd03aa5f0ed56e2a1996) | `v0.86.3` | API 过滤/AIP 语义辅助 | MIT | 服务 |
| [go.opentelemetry.io/otel/trace](https://github.com/open-telemetry/opentelemetry-go/tree/58db4c898f5b5594f8ba78f156475bf48486e2f2/trace) | `v1.46.0` | 链路上下文 | Apache-2.0 | 服务 |
| [golang.org/x/crypto](https://go.googlesource.com/crypto/+/86efde54dc7069251a8b007026c500d28e4239ce) | `v0.56.0` | HKDF/密码学辅助 | BSD-3-Clause | 服务 |
| [golang.org/x/net](https://go.googlesource.com/net/+/acc78e0d2b2c855c0c4fbdcfe5f42a9e3d0f9778) | `v0.58.0` | publicsuffix 等网络辅助 | BSD-3-Clause | 服务 |
| [google.golang.org/genproto](https://github.com/googleapis/go-genproto/tree/f8649ddbbfe6e76f58061029cf4e6a13f77a23bf) | `v0.0.0-20260908043556-f8649ddbbfe6` | Google 公共 protobuf 模型 | Apache-2.0 | 服务 |
| [google.golang.org/genproto/googleapis/api](https://github.com/googleapis/go-genproto/tree/f8649ddbbfe6e76f58061029cf4e6a13f77a23bf/googleapis/api) | `v0.0.0-20260908043556-f8649ddbbfe6` | Google API 注解/HTTP 模型 | Apache-2.0 | 服务 |
| [google.golang.org/grpc](https://github.com/grpc/grpc-go/tree/030ee8becb20ce4315d6bf2dfa26bdd876169dc4) | `v1.83.2` | gRPC 运行时 | Apache-2.0 | 服务 |
| [google.golang.org/protobuf](https://go.googlesource.com/protobuf/+/cdd4c5f7406e82462949c7a65defa9f3029c162d) | `v1.36.12` | protobuf/protojson 运行时 | BSD-3-Clause | 服务 |
| [modernc.org/sqlite](https://gitlab.com/cznic/sqlite/-/tree/722282f38b49191a4e24569eeac960bc033bd8f0) | `v1.58.0` | SQLite 仓储测试夹具 | BSD-3-Clause；内含 SQLite public domain、sqlite-vec MIT | 开发/辅助 |

`miniredis`、Moby API、testify、testcontainers 和 SQLite 用于测试；`shopspring/decimal` 已被 `pkg/money` 使用，但尚不可从两个服务入口到达。不能删掉这些版本，也不能把它们都列成当前服务链接依赖。`modernc.org/sqlite` 除根 BSD-3-Clause 外，保留 `LICENSE-SQLITE`（public domain）及 `LICENSE-SQLITE_VEC`（MIT），不把整个模块压缩成单一许可。

Atlas 仅使用源码 Go 库；实际链接包和许可已在 [决策 0004](0004-atlas-migrations.md) 分模块列出。**`github.com/hashicorp/hcl/v2 v2.24.0` 为 MPL-2.0**，虽然是间接依赖，必须单独保留许可并履行相应源文件义务，不随 Atlas 统一写 Apache-2.0；官方 [v2.24.0 LICENSE](https://github.com/hashicorp/hcl/blob/v2.24.0/LICENSE)。Atlas 库依赖包含 mysql/sqlite 驱动包不代表项目支持这些数据库；当前业务库为 PostgreSQL。

本次模块图有 413 项（主模块 1、外部模块 412），其中直接 63、间接 349；go.mod 显式 require 为 214 项（直接 63、间接 151），`replace` 为 0。完整图比 go.mod 显式 indirect 多是 Go 模块图解析结果，不能省略。完整机器导出记录 Path/Version/Sum/GoModSum/Replace；校验所有下载模块的命令为 `go -C backend mod verify`。`go.sum` 和机器清单共同覆盖传递模块及校验值，不声称所有图中模块都已实际链接或全部按直接模块审过许可。发行阶段需按实际二进制 `go version -m` 与许可证文件再次核对；本次 63 项许可文件名和 SHA-256 保留在 `docs/versions/go-direct-audit.json`。

M3-02 新增独立 `cdn-go/agent` 模块，Go 仍为 `1.26.4`，唯一仓库替换为 `cdn-go v0.0.0 => ../backend`，只引用公开协议及 crypto 包，不跨 `internal`。直接外部依赖复用既有精确版本：UUID `v1.6.0`、gopsutil/v4 `v4.26.6`、go.yaml.in/yaml/v3 `v3.0.5`、protobuf `v1.36.12`；没有新增大型依赖。Agent 自有 go.mod/go.sum 与 [Agent 完整模块图](../versions/agent-go-modules.json) 一并锁定；当前图 248 项（含两个仓库模块），逐项列版本、已观察校验值及许可文件散列。图中未下载归档的条目保持 graph-only，不宣称全部已链接。

Agent 库存用 `python3 scripts/export-version-inventory.py --agent-only --output /absolute/new-directory` 离线导出候选，人工核对后复制。固定 Go 1.26.4 的 `go mod verify` 会把非域名本地替换 `cdn-go` 当作缓存归档而报缺少 ziphash；导出器仅在缓存核验时使用包含 Agent、backend 的临时工作区，将两个仓库模块识别为源码根，外部归档继续真实核验。模块图、正常构建和测试保持 `GOWORK=off` 的独立模块语义；不为本地源码编造校验和，不提交根 go.work。Agent 的 CGO=0 Linux/amd64 构建、vet/lint/race/真实进程验收已接入根门禁和 CI。

## 4. 代码生成与门禁工具

安装入口为 `make tools`，版本正确且缓存验证通过时跳过；`scripts/install-generation-tools.sh` 中 Go 工具以固定模块版本安装并由 Go module checksum 验证，protoc 使用四平台官方 SHA-256，golangci-lint 使用独立安装脚本的四平台 SHA-256。`docs/versions/generators.json` 保存二进制 buildinfo（含工具自身传递依赖），不把后端 go.mod 当成所有工具的依赖锁。

| 工具 | 精确版本 | 用途/官方来源/许可 |
| --- | --- | --- |
| protoc | `33.2` | protobuf 编译；[官方发布](https://github.com/protocolbuffers/protobuf/releases/tag/v33.2)，BSD-3-Clause，发布 zip 与 LICENSE |
| Buf | `1.72.0` | STANDARD proto lint/生成；[bufbuild/buf](https://github.com/bufbuild/buf/tree/v1.72.0)，Apache-2.0 |
| gow | `v1.0.2-0.20260831125122-5bb4931991b2` | GoWind 生成装配；[gowind 子模块](https://github.com/tx7do/go-wind-toolkit/tree/5bb4931991b2/gowind)，MIT |
| Ent generator | `v0.14.6` | schema 生成，版本与 Ent 运行时一致；Apache-2.0 |
| protoc-gen-go | `v1.36.11` | Go protobuf 生成；[protobuf-go](https://github.com/protocolbuffers/protobuf-go/tree/v1.36.11)，BSD-3-Clause；与运行时 `v1.36.12` 区分 |
| protoc-gen-go-grpc | `v1.6.2` | gRPC 生成；[grpc-go](https://github.com/grpc/grpc-go/tree/cmd/protoc-gen-go-grpc/v1.6.2)，Apache-2.0；与运行时 `v1.83.2` 区分 |
| protoc-gen-go-http / errors | 均 `v2.0.0-20251205160234-b9fab9a5a5ab` | [Kratos 插件](https://github.com/go-kratos/kratos/tree/b9fab9a5a5ab/cmd)，MIT |
| protoc-gen-validate | `v1.3.3` | PGV Validate 生成，Apache-2.0；请求中间件继续使用同一 Validate 规则 |
| protoc-gen-go-redact | `v0.0.0-20260831125122-5bb4931991b2` | [脱敏插件](https://github.com/tx7do/go-wind-toolkit/tree/5bb4931991b2/protoc-gen-go-redact)，Apache-2.0 |
| gnostic / protoc-gen-openapi | `v0.7.1` | [gnostic](https://github.com/google/gnostic/tree/v0.7.1)，Apache-2.0；内嵌接口同步文档，不开放 Swagger UI |
| protoc-gen-typescript-http / protoc-gen-common | 均 `v0.0.0-20260930120145-e3d2a3635e9c` | [GoWind TS 插件](https://github.com/tx7do/go-wind-toolkit/tree/e3d2a3635e9c)，MIT；两子模块固定同一提交，构建副本保留上游 sibling replace，不改后端依赖 |
| 本地 TS protojson 适配器 | 本仓库源文件散列 | `backend/tools/protoc-gen-typescript-http-json/`，int64/string、protojson 语义；缓存身份包含 *.go、go.mod/go.sum 与编译器版本/平台，随源码审核 |
| golangci-lint | `2.14.0` | [官方发布](https://github.com/golangci/golangci-lint/releases/tag/v2.14.0)，发布实物 LICENSE 为 GPL-3.0；仅开发门禁，保留 backend/.golangci.yml，不调整规则。官方二进制 buildinfo Go `1.27.0` 不等于项目编译器升级 |

适配器本次 `main.go` SHA-256 为 `f45fd26a6f19b5d23e9147352ebfae294f20bcd0c64273a5acd568594d14aa44`，`main_test.go` 为 `5a7de45156a7fa9feb2384573045aadbd16ad022d4e677b4a74de5ac639118f3`。生成文件不手改；`scripts/check-generated.sh` 重新生成后无差异才算通过。protoc/lint 全平台下载散列由安装脚本及总清单的文件散列一起覆盖，禁止只记工具显示版本。

## 5. 前端精确解析值

根 package.json 的范围不是实际版本来源。`pnpm-workspace.yaml` 的 catalog 固定 Vue `3.5.13`、TypeScript `5.6.3`、vue-tsc `2.1.10`；`pnpm-lock.yaml` 和 `docs/versions/frontend-packages.json` 覆盖全部 workspace importers、直接/间接包、peer 组合与 integrity。下表来自锁文件和已安装 package.json；同一库存在多个已锁版本时全部保留，不能为表格整齐顺手升级或去重。

| 组件 | 精确版本 | 用途 | 官方源码/许可 |
| --- | --- | --- | --- |
| Vue | `3.5.13` | 门户 UI 运行时 | [vuejs/core](https://github.com/vuejs/core)，MIT |
| TypeScript | 主工具 `5.6.3`；传递包 `5.4.2` | 类型检查/编译 | [microsoft/TypeScript](https://github.com/microsoft/TypeScript)，Apache-2.0 |
| vue-tsc | `2.1.10` | Vue 类型检查 | [vuejs/language-tools](https://github.com/vuejs/language-tools)，MIT |
| Ant Design Vue | `4.2.6` | 管理门户组件 | [vueComponent/ant-design-vue](https://github.com/vueComponent/ant-design-vue)，MIT |
| Pinia / Vue Router / Vue I18n | `2.2.2` / `4.6.4` / `10.0.8` | 状态/路由/国际化 | [pinia](https://github.com/vuejs/pinia)、[router](https://github.com/vuejs/router)、[vue-i18n](https://github.com/intlify/vue-i18n)，MIT |
| Axios | `1.7.9` | HTTP 请求 | [axios](https://github.com/axios/axios)，MIT |
| VXE PC UI / VXE Table | `4.18.1` / `4.21.5` | 表格与交互组件 | [x-extends](https://github.com/x-extends)，MIT |
| Tailwind CSS | `3.4.19` | CSS 构建 | [tailwindcss](https://github.com/tailwindlabs/tailwindcss)，MIT |
| Vite | 主构建 `6.4.3`；传递包 `5.4.11` | 门户构建/dev server | [vite](https://github.com/vitejs/vite)，MIT |
| Vite Vue / Vue JSX 插件 | `5.2.1` / `4.1.1` | SFC/JSX 处理 | [vite-plugin-vue](https://github.com/vitejs/vite-plugin-vue)，MIT |
| Rollup | `4.63.1`、`4.28.0`、`2.80.0` | 构建链打包 | [rollup](https://github.com/rollup/rollup)，MIT |
| Turbo | `2.10.12` | monorepo 任务调度 | [turborepo](https://github.com/vercel/turborepo)，MIT |
| Vitest / Vue Test Utils / happy-dom | `2.1.8` / `2.5.0` / `15.11.7` | 单测和 DOM 测试 | [vitest](https://github.com/vitest-dev/vitest)、[test-utils](https://github.com/vuejs/test-utils)、[happy-dom](https://github.com/capricorn86/happy-dom)，MIT |
| ESLint | `9.39.5` | TS/Vue lint | [eslint](https://github.com/eslint/eslint)，MIT |
| Prettier | 主工具 `3.9.6`；传递包 `2.8.8` | 格式校验 | [prettier](https://github.com/prettier/prettier)，MIT |
| Stylelint | `16.26.1` | 样式校验 | [stylelint](https://github.com/stylelint/stylelint)，MIT |
| Playwright/test/core | 均 `1.63.0` | 浏览器集成测试 | [microsoft/playwright](https://github.com/microsoft/playwright)，Apache-2.0 |
| Chromium / headless shell | revision `1243`，浏览器 `153.0.8010.12` | 本项目 Playwright 实际浏览器 | playwright-core 的 `browsers.json` 固定 revision；[Chromium](https://www.chromium.org/) BSD 主许可加第三方许可，不能套用 Playwright 的 Apache 许可 |

npm 包许可标识来自固定包 package.json，对应实际包中的 LICENSE/NOTICE 仍须随发行场景核对；全图不以 MIT 一概而论。Playwright 同包声明的 Firefox/WebKit 等不是本项目已测试浏览器。Node `.node-version` 已与实际 `24.12.0` 对齐，避免使用上游残留 `20.14.0`。前端依赖安装使用 `pnpm install --frozen-lockfile`，不得在检查时重写锁文件。

## 6. OpenResty 原生栈、测试工具和补丁

运行包版本 `1.31.1.1-cdn.1`（2026-12-24 起为 `-cdn.2`，增加 `--with-http_slice_module`），目标固定 `linux/amd64`、通用 x86-64 ISA，构建宿主最低 glibc 2.28 容器。源码 URL、源码 SHA-256、签名、公钥指纹见 `edge/deps.lock.json`；编译开关见 `edge/build/build.sh`，构建镜像与六系统镜像见 `edge/images.lock.json`。M0-09 两次独立干净构建得到同一包 SHA-256 `a4c40e75169223a74dc3a2b6e372e4aca2bff48ac28d5f6c0f8996283d0b0889`；后续只有输入散列和产物 SHA 均匹配才复用。

| 组件 | 精确版本/提交 | 用途/许可/官方来源 |
| --- | --- | --- |
| OpenResty / NGINX | `1.31.1.1` / `1.31.1` | 反向代理运行包；[OpenResty](https://openresty.org/en/download.html)、[NGINX](https://nginx.org/)，BSD-2-Clause 主许可，随包第三方模块分别核对 |
| LuaJIT | `2.1-20260415` | OpenResty bundle 中的 LuaJIT，静态链接 NGINX；[OpenResty LuaJIT](https://github.com/openresty/luajit2)，MIT，COPYRIGHT 含内置许可 |
| libinjection | `4.0.0` / `211782219663f889f471650150df12b623c5766e` | SQLi/XSS FFI，动态共享库；[上游](https://github.com/libinjection/libinjection/tree/v4.0.0)，BSD-3-Clause，COPYING 已实物核对；GitHub 验证签名 tag 对象，源码归档另核 SHA；没有声明 codeload 归档具有独立 PGP 签名 |
| OpenSSL | `3.5.9` | TLS 与 ClientHello 数据；[官方发布](https://github.com/openssl/openssl/releases/tag/openssl-3.5.9)，Apache-2.0，源码 SHA 与 GPG 签名 |
| PCRE2 | `10.49` | 正则/JIT；[上游](https://github.com/PCRE2Project/pcre2/releases/tag/pcre2-10.49)，BSD-3-Clause WITH PCRE2-exception；内含 SLJIT 的 BSD-2-Clause 单列，源码 SHA 与 GPG 签名 |
| zlib | `1.3.2` | gzip 压缩；[官网](https://zlib.net/)，Zlib 许可，源码 SHA 与 GPG 签名 |
| ngx_lua / stream_lua | `0.10.31rc5` / `0.0.19rc4` | HTTP/stream Lua 模块，BSD-2-Clause；随 OpenResty bundle 固定 |
| resty-core / cjson | `0.1.34rc3` / `2.1.0.17` | Lua FFI 基础/cjson；分别 BSD-2-Clause/MIT，随 bundle 固定 |
| LuaRocks | `3.12.2` | 仅开发工具安装；[官方](https://luarocks.org/releases/)，MIT；源码 SHA 固定 |
| busted / luacheck | `2.2.0-1` / `1.2.0-1` | 不依赖 NGINX 的 Lua 单测/静态检查，MIT；`edge/test/rocks.lock` |
| 其余 rock | luafilesystem `1.9.0-1`、luasystem `0.7.1-1`、dkjson `2.11-1`、say `1.4.1-3`、lua_cliargs `3.0-2`、luassert `1.9.0-1`、lua-term `0.8-1`、penlight `1.15.0-1`、mediator_lua `1.1.2-0`、argparse `0.7.2-1` | 全部固定 rockspec 声明 MIT/MIT-X11，源码与 rockspec 的 URL/SHA 均在 `edge/test/rocks.lock`，实物许可各自保留；仅开发验证 |

46 个 bundle 目录（45 个源码组件和 pod 文档）的完整树散列/版本在 `edge/bundled-components.lock.json`，包括 lrucache、resty-openssl、resty-redis 及所有其他模块，不以表中重点项替代。运行包许可收集结果为 `docs/validation/M0-09-licenses.json`（53 组、59 个许可文件），详细解释见决策 0005。libgcc 静态链接时保留 GCC 运行库例外；外部 DT_NEEDED 仅基线 glibc 组件，不打包宿主 glibc。M0-09 ELF 检查：NGINX 最高 GLIBC_2.28，LuaJIT/libinjection 最高 GLIBC_2.14。

### 6.1 升级 OpenSSL/OpenResty 时必须重新确认的四个补丁

补丁原文、下列 SHA、源码版本与测试都属于构建输入。每次升级 OpenSSL 或 OpenResty，四项都要重新审查必要性、上游是否已修复、接口/ABI 是否变化；不得仅因 patch 还能应用就判定兼容。应用必须 fuzz=0，不得静默更改或删除补丁。

| 补丁 | 当前对应版本与作用 | SHA-256 | 必须重跑的验证 |
| --- | --- | --- | --- |
| `openresty-clienthello-ffi.patch` | OpenResty `1.31.1.1`、ngx_lua `0.10.31rc5`；在 ClientHello 阶段暴露原始字段 FFI | `8ea39c1be6092503aef1d777d44315b4800e4da08e5c75d04d39094f365954a1` | `TestM009Runtime/.../JA3_raw_order_GREASE_unknown_fragmentation`、`TLS12_TLS13_resumption`，含 reload 后重测 |
| `openssl-clienthello-raw.patch` | OpenSSL `3.5.9`；按线序保留原始扩展，包含标准公开 API 会丢失的未知扩展，保证 JA3 输入完整 | `d2e36fe4df61d1b284ae8da5034cf58662606d58d2bd6891041a7e5a17396cd1` | 上述 JA3/TLS 子测试及 `edge/test/unit/fingerprint_spec.lua`：未知扩展 65000、顺序、GREASE、TLS1.2/1.3、会话恢复、分片、畸形长度、超过 128 项 cipher list；预期来自独立 Go 原始字节解析器 |
| `openresty-static-luajit.patch` | OpenResty `1.31.1.1`、LuaJIT `2.1-20260415`；静态链接与移除绝对 RPATH | `9473928a135f35cf0427319c02bf2c6ee8f672f713734c5a2fed1ee785ef27db` | `edge/build/verify-elf.sh`、六系统 `TestM009Runtime` 的 `FFI_binary_lengths`、TLS、reload/退出；检查无绝对 RPATH 和新增 DT_NEEDED |
| `zlib-recursive-make.patch` | zlib `1.3.2`、OpenResty `1.31.1.1`、GNU make `4.2.1`；正确传递递归 make jobserver，避免子构建文件描述符错误 | `259936ede149e2f1edb86410989e676a2d050bf2937f7cdcd57b5198594ed180` | `python3 edge/build/runtime.py --rebuild` 的真实完整并行构建、可复现归档和六系统 `TestM009Runtime`；命中旧缓存不能替代该补丁重建验证 |

FFI 对照工具 `injection-oracle` 使用相同锁定 libinjection 源码和固定 GCC，Go TLS 驱动使用 Go `1.26.4`。实际测试入口为 `backend/internal/integration/edge/runtime_test.go` 的 `TestM009Runtime`；包含 NUL 的精确字节长度、SQLi/XSS、TLS1.2/1.3、JA3、reload 和 graceful quit。缓存负向测试为 `test_m009_bad_cached_source_is_not_replaced_or_downloaded`、`test_m009_cache_rejects_stale_missing_and_corrupted_artifacts`。这些测试与 `make check-full` 一起构成升级门禁，模拟环境通过不产生真实性能结论。

## 7. 数据库、队列、日志和测试镜像

| 组件 | 固定版本 | 用途/许可/校验 |
| --- | --- | --- |
| PostgreSQL | `17.11-alpine` | 开发/集成测试数据库，主控与授权中心独立库；[官方](https://www.postgresql.org/)、[PostgreSQL License](https://www.postgresql.org/about/licence/)。精确 amd64/arm64 摘要在 `deploy/dev/images.lock.json` |
| Redis | `7.2.16-alpine` | 队列/缓存测试；[7.2.16 COPYING](https://github.com/redis/redis/blob/7.2.16/COPYING) 为 BSD-3-Clause，不能套用较新主版本许可；同一镜像锁固定平台子清单 |
| Testcontainers Ryuk | `0.14.0` | 测试容器清理；[上游](https://github.com/testcontainers/moby-ryuk)，Apache-2.0；Testcontainers `0.44.0` 使用此固定 tag，`scripts/check-test-images.py` 先核对锁定摘要，缺少时只拉锁 digest 再打本地 tag，已有冲突失败，不覆盖 |
| Elasticsearch | `9.5.4` | 单节点 TLS 探针；[官方发行](https://www.elastic.co/downloads/elasticsearch)，官方镜像内许可证 ELv2，LICENSE SHA `48255018b41fc0e965b1115af7e6779bc218bb8a6747d561da800d5022622aa2` |
| Filebeat | `9.5.4` | 真实三流写入；[官方发行](https://www.elastic.co/downloads/beats/filebeat)，实物许可证为 Elastic License Agreement（Posted Date 2018-04-20），LICENSE SHA `7266712b8f919cb2cce1796767d79b987a948033a94b0b138bd5a60abe6710ec`，不能误记 Apache-2.0 或 ELv2 |

ES/Filebeat 的 amd64 和 arm64 子清单均由 `deploy/dev/es-probe/images.lock.json` 固定。本机 ES 使用原生 arm64，CI 使用 amd64；OpenResty 六系统仍全部 linux/amd64。ES 构建提交 `9170df19cae1adb107b7b489b4d82dec66d7a337`，内含 JVM `26.0.2`；Filebeat 构建提交 `ccdfcad1de773e22e494089f508162c52b027ee2`，构建 Go `1.26.7`，这些内含版本不改变本项目 Go 工具链。

最终节点 API Key 为 cluster `monitor`，精确三个数据流 `cdn-access`、`cdn-stream-access`、`cdn-waf` 的 `create_doc`；两次 403、权限退路与真实正负验证见 [决策 0006](0006-es-filebeat.md)。M0 使用官方镜像验证；将来原生 linux-x86_64 包必须取同版本官方 tar.gz 与官方 SHA-512（有签名时同时验证），核对后写安装锁；当前未下载/校验的原生包不虚构散列、不复用镜像摘要代替 tar 校验。ELK 不由本项目重打包发行。

## 8. 六发行版系统组件边界

镜像摘要与 `--platform linux/amd64` 由 `edge/images.lock.json` 固定；以下是该摘要的实物包查询，不是客户机器必须升级到这些补丁版。完整原始输出见 `docs/versions/system-packages.json`。

| 镜像实物系统 | glibc | tar | gzip | coreutils | CA / systemd |
| --- | --- | --- | --- | --- | --- |
| Ubuntu 22.04.5 | `2.35` | `1.34+dfsg-1ubuntu0.1.22.04.6` | `1.10-4ubuntu4.2` | `8.32-4.1ubuntu1.4` | CA、systemd 未安装 |
| Ubuntu 24.04.5 | `2.39` | `1.35+dfsg-3ubuntu0.4` | `1.12-1ubuntu3.2` | `9.4-3ubuntu6.3` | CA、systemd 未安装 |
| Debian 12 | `2.36` | `1.34+dfsg-1.2+deb12u1` | `1.12-1` | `9.1-1` | CA、systemd 未安装 |
| Debian 13.7 | `2.41` | `1.35+dfsg-3.1` | `1.13-1+deb13u1` | `9.7-3` | CA、systemd 未安装 |
| Rocky Linux 9.8 | `2.34` | `1.34-11.el9` | `1.12-1.el9` | coreutils-single `8.32-40.el9` | CA `2025.2.80_v9.0.305-91.el9`；systemd 未安装 |
| AlmaLinux 9.8 | `2.34` | `1.34-13.el9_8` | `1.12-2.el9_8` | coreutils-single `8.32-41.el9_8.1` | 同上 CA；systemd `252-67.el9_8.6.alma.1` 已安装，但未作为 PID 1 验证 |

六镜像均未安装 ipset、iptables、nftables。dpkg 的 ca-certificates 空版本项不算已安装。RPM 的 `curl`/`coreutils` 包名未安装不等于没有可执行文件，发行版可提供 `curl-minimal`/`coreutils-single`；已只读核对 Rocky 的 curl-minimal `7.76.1-40.el9` 和 Alma 的 `7.76.1-40.el9_8.7`；coreutils-single 版本见上表，实际提供包已追加机器库存。glibc 主许可 LGPL-2.1-or-later（部分文件另有许可），GNU tar/gzip/coreutils GPL-3.0-or-later，systemd LGPL-2.1-or-later 为主并含其他许可；CA bundle 含 Mozilla 信任数据等组件，实际许可由发行版源码包/copyright 提供。上述工具由宿主发行版供应，不随 OpenResty 运行包携带。

M9 原生安装必须选择当时已核对的六发行版仓库包版本并记录包校验、许可、兼容范围，核验 systemd、ipset、iptables/nftables、CA、curl、tar/gzip、SHA-256 工具；安装器不得因这里的容器边界宣称真实系统安装验收通过。当前兼容结论仅覆盖固定镜像内运行包启动/FFI/TLS/JA3/reload。

### M1-09 授权中心原生安装输入

授权中心的独立原生安装入口为 `deploy/license/`。[packages.lock.json](../../deploy/license/packages.lock.json) 固定 PostgreSQL **17.11** 和 Redis **7.2.16**，与本地数据库测试使用的服务版本一致，没有升级组件。原生包由制品准备机从 PGDG/Redis 官方源收集并核验源签名/摘要，精确到包名、含 epoch 的版本、架构和 SHA-256 的完整递归依赖清单放入每个发行制品的 `packages.json`；依赖归档自身和静态服务二进制再由 Ed25519 清单签名。安装前逐包验 SHA、实际原生包元数据，安装后验证服务器版本；APT 禁止下载、DNF 关闭仓库，缺包或不一致直接失败。安装器不使用默认仓库的浮动版本或替换实现。

安装工具最低 **Python 3.9**（标准库，无 pip 包）和系统 **OpenSSL 3.x**，以涵盖 RHEL 9 系的默认 Python；这不改变构建/开发门禁 Python 3.10 的最低要求，也不是已安装 Go 服务的运行依赖。Python 为 PSF 许可，OpenSSL 3 为 Apache-2.0；具体解释器/OpenSSL/systemd/包管理器的发行版补丁版本、原生包许可证与 SBOM 随 M9 实装清单记录，不以本机 OpenSSL 3.6.3 代替六系统证据。验签使用 [OpenSSL pkeyutl](https://docs.openssl.org/3.0/man1/openssl-pkeyutl/) 的 Ed25519 raw-input 操作，并严格检查公钥类型；Go 签名→独立 OpenSSL 安装器验签有自动化互操作测试。

`package.py` 仅接受本地已核验输入，输出 trial 清单、归档、二进制和公钥；不输出私钥、不发布 stable。真实六系统 systemd 安装/升级/卸载 **未运行，M9 发行门禁**。脚本/模板/服务版本锁进入总库存，但本次不声称已经收集或安装六系统全部原生依赖包。完整契约和准备方式见 [安装说明](../../deploy/license/README.md)。

## 9. 性能脚手架版本

`edge/bench/versions.lock` 固定 [wrk 4.1.0](https://github.com/wg/wrk/tree/7594a95186ebdfa7cb35477a8a811f84e2a31b62)，提交 `7594a95186ebdfa7cb35477a8a811f84e2a31b62`，源码 SHA-256 `6fa1020494de8c337913fd139d7aa1acb9a020de6f7eb9190753aa4b1e74271e`。LICENSE 实物是 **Modified Apache 2.0 License 2.0.1**（额外 4e 条款：重大修改需改名），不能简称 Apache-2.0。其内含 LuaJIT `2.1.0-beta3`（MIT）和 OpenSSL `1.1.0g`（OpenSSL/SSLeay 双许可）单独锁 SHA，与线上运行包的 LuaJIT/OpenSSL 分开。

`edge/bench/build-wrk.sh` 将使用 M0-09 固定 GCC 构建镜像、固定 `VER=4.1.0` 和 `make -j2`；`build-no-lua.sh` 将使用相同源码/C 库/优化参数但明确禁用 HTTP Lua、Lua upstream 和 stream Lua，保留 stream 其他配置，以 nginx -V、nm/readelf 证明区别。两者默认只展示计划，M0-11A 尚未构建/压测；源码下载和散列核对不能当作性能验证。三台机器信息、CC worker/CPU 亲和以及监测工具版本由 M0-11B 批准时实测入报告；不为尚未提供的机器填写数值。方法见 [决策 0007](0007-benchmark-method.md)。状态仍为“脚手架完成，真实基线待批准”，M0-11 不勾选，M0-11B 必须在 M3 前完成。

## 10. 后续接入组件

以下均为规格已选择、后续才接入的组件，本次下载源代码/数据并核验版本、许可、sum/hash，没有加入业务 go.mod、没有执行下载的代码或集成验证。全部 commit、模块 sum、zip/许可 SHA、数据头/时间和来源在 `docs/versions/future-components.json`。目标 linux/amd64，开发 darwin/arm64；平台声明是后续目标，不是已完成适配。

| 组件 | 固定版本/提交 | 用途、许可与来源 | 首次接入 |
| --- | --- | --- | --- |
| go-elasticsearch/v9 | `v9.5.2` / `3057ff1608d6fb9b88efe1f550dfd953b720c0d0` | ES 9.5 SDK；[源码/Apache-2.0 LICENSE](https://github.com/elastic/go-elasticsearch/blob/3057ff1608d6fb9b88efe1f550dfd953b720c0d0/LICENSE)，Go 最低 1.25；与 ES `9.5.4` 同 minor，集成仍待验证 | M3-06/07、M8 |
| lego/v5 | `v5.5.2` / `452dc82113609488fb680acf8fc72712b1794f8d` | ACME/DNS-01；[源码/MIT LICENSE](https://github.com/go-acme/lego/blob/452dc82113609488fb680acf8fc72712b1794f8d/LICENSE)，Go 最低 1.26.0；未访问真实 DNS/ACME | M6-06 |
| ip2region Go binding | `v0.0.0-20260901011515-c1a1fc7d5941` / `c1a1fc7d5941760db3f8431dc05c48cf7f0e30a1` | 离线 Geo；[binding LICENSE.md](https://github.com/lionsoul2014/ip2region/blob/c1a1fc7d5941760db3f8431dc05c48cf7f0e30a1/binding/golang/LICENSE.md) 为 Apache-2.0 OR MIT，按规格选择 Apache-2.0 并保留完整声明；Go 最低 1.18。仓库 `v3.18.0` 不是 Go `/v3` 模块 tag，使用真实子模块 pseudo-version | M3-02、M7-01/05 |
| garble | `v0.17.0` / `39c484d3007e9a608ac8692dab0b9bb5f71dfc2a` | 发行混淆工具；[BSD-3-Clause LICENSE](https://github.com/burrowers/garble/blob/39c484d3007e9a608ac8692dab0b9bb5f71dfc2a/LICENSE)，Go 最低 1.26.2；选择支持项目 Go 1.26 的版本，未做混淆构建 | M9-04/05 |
| ip2region IPv4 / IPv6 xdb | 同一仓库 `v3.18.0`、上述完整提交；发布于 `2026-09-08` | [IPv4](https://raw.githubusercontent.com/lionsoul2014/ip2region/c1a1fc7d5941760db3f8431dc05c48cf7f0e30a1/data/ip2region_v4.xdb)、[IPv6](https://raw.githubusercontent.com/lionsoul2014/ip2region/c1a1fc7d5941760db3f8431dc05c48cf7f0e30a1/data/ip2region_v6.xdb)，公开仓库数据采用其 Apache-2.0 OR MIT，选择 Apache-2.0；schema 3，生成时间分别 `2026-08-28T04:43:01Z` / `2026-08-14T05:38:41Z` | M3-02、M7-01/05 |
| IPtoASN combined IPv4/IPv6 | `snapshot-2026-10-04T14:37:49Z` | [官方数据地址](https://iptoasn.com/data/ip2asn-combined.tsv.gz)，[官方许可声明](https://iptoasn.com/) 为 [PDDL-1.0](https://opendatacommons.org/licenses/pddl/1-0/)，不随 SDK 许可；官方说明每小时更新 | M3-02、M7-01/05 |

IPv4 xdb SHA-256 `8e31bbdccb5bf21028af10592d4312ec975da0bffa108c0c5d862a12190f9ad3`，IPv6 xdb `939f6b46bd2b8bec3cf7c5ceb8ba782266ae9b1f35b5ba7916700dec0b7506ed`，同时核对固定提交 git blob 和数据头。IPtoASN gzip SHA-256 `ad7e82d36e00b8b7335690a39733c988cbb1363ab469f05b2694e39250fad0f1`，解压内容 `48cdcd28efdce4b4c288b38697bdf032a8f9317e203d65753e96bf66e4adb19a`，共 721997 行，已核验 gzip 与全部 TSV 范围。上游 country 含 `None`/`Unknown`，首次接入须定义未知值处理，不编造 ISO 国家码。

IPtoASN 官方 URL 是可变地址，不能保证未来重取历史字节。本次快照留在被忽略的 `dist/validation/M0-12/sources/ip2asn-combined.tsv.gz`，首次接入前保存到版本化制品库；以后同 URL 得到不同 SHA 是新数据版本，必须重新核验/审批锁值，不能覆盖已锁字节。ip2region 更新也由主控按审核后的 commit+SHA 发布制品。Agent 校验成功才声明对应 geo capability，缺失/无效时按 R-CC-06 降级；M0 不接入真实节点分发。大数据和二进制不提交 Git，只提交来源、散列、许可与验证记录。

## 11. 库存维护与验证

锁文件覆盖关系：`docs/versions.lock.json` 记录本文和所有输入散列；`docs/versions/go-modules.json` 为完整 Go 图；`frontend-packages.json` 为 npm 包图；`generators.json` 为生成工具 buildinfo；`system-packages.json` 为六镜像实物包输出；`future-components.json` 为未接入组件。`backend/go.mod`/`go.sum`、前端 package/workspace/lock、安装脚本、全部原生源码/镜像/RPM/rock/bench 锁仍是可执行来源，不存在只更新本文就改变版本的通道。

重新生成到新/空的绝对目录，人工审阅差异后才更新已提交清单与总锁；导出器离线读取当前已安装 Go/pnpm/buildinfo 和固定 YAML `2.6.1`，不会安装依赖、覆盖已有锁或把检查变成自动升级：

```sh
python3 scripts/export-version-inventory.py --output /absolute/new-empty-directory
go -C backend list -m -json all
go -C backend mod verify
pnpm --dir frontend/admin/vue-vben list -r --depth Infinity --json
scripts/check-versions.sh
make tools
make check
make check-full
git diff --check
```

M0-12 消除旧入口的浮动安装：上游 `backend/scripts/env/install_unix_dev.sh` 转至根 `make tools`；旧生产/PM2/SSE 镜像与 Windows 浮动安装入口明确报错，引导到固定开发工具或 M9 原生安装；旧 frontend build:docker 和 backend full_deploy/libs_only 入口退役，避免遗留脚本修改宿主路径。无调用入口的上游函数只保留参考。删除不再使用且浮动的 `frontend/admin/vue-vben/scripts/deploy/Dockerfile`、`backend/scripts/deploy/sse/Dockerfile`；版本检查枚举 Dockerfile，仅允许审核过的 backend/Dockerfile 和 edge/build/Dockerfile。开发 Dockerfile 固定 Go/Alpine 摘要和构建侧 CA，旧 compose 复用标准开发 compose，不是生产发行入口。生产发行仍由 `make build` 输出主控与授权中心二进制。CI runner 为 ubuntu-24.04、Actions 使用审核后的 commit SHA；CI 工具使用同一锁定来源。

日常门禁不编译模拟 OpenResty、不跑六系统/ES；缺少缓存明确“未运行（需 make check-full）”。M0-12 验收必须真实通过完整 `make check-full`（含六系统、FFI/JA3、ES/Filebeat），保存完整日志。任何未完成的测试均不得由本版本记录推断为通过。

### M2-04 用户端富文本净化复用

用户应用显式声明 `dompurify: 3.2.7`，与管理端使用同一个已锁定版本及 integrity。沿用清单中 `(MPL-2.0 OR Apache-2.0)` 的既有许可记录，发行继续保留其许可文件；未引入新的组件版本。锁文件只增加用户应用的 importer 引用，包及 peer snapshot 集合不变；同步用户 package.json、前端清单与版本锁的对应摘要。Go 模块、生成工具及其版本清单均不变。

Go/Node 的四平台官方发行件 URL 与官方 SHA256 元数据另列于 [host-toolchains.json](../versions/host-toolchains.json)。这些是官方 HTTPS 校验清单的读值，本轮未重下全部发行件，也未额外完成 Node PGP 签名验证，不把元数据查询写成签名验证成功。宿主 Git/make/curl/tar/gzip/unzip/shasum 的实测输出与 Node 内含 V8/OpenSSL/libuv 等版本见 [host-utilities.json](../versions/host-utilities.json)；它们是本轮环境证据，不要求其他宿主匹配相同的系统包补丁号。Node 内含 OpenSSL 3.5.4 属于开发工具，与节点运行包的 OpenSSL 3.5.9 分列。
