# M3-10 本地最终通过数据复用

日期：2026-10-24。保留首轮两组本地通过数据、安装页续做的一组通过数据、WSL 四链路通过数据及本轮 WSL 联合链路的一组通过数据；M3-10 仍未完成，不是双真实 VM 验收材料。WSL systemd 证据单独标注环境。完整诊断日志单独保存在 `dist/validation/M3-10/`，失败日志不是保留数据集。

## 保留内容

私有根目录为 `frontend/admin/vue-vben/.cache/review/`，被 Git 忽略，不提交密钥/凭据/二进制/原始业务文件。

| 目录/服务 | 用途及约束 |
| --- | --- |
| `M3-10-openresty-final/` | `SUCCESS`、原 Agent 身份/本地密钥、版本 1 的已签配置包/计划、当前配置链接、owner/inode 记录、当前及历史日志、Linux 测试程序。`logs/error.log` 无 socket chmod 错误；旧 access 轮转文件在复用检查前后内容相同 |
| `M3-10-filebeat-final/` | `SUCCESS`、固定 9.5.4 原生程序、CA、0600 私有 `control.json`、`metadata.json`、原配置/registry/UUID/轮转日志。第一把节点 Key 已撤销；第二把用于原数据复用。禁止打印配置或 control 内容 |
| `M3-10-install-page-final/` | 安装页 `SUCCESS`、只含公开元数据的 `intent.json`、私有 `ui/` 原身份/信任/配置/二进制；真实签发意图 ID 1、区域 `9007199254741993`、测试版本 `1.10.0`，节点数 11。只保存令牌哈希，原令牌不落文件 |
| `M3-10-wsl-final/` | WSL 四链路 `SUCCESS`、`node-22.json` / `node-22001.json` 去敏收据、`materials.json`、`reuse-result.json`、真实签名三组件包及本机验证的原生依赖；私有 `ui/` 和两个独立库。原节点 ID 1/2、本轮消费意图保留；远端两节点与引导临时目录均已彻底卸载，不保存原安装令牌或节点明文凭据 |
| `M3-10-wsl-joint-final/` | 本轮初始化/发布回退/三流联合证据；独立库、专用 Redis、node 9331001/9331002、消费意图、配置历史、原始计时和 ES 受控集合。TEST ONLY 签名包中 Agent 为本轮修复版；与历史四链路包分别保存，不覆盖历史材料。最终状态须同时有 SUCCESS、两端 PURGED 收据及 reuse-result.json |
| `cdn-go-m306-es-es-1` 及既有卷 | 复用已有 TLS ES 的三预建流，不新建/删除历史索引。仅本轮 node `9310001`、请求前缀 `TEST_ONLY_M310_` 属于本数据；既有其他任务的数据保持 |
| `M3-10-private-access/` | 既有私有 SSH 凭据，不是测试数据；新授权 WSL 验证按环境中的私有文件路径读取，不清理、复制到数据集或提交 |

Filebeat 最终精确集合为：`cdn-access` 的 `TEST_ONLY_M310_access_1/4/5/6`，`cdn-stream-access` 的 `TEST_ONLY_M310_stream_2`，`cdn-waf` 的 `TEST_ONLY_M310_waf_3`，共六行。原 registry 重启复用后集合未增加。OpenResty 与 Filebeat 是两个隔离的本地夹具，不把两个目录冒充同一真实节点或虚拟机。

首轮 PostgreSQL 集成使用自动清理的临时容器/库。安装页续做在原共享 PG 容器内保留独立 `cdn_go_m310_page` / `cdn_go_m310_page_license`，由已停止的通过输入克隆；源库不改。主控克隆比源 M3-11 多 1 条安装意图，节点数同为 11；测试 API 和浏览器仅用克隆库。首次失败准备的本项克隆已删除，不保留重复库。

失败 OpenResty/Filebeat 候选目录、本轮失败 Filebeat Key 和对应命名空间文档均已定点清理；未 prune Docker，也未删除历史通过组、共享卷、运行包缓存或其他任务资料。

## 原数据复用命令

先在仓库根目录使用锁定 Go 工具链和既有 Docker 环境。OpenResty 夹具读取现有 `dist/edge/` 运行包和 `edge/images.lock.json` 锁定运行镜像；本机现有缓存应保持，不能把测试签名材料用于产品发行。

