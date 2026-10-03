# AGENTS.md — CDN-Go 实现规则

本仓库是一套对标 CDNFly v6 的 CDN 系统，全部用 Go 重新实现，包含授权中心与商店、主控（管理端、用户端、开放 API）、节点（OpenResty 加 Lua，Go Agent）和监控点。底座是 GoWind Admin。

## 必读顺序

每次开始工作前按顺序阅读：

1. `docs/00_master-plan.md` 的第 0 节（资料优先级、工作规则、术语）和第 6.8 节（沿用 GoWind 的约定）。
2. `docs/00_master-plan.md` 中当前任务所在的里程碑（第 16 节）以及任务引用的正文章节和规则编号（`R-xxx`）。
3. `docs/progress.md`（已经做到哪里）和 `docs/UNKNOWN.md`（尚未解决的问题）。
4. 涉及后端时读 `backend/AGENTS.md`；涉及前端时读 `frontend/admin/vue-vben/AGENTS.md`；新增 CRUD 模块时读 `docs/gowind/crud_module_guide/`。

`docs/00_master-plan.md` 是唯一的总体规格。GoWind 上游的指南（`docs/gowind/UPSTREAM_AGENTS.md` 等）与它冲突时，以总体规格为准。上游文档原本位于 `docs/`，现在整体位于 `docs/gowind/`，上游文件中写的 `docs/xxx` 对应 `docs/gowind/xxx`。

## 工作规则

1. 按第 16 节的任务编号顺序执行，一次只做一个任务。
2. 规格没写清楚时不要猜：在 `docs/UNKNOWN.md` 记录问题和临时做法，把临时做法做成可配置项或独立函数。
3. 小步提交。每次提交都能编译、测试全部通过。提交信息以任务编号开头，例如 `M0-03: 启用 Casbin 默认拒绝`。
4. 每条业务规则至少有一个自动化测试，测试名或注释写上规则编号。
5. 不逐行翻译旧项目 `/Users/ifangyang/develop/CDN-Rj` 的 Java 代码，只读它理解行为；旧项目的 Go 代码（`cdn-node-agent`、`cdn-ip-monitor`）可以拷贝后改造。
6. 不引入总体规格第 3 节以外的大型依赖。确实需要时先在 `docs/decisions/` 写决策记录（背景、选项、结论、许可证）。
7. 每完成一个任务，在 `docs/progress.md` 追加一行，并把总体规格第 16 节中对应的任务勾选为完成。
8. 完成标准见总体规格第 17.1 节，没有达到的任务不得标记为完成。门禁出现任何报错，都当作自己引入的问题修复。

## 安全红线

- 密码、令牌、私钥、DNS 凭据、激活码、API Secret 不得出现在代码、配置样例、日志、测试快照、截图和提交信息中。测试数据使用明显的假值；真实凭据只从环境变量读取。
- CDNFly 只阅读公开文档 <https://doc.cdnfly.com/>，不登录其演示站、不调用其接口、不复制其源码、文案、图片和品牌。
- 不在真实 DNS 服务商、真实节点或真实授权中心上执行删除或覆盖操作，除非项目所有者在当次对话中明确同意。

## 必须先停下来询问项目所有者的情况

- 要偏离总体规格的任何规定。
- 涉及计费金额、授权判定、DNS 写入或数据删除的规则存在歧义。
- 需要引入新的大型依赖，或需要付费的外部服务。
- 需要真实的服务器、域名、凭据或邮箱才能继续。

## 进度记录格式

`docs/progress.md` 每行格式：`| 日期 | 任务编号 | 结果 | 验证命令 | 备注 |`。
