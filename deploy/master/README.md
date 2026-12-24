# 主控安装（M9-01，总体规格第 15.2 节）

客户按授权中心下载页的命令执行 `install-master.sh`。发行工具（`backend/tools/release`）在打包时写入发行公钥和授权中心地址，仓库里的这份是模板，不能直接运行。

| 文件 | 内容 |
| --- | --- |
| `install-master.sh` | 环境检查、下载、验签、解包；验签前不解压、不执行包内内容 |
| `install.py` | 依赖安装、密钥与配置、初始化、启动、激活、卸载 |
| `generate.py` | 密钥、证书、配置和环境变量 |
| `es_firewall.py`、`cdn-master-es-firewall*` | 9200 白名单驱动、套接字服务和开机恢复 |
| `configs/`、`*.service` | 配置模板和两个 systemd 单元 |

包内 `share/` 的文件清单见 `scripts/release.sh`。

支持：Ubuntu 22.04/24.04、Debian 12/13（x86_64，至少 4 GB 内存、50 GB 磁盘）。PostgreSQL 17、Redis 7.2、Elasticsearch 9.5.4 从官方软件源安装，签名密钥指纹写在 `install.py`。Elasticsearch 按 Elastic License 2.0 等许可提供，安装程序不修改、不重新打包。

## 外部 Elasticsearch（第 15.2 节）

在下载页命令后追加下面的参数，密码按提示输入（也可用环境变量 `CDN_ES_PASSWORD`，不能写在命令行）：

```bash
--no-es --es-url https://es.example.com:9200 --es-user cdn_master --es-ca /root/es-ca.crt
```

- 版本 9.x。地址主控和所有节点都要能访问，证书须与地址相符。
- `--es-ca` 是签发该证书的 CA（PEM，不超过 128 KB），主控会下发给节点；公网证书就给对应的根证书，不要用整个系统证书包。
- 账号要先在该集群上建好。安装程序只读检查版本和权限，缺权限时打印所需角色（`generate.py` 的 `ES_ROLE`）并停止，此时只下载了程序包，还没有安装任何软件包或写入配置。建议用专用账号，不用 `elastic`。
- 索引模板按单节点设置（0 副本），多节点集群要注意数据没有副本。
- 本机不装 Elasticsearch，也不维护 9200 白名单；访问限制在该集群一侧配置。
- 卸载（含 `--purge-data`）不删除该集群中的数据、账号和节点 API Key。

## 9200 白名单（第 11.1 节）

默认由系统维护：nftables 表 `inet cdn_go_es` 只放行本机回环、主控 IP 和已接入节点的 IP，其余到 9200 的连接丢弃；其他端口和其他表不改。

- `master-task` 没有网络管理权限。它运行 `/opt/cdn-go/firewall/es-firewall`，经套接字交给 root 服务，该服务只能改这张表，只接受单个 IP 地址。
- 规则在内核里，重启后由 `cdn-master-es-firewall-restore.service` 按上次名单恢复，早于 Elasticsearch 启动。
- 执行过 `nft flush ruleset` 后要重启该服务：`systemctl restart cdn-master-es-firewall-restore.service`。
- 本表放行不覆盖其他防火墙的拦截：云安全组和 `ufw` 仍须允许节点访问 9200。
- 名单按节点的主 IP 和附加 IP 生成；节点经另一个出口地址访问主控时会被拦下，需在节点上把该地址登记为附加 IP。
- 安装时加 `--no-es-firewall` 表示自行管理，此时系统不改任何防火墙规则。

卸载保留数据时规则保持生效；`--purge-data` 停掉 Elasticsearch 后删除规则。

卸载：

```bash
sh /opt/cdn-go/uninstall-master.sh
```

彻底删除本安装的数据（要求输入 `DELETE` 确认）：

```bash
sh /opt/cdn-go/uninstall-master.sh --purge-data
```

本地检查（不装任何软件）：

```bash
sh scripts/check-master-install.sh --fixtures
```

## 出发行版本（M9-05）

在发行构建机（x86_64 Linux，有 Docker）的干净检出上执行。授权验签公钥、授权中心地址和发行签名私钥从环境变量读取，见 `scripts/release.sh` 开头：

```bash
make release VERSION=1.0.0
```

产物在 `dist/release/<版本>/`（三个文件全部上传授权中心），门禁记录在旁边的 `<版本>-gates.md`。当前只出 `trial`，程序未混淆（M9-04）。
