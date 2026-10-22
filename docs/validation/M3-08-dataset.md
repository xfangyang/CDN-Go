# M3-08 最终数据集复用

仅保留本轮一个最终材料根：`frontend/admin/vue-vben/.cache/review/M3-08-final/`，均忽略于 Git。目录/程序 0700、私有文件 0600。`SUCCESS`、`verification-manifest.json`、`database-final-summary.json`、`dataset-sha256.json` 保存最终范围、行数和文件摘要。失败候选库/目录已删除，完整失败日志保留在 `dist/validation/M3-08/` 供追踪，不作为通过数据集。历史 M3-07/M3-06 等最终数据没有删除或重新播种。

| 材料 | 最终状态及用途 |
| --- | --- |
| `dependencies.json` | 三个私有 DSN、原 PG/Redis 容器、Redis 地址；只读取必要字段，不输出凭据 |
| `cdn_go_m308` / `dsn`、`CORE_SUCCESS` | 6 个测试节点，2 计划、8 目标；1 FAILED、1 CANCELLED。真实金丝雀/回退/并发调度/取消历史，标记存在时仅核对原状态 |
| `cdn_go_m308_native` / `native_dsn`、`native/` | 1 节点、1 Agent 身份、1 配置版本，3 计划（1 SUCCEEDED、2 FAILED）；实际升级后当前 1.10.0，保留两类回退记录和五分钟观察证据 |
| `native/signed-artifacts/` | 独立测试签名的 1.9/1.10/1.11 可执行程序与清单，OpenResty/Filebeat 成员为明确惰性 TEST ONLY 文件；实际运行时使用另外锁定的 OpenResty 运行包 |
| `native/agent/` | 原身份/密钥、配置、执行日志、journal 和每目标 previous/candidate；不得重新注册或以此生产签发 |
| `native/TEST-ONLY-*.pem`、`native/tls/` | 本轮私有测试配置/发行签名及 TLS 材料；没有借用生产信任根 |
| `cdn_go_m308_ui` / `ui_dsn`、`ui/` | 原 M3-07 UI 库克隆后迁移 0014，保留原身份密文；9 节点中 4 个本轮明确 TEST ONLY 节点，真实界面只受理 1 个升级计划。无 Agent 的计划随后因离线失败，页面没有假报升级成功 |
| `ui/test-only-m308-ui.json`、`ui/test-only-m308-artifacts/` | 固定 bigint 节点与独立签名目录（目标 1.10、最低 1.9），实际 U-046 拒绝和 403 权限负例没有创建额外计划 |
| `ui/reuse.json`、`ui/run/`、`ui/runtime.json` | 当前管理页与本地审查主控，7795 HTTPS；需要私有配置/测试信任根，不能当正式发行包。克隆中的 ES 凭据环境已移除，本项不重新签发 ES Key |

原 PG/Redis 容器继续保留：`cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres` / `cdn-go-e2e-12f3d4cc2b416c675a862a77-redis`。本轮临时 native/迁移/常规集成容器已经清理，审查 API/task 已停止。不要执行全局 prune、删除历史库，或重新执行 UI 的已受理提交用例。

依赖若停止，启动原容器并仅刷新私有端口：

```sh
docker start cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres \
  cdn-go-e2e-12f3d4cc2b416c675a862a77-redis
python3 - <<'PY'
import json, os, subprocess
from pathlib import Path
from urllib.parse import urlsplit
base = Path('frontend/admin/vue-vben/.cache/review/M3-08-final')
p = base / 'dependencies.json'
d = json.loads(p.read_text())
def port(container, number):
    return subprocess.check_output(['docker', 'port', container, str(number)], text=True).splitlines()[0].rsplit(':', 1)[1]
for key in ('dsn', 'native_dsn', 'ui_dsn'):
    u = urlsplit(d[key])
    d[key] = u._replace(netloc=u.netloc.rsplit('@', 1)[0] + '@127.0.0.1:' + port(d['postgres_container'], 5432)).geturl()
d['redis_address'] = '127.0.0.1:' + port(d['redis_container'], 6379)
p.write_text(json.dumps(d, indent=2) + '\n')
os.chmod(p, 0o600)
print('Private addresses refreshed; original data retained')
PY
```

