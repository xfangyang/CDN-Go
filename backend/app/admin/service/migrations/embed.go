// Package migrations 内嵌经审查的主控迁移，不执行自动建表。 / Embed reviewed master migrations without automatic schema creation.
package migrations

import "embed"

// Files 的根包含 atlas.sum 与顺序 SQL，供公共事务迁移器读取。 / Files exposes atlas.sum and ordered SQL at its root for the shared transactional runner.
//
//go:embed atlas.sum *.sql
var Files embed.FS
