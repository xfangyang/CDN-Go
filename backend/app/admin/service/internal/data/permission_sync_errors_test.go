package data

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/enttest"
)

// M0-03: 关联清理失败必须中止同步。 / Failed cleanup must abort synchronization instead of retaining stale grants silently.
func TestPermissionSynchronizationPropagatesCleanupErrors(t *testing.T) {
	for _, kind := range []string{"api", "menu"} {
		t.Run(kind, func(t *testing.T) {
			client := enttest.NewEntClientForTest(t)
			ctx := enttest.NewSystemViewerCtx(context.Background())
			failure := errors.New("injected relation cleanup failure")
			hook := func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
					if mutation.Op().Is(ent.OpDelete) {
						return nil, failure
					}
					return next.Mutate(ctx, mutation)
				})
			}
			var err error
			if kind == "api" {
				client.Client().PermissionApi.Use(hook)
				err = newPermissionApiRepoSqlite(t, client).AssignApis(ctx, 1, nil)
			} else {
				client.Client().PermissionMenu.Use(hook)
				err = (&PermissionMenuRepo{log: newPermissionApiRepoSqlite(t, client).log, entClient: client}).AssignMenus(ctx, 1, nil)
			}
			require.Error(t, err)
		})
	}
}
