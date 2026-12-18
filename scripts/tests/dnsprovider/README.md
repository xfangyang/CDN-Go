# DNS 服务商手工定向验证

M4-01；五个入口分别为 `aliyun.sh`、`dnspod.sh`、`dnspod_intl.sh`、`huaweicloud.sh`、`cloudflare.sh`。M7-12 增加 `dnsla.sh`、`dns51.sh`、`jdcloud.sh`、`dnscom.sh`，用法相同（DNSDUN 未交付，见 U-106）。共用 `backend/tools/dnsproviderprobe`，使用仓库固定 Go 1.26.4。默认 `check` 只执行凭据校验、FindZone、该 zone 允许线路和记录列表；不写 DNS。

真实验证须先有所有者明确提供的隔离测试 zone、精确记录名与创建/修改/删除范围。不能从节点安装/卸载授权推断 DNS 授权，不能拿生产既有记录测试。代码中所有 FAKE_M401 值都是假值，不构成可用凭据。

## 输入与调用

凭据只从 `CDN_DNS_CREDENTIALS_JSON` 环境变量读取，JSON 键名见下表。不要把真实值写入仓库、命令参数、shell 历史、截图或日志。可在私有终端关闭回显读入整段 JSON，再导出到进程环境；验证完取消环境变量。其他变量为非秘密测试作用域。

| 入口 | JSON 凭据键 |
| --- | --- |
| aliyun | `access_key_id`、`access_key_secret`；可选 `security_token` |
| dnspod（腾讯 API） | `secret_id`、`secret_key`；可选 `session_token` |
| dnspod（国内 token API） | `login_token`，内容为对应 API 的 ID/token 组合；不可同时提供腾讯密钥 |
| dnspod_intl | `login_token`，内容为国际 API 的 ID/token 组合 |
| huaweicloud | `access_key`、`secret_key`；可选 `security_token` |
| cloudflare | `api_token`，对应测试 zone 的只读/写入权限按实际模式准备 |
| dnsla | `api_id`、`api_secret`（HTTP Basic） |
| dns51 | `api_key`、`api_secret`（MD5 签名） |
| dnscom | `api_key`、`api_secret`（MD5 签名） |
| jdcloud | `access_key_id`、`access_key_secret`（JDCLOUD2-HMAC-SHA256；区域固定 cn-north-1） |

DNSPod token 模式另需 `CDN_DNS_CONTACT_EMAIL`，用于其官方要求的程序 User-Agent；不使用账号密码登录。`CDN_DNS_DOMAIN` 为经托管的精确根域名，例如 `example.co.uk`，不得只写后两段。`CDN_DNS_RECORD_NAME` 在只读模式可选，提供时按完整名字精确过滤。

```sh
# 先通过私有终端把凭据读入环境，再运行以下非秘密命令。
sh scripts/tests/dnsprovider/cloudflare.sh check
```

`check` 输出 JSON 包含实际 zone ID、允许线路代码、记录数量及已完成阶段；不输出凭据或整个 API 响应。凭据错误和权限不足原样失败为去敏错误，不伪装为空域名/空记录列表。

## 显式写入试验

只有 `roundtrip` 模式会写入。先运行 `check` 核对实际 zone，再显式设置：

- `CDN_DNS_RECORD_NAME`：该 zone 下获批且没有任何记录的完整测试名字；不允许 zone 顶点。
- `CDN_DNS_ALLOW_WRITES`：精确等于 `实际 zone ID:完整测试名字`，与本次解析结果逐字匹配。
- `CDN_DNS_RECORD_TYPE`：默认 A，也可指定 AAAA 或 CNAME；ACME DNS-01 仍使用 lego。
- `CDN_DNS_TTL`：明确的正整数秒，满足当前域名/服务商权限。
- `CDN_DNS_RECORD_VALUE`、`CDN_DNS_RECORD_VALUE_2`：获批、不同的测试值，脚本不生成真实 IP 或猜测目标。

```sh
sh scripts/tests/dnsprovider/cloudflare.sh roundtrip
```

各入口将依次新建 → 完整回读 → 按原生 ID 更新 → 完整回读 → 按原生 ID 删除 → 确认 ID 不再存在。默认线路须实际允许；不测试未获批线路、不启停权重组、不自动升级域名套餐。最长 2 分钟，每 3 秒回读，允许 DNSPod 的记录索引延迟；最终仍未确认则失败，不能只凭写请求成功报告通过。

异常清理只针对本次创建返回的原生 ID，且重新查询的完整对象仍与本次明确期望一致；已有同名记录、未知 ID 或其他值混入时拒绝接管/删除。创建超时且没有返回 ID 时不按名字自动认领，保留非秘密作用域供人工核查；脚本失败不代表外部没有效果。清理失败会同时返回原错误和清理错误，不能吞错。每次只在隔离名字运行，禁止并发写同一名字。

仅保留最终通过的 JSON 报告/数据集供复用；试验 DNS 记录须已精确清理并回读，失败候选按归属记录处理，历史通过数据不动。复用先执行 `check`，不得把重建试验记录当作原数据复用。实际服务商测试结果由对应验证记录注明，本脚本存在不等于已执行实网写入。

## 已保留数据与只读录制器

[M4-01 最终数据集](../../../docs/validation/M4-01-dataset.md)可完全离线复用，不需要真实凭据。成功响应样例改编、合成边界和实际鉴权失败录制分别注明来源，不能混称真实账号成功验收。

`capture-auth.go` 只使用源码内明显的 FAKE_M401 假凭据，对六种认证入口执行只读 VerifyCredentials 并保存拒绝响应；不读取环境凭据、不写 DNS。它拒绝覆盖任何非空目录。仅在需要重新核对公开入口时，指定新的空候选目录：

```sh
go -C backend run ../scripts/tests/dnsprovider/capture-auth.go ../dist/validation/M4-01/auth-candidate
```

这不是复用命令；候选须检查取得方式、去敏和离线回放后才可替换最终数据，失败/中间候选不保留。日常验证直接使用仓库已有数据，不重复录制。
