# 0006：ES / Filebeat 数据流最小权限验证

- 状态：U-007 已确认（2026-10-03 项目所有者），方案 1 的真实 ES / Filebeat 实测及完整 `make check-full` 通过，M0-10 验收通过。
- 依据：总体规格第 10.10、11 节，计划第 6.3、6.7 节及项目所有者确认的权限退路。
- 固定版本：Elasticsearch / Filebeat 9.5.4；官方镜像的 amd64、arm64 清单摘要见
  [`images.lock.json`](../../deploy/dev/es-probe/images.lock.json)。本机使用 arm64，CI 明确使用 amd64。

## 决策边界

初始化管理员预建精确命名的数据流、索引模板、显式 mapping 与 ILM。Filebeat 节点 Key 的索引
权限只允许 `cdn-access`、`cdn-stream-access`、`cdn-waf` 的 `create_doc`；不允许通配符、读、更新、
删除、模板管理、`auto_configure` 或索引管理权限。

首先用真实 Filebeat 测试无集群权限。若连接因版本读取被拒绝，先尝试
`cluster:monitor/main`；ES 不接受该动作写法，或接受后 Filebeat 仍因缺少 `cluster:monitor/*`
集群只读动作被拒绝时，改用 `["monitor"]`，不逐个追加动作。新增分支已由项目所有者在
U-007 确认，总体规格第 10.10 节对应提交为 `421803d`。被拒动作不是该前缀、无法确认动作或
改用 `monitor` 仍失败时明确退出并记录询问，不推定获得进一步扩权授权。
不能用直接 `_bulk` 成功代替 Filebeat 进程验证，不能伪造版本响应或放宽索引权限。