核心原库只读核对；必须保留 `CORE_SUCCESS`，不要先删标记：

```sh
CDN_M308_DEPENDENCIES="$PWD/frontend/admin/vue-vben/.cache/review/M3-08-final/dependencies.json" \
  go -C backend test -tags=integration,m308_review -race -count=1 \
  -run '^TestM308PostgresUpgradePlanAndConcurrentScheduling$' -v ./app/admin/service/internal/data
```

原生数据只读复用经 Agent 的常规 integration 入口。必须保留 `native/SUCCESS`，避免重播已通过升级；命令只在内存传递 DSN，不把秘密写到 shell 参数或日志：

```sh
python3 - <<'PY'
import json, os, subprocess
from pathlib import Path
base = Path('frontend/admin/vue-vben/.cache/review/M3-08-final').resolve()
assert (base / 'native/SUCCESS').is_file()
d = json.loads((base / 'dependencies.json').read_text())
env = os.environ.copy()
env.update(CDN_M308_PG_DSN=d['native_dsn'], CDN_M308_REDIS_ADDR=d['redis_address'], CDN_M308_REVIEW_DIR=str(base / 'native'))
raise SystemExit(subprocess.call(['go', '-C', 'agent', 'test', '-tags=integration', '-race', '-count=1', '-run', '^TestM308RealLinuxUpgradeAndRecovery$', '-v', './internal/upgrade/integration'], env=env))
PY
```

如需重新执行全新的原生验收，使用常规集成标签且不传上述私有依赖，测试会创建临时 PG/Redis 和 Linux 运行容器；这会运行真实五分钟观察，不是原数据复用。还依赖 `dist/edge/cdn-openresty-<edge/VERSION>-linux-amd64.tar.gz` 缓存、`edge/images.lock.json` 固定镜像及 Go 工具链；运行包没有复制进本材料目录。真实 systemd/VM 安装仍需按既定任务获批执行。

页面复核在两个终端分别保持已有服务运行，不重新运行 e2e 初始化器：

```sh
python3 scripts/e2e/reuse.py frontend/admin/vue-vben/.cache/review/M3-08-final/ui 'master HTTPS api'
python3 scripts/e2e/reuse.py frontend/admin/vue-vben/.cache/review/M3-08-final/ui 'master task'
```

页面沿用原共享测试授权 API。若该服务也已停止，可在额外终端用同一 `scripts/e2e/reuse.py` 入口选择 `license api` 恢复原服务；不重新播种授权库，也不并行占用已有监听端口。

第三个终端仅运行原计划查看/越权拒绝用例。该角色登录建立会话，但不创建升级计划：

```sh
mkdir -p frontend/admin/vue-vben/.cache/m0-02
cp frontend/admin/vue-vben/.cache/review/M3-08-final/ui/runtime.json frontend/admin/vue-vben/.cache/m0-02/runtime.json
chmod 600 frontend/admin/vue-vben/.cache/m0-02/runtime.json
NODE_EXTRA_CA_CERTS="$PWD/frontend/admin/vue-vben/.cache/review/M3-08-final/ui/test-only-browser-ca.pem" \
E2E_BASE_URL=https://localhost:7795/admin/ E2E_REUSE_SERVER=1 \
CDN_M308_UI_FIXTURE="$PWD/frontend/admin/vue-vben/.cache/review/M3-08-final/ui/test-only-m308-ui.json" \
  pnpm --dir frontend/admin/vue-vben exec playwright test --project=master-auth \
  e2e/m3-node-upgrade.spec.ts --grep viewer
```

完成后停止自己启动的两个前台服务，并移除本轮临时全局 runtime 指针。复用脚本会刷新原配置的容器端口。测试 TLS 短期过期时可参考 [M3-07 的测试证书续期步骤](M3-07-dataset.md)，仅将 `base` 改为本轮 `ui`，保留叶证书私钥/SPKI；不能因此重建数据库或替换原身份。文件摘要对应交付时快照，后续端口刷新和会话会产生预期变化，不应据此重播升级。
