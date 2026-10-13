// Package migrations 内嵌独立授权库的追加式迁移。 / Package migrations embeds append-only license database migrations.
package migrations

import "embed"

// Files 由共享执行器校验并在一个事务内执行。 / The shared runner validates and applies Files in one transaction.
//
//go:embed *.sql atlas.sum
var Files embed.FS
