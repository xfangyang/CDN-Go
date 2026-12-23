# 全流程演练记录

计划见 [rehearsal-full](../plans/rehearsal-full.md)。

## 准备（2026-12-23，本机 arm64，`CDN_S8_NATIVE=1`）
- `go vet -tags integration,s8_testenv ./tools/e2e/`、`sh -n scripts/s8/{prepare-master,rebuild-master,setup-host}.sh`：通过。
- `go test -tags integration,s8_testenv -run '^TestS8PrepareTestEnvironment$' ./tools/e2e/`：自带授权中心方式通过；指向已有授权中心方式通过。
- 后者装出的主控实际启动：api、task 存活，验证码接口 200，授权未激活。
- 未运行：`setup-host.sh`（需全新 x86_64 主机，将在 ecs3 首次执行）；界面激活（在演练第 2 步验证）。

## 第 2 步：安装新主控（ecs3）
- 缺陷 R1（脚本）：`setup-host.sh` 在刚开机的主机上因系统自动更新占用 apt 锁失败，改为等待锁。
- ecs3（4 核 8G）：`setup-host.sh`、`prepare-master.sh`（指向现有授权中心）、`prepare-es.sh` 通过；Let's Encrypt 证书一次签发；本机外部访问管理端、用户端 200 且证书有效；授权未激活。
- 操作问题（非产品缺陷）：换证书时把配置备份留在配置目录，主控按设计拒绝启动，移出后正常。

## 第 1 步：授权
- 授权中心销售后台建客户、授权（编号 2）通过。
- 发现 R2：销售后台手工建的授权没有生成激活码的入口；激活码只能由商店客户领取已审核订单时生成（注册需要邮件，当前未配置 SMTP）。待所有者选择本次取码方式。
- 本次按方式 B（所有者 2026-12-23 同意）：脚本为授权 2 写入一个激活码哈希，原码只在授权服务器 root 专读文件。
- 缺陷 R3（已修，待部署授权中心）：商店把激活码按 6 位一组显示，授权中心只接受连写或 4 位一组，客户照抄会激活失败。改为 4 位一组；`vitest run --dom apps/license`、类型与规范检查通过；浏览器用例已同步改写，未运行。
- 界面激活通过：所有者首次登录后在“软件授权”页激活，状态“正常”，客户、授权 2、绑定 IP、节点额度 20 与授权中心一致；激活码已消费，取码文件已删除。
- 发现 R4（小，未修）：未激活时“当前模式原因”显示内部代码 `LICENSE_UNACTIVATED`。

## 第 3 步：解析与节点
- 两台节点信任文件就位：CA 指纹一致，能取到主控 `/agent/install.sh`，内网 9200 可达，80/443 空闲。
- DNS 账号（所有者填密钥）连接测试通过；根域名 `pulsehighspeedcdn.com`、区域“新加坡”、线路分组在界面建成。
- 发现 R5（小，未修）：线路分组列表的“区域”列显示区域编号而不是名称。
