# 授权中心原生安装（M1-09）

仅供销售方在独立 Linux x86_64/systemd 主机安装授权中心和商店。支持 Ubuntu 22.04/24.04、Debian 12/13、Rocky Linux 9、AlmaLinux 9。安装 PostgreSQL 17.11、Redis 7.2.16 和带内嵌 license 门户的 `cdn-license`，不需要主控、ES 或 OpenResty。已有主控、授权中心、数据库服务/配置或同名服务账号时拒绝安装；已有安装目录（包括中断目录）一律拒绝覆盖。

本阶段完成本地脚本契约和真实 PostgreSQL/Redis/HTTPS 进程验收。六系统真实 systemd VM 首装、重复安装、升级、卸载：**未运行，M9 发行门禁**。没有上传或发布正式安装包，没有连接真实机器、域名、邮箱或 ACME。M0-11B 真实三机基线仍待另行批准，不能据此宣称正式发行。

## 准备输入

目标主机预备系统提供的 Python 3.9+、OpenSSL 3.x（含 Ed25519）、systemd、shadow-utils/passwd（useradd）、util-linux（runuser）及对应原生包管理器。它们是安装工具；运行 Go 服务无需 Python、Go、Node、Docker 或源码。安装目录默认 `/opt/cdn-go`，可用 `--root /srv/cdn-license` 改为独立目录；父目录须由 root 所有且其他账号不可写，不接受符号链接或共享临时目录。

将本目录的脚本、配置模板、四个 unit 和 `packages.lock.json` 作为同一份已审计安装工具分发，勿只复制 shell 文件。由可信渠道独立取得软件发行公钥 PEM 的 SHA-256，不得使用与待验安装包一起提供而未经核对的指纹。用于验证软件包的既有信任公钥，与新服务器自己生成的授权/发行私钥分属不同职责。

安装输入为本地、已下载的不可变文件：

- `cdn-license`：`make build` 的 linux/amd64、CGO=0 二进制，不使用 `dist/native/` 开发产物。
- `license-dependencies-<系统>-<版本>-amd64.tar.gz`，例如 `license-dependencies-ubuntu-24.04-amd64.tar.gz`：对应系统的离线原生包及 `packages.json`。
- `manifest.json`：沿用 `pkg/licenseproto` 的 v1 发行清单，Ed25519 签名覆盖 `cdn-go-release-manifest-v1\n` 加排序、紧凑的 JSON；文件名、大小、SHA-256 均在签名范围内。本安装工具要求清单恰好包含上述两个制品。
- 信任公钥 PEM、独立确认的 PEM SHA-256；门户 HTTPS 地址、证书链和 0600 私钥文件。证书须匹配门户主机名/IP 且当前有效。私有 CA 用 `--ca` 显式提供信任根；不会跳过 TLS 验证，不会接受令牌网址参数或以 HTTP 替代生产 HTTPS。

## 原生依赖包契约与试装打包

