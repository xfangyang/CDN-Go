# M7：登录错误提示、弹层间距、网站列表信息

日期：2026-12-23。分支 `claude/login-layout-fixes`，未部署。

## 范围

- **登录提示**：验证码错、账号密码错、限流、安全策略拦截、二次验证码错、密码强度和重复，原先被统一成“请求参数无效”或“没有访问权限”。后端补了错误原因和中文说明，三端按原因显示中英文提示并清空验证码。授权中心输错验证码计入限流。
- **布局**：抽屉和弹窗内容补默认间距；修正换行按钮组的负外边距（内容重叠的原因）；网站编辑页开关行和 WAF 模块重排。
- **网站列表**：两端增加协议与端口、证书状态与有效期、源站、防护、套餐。接口 `Site` 新增只读字段 `certificate`，只在列表返回。部署需同时更新后端和三端。

## 命令与结果

| 命令 | 结果 |
|---|---|
| `go build ./...`、`go test ./app/admin/... ./app/license/... ./pkg/...` | 通过 |
| `go test -tags integration ./app/admin/service/internal/data/` | 通过（含列表证书状态断言） |
| `golangci-lint run ./app/admin/... ./app/license/...` | 1 条与本次无关：`node_agent_repo_test.go` 的函数只被 `integration` 标签用例调用；加 `--build-tags integration` 查主控为 0 条 |
| 三端 `pnpm run typecheck`、`pnpm exec vitest run apps packages`（96 文件 555 项）、改动文件 `eslint`/`prettier`、`pnpm run build` | 通过 |

页面目检：本地开发服务接假数据接口（不连任何真实环境），看过两端网站列表、WAF 页签、线路解析抽屉、节点安装抽屉。

## 未运行

- 授权中心集成测试和主控浏览器用例（本机无 Docker）。
- 真实环境页面复核和登录错误提示目检（提示逻辑由单元测试覆盖）。
