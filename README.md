# CDN-Go

对标 CDNFly v6 的 CDN 系统，全部用 Go 实现：

- 授权中心与商店（销售方部署）
- 主控：管理端、用户端、开放 API、后台任务（运营方部署）
- 节点：OpenResty 加 Lua 数据面，Go Agent
- 监控点

总体规格与里程碑见 [docs/00_master-plan.md](docs/00_master-plan.md)，实现规则见 [AGENTS.md](AGENTS.md)，当前进度见 [docs/progress.md](docs/progress.md)。

底座为 [GoWind Admin](https://github.com/tx7do/go-wind-admin)（MIT 许可证，见 [third_party/licenses/go-wind-admin-MIT.txt](third_party/licenses/go-wind-admin-MIT.txt)），上游文档保存在 [docs/gowind/](docs/gowind/)。
