这里仅跟踪占位说明，以支持干净检出的 Go 编译。构建脚本将管理端和用户端产物复制到 `admin/`、`user/`；缺少实际 `index.html` 时 API 启动会明确失败。

This tracked placeholder permits Go compilation from a clean checkout. The build script copies portal output into `admin/` and `user/`; API startup fails explicitly when a real `index.html` is missing.
