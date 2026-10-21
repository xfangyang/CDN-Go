# M3-04 最终数据集及复用

日期：2026-10-21。本轮只保留最终通过的数据；没有新增长期 PostgreSQL/Redis 容器，复用 M3-03 的同一组服务器，在独立库中测试。原始秘密及运行材料只保存在忽略目录，未提交。

| 资源 | 实值 |
| --- | --- |
| PostgreSQL / Redis 容器 | `cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres` / `cdn-go-e2e-12f3d4cc2b416c675a862a77-redis` |
| 命名卷 | 上述名字分别加 `-data`，沿用 M3-03 |
| M3-04 数据库 | `cdn_go_m304`，74 张 public 表（73 模型及迁移历史），迁移 0001～0011 |
| M3-04 主控/Agent 私有材料（0700） | `/Users/ifangyang/develop/CDN-Go/frontend/admin/vue-vben/.cache/review/M3-04-final/master` |
| 真实 OpenResty 夹具私有材料（0700） | `/Users/ifangyang/develop/CDN-Go/frontend/admin/vue-vben/.cache/review/M3-04-final/runtime` |
| 当前回环端口 | PG `127.0.0.1:61700`、Redis `127.0.0.1:61713`；重启以 `docker port` 为准 |

最终库有节点 1、Agent 1、变更 2、配置版本 2、blob 2。节点 ID 为字符串 `1`，主 IP `192.0.2.44`；v1、v2 均 SYNCED，期望/已应用为 2。这是受控初始化夹具，不能据此宣称 M3-07 生命周期或 M6 建站已交付。主控服务关闭后，真实 Agent 用原目录重启，HTTP 仍返回 v2 默认拒绝页；随后进程正常退出 0。最后一次验收含真实两秒合并的总耗时为 2.500 秒、2.550 秒，[逐阶段记录](M3-04-publication.json)。

只需复用现有服务器，不必重拉镜像或重新导入上述数据：

```sh
docker start cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres cdn-go-e2e-12f3d4cc2b416c675a862a77-redis
docker exec -it cdn-go-e2e-12f3d4cc2b416c675a862a77-postgres psql -U e2e -d cdn_go_m304
```

连接信息从 `master/dependencies.json`（0600）读取，不把密码抄入文档或命令行。`master` 同时保留了真实 Agent 二进制、`agent.yaml`、完整身份/凭据/本地 keyring、两版原包和渲染目录、TLS 材料、配置签名 PKCS#8 私钥、许可/制品公钥、测试主控 keyring、签名制品目录及 `result.json`；相关秘密和状态文件均核验 0600。保留主控测试 keyring 与信任公钥，是为了后续可以解密同一库并装配相同的协议夹具。它使用测试机器码提供者（64 个 `a`）及测试许可，不是可直接拿去部署的生产主控配置。

验收主控是生产处理器与仓储组成的 HTTPS 夹具，退出后没有长期监听，也不伪称保存了可直接运行的 API/task 主进程。后续装配同一测试服务时使用已保存的密钥、制品目录、数据库和 Redis，不重新生成信任根；需要新写入场景时先克隆此库或选择新的隔离记录，不能直接重放要求空库和新注册的原验收用例覆盖审查数据。

## 不依赖主控的 Agent/默认页审查

以下命令从仓库根执行，挂载位置必须仍为 `/fixture`，以保持已通过测试的绝对版本路径。镜像取锁定的 Ubuntu/amd64；这里只启动本地测试容器，端口只发布到回环，不使用安装令牌。

```sh
m304_review="$PWD/frontend/admin/vue-vben/.cache/review/M3-04-final/master"
m304_image=$(python3 -c 'import json; print(next(x["image"] for x in json.load(open("edge/images.lock.json"))["runtime_matrix"] if x["name"] == "ubuntu:24.04"))')
m304_version=$(cat edge/VERSION)
docker run -d --name cdn-go-m304-review --platform linux/amd64 --label cdn-go.m304=review \
  -p 127.0.0.1::80 -p 127.0.0.1::443 \
  --add-host host.docker.internal:host-gateway \
  -v "$m304_review:/fixture" \
  -v "$PWD/dist/edge/cdn-openresty-$m304_version-linux-amd64.tar.gz:/runtime.tar.gz:ro" \
  "$m304_image" sh -c 'mkdir -p /runtime && tar -xzf /runtime.tar.gz -C /runtime && exec /fixture/cdn-agent --config /fixture/agent.yaml --repair'
docker port cdn-go-m304-review 80/tcp
docker port cdn-go-m304-review 443/tcp
```

用输出的 HTTP 地址访问应为 404、“域名未配置”及 `X-CDN-Config-Version: 2`，HTTPS 对未知/缺失 SNI 拒绝握手；主控不可用的通讯重试是该离线审查的预期现象。完成后只停止和删除这个审查容器，保留挂载目录和数据库：

```sh
docker stop --time 5 cdn-go-m304-review
docker rm cdn-go-m304-review
```

上面恢复路径已在最终验收中实测，复用了原库/身份/文件，没有再次注册。运行包、编译缓存及 `dist/validation/M3-04/` 原始日志也保留。独立 OpenResty 夹具另外按保留策略保留 v9～v13，当前为不依赖临时源站的空节点 v13；v12 是已知 Host/SNI 的证书夹具，v10 是 TCP/UDP 转发夹具，均只作测试证据，不属于主控网站/Stream 业务数据。

## 清理及历史数据

失败轮次只使用上述独立 M3-04 库和同一个私有候选目录；修复后替换候选，没有每轮启动新的数据库服务器。失败原始日志保留，旧候选行/身份已清理，最终通过后不再重造。真实运行包/诊断、M3-04 应用及 M3-02 直接回归的所有临时容器均清理；M3-03 的 `cdn_go_e2e` 仍为节点 2、Agent 1、变更 3、版本 3、blob 1，未被本轮修改。历史 M3-01/02 归档及卷保持。
