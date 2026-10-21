# M3-03 最终测试数据集与复用

日期：2026-10-21。只保留本轮最终通过的一组；原始秘密、证书私钥、节点凭据及环境配置不提交。

## 资源

| 资源 | 实值 |
| --- | --- |
| 私有保存目录（0700） | `/Users/ifangyang/develop/CDN-Go/frontend/admin/vue-vben/.cache/review/M3-03-final/cdn-go-e2e-2848729015` |
| 归属 run ID | `12f3d4cc2b416c675a862a77` |
| PostgreSQL 容器 / 卷 | `cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres` / `cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres-data` |
| Redis 容器 / 卷 | `cdn-go-e2e-12f3d4cc2b416c675a862a77-redis` / `cdn-go-e2e-12f3d4cc2b416c675a862a77-redis-data` |
| 当前回环端口 | PostgreSQL `127.0.0.1:61700`；Redis `127.0.0.1:61713`，重启后以 `docker port` 为准 |
| 库 | `cdn_go_e2e`、`cdn_go_e2e_license`；用户名及密码按保存配置读取，不抄入文档 |
| 主控结构 | 73 模型表 + 迁移历史 = 74 张 public 表，迁移 0001～0011 |
| 本项数据 | 节点 2、Agent 1、配置变更 3、配置版本 3、blob 1 |

测试节点 `9007199254742093` 为隔离夹具中的已注册/已初始化节点，主 IP `192.0.2.33`；这不是 M3-07 初始化交付证明。v1 为 SYNCED，v2 为受控协议 FAILED，v3 为 SYNCED，当前期望/已应用均为 3。另一个历史夹具节点仍待初始化。网站等尚无正式数据，不造生产演示内容。

该节点的 `test-only-m303-agent.json`（0600）仅含本地测试身份/凭据和配置公钥，供受控 HMAC 客户端复用；它不含原安装令牌。保存目录中的 reuse.json、runtime.json、keyring 和配置签名文件均已核验 0600。节点没有真实运行的 renderer/Agent 进程，离线但保留 SYNCED 的最后确认版本是预期状态。

## 已实测的复用

本轮最后通过的发布用例直接恢复同一组库、原二进制及原私有材料，未新建容器、迁移或重新造数：HTTPS/API、后台 task、已等待的 HMAC 长轮询、签名配置下载及 APPLIED/FAILED/旧结果均实际通过；完成后两服务均退出 0。权限用例已在前轮通过，修复后不重复无关检查。

```sh
python3 scripts/e2e/reuse.py frontend/admin/vue-vben/.cache/review/M3-03-final/cdn-go-e2e-2848729015 "master HTTPS api"
python3 scripts/e2e/reuse.py frontend/admin/vue-vben/.cache/review/M3-03-final/cdn-go-e2e-2848729015 "master task"
```

分别在独立终端前台运行，使用 `https://localhost:7794/admin/` 审查节点发布状态。助手只恢复原服务并刷新回环端口，不迁移/重造；需要新迁移时先备份并显式执行。新测试优先按影响范围选择，可复用适合的本轮数据；含不可重复写入的自动化流程应创建隔离数据或恢复受控初始状态，不能对既有审查数据盲目重放。应用 API/task/Vite/SMTP 均已停止，仅本轮 PG/Redis 保持运行。

## 中间轮次与历史归档

- `3f4cb5087b77e2fca3556283`：Chromium 沙箱启动失败；2 容器、2 卷及私有目录已清理。
- `56fa67fc847c0c31bc4cc785`：加载态断言失败，权限用例通过；同样已清理。
- `9bd98efa279e6ccaa0de51d1`：空态/请求拦截修复轮，权限用例通过；同样已清理。
- 当前 `12f3d4cc2b416c675a862a77` 未通过时没有再造新数据，直接修复请求拦截和恢复 runtime 指针后复用至通过；只保留这一组。完整失败输出在本项验证记录中。
- 历史 M3-02 `6e211845cfdd144e91f87c49` 已核对归属后停止，卷与私有材料保持；历史 M3-01 组继续停止。未删除既有最终审查归档，也未使用全局 prune。
