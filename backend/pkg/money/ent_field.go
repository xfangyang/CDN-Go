package money

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/schema/field"
)

// EntField 用精确的 Scanner/Valuer 映射金额，禁止浮点中转。 / EntField stores exact amounts without floating point conversion.
func EntField(name string, optional bool) ent.Field {
	builder := field.Other(name, Amount{}).SchemaType(map[string]string{dialect.Postgres: SQLType})
	if optional {
		builder.Optional().Nillable()
	}
	return builder
}