```bash
CDN_M310_REVIEW_DIR="$PWD/frontend/admin/vue-vben/.cache/review/M3-10-openresty-final" \
  go -C agent test -tags=integration -count=1 \
  -run '^TestM310RetainedLogRotation$' -v ./internal/apply
```

这条命令重用原身份/配置/日志，启动受控 OpenResty、请求原入口后停止；不重新运行创建数据集的 `TestM310RealLogRotation`，后者会建立新候选材料。

Filebeat 复用需要先启动已有 ES，助手会自动读取新映射端口，不把旧宿主端口写死：

```bash
docker start cdn-go-m306-es-es-1
python3 scripts/tests/m310_filebeat_runtime.py --reuse
docker stop --time 20 cdn-go-m306-es-es-1
```

`--reuse` 使用原目录、CA、第二把 Key 和原 registry，检查六个精确请求 ID，启动实际进程扫描后正常停止并确认无重复；不会签发新 Key 或创建新数据集。ES 启动后须已就绪再运行；若有其他任务正在使用 ES，不执行最后的停止命令。本轮开始时 ES 停止，收尾恢复为停止并保留卷；实际测试容器已移除。

新建夹具入口 `python3 scripts/tests/m310_filebeat_runtime.py` 在上述 final/candidate 目录存在时主动拒绝，避免覆盖最终通过材料。不要为了重复测试删除 final 或撤销第二把 Key；需要重新创建时，先明确现有数据的处理范围。

## 安装页原数据复用

`scripts/tests/m310_install_page_runtime.py prepare` 只用于没有本项目录时的首次准备；它复制历史通过输入、克隆两个独立库、签发 TEST ONLY 浏览器证书并构建候选，不覆盖已有 final。保留证书是临时测试信任，过期后需续签并更新测试 CA，不关闭 TLS 校验；测试版本制品为明确的惰性夹具，不能作为真实节点程序执行或产品发行。

当前数据已通过，无需再次 prepare。两个终端分别执行以下命令：

```bash
# 终端 1：使用本项原库、原身份和原信任材料；Ctrl-C 只停止本项两进程。
python3 scripts/tests/m310_install_page_runtime.py serve

# 终端 2：只读复核原意图和引导条件，不重新签发令牌。
E2E_BASE_URL=https://localhost:7796/admin/ E2E_REUSE_SERVER=1 \
  NODE_EXTRA_CA_CERTS="$PWD/frontend/admin/vue-vben/.cache/review/M3-10-install-page-final/ui/test-only-browser-ca.pem" \
  pnpm --dir frontend/admin/vue-vben exec playwright test \
  --config playwright.m310.config.ts m3-node-install.spec.ts --grep retained
```

若需用新代码重建测试主控，先停止 serve，再执行 `python3 scripts/tests/m310_install_page_runtime.py build`；这不会重建或播种数据库。不要重复运行完整成功签发用例来证明复用，也不要输出 `ui/reuse.json` / 密钥文件 / 原令牌。

`serve` 核验并启动原共享 PG/Redis，创建受限的临时 runtime 指针，退出时移除指针并有界停止本项 API。操作结束后，如没有其他任务在使用共享容器，再将 PG/Redis 停止，保留卷；本轮已恢复开始时的停止状态。M3-07/08/09/11 原数据、前一阶段 OpenResty/Filebeat 数据和 SSH 私有凭据保持。

## WSL 辅助验证原数据复用

本轮只保留一个 `M3-10-wsl-final/`，独立数据库为 `cdn_go_m310_wsl` / `cdn_go_m310_wsl_license`。克隆基线 11 节点/1 意图，本轮增加两个独立待初始化节点和两个已消费意图，最终 13/3；页面原库仍为 11/1。实际包版本为测试 Agent 1.10.1、OpenResty 1.31.1.1-cdn.1、Filebeat 9.5.4，包摘要及 TEST ONLY 清单/公钥保留，可重新校验，不得用于生产发行。

```bash
# 终端 1：原库和原信任材料；Ctrl-C 停止本项两个 API。
python3 scripts/tests/m310_wsl_runtime.py serve

# 终端 2：只读复核原节点、消费意图、引导和签名目录，不 SSH/重装/签发。
python3 scripts/tests/m310_wsl_runtime.py --reuse
```

