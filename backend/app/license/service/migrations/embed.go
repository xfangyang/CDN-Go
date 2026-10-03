// Package migrations 内嵌授权中心迁移，M0-06 仅提供空清单。 / Package migrations embeds license service migrations, with an empty manifest in M0-06.
package migrations

import "embed"

// Files 供共享迁移器校验；M1 新增 SQL 时将 *.sql 加入嵌入模式。 / Files is validated by the shared runner; add *.sql to the embed pattern when M1 introduces SQL.
//
//go:embed atlas.sum
var Files embed.FS
