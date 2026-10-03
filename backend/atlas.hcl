// 可选的开源 CLI 检查配置；常规生成走固定 Go 包的 migrategen。 / Optional community CLI inspection; normal generation uses pinned Go packages in migrategen.
// 仅由隔离开发库提供 URL，不配置生产地址。 / Only the isolated development database supplies this URL; no production URL is configured.
env "dev" {
  dev = getenv("CDN_MIGRATION_DEV_URL")
  migration {
    dir = "file://app/admin/service/migrations"
  }
}
