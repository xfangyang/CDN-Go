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
