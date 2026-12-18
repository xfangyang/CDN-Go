# WAF 规则与订阅格式（M7-09）

规格出处：总体规格 §9.14（WAF 规则页、订阅格式）、§8.10（`cdn_waf_library`、`cdn_waf_rule`）、§10.8。
机器可读的 JSON Schema 在同目录 [`waf-rule-schema.json`](waf-rule-schema.json)。主控的校验（`biz/waf.go`）、
订阅拉取、节点 Lua（`edge/lua/cdn/waf/rules.lua`）都按本文件；两端的判定结果由共用用例
`edge/test/fixtures/waf-rules.json` 对齐。

## 1. 规则

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | 字符串，1 到 64 字符，只含字母数字与 `._:-` | 规则编号。订阅规则靠它识别（库内唯一）；手动规则由主控生成。 |
| `name` | 字符串，1 到 64 字符 | |
| `enable` | 布尔 | 默认 `true`。 |
| `action` | `pass`、`observe`、`protect` | 直接放行、观察记录、防护处理。 |
| `action_config` | 对象 | 只对 `protect` 有意义：`{"status": 403}`（默认）；`status` 为 403、404、444，或 301、302、307（此时 `location` 必填）。`location` 是以 `/` 开头的路径，或 `http://`、`https://` 开头的地址，不超过 2048 字符，不含控制字符。 |
| `matcher_groups` | 数组，1 到 10 组 | 组间“或”。 |

组：`{"matcher": [条件, …]}`，1 到 10 个条件，组内“且”。一条规则的条件总数没有额外上限。

## 2. 条件

`{"field", "key", "op", "value", "transform"}`。

**`field`**（匹配项）：

| 代码 | 含义 | `key` |
| --- | --- | --- |
| `host` | Host（小写，去端口） | 不用 |
| `scheme` | 协议 `http` 或 `https` | 不用 |
| `method` | 请求方法（大写） | 不用 |
| `uri` | 完整 URI（路径加查询串，原样） | 不用 |
| `path` | 路径 URI（不含查询串，原样） | 不用 |
| `header` | 请求头 | 必填，请求头名 |
| `arg` | 请求参数（查询串与表单体里的同名参数，解码后的值） | 必填，参数名 |
| `cookie` | Cookie | 必填，Cookie 名 |
| `body` | 请求体（只取前 1 MB，只对文本类请求体） | 不用 |
| `ip` | 客户端 IP | 不用 |
| `country` | 国家代码（大写） | 不用 |
| `province`、`city`、`isp` | 省份、城市、运营商 | 不用 |
| `asn` | ASN 编号（只含数字） | 不用 |
| `tls_fingerprint` | TLS 指纹 | 不用 |
| `date` | 日期 `YYYY-MM-DD`（UTC） | 不用 |
| `time` | 时间 `HH:MM:SS`（UTC） | 不用 |
| `weekday` | 星期 `1`（周一）到 `7`（周日）（UTC） | 不用 |

`arg`、`header`、`cookie` 可能有多个值（重复的参数、重复的请求头）。条件对正向操作符是“任一值满足”，对
否定操作符（`ne`、`not_contains`、`not_regex`）是“没有一个值满足对应的正向条件”。

**`op`**（操作符）：`eq`、`ne`、`contains`、`not_contains`、`prefix`、`suffix`、`regex`、`not_regex`、
`exists`、`not_exists`、`gt`、`lt`、`in`（在列表中）、`in_cidr`（在 IP 段，只用于 `ip`）。

- `exists`、`not_exists`：不写 `value`；字段有非空值即为存在。
- `gt`、`lt`：把两边按十进制数字比较（只认 `123`、`-1.5` 这类写法，不认十六进制和指数），任一边不是数字则不成立；`value` 必须是这样的数字；`date`、`time` 按文本比较（格式固定，字典序即时间序）。
- `in`：`value` 是 1 到 1000 个字符串，任一相等即成立；`in_cidr`：1 到 1000 个 IP 或 CIDR。
- 其余操作符：`value` 是 1 个字符串，不超过 1024 字符。订阅里 `value` 可以写成字符串或字符串数组；主控存储与下发时
  统一成数组。
- `regex`：RE2 语法（Go `regexp`），不超过 512 字符；主控校验时编译，节点用 PCRE 执行。**不接受**回溯引用、前后瞻等
  RE2 不支持的写法。
