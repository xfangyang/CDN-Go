# CDN-Go 后端辅助脚本

此目录沿用底座的环境、开发容器和进程管理辅助脚本。生产安装按总体规格 D5 使用原生安装，正式安装、升级和数据库备份验收在后续里程碑完成；这里的 Docker 脚本仅用于开发，不代表生产部署方案。

- `env/`：开发工具辅助安装。Unix 入口调用根目录固定版本生成器与 golangci-lint 安装脚本；日常验证优先按 `../README.md` 的 `make tools`、`make check` 流程。
- `docker/`：开发数据库和缓存管理；MinIO 及其依赖已删除。文件使用应用配置的本地目录。
- `deploy/`：保留的进程管理辅助脚本。
- `backup/pg_backup.sh`：保留 PostgreSQL 备份脚本，参见同目录说明；M9 尚未完成。

完整门禁在仓库根目录执行 `make check`。真实浏览器测试使用 `scripts/e2e/start.sh` 创建并清理独立 PostgreSQL 17、Redis 7.2 与本地文件目录，不使用这些长期开发容器。当前前端只保留 `frontend/admin/vue-vben`。