`packages.lock.json` 固定服务版本和六系统分支。制品准备机从 [PGDG 官方源](https://www.postgresql.org/download/linux/) 和 [Redis 官方源](https://redis.io/docs/latest/install/install-redis/install-redis-on-linux/) 收集**对应系统、amd64** 的确切版本和递归依赖，核对源签名/官方元数据散列，再放入专用输入目录；不能以别的 Redis 主版本、Valkey 或发行版默认 PostgreSQL 代替。系统共享库的安全修订由本次原生包完整清单固定，不借安装流程升级宿主已安装的软件。完整下载与各发行版实装证据由 M9 发行流水线补齐，本地夹具里的惰性假包不是可分发依赖。

输入目录只能包含 `packages.json` 和其列出的普通 `.deb`/`.rpm` 文件；不允许目录、符号链接、脚本、私钥、`.env` 或其他配置文件。`packages.json` 示例（摘要必须换成实际字节的散列）：

```json
{
  "schema": 1,
  "system": "ubuntu:24.04",
  "architecture": "amd64",
  "postgres": "17.11",
  "redis": "7.2.16",
  "packages": [
    {
      "name": "postgresql-17",
      "version": "17.11-1.pgdg24.04+2",
      "file": "postgresql-17_17.11-1.pgdg24.04+2_amd64.deb",
      "sha256": "<实际文件的64位小写十六进制SHA256>"
    }
  ]
}
```

上例仅展示字段，不是完整可安装清单。Deb 分支必须包含 postgresql-17、postgresql-client-17、redis-server、redis-tools；RPM 分支必须包含 postgresql17-server、postgresql17、postgresql17-libs、redis；两者均须包含干净目标系统尚缺的全部递归依赖。`version` 精确匹配 `dpkg-deb -f <包> Version` 或 `rpm -qp --queryformat '%{EVR}' <包>` 的输出；包名和架构也独立核验。Redis Deb 版本含 `6:` epoch。包及清单各有 SHA-256，整个依赖归档再纳入软件发行签名。

仅生成离线 **trial** 制品的辅助入口（输出放 `dist/`，不提交二进制）：

```sh
make build
python3 deploy/license/package.py --version <明确版本> --system ubuntu:24.04 \
  --binary dist/cdn-license --packages <已核验的原生包目录> \
  --signing-key <0600的既有软件发行私钥文件> \
  --published-at <UTC时间例如2026-10-16T00:00:00Z> \
  --output dist/license/<明确版本>/ubuntu-24.04
```

辅助入口不联网、不创建密钥、不把私钥打包，输出不可覆盖；只允许 trial 并用安装器独立验签。它不实现 M9 的 stable 发布门禁。安装过程中完全离线：APT 使用 `--no-download`，DNF 关闭全部仓库；缺包、摘要/签名/版本/架构不符直接失败。安装前屏蔽发行版默认 PG/Redis unit，Deb 分支通过 [create_main_cluster](https://manpages.debian.org/bookworm/postgresql-common/pg_createcluster.1.en.html#DEFAULT_VALUES) 禁止生成默认 PG 集群；只启动下述本项目独立服务。

## 安装

```sh
sudo sh deploy/license/install-license.sh --version <明确版本> \
  --files <已下载制品目录> --manifest <manifest.json> \
  --public-key <可信发行公钥.pem> --public-key-sha256 <独立确认的PEM文件SHA256> \
  --url https://<授权中心域名> --cert <证书链.pem> --tls-key <0600的TLS私钥.pem>
```

门户默认监听 `0.0.0.0:443`；需要其他 IPv4 地址/端口时显式传 `--listen <IP:端口>`，并在 `--url` 使用相同端口。数据库和 Redis 固定仅监听 `127.0.0.1:5432/6379`，预检须为空闲。不会修改防火墙、DNS 或申请 ACME，域名解析/证书由所有者准备。生产不要打开开发 HTTP 开关。安装不接收命令行密码、激活码或私钥正文。

顺序：预检 → 在私有临时目录验签、复制并校验所有输入 → 原子占用安装目录 → 离线安装并核验实际服务版本 → 创建独立服务账号 → 生成随机数据库/Redis/数据密钥、不同的 Ed25519 授权和发行密钥 → 配置独立数据库 → `cdn-license migrate` → `cdn-license initialize` → 启动 api/task → 验证受信任的 HTTPS 健康响应及全部 unit 活跃 → 启用开机启动。没有 SQL 身份种子或默认业务商品、钱包、客户。

安装只输出销售方登录地址和初始密码文件**位置**。初始账号为 `admin`；密码写入 `/opt/cdn-go/conf/license-keys/initial-license-admin.txt`（0600），只能在服务器本地安全读取，不能复制到命令参数、日志或工单。首次登录强制改密并登记/验证 TOTP 后才得到会话。登录后配置 SMTP、官网、套餐和收款钱包；安装器不提供虚构业务默认值。

## 文件与服务

| 路径/服务 | 用途与权限 |
| --- | --- |
| `bin/cdn-license` | root 所有的 0755 静态服务二进制，包含 license 门户 |
| `conf/license/license.yaml` | 0600，非秘密监听/连接结构；license 用户只读 |
| `conf/license.env` | root 0600，systemd 注入授权库/Redis 独立连接，勿输出 |
| `conf/license-keys/` | license 用户 0700；数据 keyring、不同用途 Ed25519 私钥、TLS、初始密码均 0600 |
| `data/license-postgres/` | cdn-license-db 所有，0700；独立原生 PG 实例，无主控表 |
| `data/license-redis/` | cdn-license-redis 所有，0700，密码认证及 AOF 持久化 |
| `data/license-releases/` | cdn-license 所有，0700；仅存待下载制品，不含任何签名私钥 |
| `releases/`、`license-install-state.json` | 已验清单/信任公钥及安装状态；不包含私钥 |
| `cdn-license-api.service` | HTTPS 门户、只投递任务；允许绑定低端口 |
| `cdn-license-task.service` | 消费任务及代码注册的周期任务，不监听门户，无绑定端口能力 |
| `cdn-license-postgres.service`、`cdn-license-redis.service` | 独立数据进程，与主控服务/数据库无关 |

四个服务使用独立账号、0077 umask、ProtectSystem/ProtectHome/NoNewPrivileges，输出到 systemd journal。业务 api/task 共用独立 license 账号，PG 和 Redis 各自使用另外的账号。停止/重启时一起检查四个 unit：

```sh
systemctl status cdn-license-api cdn-license-task cdn-license-postgres cdn-license-redis
curl --fail https://<授权中心域名>/healthz
```

`initialize --conf <配置目录>` 与 API 启动复用同一套 Go 播种；需由服务环境注入连接与密钥文件路径，以 license 用户执行。它不运行迁移、不启动监听器，不改变已有密码/角色授权/会话密钥；有未执行迁移或错服务库时失败。不要把秘密环境文件直接 `cat` 到日志，也不要依靠 shell `source` 执行其内容。

## 失败处理与备份边界

签名/摘要/信任公钥/TLS/平台不符时，在任何持久化安装动作之前退出。迁移、初始化、启动或健康检查失败/收到中断时，停止本次启动的服务；开机启用失败则撤销本次启用，保留配置、密钥、数据库和失败状态。不会删除数据库、回滚业务数据、重写密码、静默换版本或覆盖后重试。失败后先本地检查受限目录和 journal，向所有者提交脱敏原因；保留现场，修复/重装方案经审查后处理。

销售方的授权签名、发行签名和数据 keyring 必须单独安全备份，和数据库备份一并保护；私钥没有客户交付、下载或日志外发路径。备份自动化、升级/卸载和六系统正式 VM 发行验证仍属 M9。

## 验证

```sh
sh -n deploy/license/install-license.sh
sh -n scripts/check-license-install.sh
scripts/check-license-install.sh --fixtures
go -C backend test ./tools/buildscripts
go -C backend test -tags=integration -race -count=1 -run TestM109InstalledLicenseInitializationHTTPSAndRestart -v ./app/license/service/cmd/server
scripts/check-integration.sh
make build
scripts/check-build.sh
make check
```

夹具覆盖六系统包管理分支、完整性、权限、拒绝重复/混装、迁移与启动失败/中断保留等；Go 签名到 OpenSSL 验签互操作测试避免两套实现各自通过。真实进程测试使用本地临时原生二进制、独立 PostgreSQL/Redis、临时受信 TLS，验证初始化、首次改密/TOTP、HTTPS 门户、api/task 分离和重启持久化；不安装开发机系统包，不使用 systemd 桩冒充六系统实装。验证记录见 `docs/validation/M1-09.md`。
