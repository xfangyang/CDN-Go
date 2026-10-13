package money

import (
	"testing"

	"entgo.io/ent/dialect"
	"github.com/stretchr/testify/require"
)

// M1-01：可选金额为 NULL，必填金额不默认浮点零；两者使用同一精确 SQL 类型。 / Optional and required amounts share the lossless SQL type.
func TestM101EntFieldContract(t *testing.T) {
	for _, optional := range []bool{false, true} {
		d := EntField("amount", optional).Descriptor()
		require.NoError(t, d.Err)
		require.Equal(t, SQLType, d.SchemaType[dialect.Postgres])
		require.Equal(t, optional, d.Optional)
		require.Equal(t, optional, d.Nillable)
		require.Nil(t, d.Default)
	}
}
