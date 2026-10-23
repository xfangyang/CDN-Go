# M3-09 最终数据复用

本轮仅保留 `frontend/admin/vue-vben/.cache/review/M3-09-final/`，不入 Git。目录下凭据/身份文件仅本机可读，不打印或粘贴内容。既有 M3-08 审查数据未删除、重置或覆盖。

- `dependencies.json`：0600 私有连接清单。独立核心数据库 `cdn_go_m309` 已完成 0015 迁移、分层覆盖、旧字段双向兼容、区域迁移、outbox 回滚和并发测试；`CORE_SUCCESS` 为通过标记。
- `ui/`：从既有通过夹具复制的身份/制品与独立主控库 `cdn_go_m309_ui`，使用本轮重建的管理端和 native development 主控。授权中心仍是本机测试服务；签名身份未替换。复用权限/用户数据只为登录和角色验证，不宣称重跑其所属里程碑。临时授权中心证书已重新签发，TLS 校验保持开启；当前测试证书有效期至 2026-10-30，过期须重签隔离测试证书并同步根证书文件，不能关闭校验。
- `native/`：真实 Linux/OpenResty 的原 Agent 身份、签名包、current/last-good 与通过标记；最终版本 4 为显式默认错误页和隐藏 Server 头，不依赖临时源站。版本 3 的坏语法是通过用例中的预期故障证据，未作为当前版本。

本轮中间容器由测试 cleanup 删除；初次未通过的浏览器输出不作为数据集保留。完整诊断日志只在 `dist/validation/M3-09/`。不要删除共享 PostgreSQL/Redis 容器，它们还承载先前通过的数据。

## 重启管理端

从仓库根分别在两个终端运行（不运行初始化/重新 seed）：

```sh
python3 scripts/e2e/reuse.py frontend/admin/vue-vben/.cache/review/M3-09-final/ui 'license api'
python3 scripts/e2e/reuse.py frontend/admin/vue-vben/.cache/review/M3-09-final/ui 'master HTTPS api'
```

访问 `https://localhost:7795/admin/`。账号资料从私有 runtime 读取，不放进文档。`reuse.py` 只启动归属已核验的本地依赖，刷新容器映射端口并继续原数据库、keyring 和身份。无需运行 task 服务来浏览配置；UI 夹具没有真实 Agent，因此其 outbox 待发布状态不冒称应用成功。实际提交至 APPLIED 由独立进程联调用例证明。

复跑浏览器需先确保没有其他 E2E 在运行，再把 `ui/runtime.json` 复制到 `.cache/m0-02/runtime.json`（0600），用该临时指针执行：

```sh
NODE_EXTRA_CA_CERTS="$PWD/frontend/admin/vue-vben/.cache/review/M3-09-final/ui/test-only-browser-ca.pem" \
E2E_BASE_URL=https://localhost:7795/admin/ E2E_REUSE_SERVER=1 \
pnpm --dir frontend/admin/vue-vben exec playwright test --project=master-auth m3-scoped-settings.spec.ts
```

测试通过后清除临时 runtime 指针；不要删除 review 里的原件。用例通过正常接口刷新测试授权/同步权限，并将其自身覆盖恢复到可重复执行的最终状态，不重新生成登录数据。

## 复用核心数据及原生目录

```sh
CDN_M309_DEPENDENCIES="$PWD/frontend/admin/vue-vben/.cache/review/M3-09-final/dependencies.json" \
go -C backend test -tags=integration -race -count=1 -run '^TestM309PostgresScopedAndConcurrentUpdates$' -v ./app/admin/service/internal/data

CDN_M309_REVIEW_DIR="$PWD/frontend/admin/vue-vben/.cache/review/M3-09-final/native" \
go -C agent test -tags=integration -count=1 -run '^TestM309RealSettings$' -v ./internal/apply
```

有通过标记时，前者核验已保留行而不重放创建；后者继续原身份与最终配置，重启实际 OpenResty、探针验证后停止。PG/Redis 容器的名称及连接信息以私有清单为准；端口变化后须同步 `dependencies.json`，不要把连接串复制到命令或日志。
