package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/enttest"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"testing"
	"time"
)

func TestM207PortalRealCountsOwnershipAndAbsentMetrics_R_STAT_01(t *testing.T) {
	runM207PortalData(t, enttest.NewEntClientForTest(t).Client())
}
func runM207PortalData(t *testing.T, client *ent.Client) {
	t.Helper()
	r := &PortalRepo{System: &SystemRepo{CustomerRepo: &CustomerRepo{client: client}}, Version: "test-only-version"}
	ctx := appViewer.NewSystemViewerContext(context.Background())
	admin, err := client.User.Create().SetTenantID(0).SetUserType("ADMIN").SetUsername("test-only-m207-admin").Save(ctx)
	require.NoError(t, err)
	a, err := client.User.Create().SetTenantID(0).SetUserType("CUSTOMER").SetUsername("test-only-m207-a").Save(ctx)
	require.NoError(t, err)
	b, err := client.User.Create().SetTenantID(0).SetUserType("CUSTOMER").SetUsername("test-only-m207-b").Save(ctx)
	require.NoError(t, err)
	access := biz.PortalAccess{Account: &pb.MasterAccount{Id: a.ID, UserType: "CUSTOMER"}, Codes: []string{"cdn:portal:view", "cdn:my-message:view", "cdn:my-announcement:view"}}
	empty, err := r.UserOverview(ctx, access)
	require.NoError(t, err)
	require.NotNil(t, empty.Messages)
	require.Zero(t, *empty.Messages)
	require.Equal(t, "Asia/Shanghai", empty.TimeZone)
	require.NoError(t, client.CDNSetting.Create().SetSection("site").SetKey("default").
		SetValueJSON(map[string]any{"timeZone": "America/Toronto", "adminDomain": "test-only-admin.example.invalid"}).Exec(ctx))
	for i, uid := range []uint32{a.ID, b.ID, b.ID} {
		require.NoError(t, client.CDNMessage.Create().SetUserID(uint64(uid)).SetEventKey(string(rune('a'+i))).SetType("test-only").SetTitle("test-only").SetContent("test-only").Exec(ctx))
	}
	require.NoError(t, client.Announcement.Create().SetTitle("test-only-visible").SetVisible(true).SetContent("test-only").Exec(ctx))
	require.NoError(t, client.Announcement.Create().SetTitle("test-only-hidden").SetVisible(false).SetContent("test-only").Exec(ctx))
	value, err := r.UserOverview(ctx, access)
	require.NoError(t, err)
	require.Equal(t, uint64(1), value.GetMessages())
	require.Equal(t, "America/Toronto", value.TimeZone)
	require.Equal(t, uint64(1), value.GetUnreadMessages())
	require.Equal(t, uint64(1), value.GetAnnouncements())
	require.Len(t, value.RecentAnnouncements, 1)
	require.Equal(t, "test-only-visible", value.RecentAnnouncements[0].Title)
	raw, err := protojson.Marshal(value)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "test-only-hidden")
	for _, secret := range []string{"boundIp", "nodeLimit", "centerUrl", "deploymentId", "test-only-m207-b", "test-only-admin.example.invalid"} {
		require.NotContains(t, string(raw), secret)
	}
	access.Codes = nil
	value, err = r.UserOverview(ctx, access)
	require.NoError(t, err)
	require.Nil(t, value.Messages)
	require.Nil(t, value.Announcements)
	access = biz.PortalAccess{Account: &pb.MasterAccount{Id: admin.ID, UserType: "ADMIN"}, Codes: []string{"cdn:overview:view"}}
	result, err := r.AdminOverview(ctx, access)
	require.NoError(t, err)
	require.Nil(t, result.Accounts)
	require.Nil(t, result.Tasks)
	require.Nil(t, result.License)
	require.Equal(t, "AVAILABLE", result.DatabaseStatus)
	require.NoError(t, client.Outbox.Create().SetEventKey("test-only-m207-task").SetPayloadCiphertext("test-only-encrypted").SetNextAttemptAt(time.Now()).Exec(ctx))
	access.Codes = append(access.Codes, "cdn:customer:view", "cdn:task:view")
	result, err = r.AdminOverview(ctx, access)
	require.NoError(t, err)
	require.Equal(t, uint64(2), result.Accounts.Customers)
	require.Nil(t, result.Accounts.Administrators)
	require.Equal(t, uint64(1), result.Tasks.Pending)
	access.Codes = append(access.Codes, "user:view")
	result, err = r.AdminOverview(ctx, access)
	require.NoError(t, err)
	require.Equal(t, uint64(1), result.Accounts.GetAdministrators())
	_, err = r.UserOverview(ctx, biz.PortalAccess{})
	require.Error(t, err)
	_, err = r.AdminOverview(ctx, biz.PortalAccess{})
	require.Error(t, err)
	require.NoError(t, client.Close())
	_, err = r.AdminOverview(ctx, access)
	require.Error(t, err)
}
