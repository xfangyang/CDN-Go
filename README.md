# 羽驿（Yuyi）

仓库与目录名沿用 `CDN-Go`。

对标 CDNFly v6 的 CDN 系统，全部用 Go 实现：

- 授权中心与商店（销售方部署）
- 主控：管理端、用户端、开放 API、后台任务（运营方部署）
- 节点：OpenResty 加 Lua 数据面，Go Agent
- 监控点

总体规格与里程碑见 [docs/00_master-plan.md](docs/00_master-plan.md)，实现规则见 [AGENTS.md](AGENTS.md)，当前进度见 [docs/progress.md](docs/progress.md)。

底座为 [GoWind Admin](https://github.com/tx7do/go-wind-admin)（MIT 许可证，见 [third_party/licenses/go-wind-admin-MIT.txt](third_party/licenses/go-wind-admin-MIT.txt)），上游文档保存在 [docs/gowind/](docs/gowind/)。

开发与验证说明见 [backend/README.md](backend/README.md)。在根目录执行 `make check` 可运行现有完整门禁；首次使用先按后端说明安装固定版本工具及前端依赖。Playwright 使用隔离的 PostgreSQL 17、Redis 7.2 和本地文件目录，需要本机 Docker。

`make build` 生成内嵌前端的 Linux x86_64 交付程序 `dist/cdn-master` 和 `dist/cdn-license`。各程序通过 `migrate`、`api`、`task` 子命令运行；主控的 API 和任务进程分别启动。用户端与授权中心当前是门户骨架，真实登录及业务分别在 M2、M1 实现。
