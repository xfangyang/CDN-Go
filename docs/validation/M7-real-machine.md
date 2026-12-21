# M7 真机验收记录（阿里云新加坡两台测试机）

日期：2026-12-21。范围：重启换 IP 后的部署、Agent 0.8.5 修正、CDN 功能真机验收。节点测试均在节点本机用 `--resolve` + 不同回环源地址发起（不依赖 DNS，不触碰真实用户流量）。

## 部署与环境
- 主控/授权中心重建并发布 0.8.4/0.8.5；两个门户域名随 IP 变化重新签发 Let's Encrypt 证书（一次成功，未重试）。
- 节点 Agent 升级到 0.8.5，心跳正常；边缘配置发布到第 17 版。
- 修复的真机缺陷（有自动化测试，`M702*`）：Agent `UMask=0077` 使日志目录 0700 导致 OpenResty 无法写日志；验证码题库与 ACME 令牌在 nginx 缓存目录内被缓存清理器反复 `unlink`。0.8.5 后节点 5 分钟内 `unlink`/`emerg` 为 0。
- 修复管理端与用户端站点编辑页「WAF 防护」页签空白：文案 `||` 被 vue-i18n 当复数分隔符。新增 `packages/locales/src/message-syntax.test.ts`（旧文案上失败，新文案通过）。已重建部署，管理端 WAF 页签恢复正常。
- 修复：在 DNS 核对页点一次「确认覆盖」后，`cdn_dns_reconcile_action` 有了数据，这张表不在节点引用检查的已知表里，导致线路分组列表与套餐保存一律返回 503（`NODE_LIFECYCLE_ADAPTER_UNAVAILABLE`）。已把它加入已知表（审批记录不含节点或线路引用），新增 `TestM702ReconcileActionRowDoesNotBlockReferenceGuards`（旧代码失败、新代码通过）。

- 修复：防火墙控制通道在队列为空时，cjson 把空表编码成 `{}`，Agent 按数组读取失败，每次空闲轮询都报 `FIREWALL_CONTROL_RESPONSE_INVALID`（有封禁事件时是数组，封禁本身没丢；本机单测用的 dkjson 编码成 `[]`，所以一直测不出）。边缘端空结果显式标为数组，Agent 端也容忍 `{}`；新增 `TestM707EmptyListsFromCjsonAreNotInvalidResponses`（旧代码失败）和 `firewall_rpc_empty_spec.lua`（本机无 Lua，由 CI 运行）。

## 通过项（节点本机请求）
HTTPS/HTTP2、HTTP/1.1、TLS 1.2/1.3；HTTP→HTTPS 行为；缓存 MISS→HIT、`If-Modified-Since` 304、源站 404 透传；回源改到新 IP 生效。CC：JS、5 秒盾、简单点击、简单滑动四类挑战提交后放行且仅对本来源生效；错误答案、5 秒盾提前提交、令牌换来源均被拒；验证码/旋转/滑动/点击四类图片挑战页出图、验证码错误答案被拒；例外规则 ALLOW/BLOCK、白名单 IP、黑名单 IP；默认组「宽松」下同一路径第 61 次、总请求第 201 次触发挑战，不解题连续失败被拉黑。

WAF（站点开启 10 个内置模块为「防护」，自动封禁 60 秒内 3 次拦截、封禁 120 秒）：正常请求（含单引号、中文参数）零误杀；SQL 注入、XSS、文件包含、命令注入、Java/OGNL、PHP 代码注入、PHP 反序列化（gadget 类拦截、普通对象放行，设计如此）、模板注入14 条攻击全部 403；POST 体、Cookie、User-Agent（Shellshock）、上传 .php 同样拦截；白名单来源不绕过 WAF；第 4 次攻击后同来源正常请求也被封禁，其他来源不受影响。
停主控 130 秒：节点持续正常服务（缓存命中 200、攻击 403、源站 404 透传），主控恢复后节点心跳 2 秒内恢复，Agent 无报错。观察：主控不可达时 Agent 每秒重试一次并刷日志，无退避（节点多时主控恢复瞬间会有重连峰值，未按缺陷处理）。
套餐无 WAF 权限时保存站点 WAF 返回 403 `SITE_WAF_NOT_ALLOWED`，符合规则；在测试套餐打开 WAF 并「同步数据」后可保存。

## 未通过 / 未做
- 线路 A 记录改写失败，见 U-110；节点换 IP 无入口，见 U-109。
- 源站不发 `Accept-Ranges` 时 Range 返回 200（nginx 默认行为，测试源站为 Python 简易服务），未按缺陷处理。
- 未做：WAF 规则库（订阅）、URL 鉴权 A/B、IPSET 封禁与解封、自动切换、爬虫放行、TLS 防护、多节点、IPv6（需要自定义 CC 权限或第二个节点，留待后续）。
