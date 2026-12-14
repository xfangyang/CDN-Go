# S8/S9 真实环境部署计划（项目所有者 2026-12-14 确认）

日期：2026-12-14。机器：阿里云国际新加坡两台 ECS，Ubuntu 24.04 x86_64，2 核 3.5 GB，40 GB 盘。执行方式：项目所有者在云终端粘贴脚本并回传输出（所有者 2026-12-14 选定）。

## 角色

| 机器 | 公网 IP | 角色 |
| --- | --- | --- |
| ECS-1 | 47.237.111.116 | 主控（管理端、用户端、API、任务）、授权中心、PostgreSQL、Redis（Docker），源站测试页 |
| ECS-2 | 47.236.205.175 | 节点（Agent、OpenResty、Filebeat），按 M3-10 安装脚本从主控安装页注册 |

ES 日志链路本轮不部署，S9 不依赖它；需要时另加。

## 步骤

1. ECS-1 准备：安装 Docker、Go、Node、构建依赖；从 GitHub 拉取源码（只读令牌由所有者在服务器上输入，不经过对话）。
2. ECS-1 构建主控、授权中心、Agent 与 OpenResty 运行包；生成仅用于本测试环境的发行签名、配置签名与通讯 TLS 材料（私钥只留在 ECS-1，权限 600）。
3. 启动 PostgreSQL、Redis，迁移，启动授权中心与主控，激活测试授权。第 2、3 步由 `sh scripts/s8/prepare-master.sh <公网IP> <内网IP>` 一次完成（实现在 `backend/tools/e2e/s8_testenv_test.go`，标签 `integration,s8_testenv`）：门户域名默认用 `admin.<公网IP横线>.sslip.io` / `user.<...>.sslip.io`，节点通讯地址默认 `https://<内网IP>:18443`；三个服务装为 systemd 单元 `cdn-s8-license-api`、`cdn-s8-master-api`、`cdn-s8-master-task`；管理员密码随机生成，只写入 root 可读的 `/opt/cdn-go-s8/admin-login.txt`。同一状态目录拒绝重复准备。
4. 管理端新增区域与节点，取得安装命令，在 ECS-2 执行，确认注册、心跳、配置下发（S8 完成标准）。
5. S9：测试域名接入 Cloudflare，套餐 CNAME 解析，按 M6 验收子集逐项检查（HTTP/HTTPS/HTTP2、二次 HIT、改源站 10 秒内生效、停主控后节点继续服务）。

## 需要所有者提供

1. GitHub 只读令牌（fine-grained，仅本仓库 Contents: Read），在 ECS-1 上输入。
2. 测试域名与仅限该 zone 的 Cloudflare API Token（DNS 编辑），S9 前提供，只在 ECS-1 以环境变量使用。

## 风险

- 粘贴执行需要多轮往返，构建输出较长，脚本会只打印摘要和失败行。
- 3.5 GB 内存构建前端可能吃紧，脚本会加 4 GB swap。
- 本环境的签名与 TLS 材料是测试用，不能用于交付。