- 字段、操作符的组合：`ip` 可用 `eq`、`ne`、`in`、`in_cidr`、`exists`、`not_exists`；`weekday`、`date`、`time` 可用
  `eq`、`ne`、`gt`、`lt`、`in`；`in_cidr` 只用于 `ip`；其余文本类字段可用 `eq`、`ne`、`contains`、`not_contains`、`prefix`、`suffix`、`regex`、`not_regex`、`exists`、`not_exists`、`gt`、`lt`、`in`。

**`transform`**（转换，可选数组，依次执行）：`lower`（小写）、`url_decode`（URL 解码，一层）、`length`（取字节长度，
结果是数字，必须是最后一个）。转换在比较前作用于字段值。`length` 之后只能用 `eq`、`ne`、`gt`、`lt`、`in`、`exists`、`not_exists`。

## 3. 订阅

订阅内容是一个 JSON 文档：

```json
{
  "version": 1,
  "generated_at": "2026-12-18T00:00:00Z",
  "rules": [
    {"id": "cve-0001", "name": "示例", "enable": true, "action": "protect",
     "action_config": {"status": 403},
     "matcher_groups": [{"matcher": [{"field": "path", "op": "contains", "value": "/cgi-bin/x", "transform": ["lower"]}]}]}
  ]
}
```

- `version` 必须为 `1`；`generated_at` 是 RFC 3339 时间，只做记录。
- 响应体不超过 **8 MB**，规则不超过 **5000** 条；未知字段直接拒绝；任一条规则不合法则**整份拒绝**，原来的规则
  保持不变（不做部分应用）。规则 `id` 在一份订阅里不能重复。
- 拉取由主控进行：地址必须是 `http` 或 `https`，经 SSRF 防护（禁止内网、回环、链路本地地址；解析后的地址也检查）；
  不跟随到内网的重定向；超时 30 秒。
- 更新间隔 5 到 10080 分钟，默认 360。拉取成功后用订阅规则整体替换该库里来源为订阅的规则；失败只记录
  `last_sync_error`，不改规则。订阅库不能手动编辑规则（手动规则每库最多 50 条，订阅规则最多 5000 条，二者不同库）。

## 4. 下发给节点的形式

配置包里 `waf_libraries` 是数组：`[{"id": "<库编号>", "name": "…", "rules": [规则, …]}]`（没有网站使用 WAF 时为 `[]`，
旧节点照常运行），只含启用的规则，条件的 `value` 一律数组。节点读入时在 `cdn.policy` 里把数组整理成以库编号为键的表
（`rules.index_libraries`，已整理过的表原样通过）。网站引用库的顺序写在 `site.waf.libraries`（库编号字符串数组）；网站的放行规则
在 `site.waf.allow`，写法同规则（动作固定为放行，最多 100 条）；`site.waf.modules` 只写不是“防护”的模块；
`site.waf.auto_ban` 含 `enabled`、`window_seconds`、`threshold`、`ban_seconds`。
只有主控确认网站套餐带 WAF 权限且开关打开时才下发 `site.waf`（R-WAF-02）。节点能力：`waf-v1`（读 `site.waf`、
`waf_libraries`、`firewall.waf`）；网站的 SQL 注入或 XSS 模块未关闭时另需 `waf-libinjection-v1`，由 Agent 在运行包里找到
`lib/libinjection.so.4` 时上报。`firewall.waf` 是 `{enabled, limits{10 项}}`，仅在运营者配置过时下发。

执行顺序（R-WAF-01）：网站放行规则 → 规则库（按网站选择的顺序，库内按规则顺序）→ 内置模块。
`pass` 命中即停止后面的一切 WAF 检测；`observe` 只写 WAF 日志，继续；`protect` 命中即按 `action_config` 应答并停止。
“观察”与“观察记录”不计入自动封禁（R-WAF-03）。

## 5. 自动封禁

`site.waf.auto_ban`：`{"enabled": true, "window_seconds": 60, "threshold": 20, "ban_seconds": 600}`。
同一 IP 在统计窗口内被 WAF 拦截（内置模块的拦截与规则库的 `protect`，不含 `observe`）达到阈值后封禁
`ban_seconds` 秒；封禁走 CC 的封禁机制（同一份封禁表、拉黑方式、IPSET、事件上报），原因记为 `WAF`。
范围：窗口 10 到 3600 秒，阈值 1 到 100000，时长 10 到 86400 秒。
