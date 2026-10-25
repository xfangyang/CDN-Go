# M4-02 最终通过数据复用

唯一新增通过组：`frontend/admin/vue-vben/.cache/review/M4-02-final/`（忽略目录）。`UI_SUCCESS` 标记通过；`ui/reuse.json` 为 0600 私有清单，包含两个有 `cdn-go.e2e.run` 归属标签的隔离 PG/Redis 容器、服务配置和八个本轮数据库。容器/卷保留且最终停止；不要重新 prepare、seed 或重跑一次性 PG 创建用例。

| 数据 | 用途 |
| --- | --- |
| `cdn_go_m402_accounts` / `known` / `ownership` / `concurrent` / `upgrade` | 五组真实 PG 通过历史：账号/凭据、已知 ID 恢复、未知创建/旧代、并发确认、升级及失败回滚。含受控负例的预期状态，使用只读复用用例；内存 provider 不重建、不重放外部效果 |
| `cdn_go_m402` / `cdn_go_m402_license` | 从已通过 M3-11 输入只读导出后恢复到本轮独立容器。原身份和测试密钥保留；当前 1 账号、1 根域名、3 状态/3 DNS 任务均完成回读，1 次人工确认；账号密文及 DNS 审计不含凭据正文 |
| `cdn_go_m402_tests` | 本轮隔离测试连接/创建入口的空基库 |
| `native-dns.json` | Cloudflare 原生协议本地样本：3 个原生对象、创建 3、更新 0、删除 0；一次创建已接受但丢失应答，原对象经确认恢复。所有响应均为本地模拟，不是实网录制 |
| `dependencies.json` / `ui-dependencies.json` / `ui/` | 私有回环 DSN、测试 keyring、配置和信任材料；不得提交或输出内容。只读取本轮材料，不使用真实凭据 |
| `dns-readback.png` | 已完成状态的无凭据页面截图；`dist/validation/M4-02/` 保存完整检查日志和构建缓存，日志不是新增业务数据集 |

从 `ui/reuse.json` 取得两个本轮容器名，核对其归属标签后以 `docker start` 启动。若回环端口改变，先执行：

```sh
python3 scripts/tests/m402_dns_runtime.py refresh-endpoints
CDN_M402_DEPENDENCIES="$PWD/frontend/admin/vue-vben/.cache/review/M4-02-final/dependencies.json" \
CDN_M402_UI_DEPENDENCIES="$PWD/frontend/admin/vue-vben/.cache/review/M4-02-final/ui-dependencies.json" \
go -C backend test -tags=integration,m402_review -count=1 -run '^TestM402Retained' ./app/admin/service/internal/data
```

该用例只检查原迁移历史、原状态/任务、原确认审计和密文/日志边界，不写库或投递任务。停启存储后的同一组已验证通过。完成后只停止本轮两个容器，不删除卷或改动源 M3 数据。

页面复用使用 `python3 scripts/tests/m402_dns_runtime.py serve`，默认只用既有数据；会启动本轮 API/task 和本地协议模拟器。若临时 TLS 证书已到期，先停止本轮服务并运行 `python3 scripts/tests/m402_dns_runtime.py renew-trust`；它保留原测试叶密钥/SPKI，仅更新测试信任，不修改数据库。Playwright 只运行 `retained UI reuse`，不得再执行创建主链路或 `TestM402SeedBrowserDesired`。新源码需要时可用 `build` 重编本地 review 二进制；`development && m402_review` 才包含回环协议注入，生产构建不包含此开关。

源 M3 测试库和其历史最终组未修改；首轮失败候选已经清理，没有另留可误复用的失败库/原生对象组。M3-10 双真实 VM 和 M4 真实 DNS 总体验收均未被本组替代。
