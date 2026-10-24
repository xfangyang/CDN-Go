# M4-01 最终通过数据集与复用

日期：2026-10-24。唯一新增数据集为仓库内 [backend/pkg/dnsprovider/testdata](../../backend/pkg/dnsprovider/testdata/README.md)，13 份 JSON 均已参与最终通过的定向测试；完整性见 [SHA256SUMS](../../backend/pkg/dnsprovider/testdata/SHA256SUMS)。未创建数据库、卷、服务或测试端口。M3 原有最终通过组不迁移、不覆盖。

| 数据 | 数量 | 取得方式/边界 |
| --- | --- | --- |
| `official/{aliyun,dnspod_tc,dnspod_token,dnspod_intl,huaweicloud,cloudflare}.json` | 6 | 官方文档响应字段改编；文件保存核对日期、来源 URL 和改编说明。名字/ID/注释/值均为假数据，不是实网成功录制 |
| `recordings/*_auth.json`（相同六入口） | 6 | 2026-10-24 06:16:51～52 UTC，以内置 FAKE_M401 凭据向官方入口执行只读鉴权请求的实际拒绝响应；保存时间、方法/URL、HTTP 状态、响应体和假凭据说明。未接触真实账号数据，无 DNS 写入 |
| `signatures.json` | 1 | 从官方签名规范，用独立 Python 标准库计算的阿里云 RPC、腾讯 TC3、华为 SDK-HMAC 冻结向量；日期固定 2021-01-01、密钥明显为假值，不是可用实网签名 |

内存中的合成变体覆盖 101 条分页、空列表、异常分页、错对象/未知线路、24 路双 zone 并发、错误/超时和不确定写入；不另存失败候选或中间数据集。IP 使用文档保留网段，域名为 example/test/invalid；实际录制保留服务商非秘密 request ID，但不保存请求鉴权头或真实秘密。样例改编、合成数据、实网拒绝必须保持各自来源标记。

## 离线复用

在仓库根使用模块锁定的 Go 1.26.4；测试直接读取保留文件并在内存中回放，不联网、不需要环境凭据、不改动数据文件：

```sh
go -C backend test -race -count=1 -cover ./pkg/dnsprovider/... ./tools/dnsproviderprobe
```

在 `backend/pkg/dnsprovider/testdata` 目录核对原文件：

```sh
shasum -a256 -c SHA256SUMS
```

六组鉴权拒绝是最终通过的负例数据，不因服务商接口仍可访问就重新录制；复用不执行 `capture-auth.go`。需要更新外部响应时使用[录制器说明](../../scripts/tests/dnsprovider/README.md#已保留数据与只读录制器)，先写全新空候选目录，完成去敏/来源核对及离线回放后才替换本组并更新校验清单；中间候选按范围清理，不动历史通过组。

本组不证明真实账号写入成功、权威 DNS 已生效、M4 总体验收或双真实 VM 验收。真实手工验证须另有所有者获批的隔离 zone/精确名字及操作范围，并执行完整回读和定点清理。
