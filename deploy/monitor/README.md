# 独立监控点安装

本目录只部署 `cdn-monitor`，不部署或操作节点 Agent、OpenResty、Filebeat、数据库和主控。规则以总体规格 §10.12、§15.3、U-063/U-064 为准。

安装器使用 Python 3.9 以上的标准库、可实际验证 Ed25519 的 OpenSSL、systemd 和 Linux amd64。启动前逐项检查，缺少依赖时报告明确错误，不隐式安装系统包或修改防火墙、sysctl。系统版本准入沿用当前原生组件维护快照；准入不代表完成该发行版虚拟机认证。运行时只需要静态二进制和 Linux ICMP 原始套接字能力；单元仅保留 `CAP_NET_RAW`，程序不能用忽略权限或 TLS 验证代替可用能力。

先通过独立可信渠道在机器上预置主控 CA、发行 Ed25519 公钥及各自指纹。CA 指纹为证书 DER 的 SHA-256；公钥指纹为 PKIX DER 的 SHA-256。两个文件都必须是普通 `0600` 文件，路径的任一现有分量不得是符号链接。安装令牌只从 `CDN_MONITOR_INSTALL_TOKEN` 环境读取，不放在命令行或 URL。

```sh
./install.sh \
  --master-url https://master.example.invalid:9443 \
  --ca-file /root/monitor-trust/master-ca.pem \
  --ca-sha256 "$MONITOR_CA_SHA256" \
  --release-public-key-file /root/monitor-trust/release-key.pem \
  --release-public-key-sha256 "$MONITOR_RELEASE_KEY_SHA256" \
  --version "$MONITOR_RELEASE_VERSION"
```

通过监控专属 Bearer 令牌读取 `/monitor/v1/installation` 的固定发行证明和唯一组件，再下载 `/monitor/v1/artifacts/{name}`。顺序为预置公钥指纹、Ed25519 签名、规范清单摘要/版本、白名单文件及完整大小/SHA、Linux amd64 ELF、二进制版本和真实 ICMP 能力；均通过后才部署和执行注册。可信公钥不从远端清单中取。`prepare` 先把原注册请求/凭据/令牌加密持久化，随后无新令牌的 `register --repair` 消费该请求，因此注册丢回包或重启不会另建监控点。心跳、轮询、请求超时、并发数由签发时显式运行参数提供，不新增旧程序频率或探测策略默认值。

固定安装范围是 `/opt/cdn-go/monitor` 和 `/etc/systemd/system/cdn-monitor.service`。归属清单只授权这些精确运行文件，清单/可信材料/运行配置是 `0600`，目录为 `0700`。主控生成下载脚本资产时运行：

```sh
python3 deploy/monitor/generate.py
python3 deploy/monitor/generate.py --output backend/pkg/monitorinstaller/install.sh
```

第二条命令的目标目录由主控资产包创建；该文件是生成资产，不能手改。仓库中的 `install.sh` 和 `uninstall.sh` 同样由本目录源生成。

普通卸载可以执行 `./uninstall.sh` 或 `./install.sh --uninstall`。先检查本机主控文件和主控 systemd 单元；存在主控就拒绝。只停止并移除哈希仍匹配本安装清单的 monitor 服务和可执行文件；单项失败继续汇总，未知、改动或符号链接文件保留，不递归删除父目录。报告位于 `install/report.json`，仅输出保留路径。以下材料原样保留：稳定身份/凭据、待注册意图、`conf/monitor.yaml`、主控 CA/发行公钥、签名清单及发行绑定、`state` 中全部 pending 和去重材料、归属清单和报告。卸载不会请求主控 API、禁用/删除服务端监控点或改 DNS。

```sh
./install.sh --repair --artifact-file /root/releases/cdn-monitor-linux-amd64
```

修复必须提供与保留发行绑定完全一致的原始签名二进制；安装器重新验签/核对完整大小和哈希，复用原身份、原注册意图和原可信材料，不接受新令牌、目标或信任参数。可执行文件已被普通卸载移除时也不需要解密并暴露待注册令牌给 Python。缺失或变化的材料会保留并报错，不能用清空状态修复。已有身份/意图或安装目录阻止全新安装。本项没有 `--purge-data`、`--force` 或任何等价的全部清理入口。

定向验证：

```sh
python3 -m unittest discover -s deploy/monitor -p 'test_*.py' -v
sh -n deploy/monitor/install.sh deploy/monitor/uninstall.sh
```

测试注入临时目录及命令 runner，只对受控文件进行删除，验签实际调用 OpenSSL。该结果不冒作真实宿主 systemd、发行版虚拟机或真实远程卸载验收。
