# CDN-Go Agent

M3-02 交付 Linux x86_64 Agent 的注册、15 秒心跳、25 秒任务长轮询及受控制品下载公共实现。协议及本地持久化见 [说明](../docs/specs/agent-protocol.md)。安装脚本/systemd 在 M3-10，配置发布/应用在 M3-03/04，实际任务执行器按后续任务交付；当前领取未支持类型会明确回报 `UNSUPPORTED_TASK`。

从仓库根构建及验证：

```sh
make build
go -C agent vet ./...
go -C agent test -race -cover ./...
go -C agent test -tags=integration -race -p 1 -count=1 ./...
make check
```

`dist/cdn-agent` 为 CGO=0 Linux/amd64。`agent/go.mod` 只以 `cdn-go => ../backend` 共享公开协议/crypto，不跨 Go internal 边界，保留同一仓库目录结构。所有模块精确锁定于各自 go.mod/go.sum；离线构建需先在联网构建环境缓存对应源码及固定工具，再使用 `GOPROXY=off GOSUMDB=off GOWORK=off` 和原构建命令。不要单独复制 Agent 目录或把 sibling replace 改成浮动下载。模块及许可库存见 [版本决策](../docs/decisions/0002-versions.md)。

预先通过可信离线交付配置 CA，核对其证书 DER 的 SHA-256；将下列配置以 0600 保存到 `/opt/cdn-go/agent/conf/agent.yaml`。以下地址与散列占位值必须换成实际值，文件不包含安装令牌。

```yaml
master_url: https://master.example.invalid:9443
ca_file: /opt/cdn-go/agent/conf/master-ca.pem
ca_sha256: REPLACE_WITH_VERIFIED_CA_DER_SHA256
main_ip: 192.0.2.40
root: /opt/cdn-go/agent
openresty_binary: /opt/cdn-go/edge/nginx/sbin/nginx
```

`main_ip` 由运营方显式填写，可为未绑定网卡的 NAT/EIP 或私网 IPv4；程序不猜测地址。CA 文件同为 0600；生产构建只允许 HTTPS，验证证书链、主机名及 CA 指纹。OpenResty 必须已经可信安装，Agent 启动读取其真实 `-V` 版本。

首次启动前从安全输入向进程环境注入 `CDN_AGENT_INSTALL_TOKEN`，然后运行 `cdn-agent --config /opt/cdn-go/agent/conf/agent.yaml`。不把令牌写入命令行、配置、URL、日志或 shell 历史。程序读环境后立即解除该环境变量，身份及加密待注册请求在首次联网前同步落盘；确认注册后清除本地待注册令牌。

普通重启沿用身份。修复用 `cdn-agent --config /opt/cdn-go/agent/conf/agent.yaml --repair`，须保留原目录及密钥且不传新令牌；缺失/损坏身份不会自动生成新节点。此参数只恢复 Agent 协议进程，完整系统安装修复仍在 M3-10。

M3-03 增加 `internal/client.Config` / `ConfigResult`：从已认证的主控通道读取本节点版本，验证实际 gzip 字节的大小/SHA/节点及版本绑定签名，再严格校验 envelope 和分段摘要。调用方需使用注册时受信的配置公钥；不会因下载成功就报告 APPLIED。实际渲染、持久包、测试/重载/自检/回退留 M3-04，协议见 [配置发布契约](../docs/specs/config-publication.md)。
