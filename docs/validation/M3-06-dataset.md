# M3-06 最终数据集复用

本轮唯一最终数据根目录（仓库相对路径）：

`frontend/admin/vue-vben/.cache/review/M3-06-final/`

材料均忽略于 Git；目录 0700、私有文件 0600、程序 0700。不要输出 `dependencies.json`、`es/private.json`、节点凭据、Agent 本地密钥或 auth.json；不要重新消费令牌/生成身份/重新播种此目录。外层及 runtime/result 的 SUCCESS 标志表明真实流量候选已通过。[验证](M3-06.md)、[计量证据](M3-06-metering.json)。

## 保留内容

| 位置/资源 | 内容与边界 |
| --- | --- |
| `dependencies.json` | 原 PG DSN、Redis 地址及容器名；不存入本文。使用原容器和原库，无需重拉/导入 |
| PG `cdn_go_m306` | 0012；两个节点，六行用量（节点 1 的实际 native 五行、节点 2 的受控 99 资源一行），两行真实主机指标。原凭据/密文、最新投影、outbox 和任务均保留 |
| PG/Redis | `cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres` / `cdn-go-e2e-12f3d4cc2b416c675a862a77-redis`；Redis DB 6 保存本项 nonce，其他历史库不重置、不 flush |
| ES | `cdn-go-m306-es-es-1`，Compose 项目 `cdn-go-m306-es`，TLS、CA、主控专用角色；实际锁定 9.5.4。卷及原数据保留，`es/private.json` 保存私有连接、CA 路径和凭据，`es/ca.crt` 是可信 CA |
| ES 数据 | `cdn-stat-minute` 与 `cdn-node-metric`；分钟逻辑行与上述六行 PG 同源，指标逻辑行两条。还有独立 TEST_ONLY_M306_ES 技术探针；修订/rollover 使物理数大于逻辑数，必须用 LatestPage 取最高修订 |
| `master/` | 原隔离目录、fixture、node.json、签名/许可材料及 Linux 主控程序；真实生产归属未开放 |
| `runtime/final/agent/` | 原注册身份、加密凭据/密钥、v1/v2、最后 v2，spool 已全部确认；76 个原文件内容经离线复用逐项 SHA 保持 |
| `runtime/final/edge/` | 原 current 和 Unix IPC；最终 v2 为真实空集合，HTTP 404、未知 TLS 拒绝；测试 HTTP/Stream 源站和 native 进程均退出 |
| `runtime/result/` | 五行原始计量、SIGKILL/原 spool 身份证据、通过标记；不作为重新入账的来源 |
| `runtime/runtime.tar.gz` | 精确通过的 native 运行包（输入 691cd17f84bcbe4106db9432；最后仅等价 Lua 换行的当前 builder 为 610c3b76bc5eec993d8f5907）；两个包的 nginx/libinjection 与 M0-11B 一致 |
| `runtime/apply.test`、`runtime/cdn-agent` | 最后源码编译的 Linux/amd64 程序，0700；`dataset-sha256.json` 保存通过材料摘要。回放从原私有材料读身份，不内嵌真实凭据 |

历史 M3-01～05 最终库/卷/私有材料保持。本轮失败候选目录、临时 `cdn_go_m306_upgrade` 和中间 builder `691cd17f84bcbe4106db9432` 清理，保留通过包文件、最终 builder `610c3b76bc5eec993d8f5907` 及此前既有镜像。完整失败/通过日志留 `dist/validation/M3-06/`，不保留第二份本轮身份数据集。不执行全局 prune。

## 启动原依赖

当前 PG/Redis/ES 均保留运行；以后停止过再执行：

```sh
docker start cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres \
  cdn-go-e2e-12f3d4cc2b416c675a862a77-redis cdn-go-m306-es-es-1
```

Docker 重启后随机发布端口可能变化；用下列命令**只更新连接地址**，不输出或重置凭据，不写测试行。等待三个服务就绪后再复用。

```sh
python3 - <<'PY'
import json, os, subprocess, urllib.parse
from pathlib import Path
base = Path('frontend/admin/vue-vben/.cache/review/M3-06-final')
def port(container, number):
    return subprocess.check_output(['docker', 'port', container, str(number)], text=True).splitlines()[0].rsplit(':', 1)[1]
def save(path, value):
    path.write_text(json.dumps(value, indent=2) + '\n')
    os.chmod(path, 0o600)
p = base / 'dependencies.json'
d = json.loads(p.read_text())
u = urllib.parse.urlsplit(d['dsn'])
auth = u.netloc.rsplit('@', 1)[0]
d['dsn'] = urllib.parse.urlunsplit(u._replace(netloc=auth + '@127.0.0.1:' + port(d['postgres_container'], 5432)))
d['redis_address'] = '127.0.0.1:' + port(d['redis_container'], 6379)
save(p, d)
p = base / 'es/private.json'
d = json.loads(p.read_text())
d['url'] = 'https://localhost:' + port('cdn-go-m306-es-es-1', 9200)
save(p, d)
print('Private dependency addresses refreshed; credentials and data retained')
PY
```

## 原数据库精确重试

以下命令实际命中过并通过。使用原凭据发一次已保存分钟的 HMAC 请求，验证用量内容、节点数、outbox 数不变，并从原 ES 读取五条逻辑行；不启动新主控守护进程、不注册新节点、不执行迁移/重新播种。

```sh
CDN_M306_REUSE=1 \
CDN_M306_DEPENDENCIES="$PWD/frontend/admin/vue-vben/.cache/review/M3-06-final/dependencies.json" \
  go -C backend test -tags=integration,agent_integration,m306_review -race -p 1 -count=1 \
  -run '^TestM306RetainedDatabaseReuse$' -v ./app/admin/service/internal/server
```

专用真实验收文件需要额外的 `m306_review` 标签（Agent 编译用 `integration,m306_review`，主控进程用 `integration,agent_integration,m306_review`）；普通 integration 不执行本机私有数据用例。标签只控制用例选择，实际运行仍严格要求输入。

不对最终目录运行 `TestM306RealMinuteIngestionAndESRecovery`：它要求空候选库，发现 SUCCESS 会拒绝。升级测试的临时克隆已经完成并清理，`upgrade_dsn` 不再是可复用环境；复用主库无需重做迁移。

## 原身份离线回放

以下固定程序/固定包命令已实际通过（最后 1.080 秒，用例 0.33 秒）。无需 Go 编译、主控/PG/ES或外网；只建临时容器，不发布宿主机端口，退出自动删除。

```sh
m306_runtime="$PWD/frontend/admin/vue-vben/.cache/review/M3-06-final/runtime"
docker run --rm --platform linux/amd64 --network none \
  --label cdn-go.m306=retained-reuse \
  -v "$m306_runtime:/fixture" \
  -e CDN_M304_LINUX=1 -e CDN_M306_REUSE=1 \
  ubuntu@sha256:f610ab94648195aa356059f5b41d6085c9d4d903c072430cdd1af7bdb646106b \
  sh -c 'mkdir /runtime && tar -xzf /fixture/runtime.tar.gz -C /runtime && exec /fixture/apply.test -test.run=^TestM306RetainedRuntimeReuse$ -test.v'
```

回放原注册身份 v2、真实 HTTP 404 / TLS 拒绝、HTTP/Stream Unix IPC 和空计量轮次；原 Agent 76 个文件内容保持。它验证原身份/配置恢复，不在 OpenResty 进程退出后将导出计量证据反灌共享区，也不把离线回放当作重新发送测试流量。
