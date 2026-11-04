# M4-06 最终定向验证数据

日期：2026-11-04。本文件记录已通过的业务数据与只读复用方法。完整工程门禁已分段通过，主库 Git 已按所有者明确授权恢复；本项独立提交与数据归属核对由根任务收尾。

## 归属与当前状态

唯一父目录为 `frontend/admin/vue-vben/.cache/review/M4-06-final/`，目录及身份文件保持私有权限。控制面 runId 为 `fac6c7377711e1086cada131`，两个原容器为：

- `cdn-go-e2e-fac6c7377711e1086cada131-postgres`
- `cdn-go-e2e-fac6c7377711e1086cada131-redis`

对应两个命名卷均为上述容器名加 `-data`。六组 PG 用例库、UI、授权中心和测试连接库分别为 `cdn_go_m406_{crud,snapshot,atomic,concurrent,references,upgrade,ui,license,tests}`；初始化的空 bootstrap 库不作为业务证明。完整连接、原密钥文件位置和动态端口只从本组私有 `dependencies.json`、`ui-dependencies.json`、`ui/runtime.json`、`ui/reuse.json` 读取。

运行时原组为 `m406-edge-final-20261103a`，固定五个角色 origin、l2a、l2b、l1a、l1b；原容器 ID、私有网络、权威地址及控制端口在 `edge/manifest.json`。它是受控网站联调，不是真实 VM 或正式 M6 网站。

最终两个本机 API 服务和七个容器都已停止；两个数据库卷、运行时原目录和原身份材料保留。根任务的精确容器/卷/端口审计在 `dist/validation/M4-06/final-stopped-inventory.json`。历史 M4-05 和 M3 数据没有启动、重放或清理。

## 保留的通过事实

六份 `pg-*.json` 以排他创建保存全表计数与 SHA；业务/并发/升级首次执行后只做只读复验。原卷停启后六库仍全部匹配，见 `pg-retained-after-restart.log`。没有重跑已通过的创建、成员写入、并发竞争或升级场景。

管理页原组保留配置 `1/revision 4`、四条成员、三个 L2 候选、内置海外条件及一个五节点嵌套条件，跨区域线路 `1/revision 3`，两个区域、四个节点及权威 IP 身份。临时正向删除对象已经按场景删除；节点标签保留 Asia、ssd、Case、case。七组业务逻辑分段通过，不记录为一次连续 7/7。

最终只读事实文件 `ui-readonly-facts.json` 的 SHA 为 `dedf67b91d5379c343927bae624c671fd547a18884322c2129e7cb4e37e4ff98`。停启和原 CA 叶证书续期后，freeze4 与布局修复后的两次 verify 均完全相等，业务资源写入为 0。认证登录/验证码不属于该业务资源计数。

只保留八张 `ui-screenshots/final-01..08-*.png`；覆盖配置、完整成员、嵌套条件、内置只读、真实查询空结果、完整标签、跨区域线路及 viewer。早期图片已按清单移除，日志和事实保留。布局修复后的最终截图清单 SHA 为 `f7f8b16682c28b8df23e43eb82b7971e6bf91b85d2c2c4ba65e6cb413deafc49`。

运行时 11 个业务检查点、签名 current/rollback、原身份和凭据、原 source 观测，以及最终 75 项保护摘要均保留。最后环境版本为 L1a 16、L1b 15、L2a 15、L2b 11。计量 socket 使用夹具派生的容器原生私有 /run 路径；八个 IPC 经真实 Go `LocalSource.Minutes` 验证。依赖有序启动后的最终只读停启，四份 error.log 字节数和 SHA 完全相同，五容器随后停止。

环境修复前未提前归档，节点正常最新五版 GC 回收了四个最旧目录的八个 bundle/metadata 文件。它们仅在 `edge/evidence/history-reconstructed-after-gc/` 独立归档：按原材料重建、逐字节匹配 GC 前 SHA 并验证签名，明确不是原物理保留，也没有写回 active store。53 项其余旧保护文件及全部 20 个仍在 active store 的签名包已独立核对；当前与回退引用完整。失败日志、GC 前收据和恢复来源均保留，不将失败尝试改记为通过。