依赖原锁定 Go 工具链（登录使用现有凭据传输函数）及共享 Docker PG/Redis。结束后如无其他使用者，再停止已由夹具启动的共享容器，保留卷。证书为临时 TEST ONLY CA/叶证书，过期后须受控更新测试信任，不跳过 TLS。

`prepare` 仅供首次创建，在 final 存在时拒绝覆盖；`m310_wsl_remote.py 22|22001` 会执行真实安装和彻底卸载，只能在获得对应机器当次授权后使用。已有收据时拒绝重签令牌；`--resume` 仅继续已核对原身份的未完成安装收据，不能复活本轮已 PURGED 的节点。不要用再次创建节点来证明本数据复用。

本轮节点标准目录、三服务、轮转配置、引导目录和通讯隧道已删除；新增依赖包已移除，既有规则/服务保留。主控记录不会随本地 purge 删除或释放名额。无失败候选数据库或目录；失败命令仅留去敏诊断，临时登录会话文件和进程清理。详见 [WSL 验证](M3-10-wsl.md)。双真实 VM、初始化后联合链路和 M3 总体验收待办保持，M3-10 未勾选、未作完成提交。

## WSL 联合链路原数据复用

本轮私有根为 `M3-10-wsl-joint-final/`，独立库为 `cdn_go_m310_joint` / `cdn_go_m310_joint_license`。专用 Redis 为 `cdn-go-e2e-12f3d4cc2b416c675a862a77-m310-joint-redis`，不使用前轮 Redis 队列。只在原共享 TLS ES 中保留本轮 node 9331001/9331002 的证据，受控 HTTP URI 前缀为 `/TEST_ONLY_M310_WSL_JOINT/`；每端受控集合为 HTTP 4、Stream 2、WAF 日志 2，其他 HTTP 健康探针不计入这个精确集合。

```bash
# 终端 1：复用原库/信任材料，启动本项 API/task/license 与既有依赖。
# ES 宿主映射端口会重新读取；Ctrl-C 只停止本项三个本地进程。
python3 scripts/tests/m310_wsl_joint_runtime.py serve

# 终端 2：只复核原节点/消费意图/正常配置、精确三流与签名包。
# 不 SSH、不签发令牌、不初始化/发布/制造流量或重装。
python3 scripts/tests/m310_wsl_joint_remote.py reuse
```

需要原锁定 Go 工具链（管理登录使用现有凭据传输函数）和 Docker；三服务启动配置及私有 CA 保留，禁止输出 `reuse.json`、SSH 文件、Filebeat 配置或签名私钥。证书过期时受控更新本轮测试信任，不跳过 TLS。结束后如无其他使用者，再停止本轮启动的 PG、专用 Redis、ES，保留卷；前轮 Redis 保持原状态。

`prepare` 只供不存在本轮目录时首次创建，会克隆隔离库并构建本轮 Agent；`build-agent` 只允许空的未通过候选，拒绝覆盖已有节点或 SUCCESS 的不可变材料。`install/initialize/publication/purge 22|22001` 会修改对应 WSL，只能按当轮明确授权执行；最终收据 PURGED 后不能重新运行来证明复用。受控路由和 WAF 标记不代表 M6/M7 业务验收。

只保留最终通过候选；初次暴露运行时归属遗漏的候选及第二端尚未建立节点的端口预检失败，已清理对应私有记录/Key/文档/临时材料，诊断日志单独保留。详细范围、修复和收尾见 [联合验证](M3-10-wsl-joint.md)。双真实 VM 联合验收和 M3 总体验收继续待办，M3-10 不勾选、不作完成提交。

收尾已停止本轮三个测试进程，PG、专用 Redis、ES 恢复停止且保留卷；前轮 Redis 与本机 7800 既有应用不动。通过一次完整停启后的复用检查，仍为 2 节点/2 消费意图，两端原版本 6 和受控文档集合不变；不留失败候选库/命名空间或重复节点。文件/链接/秘密检查可用 `python3 scripts/tests/m310_wsl_joint_remote.py check-files` 复核，SSH 凭据路径通过 `CDN_M310_SSH_CREDENTIALS_FILE` 环境变量提供，不读取或写入远端。
