# M4-03 最终通过数据复用

本项唯一新增通过组位于 `frontend/admin/vue-vben/.cache/review/M4-03-final/`（忽略目录、私有配置 0600）。`UI_SUCCESS` 标记完整浏览器通过；`ui/reuse.json` 记录本轮两项容器及其归属标签。仅停止服务/存储，保留卷、既有记录和通过摘要；不重新 prepare、seed 或执行一次性 PG 创建测试。

| 数据 | 用途 |
| --- | --- |
| `cdn_go_m403_crud/publication/unexecuted/binding/ip/lifecycle/replacement` | 七组通过 PG 历史：冻结、DNS 代次/回读、主备、无效果撤回、能力/权重、附加 IP、生命周期和替换；每个名称实际使用完整的 `cdn_go_m403_` 前缀 |
| `cdn_go_m403_concurrent/atomic/upgrade/multiroot` | 四组通过 PG 历史：并发只能一次成功、成员/outbox 同事务回滚、0017 升级及失败 DDL 整批回滚、多目标发布 |
| `pg-<case>.json` | 各 PG 库通过后的逐表行数/SHA-256；只读复用要求完全一致，不保存凭据或原始行内容 |
| `cdn_go_m403` / `cdn_go_m403_license` | 独立 UI/测试授权中心库。身份输入来自已通过 M4-02 组的只读导出，源存储原状态已恢复；新增 1 个组、4 条成员、2 个假节点，组无实际根域名，新增 `line:` DNS 状态/任务为零 |
| `cdn_go_m403_tests` | 隔离测试连接与一次性创建入口的空基库；镜像默认维护库也为空 |
| `dependencies.json` / `ui-dependencies.json` / `ui/` | 私有回环 DSN、测试 keyring、配置、临时信任、复用二进制；不得提交或输出正文 |
| `lines-final.png` / `lines-members-final.png` | 最终列表与成员抽屉截图，显示待校验、保存权重和冻结状态，不含凭据 |

PG 历史中的 Provider 是测试进程内的有状态夹具，复用不重建它，也不启动任务重放效果。UI 组继承的 M4-02 DNS 状态保持原事实，当前只启动 API，没有本地 Provider 覆盖或 task 守护进程。假库存不是注册/许可/VM 证据。

从仓库根目录启动原有存储并更新私有回环端口：

```sh
python3 scripts/tests/m403_lines_runtime.py start-stores
CDN_M403_DEPENDENCIES="$PWD/frontend/admin/vue-vben/.cache/review/M4-03-final/dependencies.json" \
CDN_M403_UI_DEPENDENCIES="$PWD/frontend/admin/vue-vben/.cache/review/M4-03-final/ui-dependencies.json" \
go -C backend test -tags=integration,m403_review -count=1 -run '^TestM403Retained' ./app/admin/service/internal/data
```

此测试只核对十一组原 PG 摘要和 UI 成员事实，不运行迁移、初始化、投递任务或 DNS 效果。存储停启后同一组已复用通过；回环映射若变化，也可单独执行 `python3 scripts/tests/m403_lines_runtime.py refresh-endpoints`。

页面复用使用 `python3 scripts/tests/m403_lines_runtime.py serve`（前台），然后只运行：

```sh
pnpm --dir frontend/admin/vue-vben exec playwright test --config=playwright.m403.config.ts --grep 'retained UI reuse'
```

不要再执行完整创建场景、`TestM403SeedBrowserNodes` 或 `TestM403FreezeBrowserNode`。需要新源码时用 `build` 重编本地复用二进制；临时证书过期时先停 API，再执行 `renew-trust`，保留原叶密钥/SPKI 和库。页面验证结束后 Ctrl-C 停止该控制器，执行 `python3 scripts/tests/m403_lines_runtime.py stop-stores`，只停止本轮归属的两个容器，不删除卷。

早期未通过的 UI 候选及失败 IP 测试库已精确清理，仅保留最终通过历史；错误日志/构建缓存留在 `dist/validation/M4-03/`，不视为业务数据集。历史 M3、M4-02 通过组未迁移或重置；M3-10 双真实 VM 和 M4 真实 DNS 验收未被本组替代。
