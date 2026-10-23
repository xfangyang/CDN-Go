# M3-11 最终数据复用

仅保留本轮 `frontend/admin/vue-vben/.cache/review/M3-11-final/`，不入 Git。私有连接/身份文件权限为 0600，不输出或复制凭据。历史 M3-07～09 最终数据不删除、不重置。

- `dependencies.json`：本轮独立主控库 `cdn_go_m311_ui` 和原共享 PG/Redis 容器信息；从 M3-09 UI 库复制登录与角色夹具，查询验证不声称重跑历史里程碑。
- `es.json`：保留 ES 的 TLS CA 与测试主控账户连接，ES 中仅新增本轮逻辑文档，未删除或更改旧数据流/ILM。节点 9311001 有两条主机逻辑样本、三条业务逻辑分钟行，其中主机/网站各有两个物理修订；9311002 无样本。
- `monitor.json`：通过数据的固定 `Start/End/nodeId`，按此自定义范围复查。快捷范围随当前时间前移后显示无样本是预期结果，不会为了保留图表而伪造新心跳。
- `CORE_SUCCESS`：真实 PG+TLS ES 查询/修订/合并/排行验证标记；再次运行集成测试只复核已有行，不重新写入 ES 修订。范围总业务流量 3600 bytes，分钟峰值 400 bps，网卡发送峰值 800 bps，最新 CPU 15%，reset 样本没有网卡速率。
- `UI_SUCCESS`：四个角色用例及两条页面链路通过，已另核查最终曲线截图。
- `ui/`：重建的测试主控、沿用的隔离授权中心、测试身份/CA/配置/私有 runtime。节点仅是受控测试库存，未连接真实 Agent，当前离线。UI 的历史任务待同步状态不冒称已应用。
- `monitor-chart.png`：通过用例中业务曲线的去敏截图；不包含凭据。失败页面输出不作为可复用数据保留。

## 重启与查询

从仓库根分别启动：

```sh
python3 scripts/e2e/reuse.py frontend/admin/vue-vben/.cache/review/M3-11-final/ui 'license api'
python3 scripts/e2e/reuse.py frontend/admin/vue-vben/.cache/review/M3-11-final/ui 'master HTTPS api'
```

复用脚本启动并核验归属明确的 PG/Redis 容器，继续原库和身份。ES 容器按 `es.json` 的 `container` 重启；若映射端口改变，需将新地址同步到 `es.json.url` 及 `ui/reuse.json` 中主控服务的 `CDN_MASTER_ES_URL`，保留 CA 校验和账号。PG 端口变化时，将 `dependencies.json` 的 DSN 地址同步为容器当前 loopback 地址，不打印连接串。测试 TLS 证书过期后重新签发隔离测试证书，不能关闭校验。

访问 `https://localhost:7795/admin/#/cdn/node-monitor`，从本地私有 runtime 取登录资料；选择 `monitor.json` 记载的自定义范围即可查看保留曲线。

```sh
CDN_M311_REVIEW_DIR="$PWD/frontend/admin/vue-vben/.cache/review/M3-11-final" go -C backend test -tags=integration -race -count=1 -v -run '^TestM311RealPostgresAndES$' ./app/admin/service/internal/data
```

浏览器复跑前，确认没有其他 E2E 运行，把 `ui/runtime.json` 复制到 `.cache/m0-02/runtime.json` 并保持 0600。随后运行：

```sh
NODE_EXTRA_CA_CERTS="$PWD/frontend/admin/vue-vben/.cache/review/M3-11-final/ui/test-only-browser-ca.pem" E2E_BASE_URL=https://localhost:7795/admin/ E2E_REUSE_SERVER=1 pnpm --dir frontend/admin/vue-vben exec playwright test --project=master-auth m3-node-monitor.spec.ts
```

通过后删除临时 runtime 指针，保留 review 原件。停止本轮测试 API 进程，保留数据库/ES 卷与通过数据；不清理共享容器或其他任务的审查材料。
