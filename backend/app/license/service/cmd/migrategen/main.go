// Command migrategen 仅用于本服务的开发迁移。 / Generate development migrations for this service only.
package main

import (
	entMigrate "cdn-go/app/license/service/internal/data/ent/migrate"
	"cdn-go/pkg/migrategen"
)

func main() { migrategen.Main("license", entMigrate.Tables) }
