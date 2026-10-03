# 实现进度

| 日期 | 任务编号 | 结果 | 验证命令 | 备注 |
| --- | --- | --- | --- | --- |
| 2026-10-03 | M0-01 | 完成 | 无（只调整目录和文档，未改代码） | 引入 GoWind 上游 `39e5b244`；上游文档移到 `docs/gowind/`；写入总体规格、AGENTS.md、决策记录 0001 |
| 2026-10-03 | M0-02 | 完成，停止等待审查 | `go -C backend build ./...`；`pnpm --dir frontend/admin/vue-vben run check:type`（每类裁剪后均通过）；`make check`（退出 0） | 六类裁剪、本地存储、零租户校验、固定工具链与 CI 完成；U-002/003/004 按确认落实；自动格式独立提交；全量 Go lint 0 issues、Buf/生成一致性/前端 lint/类型检查通过，单测 287/287、Playwright 3/3；[验证记录](validation/M0-02.md)、[完整门禁输出](validation/M0-02-make-check.txt)；未进入 M0-03 |
| 2026-10-03 | M0-03 | 完成 | `make -C backend api`；`go -C backend build ./...`；授权、路由、启动初始化和竞态回归测试；`make check`（退出 0）；`git diff --check` | Casbin 默认拒绝、完整真实路由和门户登记、原子管理员初始化；U-005 已落实；Go lint 0 issues、前端 287/287、Playwright 6/6；[验证记录](validation/M0-03.md)、[完整门禁输出](validation/M0-03-make-check.txt)；继续 M0-04 |
| 2026-10-03 | M0-04 | 完成 | `gow api`（backend 目录）；`make -C backend/app/admin/service ent`；接口契约、列表及幂等定向测试；PostgreSQL 集成与幂等竞态测试；`make check`（退出 0）；`git diff --check` | 管理端新前缀、64 位 TS 字符串、错误/时间/金额/列表契约、事务内幂等及 HKDF 文件签名完成；GoWind 32 位 ID 保持；Go lint 0 issues、前端 313/313、Playwright 7/7；[验证记录](validation/M0-04.md)、[完整门禁输出](validation/M0-04-make-check.txt)；无新增 UNKNOWN，继续 M0-05 |
| 2026-10-03 | M0-05 | 完成 | `scripts/generate-migration.sh initial`；`make migrate-check`；迁移器及启动检查真实 PostgreSQL 集成/竞态测试；开发 Compose 配置和健康检查；`make check`（退出 0）；`git diff --check` | Ent/Atlas 开发生成、内嵌整批事务迁移与只读启动检查完成；Atlas 许可证与源码自编译核实见决策 0004；无自动建表/SQL 播种/0002；Go lint 0 issues、前端 313/313、Playwright 7/7；[验证记录](validation/M0-05.md)、[完整门禁输出](validation/M0-05-make-check.txt)；无新增 UNKNOWN，继续 M0-06 |
| 2026-10-03 | M0-06 | 完成 | `gow api`（backend 目录）；`make -C backend openapi`；独立服务构建、健康及真实进程数据库隔离测试；主控环境覆盖回归；`make check`（退出 0）；`git diff --check` | 授权中心独立配置、公开健康接口、合法空迁移和三个协议空包完成；修复 GetConfig 副本上的环境覆盖失效；Go lint 0 issues、前端 313/313、Playwright 7/7；[验证记录](validation/M0-06.md)、[完整门禁输出](validation/M0-06-make-check.txt)；无新增 UNKNOWN，继续 M0-07 |
