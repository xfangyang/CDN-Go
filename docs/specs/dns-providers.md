# DNS 服务商适配契约与第一批能力

M4-01，2026-10-24。依据总体规格 §9.5/§12、已确认 U-054/U-055。实现位于 `backend/pkg/dnsprovider/`，当前没有主控账号 CRUD、DNS outbox 或生产调用方；M4-02～05 继续接入。没有新增 Go 依赖、proto、表或生成文件。

## 统一对象与调用

Provider 保留七个方法，`Lines(ctx, zone)` 显式传入区域。`Zone` 包含服务商代码、原生 ID 和完整区域名字；ID 一律为字符串，包括超过 JavaScript 安全范围的整数。FindZone 查询精确托管区域，不按后两段推断父域；每个区域操作重新核验区域身份。Names 接受 ASCII/Punycode、按 DNS 语义规范大小写/末尾点；不接受 URL、相对名字或跨区域记录。

Record 的 ID 对应一个原生可操作对象，Values 保存完整集合；华为云多个值共享一个记录集 ID，不能拆成多个可删除项。ListRecords 完整读取原生分页后执行 AND 精确过滤，不返回部分成功；重复 ID、缺失分页元数据及不完整响应明确失败。原生未映射线路仍在记录中保留 ID，不冒充 DEFAULT。列表可读其他原生记录类型；本批通用写入覆盖 A/AAAA/CNAME，ACME TXT 继续由 lego 处理。

Upsert 空 ID 仅创建，不查找并接管同名记录；有 ID 时先确认其区域/名字/类型/线路相符，完整值集合由调用者明确提供。修改保留既有状态、代理及适用备注/权重；未变化的对象只读返回，避免反复无效修改。Delete 先在该区域精确查询原生 ID，再删除整对象；不存在返回 NotFound，不将失败当删除成功。阿里云原生修改/删除接口仅收 RecordId 时，也必须先完成库层的区域与对象核验。

这层提供明确的原生操作，不认定资源归属，不自动补齐/合并/拆分，也不实施单 IP 监控摘除。上层仍须证明完整期望及管理范围，遵守 R-DNS-03/04 的确认流程，单 IP 变化更新完整集合并保留其他值。M4-02 接入 generation、可靠任务及最终回读；不能把调用返回 nil 当作权威 DNS 已生效。华为云的 PENDING 状态继续原样返回。

网络/响应失败通过去敏 `Error` 返回类别、阶段、HTTP 状态、重试提示及 Uncertain；错误不带原始响应、密钥、签名或 URL。Uncertain 表示可能已有外部效果，先回读再重试。阿里云记录写入后修改权重失败时同时返回已知 Record.ID / PartialRecordID，不隐式回滚或丢掉 ID。脚本/领域层不得盲重试不确定创建。

## 能力表

Capabilities 是 API/适配器一般能力；线路按实际 zone 查询，权重还受套餐和前置开关约束。没有可核验结果就明确拒绝，不缓存“上次查询的域名”。当前不新增缓存失效策略。

