package data

import (
	p "cdn-go/api/gen/go/permission/service/v1"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"testing"
)

func TestM207OverviewMenuAlignmentKeepsIDAndCustomization(t *testing.T) {
	r := newMenuRepoSqlite(t)
	ctx := appViewer.NewSystemViewerContext(context.Background())
	a, err := r.entClient.Client().Menu.Create().SetName("Analytics").SetPath("/analytics").SetComponent("dashboard/analytics/index.vue").SetMeta(&p.MenuMeta{Order: trans.Ptr(int32(15))}).Save(ctx)
	require.NoError(t, err)
	other, err := r.entClient.Client().Menu.Create().SetName("test-only-custom").SetPath("/test-only").SetComponent("dashboard/analytics/index.vue").Save(ctx)
	require.NoError(t, err)
	require.NoError(t, r.AlignPortalOverview(ctx))
	require.NoError(t, r.AlignPortalOverview(ctx))
	got, err := r.entClient.Client().Menu.Get(ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, "dashboard/cdn/index.vue", *got.Component)
	require.Equal(t, int32(15), got.Meta.GetOrder())
	require.Equal(t, a.Status, got.Status)
	got, err = r.entClient.Client().Menu.Get(ctx, other.ID)
	require.NoError(t, err)
	require.Equal(t, "dashboard/analytics/index.vue", *got.Component)
}
