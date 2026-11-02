# M4-04 最终通过数据集与复用边界

本项只在独立 M4-04 集群创建数据，不读写 M3/M4-01～03 的最终通过组。下面命名属于本次本地验证，不是真实运营环境。凭据/测试私钥内容不写入本记录或日志。

## PostgreSQL

依赖描述位于 `frontend/admin/vue-vben/.cache/review/M4-04-final/dependencies.json`，只供本地受控测试读取；`CDN_M404_DEPENDENCIES` 指向该文件。基库为 `cdn_go_m404_tests`，测试入口严格要求回环地址和该基库，然后只允许创建本项明确命名的新库：

| 库名 | 最终通过内容 |
| --- | --- |
| `cdn_go_m404_repair` | 只读扫描、缺失补齐、已归属漂移确认、旧 ID 消失后的精确缺失重建、回读与不可变审批 |
| `cdn_go_m404_safety` | 同值外来对象拒绝、旧页面摘要拒绝、补齐竞争、U-057 不确定创建跨代保护、错误页/重试不清原事实 |
| `cdn_go_m404_orphan` | 完整多值孤儿、默认未确认、同名多对象拒绝、精确删除及响应丢失后只读回读，账号/root 引用释放 |
| `cdn_go_m404_concurrent` | 两个并发审批仅一成功，API 阶段零服务商写入 |
| `cdn_go_m404_upgrade` | 19→20、幂等重复执行、故障迁移全事务回滚、原高位 ID 数据保留 |
| `cdn_go_m404_recovery` | FAILED/CANCELLED 已知孤儿删除意图的 VERIFY_DELETE 后继，旧终态保留、历史事实统一确认，删除不重放 |
| `cdn_go_m404_receipt` | 标准无 ID 创建在第二事务许可拒绝时，以真实许可行锁/库存锁保存完整零效果意图收据，零服务商创建 |
| `cdn_go_m404_superseded` | 原意图 COMMIT 后合法生产者发布新代，原任务取消、只清旧零效果事实；新代仅创建一次并回读收敛 |

八库全部已通过，随后 `TestM404RetainedPostgresReuse` 仅执行迁移版本检查/读取，不播种、迁移或重放 DNS。原始日志分别为 `postgres.log`、`postgres-recovery.log`、`postgres-receipt.log`、`postgres-superseded-recheck.log`、`postgres-reuse-final-8.log`。本轮前七库首次通过。新增 superseded 测试夹具首次因 optional ExecContext 转发遗漏，在首个账号写入前失败；只清理这个本项失败新库（20版、账号/审批均0），去敏 before/after 收据为 `dist/validation/M4-04/failed-superseded-cleanup.json`，不涉及清理已有成功库。修复测试 driver 后该新库重建通过。

再次复用时只运行只读复用入口；不要再次运行创建型 `TestM404Postgres*` 对这些既有库。新增代码若使某个旧通过场景不再成立，应新建归属明确的候选库验证并记录替代关系，不重置成功库来抹除历史。

## 管理页与本地原生协议夹具

UI 使用同一独立集群内新建的 `cdn_go_m404_ui` 和 `cdn_go_m404_license`，真实测试身份、初始口令变更及 TEST ONLY 授权激活通过真实接口建立。元数据文件为同目录 `ui-dependencies.json`、`ui/runtime.json`、`ui/reuse.json`，本项公开去敏种子收据由 `CDN_M404_UI_DATA` 指定输出。

种子入口 `TestM404SeedBrowserReconcile` 只接受全新无 DNS 账号的 UI 库和回环 Cloudflare 协议夹具。它创建实际账号/root/内部期望，完整发布并回读 matching/drift 对象后才注入漂移；missing/foreign 原任务明确取消以保留待核对期望。一个真实 403 拒绝产生可重试错误，两个明确孤儿用于证明逐项删除只影响选中对象。不存在任何假套餐绑定或演示线路引用。

夹具只编入 `development,m404_review` 候选，端点严格固定 `http://127.0.0.1:7826`，仅允许 Cloudflare 与 `FAKE_M404_` 明显假凭据；普通生产 build 不包含注入。原生完整 JSON 和读写计数只属于合成协议环境，不构成真实 DNS 账号写入验收。

最终浏览器 6/6、capture 1/1、同卷停启后只读 verify 1/1 均通过；见 [UI 验证](M4-04-ui.md)。公开 checkpoint 位于同目录 `ui-final-readback.json`，只包含 DNS 身份/状态/代次/任务与 native 对象/计数。最终 missing 2/2、drift 2/2、matching 1/1、failure 1/1 均已读回成功；foreign 1/0 仍无托管 ID、原任务取消且外来对象不变。native 创建 4 / 更新 1 / 删除 1 / 写尝试 7 在停启前后严格相等；另一个未选孤儿保持。

容器及命名卷使用同一 run ID、container IDs、mounts，TEST ONLY TLS 续期保留叶 key/SPKI 和签名/secret-store 身份，没有重置数据库或复播已完成任务。API/task/license/native/Vite/浏览器均停止；后台代理在最后八库增强只读检查后也以退出 0 停止同一 PG/Redis，原卷保留。收据分别为 `ui-stores-before-reuse.json`、`ui-stores-reuse.log`、`ui-runtime-stop-final.log`、`ui-final-stop.log`、`pg-retained-after-restart.log` 和 `pg-retained-stop-confirmed.log`。

`ui/reuse.json.databases` 保留原 `cdn_go_m404_ui`、`cdn_go_m404_license`、`cdn_go_m404_tests`，再登记上述八个子库，共 11 条；`reuse-inventory-final.json` 是去敏库存收据，不改变服务配置或身份。只读复用入口另验证每库的业务事实（已收敛实际值/仍未解决意图/单次审批/历史删除确认/零效果许可等待/高位原数据），而非只核对空表版本。

本轮 `M4-04-final/PENDING` 已移除，0600 `UI_SUCCESS` 已写入；去敏完成收据为 `dist/validation/M4-04/dataset-finalization.json`。这些标记只记录已完成的本地验证，不能代替 M4 真实服务商总体验收。没有执行真实 DNS/节点/授权服务操作。

## 原始复用命令

从仓库根目录执行，先启动本轮已存在的存储，最后即使检查失败也必须停止；禁止再次运行 `prepare`、seed 或创建型 `TestM404Postgres*`。本机 PATH 须包含固定 Go、仓库工具及 Docker CLI；下列不包含命令包装器：

```sh
python3 scripts/tests/m404_dns_runtime.py start-stores
GOCACHE="$PWD/dist/validation/M4-03/go-cache" CDN_M404_DEPENDENCIES="$PWD/frontend/admin/vue-vben/.cache/review/M4-04-final/dependencies.json" go -C backend test -tags=integration,m404_review -race -p 1 -count=1 -v ./app/admin/service/internal/data -run '^TestM404RetainedPostgresReuse$'
python3 scripts/tests/m404_dns_runtime.py stop-stores
```

实际 start / read-only test / finally stop 全部退出 0，日志为 `pg-retained-start-confirmed.log`、`pg-retained-after-restart.log`、`pg-retained-stop-confirmed.log`。最初仅环境 PATH 没有 Docker CLI、随后默认用户级 GOCACHE 被 sandbox 拒绝的尝试均在业务检查前失败，已分别保留 `pg-retained-start-path-failure.log`、`pg-retained-cache-path-failure.log`；修正为本机 `/usr/local/bin` Docker 及已批准工作区 Go cache 后通过，没有绕过数据库或产品断言。