| 代码/认证 | 原生单位 | 实际线路查询 | A/AAAA/CNAME 权重 | 原生分页 |
| --- | --- | --- | --- | --- |
| aliyun：AK/SK，可选 STS token；RPC HMAC-SHA1 | 单值记录 ID | DescribeDomainInfo 的本域名 RecordLineTreeJson / RecordLines，不使用全局目录代替域名权限 | 支持；仅适用原生类型，必须先只读确认该子域名/类型/线路权重组已开启，再调用 UpdateDNSSLBWeight。库不调用 SetDNSSLBStatus | PageNumber/PageSize，读取 TotalCount |
| dnspod：腾讯 SecretId/SecretKey，可选 session token；TC3 | 单值记录 ID | DescribeDomain 查询本域名套餐 Grade，再传 DomainId/Grade 到 DescribeRecordLineList | API 支持，受域名套餐/容量限制 | Offset/Limit，读取 RecordCountInfo.TotalCount |
| dnspod：国内 login_token；TLS 表单 API | 单值记录 ID | Domain.Info → Record.Line，传本域名 ID/grade，使用服务商 line_ids | API 支持，受企业 VIP 等前提限制；不默默忽略拒绝 | offset/length，读取 info.record_total |
| dnspod_intl：国际 login_token；TLS 表单 API | 单值记录 ID | Domain.Info → Record.Line，保留服务商返回的层级 ID 并只暴露可映射的内部线路 | 本批国际 A/AAAA/CNAME API 不提供该权重参数，Capabilities 为 false；不套用 SRV 权重 | offset/length，读取 info.record_total |
| huaweicloud：AK/SK，可选 security token；SDK-HMAC-SHA256 | 多值原生记录集 ID | 核验公网 zone 后查询系统标准线路及本 zone 的自定义/线路组；未识别的自定义名称不映射成内置线路 | 记录集级，API 范围 0～1000；系统显式设置遵循成员 1～100，读取保留原生值，省略保持原值 | limit/offset，读取 metadata.total_count |
| cloudflare：API token | 单值记录 ID | 核验本 zone 后只返回 DEFAULT | 普通 A/AAAA/CNAME 无权重，明确拒绝；不引入 Load Balancer 资源 | page/per_page，读取 result_info.total_pages |
| dnsla：API ID/Secret，HTTP Basic（M7-12） | 单值记录 ID（字符串） | `availableLine?domain=` 按域名查询；只取一级的电信/联通/移动/教育网/国内/海外，以及“国内”分支下的省份，运营商之下的同名省份不映射 | A/AAAA/CNAME 支持，范围 1–10 | pageIndex/pageSize，读取 total |
| dns51：API Key/Secret，MD5 签名（M7-12） | 单值记录 ID | 无按域名查线路的接口：固定基础线路 ID（0 默认、电信、联通、移动、教育网、国内），套餐不含的线路由服务商拒绝（3025）；无海外/省份 | 支持（复用 `mx`），范围 1–55，TXT 无权重 | page/pageSize，读取 pageCount |
| dnscom：API Key/Secret，MD5 签名（M7-12） | 单值记录 ID | `domain/getView` 按域名查询，按名称精确映射默认/电信/联通/移动/教育网/国内/境外，已禁用线路不返回 | 支持（复用 `mx`），范围 1–55 | page/paginate，读取 total |
| jdcloud：AccessKey，JDCLOUD2-HMAC-SHA256（M7-12） | 单值记录 ID | `viewTree`（按域名套餐 packId）按名称精确映射顶层线路，已禁用线路不返回；省份不映射 | A/AAAA/CNAME 支持，库内范围 1–100（原生 A/AAAA 可到 0） | pageNumber/pageSize，读取 totalPage |

写入 TTL 显式提供正整数，不替用户选择服务商默认；最终套餐下限由服务商验证并返回错误。Cloudflare 的 1 为原生 Auto 语义；新记录显式 DNS-only，更新不翻转既有代理状态。认证只使用 API 密钥/token，不使用账号密码。DNSPod 两种国内凭据模式互斥，token API 按官方要求显式提供 ContactEmail 构造 User-Agent。

内部线路为 DEFAULT/CN/OVERSEAS/CN_TELECOM/CN_UNICOM/CN_MOBILE/CN_EDU 和省份。映射只使用已核对的原生 ID/精确名称，并与实际查询结果取交集；没有对应就不支持，不回退成 DEFAULT。运营商细分省线路不误当作纯地域省线路。山西为 CN_SHANXI，陕西为 CN_SHAANXI；阿里云公开地域 ID 的 shannxi 拼写映射到后者。重复且不同原生 ID 指向同一个内部代码时拒绝模糊映射。

## 凭据、网络和实测边界

构造数据不持久化；Config 的打印/JSON 隐去凭据，复制凭据映射避免调用方改变已创建实例。端点固定，URI/名字不能指定任意服务器。默认 HTTPS 验证、20 秒请求超时、禁用重定向，不接受显式 InsecureSkipVerify；可信 Go 调用者可注入用于隔离回放/测试 CA 的 HTTPClient。响应最大 8 MiB，分页异常或超出防循环边界返回错误。

[五家手工入口](../../scripts/tests/dnsprovider/README.md)默认只读。roundtrip 另需所有者获批的隔离 zone/精确名字及环境作用域，依次创建/回读/更新/回读/删除/回读，仅清理本次返回 ID 且完整测试值仍匹配的对象。本轮自动化成功用例是明确标注的官方响应样例改编/有状态负例回放；另有使用明显假凭据实际录制的六组只读鉴权失败响应和独立签名向量。它们不构成真实账号写入成功或 M4 总体验收证据。

## 第二批（M7-12）