依据：[Filebeat 发布权限](https://www.elastic.co/docs/reference/beats/filebeat/privileges-to-publish-events)、
[Elasticsearch output](https://www.elastic.co/docs/reference/beats/filebeat/elasticsearch-output)。
以下记录原始失败证据、最终实测采用的权限与门禁状态。

## 2026-10-04 首轮实测与 U-007 确认

实际 `filebeat test output`（TLSv1.3、CA/主机名完整校验）结果：

| 集群权限 | Key 创建 | Filebeat 连接 | 证据 |
| --- | --- | --- | --- |
| `[]` | 200，实际权限已读回核验 | 退出 1；403，拒绝 `cluster:monitor/main` | [输出](../validation/M0-10-create-doc-only.txt) |
| `["cluster:monitor/main"]` | 200，ES 接受动作写法；实际权限已核验 | 退出 1；403，拒绝 `cluster:monitor/xpack/license/get` | [输出](../validation/M0-10-monitor-main.txt) |

两次索引权限都只包含精确三个流的 `create_doc`。首轮未运行 `monitor` 或额外许可证动作的试验，
因为当时第 10.10 节只允许在 ES 不接受动作写法时切换，而本次 ES 已接受。
随后 [U-007](../UNKNOWN.md) 已确认方案 1，允许在此集群只读动作拒绝下改用 `monitor`。
首轮临时容器、Key、数据卷、证书卷已清理，去敏状态记录见
[`M0-10-permission-probe.json`](../validation/M0-10-permission-probe.json)。

## 采用 monitor 的原因与权限边界

不逐个追加许可证读取等内部动作：Filebeat 升级可能引入新的集群探测动作，逐项列举会将
节点连接依赖在内部动作清单上。官方 [Filebeat 发布权限](https://www.elastic.co/docs/reference/beats/filebeat/privileges-to-publish-events)
明确要求集群 `monitor` 用于取得版本等集群信息。本项目采用这一集群权限，同时通过主控预建
模板、ILM、数据流和完整字段 mapping 保持索引权限只有 `create_doc`；不沿用官方示例的
`auto_configure`，其可行性仍必须由实际发送验证。

`monitor` 允许读取集群健康与状态、节点信息和统计等元数据；集群状态会暴露索引名称。
它不授予文档 search/get，文档读取仍需要索引 `read`。它也不授予修改 ILM、模板、数据流或
覆盖文档的权限。依据：[Elasticsearch 权限定义](https://www.elastic.co/docs/reference/elasticsearch/security-privileges)。
本项目接受上述元数据可见性，必须用真实负向请求证明文档和管理操作仍被拒绝。

最终实际采用并由管理员读回核验的 Key 权限如下，与项目所有者确认的配置一致：

```json
{
  "cluster": ["monitor"],
  "indices": [{
    "names": ["cdn-access", "cdn-stream-access", "cdn-waf"],
    "privileges": ["create_doc"]
  }]
}
```

## 确认后的实测记录

2026-10-04，运行 `python3 -u scripts/es-probe.py all`，运行 ID `run-ff5eca98d15d`，退出 0。
固定 arm64 镜像的实测状态见 [`M0-10-final-probe.json`](../validation/M0-10-final-probe.json)，
真实 Filebeat 连通及运行输出见 [`M0-10-monitor.txt`](../validation/M0-10-monitor.txt)。

- 无集群权限和 main 动作的两次 403 再次复现；只有缺少 `cluster:monitor/xpack/license/get`
  满足 U-007 新条件后才切换为 `monitor`。Key 权限由管理员读回核验，没有增加其他索引权限。
- `filebeat test output` 退出 0，TLSv1.3、证书链及主机名验证通过。真实 Filebeat 向三个数据流
  各写入 1 条；管理员核对全部夹具字段、类型及 `.ds-*` backing index，64 位 `node_id`
  `9007199254740993` 精确保留。各流重复 create 为 409，原文保持。
- 13 个 HTTP 越权用例均为 403，覆盖 search/get、update/index 覆盖、删除文档/数据流、
  写入 `cdn-ban`/未知流、创建索引/数据流、创建/修改模板、修改 ILM。bulk index 覆盖的
  外层 HTTP 为 200、操作项为 403；再次由管理员核对原文与数据流未改动。
- 集群状态和节点统计真实请求返回 200，文档 search/get 真实请求返回 403，验证元数据与文档
  的权限边界。匿名、错误 CA/主机名和明文 HTTP 拒绝均通过；临时环境已清理。

过程中的 hits 响应解析及 backing index 并发参数两处验证脚本错误均未计为通过，修复和失败
记录保留在 [验证记录](../validation/M0-10.md)。`make check` 已退出 0，前端单测 329/329、
Playwright 28/28，见 [完整日常门禁输出](../validation/M0-10-make-check.txt)。
完整 `make check-full` 退出 0，六系统 FFI/JA3 及重新创建环境的 ES/Filebeat 验证通过，
见 [完整门禁输出](../validation/M0-10-make-check-full.txt)。M0-10 验收通过。

## 安全与运行

单节点 ES 同时开启 HTTP / transport TLS，完整校验 CA 和主机名。宿主端口只绑定回环地址，
Filebeat 经临时项目内部网络连接。1 GiB 堆，禁用 mmap，3 GiB 容器内存上限，不修改全局 sysctl。
CA、ES 私钥和节点 Key 临时生成；Filebeat 只获得自己的 Key 和公共 CA，不能读取初始化密码或 ES 私钥。
异常路径同样清理当前项目，保留的证据已去敏。

## 许可证与发行边界

本次选用的是官方默认发行镜像，不是 `-oss` 构建；逐个读取镜像内实际 LICENSE 后记录许可和散列。
不把源码文件的 Apache / AGPL / SSPL 可选许可自动套用于官方发行包。
[Beats v9.5.4 根许可](https://github.com/elastic/beats/blob/v9.5.4/LICENSE.txt)明确区分源码目录与
默认、`-oss` 两类构建；[Elastic 许可说明](https://www.elastic.co/pricing/faq/licensing)及
[Elastic License 2.0](https://www.elastic.co/licensing/elastic-license)说明官方发行的限制。
项目只记录官方获取方式、版本与许可，不修改或重新分发镜像，不移除许可声明或绕过许可功能。

已直接读取固定 arm64 Filebeat 镜像的 `/usr/share/filebeat/LICENSE.txt`：其实际文件是
**Elastic License Agreement，Posted Date: April 20, 2018**，不能记成 ELv2，也不能记成 Apache-2.0。
SHA256 为 `7266712b8f919cb2cce1796767d79b987a948033a94b0b138bd5a60abe6710ec`。
条款区分基础功能内部使用、商业源码测试、转发和特定 SaaS 限制；本次只进行本地非生产验证。
客户安装仍直接从官方取得原发行包，项目不把 Filebeat 镜像或二进制加入自有运行包。

固定 arm64 ES 镜像 `/usr/share/elasticsearch/LICENSE.txt` 为 **Elastic License 2.0**，
SHA256 为 `48255018b41fc0e965b1115af7e6779bc218bb8a6747d561da800d5022622aa2`。
实际 ES 构建为 `9170df19cae1adb107b7b489b4d82dec66d7a337`，内含 JVM 26.0.2；
Filebeat 构建为 `ccdfcad1de773e22e494089f508162c52b027ee2`。
