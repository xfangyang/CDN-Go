# M3-05 最终数据集复用

本轮是 Lua/Agent 运行时验证，没有新增 PostgreSQL 库或迁移。M3-04 的 `cdn_go_m304`、M3-03 的原库、历史容器/卷和私有材料保持；现有六个 PG/Redis 容器的运行/停止状态未改变。无需为复用本项再拉数据库或倒数据。

## 唯一最终数据集

从仓库根起的私有目录：

`frontend/admin/vue-vben/.cache/review/M3-05-final/runtime/`

- `final/agent/`：原安装身份、加密凭据/本地密钥、加密应用日志及 v1/2/3/5 包与渲染目录；v4 在线改容量在写入前拒绝。当前 v5、前一正常版本 v2。文件 0600、私有目录 0700，勿加入 Git。
- `final/edge/`：原子 current 链接、受控启动配置和 PID 路径；最终 v5 是生产真实空集合的默认拒绝，原生测试源站/缓存/控制端口已经退出。
- `result/`：最终通过时实际 HTTP/Stream JSON 日志、error.log、7 行分钟计量及 SUCCESS 标志。拦截策略错误等预期失败诊断保留；没有真实秘密。日志中的原始头 JSON 字符串要二次解码，含义见 [契约](../specs/edge-base-lua.md)。
- `runtime.tar.gz`：本项确切的通过运行包副本，避免未来 dist/edge 更新影响复用；对应 4b42ec2a1dbdb2e477471445fc8c8f4a7424afc60ac93bb9778244673f666f69 输入。nginx / libinjection 原生 ELF 与 M0-11B 一致。
- `apply.test`：最后编译的 Linux/amd64 回放测试程序，0700；`cdn-agent` 是当前 Linux/amd64 静态交付编译产物，0700。两者不含真实凭据；实际身份从原私有文件读取。
- `dataset-sha256.json`：固定运行包、程序和计量证据校验值，0600。不要把后续版本产物覆盖到这个审查目录。

只保留这一份本轮可复用数据。此前失败候选和中间通过候选的运行目录已移除，原始日志在 `dist/validation/M3-05/` 保留；本轮两个中间 builder 镜像已确认无容器引用后定点移除。最终 builder `cdn-go-edge-build:4b42ec2a1dbdb2e477471445` 及此前既有镜像保留，没有全局 prune。测试/复用容器均已删除，无新常驻进程或对外端口。

## 使用原身份离线回放

下列命令已实际执行，使用固定运行包和原文件，无需 Go 编译、不启动主控、不连外网、不初始化数据库。只创建一个临时容器，退出自动删除；不对宿主机发布端口。

```sh
m305_review="$PWD/frontend/admin/vue-vben/.cache/review/M3-05-final/runtime"
docker run --rm --platform linux/amd64 --network none \
  --label cdn-go.m305=retained-reuse \
  -v "$m305_review:/fixture" \
  -e CDN_M304_LINUX=1 -e CDN_M305_REUSE=1 \
  ubuntu@sha256:f610ab94648195aa356059f5b41d6085c9d4d903c072430cdd1af7bdb646106b \
  sh -c 'mkdir /runtime && tar -xzf /fixture/runtime.tar.gz -C /runtime && exec /fixture/apply.test -test.run=TestM305RetainedReuse -test.v'
```

实测退出 0（1.02 秒），用例实际命中而非跳过：原身份/目录的 v5 恢复，实际 HTTP 404 和 TLS 拒绝均通过；原 `final/agent/` **147 个文件内容 SHA 前后逐项一致**。OpenResty 测试进程结束后退出，不重建安装身份或重新消费令牌。

如当前源码及锁定运行包仍匹配，也可从根目录运行：

```sh
CDN_M305_REUSE=1 \
CDN_M305_REVIEW_DIR="$PWD/frontend/admin/vue-vben/.cache/review/M3-05-final/runtime" \
  go -C agent test -tags=integration -p 1 -count=1 \
  -run '^TestM305RetainedReuse$' -v ./internal/apply
```

该命令最后实际通过（4.12 秒），会重编译回放测试程序；有后续未审查源码时优先使用上一条固定程序/运行包命令。不要对保留目录执行 `TestM305RealLua`：它用于干净候选数据，原身份的 completed=5 会跳过旧版本，不能当作重新播种命令。

## 证据与边界

[分钟计量](M3-05-metering.json)：HTTP 四个资源、Stream 三个资源。HTTP/2 并发峰值 2；正常站点 372 次、缓存命中 2，TCP/UDP 各 8 个完成会话，拒绝转发 1 次。正常源站 500 按体计费，停用网站/拒绝转发计费字节为零。全部计数与原生日志逐项一致。[完整验证](M3-05.md)。

这是受控基础策略流量，生产签名包仍为空网站/转发；本地额外 routing JSON 和 Nginx server 由测试装配，未开放生产 schema 或冒充 M6 的 CRUD/真实源站接入。最终已切回无夹具监听的 v5。

共享内存保证平滑重载保留；整进程停止后不会从导出证据反灌计费。持久 spool/确认/补报是 M3-06，Filebeat/轮转是 M3-10。本项复用证明旧配置与身份离线可恢复，不把文件证据冒充已完成的主控计费链路。