DNSLA、51DNS、京东云、DNS.COM 已实现，fixed endpoint 分别为 `api.dns.la`、`www.51dns.com`、`domainservice.jdcloud-api.com`（区域固定 cn-north-1）、`openapi.dns.com`。四家都是单值记录，没有记录集。无单条查询接口的（DNSLA、京东云）用区域列表按原生 ID 精确读取；51DNS 修改与 DNSLA 修改/创建只返回 ID，随后读回完整对象，读回失败返回 `Uncertain` 与 `PartialRecordID`。DNS.COM 只有 0/1 两个状态码：读取失败后再列表确认才返回 NotFound。ACME TXT 由本库自己写入（见 M6-06），不经过 lego。**DNSDUN 因没有可读的公开文档，经所有者确认排除，不接入（U-106）。**

测试用本地模拟服务与文档样例改编的响应、Python 标准库独立算出的签名向量；未做真实账号写入，手工入口见 `scripts/tests/dnsprovider/`。

## 官方依据

以下于 2026-10-24 核对公开文档/官方协议字段；文档示例、接口字段和实际录制来源在 testdata 中分别标注，不复制服务商产品文案。

- 阿里云：[域名实际线路与信息](https://help.aliyun.com/zh/dns/api-alidns-2015-01-09-describedomaininfo)、[原生记录详情](https://help.aliyun.com/zh/dns/api-alidns-2015-01-09-describedomainrecordinfo)、[权重组](https://help.aliyun.com/zh/dns/api-alidns-2015-01-09-describednsslbsubdomains)、[单记录权重](https://help.aliyun.com/zh/dns/api-alidns-2015-01-09-updatednsslbweight)、[组开关作用域](https://help.aliyun.com/zh/dns/api-alidns-2015-01-09-setdnsslbstatus)、[基础线路](https://help.aliyun.com/zh/dns/pubz-resolve-line-enumeration//)、[省级地域 ID](https://help.aliyun.com/zh/dns/pubz-regional-routes-mainland-china)。
- 腾讯 DNSPod：[按域名/套餐查线路](https://cloud.tencent.com/document/product/1427/56167)、[创建](https://cloud.tencent.com/document/api/1427/56180)、[原生记录详情](https://cloud.tencent.com/document/api/1427/56168)、[列表与索引延迟](https://cloud.tencent.com/document/product/1427/56166)、[官方协议字段](https://github.com/TencentCloud/tencentcloud-sdk-go/blob/master/tencentcloud/dnspod/v20210323/models.go)。
- DNSPod token API：[国内创建/修改/列表/详情](https://dnspod.github.io/dnspod-api-doc/records.html)、[国内线路](https://dnspod.github.io/dnspod-api-doc/domains.html)、[国际线路](https://docs.dnspod.com/api-legacy/domains.html#get-all-the-lines-allowed-for-a-domain-grade)、[国际记录列表](https://docs.dnspod.com/api/get-record-list/)、[国际记录详情](https://docs.dnspod.com/api/get-the-record-information/)、[User-Agent 与调用约束](https://docs.dnspod.com/api/api-development/)。
- 华为云：[原生多值记录集](https://support.huaweicloud.com/api-dns/dns_api_64001.html)、[更新字段](https://support.huaweicloud.com/api-dns/UpdateRecordSets.html)、[整对象删除](https://support.huaweicloud.com/api-dns/dns_api_64005.html)、[系统线路](https://support.huaweicloud.com/api-dns/ListSystemLines.html)、[zone 线路](https://support.huaweicloud.com/api-dns/ListPublicZoneLines.html)、[线路 ID](https://support.huaweicloud.com/intl/zh-cn/api-dns/zh-cn_topic_0085546214.html)、[签名规范](https://support.huaweicloud.com/eu/devg-apisign/api-sign-algorithm-001.html)。
- Cloudflare：[原生 DNS 记录 API](https://developers.cloudflare.com/api/resources/dns/subresources/records/)、[zone API](https://developers.cloudflare.com/api/resources/zones/)、[TTL 与代理状态](https://developers.cloudflare.com/dns/manage-dns-records/reference/dns-record-types/)。
- M7-12：[DNSLA](https://www.dns.la/docs/ApiDoc)、[51DNS](https://www.51dns.com/document/api/index.html)、[DNS.COM](https://www.dns.com/zh/docs/12/15)、[京东云云解析 API](https://docs.jdcloud.com/cn/jd-cloud-dns/api/overview)（请求结构与签名按其公开 SDK 源码核对），2026-12-18 核对。