## 只读复用

以下原始命令在代码合入后的仓库根目录执行；使用仓库锁定的 Go、Node、pnpm。当前独立候选可显式设置 `CDN_M406_SOURCE_ROOT` 为候选根，并从该候选运行脚本。不要重新初始化、播种、换密钥或调用已通过的写场景。

```bash
export CDN_M406_FINAL_DIR="$PWD/frontend/admin/vue-vben/.cache/review/M4-06-final"
export CDN_M406_LOGS_DIR="$PWD/dist/validation/M4-06"
mkdir -p "$CDN_M406_LOGS_DIR"
python3 scripts/tests/m406_l2_runtime.py start-stores
# 仅叶证书确有需要续期时执行；原服务必须停止，原 CA/密钥保持。
python3 scripts/tests/m406_l2_runtime.py renew-trust
python3 scripts/tests/m406_l2_runtime.py serve
```

serve 在第一终端运行；第二终端只执行只读验证：

```bash
export CDN_M406_FINAL_DIR="$PWD/frontend/admin/vue-vben/.cache/review/M4-06-final"
CDN_M406_DEPENDENCIES="$CDN_M406_FINAL_DIR/dependencies.json" \
  go -C backend test -tags=integration,m406_review -p 1 -count=1 -v \
  ./app/admin/service/internal/data -run '^TestM406RetainedPostgresReuse$'
CDN_M406_REUSE_STAGE=verify \
  pnpm --dir frontend/admin/vue-vben exec playwright test --config playwright.m406.config.ts
python3 scripts/tests/m406_l2_runtime.py stop
python3 scripts/tests/m406_l2_runtime.py stop-stores
```

候选搬迁的浅链接依赖如触发 pnpm 自动安装提示，仅在已做本轮独立锁文件/依赖图核对的环境中使用进程级 `pnpm_config_verify_deps_before_run=warn`；不修改仓库配置或依赖。不要把该搬迁提示本身记为通过。干净环境先按锁文件准备依赖。

运行时只复用原五角色组，不运行 create、verify 业务场景或环境版本推进：

```bash
python3 scripts/tests/m406_l2_edge_runtime.py reuse --work "$CDN_M406_FINAL_DIR/edge"
```

该入口核对原容器/网络归属，按 origin→L2→L1 顺序就绪，只读校对身份、版本、签名、IPC 和错误日志，最后停止本组。不得手工改 manifest、checkpoint、身份或签名内容绕过检查。

禁止对本通过组再次运行 `prepare-stores`、`finish-stores`、`initialize`，也不运行 `TestM406Postgres*` 首次业务/升级入口；这些入口会明确拒绝已有组/已有库。不要将 read-only 基线覆盖成新的业务状态。

布局修复后的原组只读复验 1/1 通过（12.8 秒/总 13.2 秒），业务写入 0；19 项原事实、检查点、PG 收据和 CA/私钥摘要保持。只更新节点最终图片，八图再次 QA 通过；原叶证书仍有效，本次没有续期或更换身份。`ui-layout-after.json` 记录两存储退出、四个固定 UI 端口关闭及 supervisor 清理。新完整门禁的临时 ES/DNS/配置依赖使用各自本轮 fresh 命名空间，成功或失败均按归属清理；不复用或覆盖此通过组及任何历史通过组。

原组已由根任务写入私有 `UI_SUCCESS`，移除准备态 `PENDING`。该标记最初只表示本项最终业务数据通过，写入时为 `taskComplete=false`；本项实际独立提交核对后，根任务另将提交哈希和任务完成状态写入私有标记，业务事实与身份不变。M3-10 真实 VM 不因本项完成或数据标记而完成。最终两控制面存储与五原生角色均为 exited，14 个固定测试/UI 端口均关闭；新完整门禁的临时组已清理，没有运行中的本轮 E2E 容器。完整结果分别见 `ui-layout-after.json`、`final-retained-edge-stopped.json` 和 `final-shutdown-audit.json`。
