package data

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"

	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	entAPI "cdn-go/app/admin/service/internal/data/ent/api"
	"cdn-go/app/admin/service/internal/data/enttest"
)

func registeredAPI(path string) *permissionV1.Api {
	return &permissionV1.Api{Path: trans.Ptr(path), Method: trans.Ptr("GET"), Status: permissionV1.Api_ON.Enum()}
}

// M0-03: 同步保留 ID 和禁用状态，并停用闲置路由。 / Preserve IDs and disablement while retiring dormant routes.
func TestApiRepoSyncRegisteredAPIsPreservesResources(t *testing.T) {
	client := enttest.NewEntClientForTest(t)
	repo := newApiRepoSqlite(t, client)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	active, disabled, removed := registeredAPI("/active"), registeredAPI("/disabled"), registeredAPI("/tenants")
	disabled.Status = permissionV1.Api_OFF.Enum()
	for _, item := range []*permissionV1.Api{active, disabled, removed} {
		require.NoError(t, repo.Create(ctx, &permissionV1.CreateApiRequest{Data: item}))
	}
	before, err := client.Client().Api.Query().All(ctx)
	require.NoError(t, err)
	active.Description = trans.Ptr("refreshed metadata")
	require.NoError(t, repo.SyncRegisteredAPIs(ctx, []*permissionV1.Api{active, disabled, registeredAPI("/events")}))
	for _, old := range before {
		current, getErr := client.Client().Api.Get(ctx, old.ID)
		require.NoError(t, getErr)
		require.Equal(t, old.Path, current.Path)
		if *old.Path == "/active" {
			require.Equal(t, entAPI.StatusOn, *current.Status)
			require.Equal(t, "refreshed metadata", *current.Description)
		} else {
			require.Equal(t, entAPI.StatusOff, *current.Status)
		}
	}
	count, err := client.Client().Api.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 4, count)
	require.NoError(t, repo.SyncRegisteredAPIs(ctx, []*permissionV1.Api{active, disabled, registeredAPI("/events")}))
	afterCount, err := client.Client().Api.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, count, afterCount)
}

// M0-03: 后续失败须回滚整批更新、新增和停用。 / A late failure rolls back metadata, additions, and retirements together.
func TestApiRepoSyncRegisteredAPIsRollsBackBatch(t *testing.T) {
	client := enttest.NewEntClientForTest(t)
	repo := newApiRepoSqlite(t, client)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	item := registeredAPI("/existing")
	item.Description = trans.Ptr("before")
	require.NoError(t, repo.Create(ctx, &permissionV1.CreateApiRequest{Data: item}))
	item.Description = trans.Ptr("after")
	err := repo.SyncRegisteredAPIs(ctx, []*permissionV1.Api{item, registeredAPI("/new"), registeredAPI("/new")})
	require.ErrorContains(t, err, "duplicate registered API route")
	rows, err := client.Client().Api.Query().All(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "before", *rows[0].Description)
	require.Equal(t, entAPI.StatusOn, *rows[0].Status)
}
