package mixin

import (
	"testing"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/schema/field"
	"github.com/stretchr/testify/require"
)

// M0-04：新增业务 ID 和身份列为 bigint，时间为 UTC timestamptz，无租户字段。 / New business IDs use bigint and timestamps use UTC timestamptz without tenant fields.
func TestBusinessMixin_M0_04_ColumnContracts(t *testing.T) {
	for _, columns := range [][]*field.Descriptor{{BusinessID{}.Fields()[0].Descriptor()}, {UserID{}.Fields()[0].Descriptor()}} {
		for _, column := range columns {
			require.Equal(t, field.TypeUint64, column.Info.Type)
			require.Equal(t, "bigint", column.SchemaType[dialect.Postgres])
		}
	}
	for _, column := range (BusinessTime{}).Fields() {
		descriptor := column.Descriptor()
		require.Equal(t, "timestamptz", descriptor.SchemaType[dialect.Postgres])
		current := descriptor.Default.(func() time.Time)()
		require.Equal(t, time.UTC, current.Location())
	}
	require.Empty(t, (BusinessID{}).Policy())
	require.Empty(t, (UserID{}).Policy())
}
