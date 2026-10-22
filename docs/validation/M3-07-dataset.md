# M3-07 最终数据集复用

本轮只保留一个最终材料根目录：`frontend/admin/vue-vben/.cache/review/M3-07-final/`。目录和程序 0700，私有文件 0600，均忽略于 Git。`SUCCESS`、`verification-manifest.json` 和 `dataset-sha256.json` 记录最终通过范围及 134 个普通文件摘要。本轮 API/task 和临时 native 进程已停，原依赖容器保留；全局临时 runtime 指针已移除，复核时按下文复制原指针。不要输出私有 JSON、DSN、签名材料、Key 或凭据，也不要重新播种、重新消费令牌或重新签发通过的 Key。[实现契约](../specs/node-lifecycle.md)、[验证记录](M3-07.md)。

| 材料 | 复用内容 |
| --- | --- |
| `dependencies.json` | 各子库的私有 DSN、原 PG/Redis 容器与 UI/原生目录；只刷新端口，不改凭据 |
| `cdn_go_m307` / `dsn` | 真实 PostgreSQL 生命周期最终历史：一个软删节点、吊销身份、两版配置、四个完成操作；用于原库只读复用 |
| `cdn_go_m307_keys` / `keys_dsn` | 真实 PG+ES 创建响应丢失、精确恢复、吊销、新代 Key 和静态密钥轮换的最终历史；`KEYS_SUCCESS` 标记后复用分支只读，不重新签发 |
| `cdn_go_m307_ui` / `ui_dsn`、`ui/` | 从既有审查夹具克隆，升级 0013 后加入明确 TEST ONLY 的节点及附加 IP；保留原身份密文。浏览器提交的异步操作、配置与进度供复核 |
| `cdn_go_m307_native` / `native_dsn`、`native-config/` | 真实 Linux Agent 的两次 APPLIED 历史、同一身份离线恢复后的 v2/HTTP 404/71 原文件不变证据；不重注册、不重放流量 |
| `es/private.json`、`es/ca.crt`、`es/node-key.json` | 专用 `cdn_master_m307` 账户、可信 CA、独立节点权限探针及三流 TEST ONLY 文档；凭据只读本地私有文件 |
| `ui/test-only-m307-ui.json` | 页面用例 ID 与权限夹具，不能据此生成生产节点 |
| `firewall/projection.json`、`firewall/TEST_ONLY_PROTOCOL_ADAPTER` | 原非空 PG 投影及隔离读回协议进程，重复读取保持指纹；没有修改宿主机规则 |

PG/Redis 继续复用 `cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres` / `cdn-go-e2e-12f3d4cc2b416c675a862a77-redis`。ES 继续复用 `cdn-go-m306-es-es-1`，不重新拉容器或倒入数据；原 M3-06 账户、流和历史数据保持。子库分别验证真实事务、真实 ES 密文、实际界面及原生 Agent，均属于同一最终通过材料，不保留失败候选库。不执行全局 prune 或删除历史审查数据。

依赖停止过再启动原容器：

```sh
docker start cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres \
  cdn-go-e2e-12f3d4cc2b416c675a862a77-redis cdn-go-m306-es-es-1
```

Docker 重启后用下面的脚本仅刷新私有连接地址，不输出密码、不执行迁移或播种：

```sh
python3 - <<'PY'
import json, os, subprocess
from pathlib import Path
from urllib.parse import urlsplit
base = Path('frontend/admin/vue-vben/.cache/review/M3-07-final')
def port(container, number):
    return subprocess.check_output(['docker', 'port', container, str(number)], text=True).splitlines()[0].rsplit(':', 1)[1]
def save(path, value):
    path.write_text(json.dumps(value, indent=2) + '\n')
    os.chmod(path, 0o600)
p = base / 'dependencies.json'
d = json.loads(p.read_text())
for key in ('dsn', 'keys_dsn', 'ui_dsn', 'native_dsn'):
    u = urlsplit(d[key])
    d[key] = u._replace(netloc=u.netloc.rsplit('@', 1)[0] + '@127.0.0.1:' + port(d['postgres_container'], 5432)).geturl()
d['redis_address'] = '127.0.0.1:' + port(d['redis_container'], 6379)
save(p, d)
p = base / 'es/private.json'
d = json.loads(p.read_text())
d['url'] = 'https://localhost:' + port('cdn-go-m306-es-es-1', 9200)
save(p, d)
print('Private addresses refreshed; data and credentials retained')
PY
```

原核心库只读复用（不重新运行要求空库的 `TestM307PostgresLifecycle`）：

```sh
CDN_M307_DEPENDENCIES="$PWD/frontend/admin/vue-vben/.cache/review/M3-07-final/dependencies.json" \
  go -C backend test -tags=integration,m307_review -race -count=1 \
  -run '^TestM307RetainedDatabaseReuse$' -v ./app/admin/service/internal/data
```

原 PG+ES Key 复用（必须保留 `KEYS_SUCCESS` 和原私有目录）：

```sh
CDN_M307_DEPENDENCIES="$PWD/frontend/admin/vue-vben/.cache/review/M3-07-final/dependencies.json" \
CDN_M307_ES_CONFIG="$PWD/frontend/admin/vue-vben/.cache/review/M3-07-final/es/private.json" \
  go -C backend test -tags=integration -race -count=1 \
  -run '^TestM307RetainedPostgresESKeyLifecycle$' -v ./app/admin/service/internal/data
```

