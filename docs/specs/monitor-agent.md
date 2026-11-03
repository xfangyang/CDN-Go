# 独立监控点程序与线协议（M4-05）

总体规格 §8.3、§9.6、§10.12 和 U-063/U-064 是上位规则。唯一 wire 源为 `backend/api/protos/cdn/monitor/service/v1/monitor.proto`；`backend/pkg/monitorproto` 提供签名、严格编解码和边界校验，独立模块 `monitor/` 构建 `cdn-monitor`。

## 身份、传输和显式参数

注册 `POST /monitor/v1/register` 使用安装令牌及持久的 `installation_id`、`registration_request_id`、32 字节随机凭据、版本/平台/能力。程序先以用途隔离的 AES-GCM journal 保存完全相同的请求，再发送；修复或重启复用它，响应丢失不生成另一组身份。注册成功只推进原 journal 的 point ID。目录 `0700`，密钥/journal/配置/可信文件 `0600`，文件有界、拒绝符号链接，原子 rename 前后同步文件和目录，进程互斥锁防止双实例。

已注册点调用 `POST /monitor/v1/heartbeat`、`GET /monitor/v1/targets`、`POST /monitor/v1/results`。HMAC-SHA256 输入是五行 `METHOD / EscapedPath / Unix时间 / nonce / 原始正文SHA256`；32 字节原始凭据不预哈希为另一个协议。头为 `X-Monitor-Id`、`X-Timestamp`、`X-Nonce`、`X-Signature`。允许时间偏差含 300 秒边界，nonce 保留 10 分钟且认证后才占用，存储不可用拒绝。路径必须在 `/monitor/v1/`，不能进入 `/agent/v1/`；身份、公钥用途、令牌和 `cdn:monitor:nonce:<point>:<nonce>` 与节点隔离。服务端凭据 AAD 为 `master:monitor-point:<id>:credential`，本地 journal 为 `monitor:journal:<installation_id>`。

主控连接必须 HTTPS、校验证书链/名称并核对预置 CA 指纹，禁止重定向、环境代理和凭据 URL。响应有界且不将远端错误正文回显。配置与 Register/Heartbeat 返回的四个运行参数均显式配置：心跳间隔、轮询间隔、请求超时和并发数。客户端按服务端已验证参数更新，不引入旧 5 秒/三点/状态码范围/冷却默认。

```yaml
master_url: https://master.example.invalid:9443
root: /opt/cdn-go/monitor
ca_file: /opt/cdn-go/monitor/conf/master-ca.pem
ca_sha256: REPLACE_WITH_CERTIFICATE_DER_SHA256
heartbeat_interval_seconds: EXPLICIT_SECONDS
poll_interval_seconds: EXPLICIT_SECONDS
request_timeout_ms: EXPLICIT_MILLISECONDS
concurrency: EXPLICIT_WORKERS
```

此段是字段说明，含占位符，不能直接运行。可选 `probe_ca_file` 增加显式受信任的目标 HTTPS CA，仍保留系统信任并正常验证名称，不提供跳过证书检查选项。

## 轮次、探测和结果恢复

每条 assignment 带 `target_id`、`round_id`、目标/策略/指派版本、字面 IP、协议、端口、path、Host、精确期望状态码、timeout 和服务端 deadline。点只执行自身经过认证连接得到的 assignment，不自行发现目标或构造新轮次。结合 response `server_time` 和本地请求开始时间保守计算可用时长，过期条目不重探；服务器的实际收件截止仍是最终准入依据。

HTTP(S) 总是拨号到指定 IP/端口，设置指定 Host，并以该 Host 或目标 IP 验证 TLS SNI/证书。path 不能带绝对域名/网络路径，连接不受 DNS 或代理替换。禁止跟随重定向；显式期望状态若是 3xx，检查原始 3xx 响应本身。TCP 实际建立指定连接。PING 使用真实 IPv4/IPv6 ICMP echo、随机挑战及精确源地址/ID/序号校验；Linux 需要 `CAP_NET_RAW`，权限不足是启动能力错误，不伪装成目标故障。超时覆盖整个探测，结果仅有成功、延迟、原 checked_at 和稳定去敏错误码，不上报响应正文。

结果完成即写入加密 pending journal，然后才发送。重启/丢回包重试完全相同的原结果和三个配置版本，不重新探测 pending，也不把旧结果改成当前轮。主控按 U-063 确定有效、重复、迟到或配置已失效。仅收到提交后返回的确定性 protobuf 二进制 SHA-256 及与批次精确对应的逐条 `ACCEPTED`/`DUPLICATE`/`LATE`/`INVALIDATED` receipt，才移除 pending 并保存已处理轮次。冲突、缺失、额外 receipt 或错误摘要都保留原结果。已处理集合只依据新的服务端时间在原 deadline 之后回收；服务器不依赖客户端集合保证判定幂等。

## 构建和操作

```sh
go -C monitor test -race -count=1 ./...
go -C monitor vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C monitor build -trimpath -ldflags '-X main.version=RELEASE_VERSION' -o ../dist/cdn-monitor ./cmd/cdn-monitor
cdn-monitor prepare --config /opt/cdn-go/monitor/conf/monitor.yaml
cdn-monitor register --config /opt/cdn-go/monitor/conf/monitor.yaml --repair
cdn-monitor run --config /opt/cdn-go/monitor/conf/monitor.yaml
```

`prepare` 的原令牌只由 `CDN_MONITOR_INSTALL_TOKEN` 环境变量提供；后续修复不再提供新令牌。`version` 输出绑定版本；`check-capability` 只检查原始 ICMP socket 权限；显式 `check-ping --ip ... --timeout-ms ...` 是受控本机验证入口。没有入站服务端口。

`snapshot --config <原配置>` 是只读诊断入口，不启动网络或初始化状态，不需要获取 daemon 的写锁。它通过原本地 keyring 校验加密 journal，只返回 point ID、稳定安装身份摘要、pending 数/原结果摘要和已完成数量，不返回注册请求、令牌、凭据、密钥或结果正文。缺文件、损坏密文、符号链接或不满足 `0600`/`0700` 时拒绝，不修改权限或重建材料。该入口也能在 daemon 停止后检查原 pending；Linux 进程联合验收的受控运行器见 [进程验证交接](../validation/M4-05-monitor-process.md)。

独立安装、普通卸载和本地原发行修复见 [安装说明](../../deploy/monitor/README.md)。普通卸载保留身份、意图、配置、可信材料、pending、归属清单和报告；没有监控点 purge，也不触发远程点删除或 DNS。

实际验证与未运行范围见 [程序验证记录](../validation/M4-05-monitor.md)。Linux ICMP、真实主控 TLS/PG/Redis/ES 联合证据由该任务统一记录，单元结果不代替这些环境。
