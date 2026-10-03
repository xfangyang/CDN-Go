package singletenant

import (
	"math"
	"testing"

	"github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

// R-AUTH-07: zero is the sole valid tenant, including future 64-bit identity values.
func TestValidate_R_AUTH_07(t *testing.T) {
	require.NoError(t, Validate(0))
	for _, id := range []uint64{1, 42, math.MaxUint32, math.MaxUint64} {
		err := Validate(id)
		require.Error(t, err)
		require.Equal(t, 403, errors.Code(err))
		require.Equal(t, "NONZERO_TENANT", errors.Reason(err))
	}
}
