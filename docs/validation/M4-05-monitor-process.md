# M4-05 Linux 监控进程运行器交接

日期：2026-11-02。入口是独立测试工具 `scripts/tests/m405_monitor_process.py`，主任务通过真实管理员 API 创建组/点、签发安装令牌并写入私有素材后，调用本工具。工具不创建服务端资源、不签名发行、不迁移数据库、不改宿主 DNS/网卡/防火墙，不连接其他机器。

## 素材与固定运行范围

`--material` 必须是本轮 `0600` JSON 文件，所有路径为绝对路径且不接受符号链接。字段为：

```text
schema: 1
runId: 本轮唯一标识
probeAddress: 本机已有的显式 RFC1918 IPv4
masterUrl: https://m405-master.test:7834
masterCaFile: 单根主控 CA 的 0600 文件
masterCaSha256: 主控证书 DER SHA-256
probeCaFile: 独立目标探测 CA 的 0600 文件
artifactFile: 可信 monitor 签名目录内原始 0600 ELF
artifactSha256: 原文件 SHA-256
artifactVersion: 显式发行版本
points: 至少两个 {pointId: uint64十进制字符串, installToken: 一次性令牌, runtime: 四个显式运行参数}
```

runtime 字段与协议一致：`heartbeat_interval_seconds`、`poll_interval_seconds`、`request_timeout_ms`、`concurrency`。素材内容、令牌和凭据不打印，也不进入 receipt 或 snapshot。原 artifact 不改权限，复制为本轮目录中的私有 `0700` 执行副本并重新核对 SHA。

镜像在代码中固定为 `alpine@sha256:1882fa4569e0c591ea092d3766c4893e19b8901a8e649de7067188aba3cc0679`，`--pull never --platform linux/amd64`，不得从素材选择任意镜像。daemon 使用只读根文件系统、`--cap-drop ALL --cap-add NET_RAW --security-opt no-new-privileges --user 0`，并只在容器内将 `m405-master.test` 指向本轮显式地址，不修改宿主 DNS。主控 CA、probe CA、配置和执行副本只读绑定，只有该点自己的 `0700` state bind 可写；程序 root 为 `/monitor/state`。

## 实际权限选择证据

主任务先在最终 probe 源上验证 Linux IPv4/IPv6 raw ICMP 2/2。随后本工具负责人实际验证：宿主 UID 501 的同 UID 容器在仅 NET_RAW 配置下仍缺有效 raw 权限，因此未采用这一方案；当前 Docker Desktop 的 root 容器会把宿主私有 bind 文件呈现为容器 uid 0、mode `0600`，在不添加 DAC 能力、不放宽文件权限的情况下，实际可读配置且可在私有目录创建 `0600` 状态。每个 fresh point 仍会重新做相同限制下的读/写权限、显式版本和 `check-capability` 真预检，失败即停止，不假定其他宿主也具备相同映射。

证据在 `dist/validation/M4-05/linux-monitor-permissions-receipt.json` 和对应 `linux-monitor-*-capability.log`；所有权限探测临时容器与两份明显假数据均已移除。Docker 实测将 `CapAdd` 归一化为 `CAP_NET_RAW`，运行器按等价标准化值核对，并核对精确标签、镜像、原 CID、user、只读属性和全部挂载，避免误操作其他任务。

## 操作与保留

```sh
python3 scripts/tests/m405_monitor_process.py register --material "$M405_FINAL/ui/monitor-process-material.json"
python3 scripts/tests/m405_monitor_process.py snapshot --material "$M405_FINAL/ui/monitor-process-material.json"
python3 scripts/tests/m405_monitor_process.py stop --material "$M405_FINAL/ui/monitor-process-material.json"
python3 scripts/tests/m405_monitor_process.py resume --material "$M405_FINAL/ui/monitor-process-material.json"
```

`register` 只接受全新 run 目录，令牌仅通过 register 子进程环境及具名 `docker -e CDN_MONITOR_INSTALL_TOKEN` 传递，不出现在 argv。注册后创建无令牌常驻容器。目录为 `<material.parent>/monitor-process/<runId>/`，含私有执行副本、每点配置/state、`receipt.json` 和 `snapshot.json`。

`stop` 仅停止已记录的原容器，保留 CID/identity/pending，并记录完整状态文件摘要。`resume` 必须复用这些原容器及原文件摘要，不创建容器、不注册、不提供新令牌；当前配置、主控 CA、probe CA 或执行副本变化均拒绝。`snapshot` 使用无网络、只读 state 的短容器调用程序只读诊断，返回 point ID、稳定身份 SHA、pending 数/摘要和完成数，不返回注册请求、凭据、密钥或结果正文。运行态还必须实际为 running，不能把已退出 daemon 报作成功运行。

首次失败只移除本轮已经创建并记录、且标签/镜像/挂载全部匹配的 daemon，保留本轮 failed state/report 供主任务定点处理；不查找或清理其他轮次/历史通过数据。错误仅保留稳定 `MONITOR_*` 码，不收集远端正文。没有 purge/强制覆盖/重新注册恢复入口。

## 已执行与待执行

```sh
python3 -m unittest discover -s scripts/tests -p 'test_m405_monitor_process.py' -v
```

4 个注入 Docker 的编排用例已通过，覆盖精确原 CID 停启、state/pending 不变、秘密不进 argv/receipt、原 artifact 仍 `0600` 而副本 `0700`、拒绝替换 state/宽权限素材/外来标签、首次失败只清自有容器且保留状态。日志为 `dist/validation/M4-05/monitor-process-runner-tests.log`。程序 `snapshot` 的真实 keyring/journal 只读/权限行为由 Go state/App 定向竞态用例验证。

这些测试不是实际 master/PG/DNS/ES 联合通过证据。真实两个 Linux daemon、四协议序列、故障摘除、总开关关闭/重开和原身份停启由主任务 Go E2E 调用本工具执行；实际通过数据保留与 producer 停止/drain 由主任务统一记录，不能在这里提前标记。
