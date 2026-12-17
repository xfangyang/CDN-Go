# S9 真机验收交接（2026-12-16）

## 环境
- ECS-1 47.237.111.116（私网 172.31.192.1）：主控、授权中心、Postgres、Redis、ES、测试源站（8081，`/opt/s9-origin/index.html`）。systemd：`cdn-s8-master-api`、`cdn-s8-master-task`、`cdn-s8-license-api`。源码 `/opt/cdn-go-src`，状态目录 `/opt/cdn-go-s8`。重建主控：`sh scripts/s8/rebuild-master.sh`（约 10 分钟，输出 `/root/rebuild.out`）。
- ECS-2 47.236.205.175：节点（`cdn-agent`、`cdn-edge`，Filebeat 未启）。
- 管理端 `https://admin.47-237-111-116.sslip.io/admin/`，用户端 `https://user.47-237-111-116.sslip.io/`（测试 CA，浏览器会告警）。管理员密码在 ECS-1 的 `/opt/cdn-go-s8/admin-login.txt`。
- 域名：`pulsehighspeedcdn.com`（套餐 CNAME，经 aliyun DNS 账号自动写入）；`pulsescdn.com`（客户站点，手动 CNAME）。站点 `awm.pulsescdn.com` → 套餐 CNAME `84a82q70l2qf.pulsehighspeedcdn.com` → `0wqt0dgqosq6.pulsehighspeedcdn.com` → 47.236.205.175。
- 中转执行器：GitHub `ops` 分支的 `jobs/<ecs1|ecs2>/NNN-*.sh` 由两台机器上的 `cdn-relay` 轮询执行，结果在 `results/`。任务输出会进 GitHub，禁止打印密钥。验收结束后卸载：`sh /opt/cdn-relay/relay.sh uninstall`，撤销 GitHub 令牌，删 `ops` 分支，删除阿里云 RAM 用户。

## 已通过
HTTP 端到端（真实 DNS 链路），第二次请求 HIT（站点缓存规则 `ALL 10m`）。

## 进行中：证书
- Let's Encrypt 验证和签发已成功，主控保存阶段曾因 ACME 账号 upsert 写 JSON map 失败（已修，commit 52d2462c，已部署到 ECS-1 需确认）。
- 重试任务 outbox 1905（`CERT_ISSUE`）：重建后执行 `update cdn_outbox set next_attempt_at=now() where id=1905 and status='RETRY'` 触发一次（每次都会向 LE 新下单，限额每周 5 张，别循环）。
- 期望 `cdn_certificate.status=VALID`，然后在用户端编辑网站启用 HTTPS、选证书、开 HTTP/2。

## 待验收
1. HTTPS、HTTP/2（`curl --http2 -I https://awm.pulsescdn.com/`）。
2. 修改源站 10 秒内生效（改站点源站或 `/opt/s9-origin/index.html`，注意缓存 10 分钟，必要时用刷新预热）。
3. 停掉主控后节点继续服务（`systemctl stop cdn-s8-master-api cdn-s8-master-task` 后访问站点，再启动）。
4. 发布含修复的节点版本并走真实升级流程。

## ECS-2 上的临时放权（修复发布前）
`chmod 0711 /opt/cdn-go /opt/cdn-go/edge /opt/cdn-go/edge/runtime /opt/cdn-go/edge/runtime/lualib`，`chmod -R a+rX /opt/cdn-go/edge/runtime/lualib`，`/opt/cdn-go/edge/acme` 为 0755。新节点版本应不再需要。

## 本轮发现并修复的缺陷（均在 main）
阿里云读取线路需 `NeedDetailAttributes=true`；权重开关改由系统开启（所有者 2026-12-16 确认，决策记录 `docs/decisions/2026-12-16-aliyun-weight-switch.md`）；缓存开启后 proxy 临时目录不可写；`cdn.acme`/`cdn.site_rules` 未预加载；ACME 令牌目录权限与位置；ACME 账号 upsert。

## 更新（2026-12-17）
HTTPS、HTTP/2、改源站约 6 秒、停主控、节点升级到 0.8.1 均已通过，ECS-2 的临时放权已还原。剩余：完整 `make check`、清理（中转执行器、GitHub 令牌、RAM 用户、ops 分支）、M7。
