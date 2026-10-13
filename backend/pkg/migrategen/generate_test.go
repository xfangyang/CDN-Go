package migrategen

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
)

// M1-01：错选/漏选服务模型不能把目标库当成空模型清空。 / Missing service tables must never produce a destructive empty target.
func TestM101RejectEmptyServiceSchema(t *testing.T) {
	err := Run(context.Background(), Options{Directory: t.TempDir(), Name: "initial"}, "", nil)
	require.ErrorContains(t, err, "non-empty service tables")
}
