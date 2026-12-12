# M3-10 本地实现与定向验证（未完成）

日期：2026-10-24。基线：`f35502c`（M3-11 已审查通过）。本记录为先同步 U-053 后的首轮本地验证；随后所有者要求补齐安装页并复用旧入口，见[安装页续做验证](M3-10-install-page.md)。**两阶段均不关闭 M3-10，不勾选、不作完成提交。**

## 范围与选择依据

- U-053：总体规格 §15.1、§6.7、M9 交付待办及 M3 计划同步扩大目标家族，兼容准入和实测认证分开。节点预检集中核对版本、架构、glibc、Python、systemd、Ed25519、内存、工具、网络及实际安装文件系统能力；不修改授权中心安装器或原生依赖矩阵。
- §10.3 / R-AGENT-01～03 / U-038：可信 CA 先于脚本下载，安装令牌仅经环境注入；首次身份持久化、丢响应精确重试、限定签名制品、Range/TLS/摘要/归档保护。安装器与通讯端口内嵌脚本同源生成。
- U-050：主控返回逐节点当前三组件签名证明，HMAC 下载限于当前绑定；独立升级成功/回退持久同步 Agent 绑定。覆盖注册、制品下载、升级/回退及其调用方；不扩大其他节点或历史版本资格。
- §10.10 / §15.3 / U-049 / U-044：普通卸载保留业务及恢复材料，显式彻底清理需归属证明和只读计量检查；保留外来文件/链接目标，汇总失败可重试。Agent 的实际文件写入、轮转、配置/升级/计量状态调用方一并验证。
- Filebeat：实际已应用日志目录、三类预建流、头字段二次解码、TLS、最小 Key、轮转旧文件继续采集、registry 和换 Key 后重启。OpenResty 新建日志目录与 USR1 重新打开直接受影响，因此使用真实运行包验证。

首轮没有新增表、迁移、大型依赖或前端变更，未运行浏览器测试；随后的安装页变更和 4 个浏览器用例单列于续做记录。两阶段均未运行全仓 `make check` / `make check-full`、扩大的发行版矩阵、真实双 VM/systemd 安装验收；改动范围可以界定，上述结果不能替代 M3 总体验收。新增家族的策略夹具不等于该发行版实装通过。

## 结果

实际原始命令、工作目录及对应日志见 [命令记录](M3-10-local-targeted-checks.txt)。完整输出在本机 `dist/validation/M3-10/`，没有将未运行项记作通过。

| 检查 | 结果及证据 |
| --- | --- |
| 安装器生成一致、shell 语法及 Python 故障夹具 | 20/20，通过；`local-scripts-final.log`。涵盖各目标家族/未来正式版、未知衍生版/预发布和能力不足、实际文件系统、首次安装令牌环境清理、精确恢复、真实 TLS/HMAC/Ed25519、Range、归档越界、归属/网络/主控保护及部分失败 |
| Agent 当前任务及直接调用链竞态 | 12 个包通过；`local-final-agent.log`。覆盖 config/state/ownership/installation/filebeat/render/spool/tasks/metering/artifacts/upgrade/apply 的已有用例与新分支 |
| 主控证明、下载及机器路由定向竞态 | 通过；`local-final-backend.log`。包含 M3-01 可信目录、M3-02 认证/下载、M3-07 ES 凭据、M3-08 金丝雀已有边界及 M3-10 新用例；真实 PostgreSQL 测试也在本次选择内 |
| 真实 PostgreSQL 当前修复绑定 | 通过；先前独立详细输出 `postgres-binding.log`、最终上述定向命令。消费后令牌拒绝、混合组件版本、在途升级、成功/回退、损坏证明及旧版/跨节点下载拒绝；临时容器和库随测试清理 |
| 最后生成脚本的 HTTP 嵌入与元数据 | 通过；`local-server-embed-final.log`。脚本仅通讯入口显式提供，TLS、认证和禁止缓存保持 |
| 实际 OpenResty USR1 与归属 | 通过；`openresty-native-fixed.log`。旧 inode 保留，新文件接收请求；等待真实 master/worker 关闭旧描述符后才断言 |
| 原 OpenResty 数据复用 | 通过；`openresty-retained-reuse.log`。原身份、已签配置及日志历史恢复，受控请求 200，历史轮转文件内容不变 |
| 实际 Filebeat 9.5.4 + TLS ES | 通过；`filebeat-native-fixed.log` / `filebeat-native.log`。三流共六个精确请求 ID；flattened 头、空 ID 移除、错误 CA 拒绝、读取/模板/其他索引越权拒绝、旧文件续读、registry/换 Key 重启及旧 Key 撤销 |
| 原 Filebeat 数据复用 | 通过；`filebeat-retained-reuse.log` / `filebeat-reuse.log`。原目录、registry 和第二把 Key 重启后，六个请求 ID 不变且无重放增加 |
| 生成/API 兼容 | `gow api`、`make -C backend openapi`、`bash scripts/check-generated.sh`、Buf lint/breaking、节点脚本再生成一致通过；`generate-api-final` / `openapi-final` / `local-final-generated` / `local-buf-lint-final` / `local-api-breaking-final` 日志 |
| 定向 vet/lint 和交付编译 | Agent、主控受影响包通过，lint 最终各 0 issues；两个 Linux amd64、CGO=0、production 标签构建通过。`local-agent-*`、`local-backend-vet-final`、`local-final-backend-lint`、`local-master-linux-final` 日志 |
| 凭据与文档 | 变更文件和本轮日志未命中本轮真实 ES 凭据；链接/内容一致性及 `git diff --check` 通过；私有材料不提交 |

