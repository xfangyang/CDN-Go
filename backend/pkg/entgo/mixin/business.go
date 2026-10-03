// Package mixin 定义新建 CDN 业务表约定，不修改 GoWind 表。 / Package mixin defines new CDN business schemas without changing GoWind tables.
package mixin

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/mixin"
)

// BusinessID 使用 PostgreSQL bigint 自增主键。 / BusinessID uses a PostgreSQL bigint identity column.
type BusinessID struct{ mixin.Schema }

func (BusinessID) Fields() []ent.Field {
	return []ent.Field{field.Uint64("id").Positive().SchemaType(map[string]string{dialect.Postgres: "bigint"})}
}

// BusinessTime 将业务时间存为带时区的 UTC 时间。 / BusinessTime stores business timestamps as UTC timestamptz.
type BusinessTime struct{ mixin.Schema }

func (BusinessTime) Fields() []ent.Field {
	now := func() time.Time { return time.Now().UTC() }
	column := map[string]string{dialect.Postgres: "timestamptz"}
	return []ent.Field{field.Time("created_at").Default(now).Immutable().SchemaType(column), field.Time("updated_at").Default(now).UpdateDefault(now).SchemaType(column)}
}

// UserID 引用 GoWind 用户时仍使用 bigint，不附加租户策略。 / UserID references GoWind users with bigint and no tenant policy.
type UserID struct{ mixin.Schema }

func (UserID) Fields() []ent.Field {
	return []ent.Field{field.Uint64("user_id").Positive().SchemaType(map[string]string{dialect.Postgres: "bigint"})}
}
