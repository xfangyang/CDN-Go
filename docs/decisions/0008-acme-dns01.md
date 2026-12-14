# 0008 ACME DNS-01 复用项目 DNS 服务商实现

- 日期：2026-12-13
- 任务：M6-06（R5）
- 状态：已采纳（项目所有者 2026-12-13 在决策卡片上选择）

## 背景

总体规格第 12 节写明“ACME DNS-01 的 TXT 记录直接复用 lego 对应服务商的实现”。项目在 M4-01 已有 `pkg/dnsprovider`，覆盖阿里云、DNSPod（腾讯云 API 与 Token）、DNSPod 国际版、华为云、Cloudflare，带录制响应测试、凭据加密存储和统一的错误分类。

## 选项

1. 按规格使用 lego 的服务商实现：会引入阿里云 tea、腾讯云 SDK、华为云等大量间接依赖，凭据格式还要再映射一层，且与运营方 DNS 账号走两套代码。
2. 复用 `pkg/dnsprovider`，补上 TXT 记录类型，用它实现 lego 的 `challenge.Provider`。

## 结论

选 2。lego 只负责 ACME 协议、验证值计算和解析传播检查；TXT 的写入与删除走 `pkg/dnsprovider`。运营方 DNS 账号与用户 DNS API 共用同一实现。

偏离点：规格第 12 节关于“复用 lego 服务商实现”的一句，以本记录为准。

## 许可证

不新增依赖。lego v5.5.2 为 MIT，已在 M0-12 核验。