`nodeartifacts` 最终选择内覆盖率为 82.7%；data/server 的 6.3%/11.8% 仅为定向选择的包统计。Agent 包统计为 config 85.7%、state 70.8%、ownership 64.2%、installation 71.9%、filebeat 65.1%、render 46.9%、spool 59.6%、tasks 78.6%、metering 41.5%、artifacts 66.1%、upgrade 53.6%、apply 55.5%。不把这些结果冒记为完整业务覆盖率门禁或 M3 总体验收。

## 失败、修复和证据限制

- 早期单元夹具存在路径/命令参数断言与新接口不一致，已按实际调用契约修正；保留早期失败日志，最终通过整组 Agent 和脚本检查。未删除原有业务断言。
- 实际 OpenResty 轮转发现 0700 日志目录阻止降权 worker 重新打开日志，改为仅新建日志目录 0711，文件仍 0600。USR1 是异步信号，测试改为等待全部真实进程关闭旧文件后检查，防止信号刚返回就发送请求产生竞态。
- macOS Docker bind mount 不支持 IPC socket 的 Linux chmod 语义，最终夹具把 IPC run 目录放入 Linux tmpfs，并预建 0700 父目录。失败候选已清理；最终 OpenResty `error.log` 无该 chmod 错误。此环境处理不改生产权限要求，也不证明 systemd/VM。
- Filebeat 镜像拉取未完成；终止本轮拉取进程，改用已缓存固定 9.5.4 原生包并核对 vendor SHA-512。真实进程发现 module 目录缺失，安装器补发布原包 module/fields/LICENSE/NOTICE；没有升级组件。
- 首次撤销夹具 API Key 缺少 `owner: true`，按既有最小权限接口补齐后通过，并确认旧 Key 返回 401；失败候选 Key 和本轮命名空间行已定点清理。
- Agent 与主控 lint 并行触发工具的进程互斥（退出 3），主控完成后单独重跑 Agent，最终 0 issues；没有将互斥失败计为通过。
- 注册确认丢失且 Filebeat 缓存缺失的恢复顺序已补测：先用可验证 Agent/OpenResty 精确重放注册，再 HMAC 补缺失组件。彻底清理额外调用验签后的精确 Agent 执行只读 spool 身份/checksum/固定截止点检查，不只依赖 Python 重复解析。

本地原生运行使用锁定 Ubuntu 24.04 容器及实际 OpenResty/Filebeat 进程；systemctl 接缝仅用于该测试，**不能作为三个真实 systemd 服务或双真实 VM 安装证据**。ES 复用已有 TLS 服务和预建流，测试只使用 node `9310001` 的 `TEST_ONLY_M310_*` 文档。

## 仍待完成

1. 所有者提供实际双 VM 入口后，先只读复核系统/隔离范围，再按既有授权执行完整安装、注册/管理员初始化、配置应用、三服务、Filebeat、修复及普通/彻底卸载，记录恢复与资源归属。
2. 安装页完整命令和实际就绪状态已在续做阶段补齐并定向验证，见[独立记录](M3-10-install-page.md)；缺部署条件时仍保持未就绪，不将本地引导就绪当作真实 VM 验收通过。
3. 达到总体规格 §17.1、补齐定向影响链路证据后，才能勾选 M3-10、更新完成进度并作单独完成提交；M3 总体验收另按计划执行。

最终通过数据及复用见 [保留说明](M3-10-dataset.md)。历史 M3-07/08/09/11 数据保持；首轮未连接真实节点，续做仅只读复核已有两个 SSH 入口，没有远端安装/修复/卸载或 DNS 操作，也未安装/删除宿主机服务。
