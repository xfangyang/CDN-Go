package data

import (
	"context"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/mailtext"

	appViewer "cdn-go/pkg/entgo/viewer"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/structpb"
)

// M7：品牌名称与 Logo 由站点设置决定，旧的内置名称在启动时换成新名称。
func TestM7Branding(t *testing.T) {
	client := enttest.NewEntClientForTest(t).Client()
	customers := m202Repository(t, client, "sqlite3")
	r := NewSystemRepo(customers)
	ctx := appViewer.NewSystemViewerContext(context.Background())

	got, err := r.Branding(ctx)
	require.NoError(t, err)
	require.Equal(t, mailtext.DefaultBrand, got.Name)
	require.Empty(t, got.Logo)

	site, err := r.GetSection(ctx, "site")
	require.NoError(t, err)
	logo := "data:image/png;base64,iVBORw0KGgo="
	values, err := structpb.NewStruct(map[string]any{"name": "Test-only CDN", "logo": logo})
	require.NoError(t, err)
	_, err = r.UpdateSection(ctx, &pb.UpdateSystemSettingRequest{Section: "site", Data: &pb.SystemSetting{Values: values}, Revision: site.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name", "logo"}}})
	require.NoError(t, err)
	got, err = r.Branding(ctx)
	require.NoError(t, err)
	require.Equal(t, "Test-only CDN", got.Name)
	require.Equal(t, logo, got.Logo)
	require.Equal(t, "Test-only CDN", r.BrandName(ctx))

	row, err := client.CDNSetting.Query().Where(cdnsetting.SectionEQ("site")).Only(ctx)
	require.NoError(t, err)
	row.ValueJSON["name"] = "CDN-Go"
	require.NoError(t, client.CDNSetting.UpdateOne(row).SetValueJSON(row.ValueJSON).Exec(ctx))
	require.NoError(t, customers.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error { return initializeSystemSettings(ctx, tx) }))
	got, err = r.Branding(ctx)
	require.NoError(t, err)
	require.Equal(t, mailtext.DefaultBrand, got.Name)
	require.Equal(t, logo, got.Logo)
}
