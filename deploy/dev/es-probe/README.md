# M0-10：本地 ES / Filebeat 验证

只用于开发验证。固定 Elasticsearch 与 Filebeat 9.5.4，摘要见 `images.lock.json`。
本机 arm64 使用同版本原生 arm64；CI 与发行目标使用 amd64。不会修改全局 sysctl。

```sh
make es-check
make check-full
```

完整门禁必须运行此验证，缺少入口或任一断言失败都返回非零。日常 `make check` 不启动 ES。
也可按步骤调试同一个临时环境：

```sh
scripts/es-probe.sh prepare
scripts/es-probe.sh up
scripts/es-probe.sh verify
scripts/es-probe.sh down
```

分步模式默认状态在 `dist/validation/M0-10/manual`；全部自动测试创建随机目录并在失败路径清理。
目录内 `private.json` 为 0600，临时管理员密码与节点 Key 不打印、不提交。不要输出该文件、
不要运行会展开真实环境变量的 `docker compose config`；配置检查使用 `.env.example` 和 `--quiet`。
证书由固定 ES 镜像内的 certutil 生成，CA 私钥签发后删除，ES 私钥只在本次专用证书卷内；
Filebeat 仅挂载公共 CA。结束时只删除本次随机项目的容器、网络、数据卷和证书卷。

ES 仅绑定回环随机端口；1 GiB JVM 堆、3 GiB 容器内存上限、单节点，HTTP 和 transport 都开启 TLS。
Filebeat 使用内部 `https://es:9200` 且完整验证 CA 与主机名。测试不使用跳过 TLS 校验的选项。

初始化管理员预建精确命名的数据流、模板、显式 mapping 与 ILM；节点 Key 的索引权限始终仅为
`cdn-access`、`cdn-stream-access`、`cdn-waf` 的 `create_doc`。先实测无集群权限，再按第 10.10 节
退路尝试 `cluster:monitor/main`。ES 不接受该写法，或接受后 Filebeat 仍因缺少 `cluster:monitor/*`
集群只读动作被拒时，改用 `["monitor"]`，不逐个追加动作（U-007，项目所有者已确认）。
被拒动作不属于该前缀、无法确认动作或 `monitor` 仍失败时明确退出，不继续扩权。
Filebeat 的 setup、ILM 安装、模板安装和内部监控关闭。`cdn-ban` 由管理员预建，仅用于验证
节点不能写其他真实数据流。`monitor` 可见集群状态、节点统计和索引名称等元数据，不能读取文档。

验收必须运行真实 `filebeat test output` 和 Filebeat 采集进程，向三个目标流写入并由管理员读回
核对。节点 Key 的 search/get、写入 `cdn-ban`、自建索引或模板、修改 ILM、删除数据流及使用
index/write 操作覆盖文档都必须被拒；不能用直接 `_bulk` 成功代替 Filebeat 的发送结果。
权限选择回归保留原禁止扩大权限测试的约束，并增加只读动作退路与非只读动作拒绝分支。

`templates/mappings.json` 只是本次验证夹具，覆盖验证日志和 Filebeat 元数据，不是 M8 的生产全量模板。
四层夹具只用时间戳、验证 request_id 和节点 ID，不在这里定义尚未设计的业务日志字段。

原始去敏 Filebeat 证据、状态码和最终权限写入每次运行目录的 `report.json` 与对应文本文件。
提交时仅保留去敏验证记录，不提交镜像、证书私钥、Key、密码或 ES 数据。镜像来自官方仓库；
项目不修改或重新分发 Elastic 二进制，发行许可核对记录在决策 0006。