页面重复复核只运行 `m3-node-lifecycle.spec.ts -g 'retained dataset'`，不要重新执行已经提交初始化/替换的整组用例。原 UI API/task 通过 `scripts/e2e/reuse.py` 启动，读取 `ui/reuse.json` 的私有配置，使用 7794 HTTPS、现有 CA 与原测试身份；不重新运行 fixture 准备测试。完整日志在忽略的 `dist/validation/M3-07/`，失败日志保留用于追踪，不作为通过证据。

分别在两个终端保持原服务运行：

```sh
python3 scripts/e2e/reuse.py frontend/admin/vue-vben/.cache/review/M3-07-final/ui 'master HTTPS api'
python3 scripts/e2e/reuse.py frontend/admin/vue-vben/.cache/review/M3-07-final/ui 'master task'
```

在第三个终端执行只读页面复核。TLS CA 必须在 Playwright 父进程启动前提供，不能等 global setup 才加载，否则 webServer 探活会误判并尝试启动新夹具：

```sh
mkdir -p frontend/admin/vue-vben/.cache/m0-02
cp frontend/admin/vue-vben/.cache/review/M3-07-final/ui/runtime.json frontend/admin/vue-vben/.cache/m0-02/runtime.json
chmod 600 frontend/admin/vue-vben/.cache/m0-02/runtime.json
NODE_EXTRA_CA_CERTS="$PWD/frontend/admin/vue-vben/.cache/review/M3-07-final/ui/test-only-browser-ca.pem" \
E2E_BASE_URL=https://localhost:7794/admin/ E2E_REUSE_SERVER=1 \
CDN_M307_UI_FIXTURE="$PWD/frontend/admin/vue-vben/.cache/review/M3-07-final/ui/test-only-m307-ui.json" \
  pnpm --dir frontend/admin/vue-vben exec playwright test --project=master-auth \
  e2e/m3-node-lifecycle.spec.ts -g 'retained dataset'
```

原生目录保存 Agent 身份、密钥、v2 及恢复证据，离线重启还依赖原 `dist/edge/cdn-openresty-<edge/VERSION>-linux-amd64.tar.gz` 缓存和 `edge/images.lock.json` 锁定的 Ubuntu 镜像；没有把运行包复制进此目录。此前主控进程夹具在保存签名私钥之前失败，因此不包含可继续签发新版本的全部主控部署材料。不要把此目录用于重新注册或重新发布配置。精确离线恢复命令：

```sh
CDN_M307_NATIVE_DIR="$PWD/frontend/admin/vue-vben/.cache/review/M3-07-final/native-config" \
  go -C backend test -tags=integration,agent_integration,m307_review -race -count=1 \
  -run '^TestM307RetainedLinuxConfigurationRestart$' -v ./app/admin/service/internal/server
```

UI 首次启动已将本轮克隆的短期测试证书更新为七天有效，保留原叶证书私钥/SPKI；历史夹具没有改动。过期后先停止本轮 API/task，只更新下列测试材料，不需要重建或导入数据库。此命令只供该 TEST ONLY 夹具使用，不处理生产证书：

```sh
python3 - <<'PY'
import os, subprocess, tempfile
from pathlib import Path
base = Path('frontend/admin/vue-vben/.cache/review/M3-07-final/ui').resolve()
tls = base / 'master-tls'
os.umask(0o077)
def openssl(*args):
    subprocess.run(['openssl', *map(str, args)], check=True,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
with tempfile.TemporaryDirectory(prefix='m307-test-tls-') as work:
    work = Path(work)
    openssl('ecparam', '-name', 'prime256v1', '-genkey', '-noout', '-out', work / 'ca.key')
    openssl('req', '-new', '-x509', '-key', work / 'ca.key', '-days', '7',
            '-subj', '/CN=TEST ONLY M3-07 temporary CA',
            '-addext', 'basicConstraints=critical,CA:TRUE',
            '-addext', 'keyUsage=critical,keyCertSign,cRLSign', '-out', tls / 'test-only-ca.pem')
    openssl('req', '-new', '-key', tls / 'test-only-key.pem',
            '-subj', '/CN=TEST ONLY M3-07 localhost', '-out', work / 'leaf.csr')
    (work / 'extensions').write_text('basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:localhost,DNS:admin.cdn.test,DNS:user.cdn.test,DNS:foreign.cdn.test,IP:127.0.0.1\n')
    openssl('x509', '-req', '-in', work / 'leaf.csr', '-CA', tls / 'test-only-ca.pem',
            '-CAkey', work / 'ca.key', '-set_serial', '307', '-days', '7',
            '-extfile', work / 'extensions', '-out', tls / 'test-only-cert.pem')
    (base / 'test-only-browser-ca.pem').write_bytes(
        (tls / 'test-only-ca.pem').read_bytes() + (base / 'license-tls/test-only-ca.pem').read_bytes())
for path in (tls / 'test-only-ca.pem', tls / 'test-only-cert.pem', base / 'test-only-browser-ca.pem'):
    path.chmod(0o600)
print('Only cloned test TLS certificates renewed; identity and data preserved')
PY
```
