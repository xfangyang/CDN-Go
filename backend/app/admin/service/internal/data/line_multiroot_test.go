package data

import (
	"encoding/json"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/enttest"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

func TestM403MultipleRootPublicationRLINE05(t *testing.T) {
	runM403MultiRoot(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM403MultiRoot(t *testing.T, c *ent.Client, driver string) {
	f := newM403(t, c, driver)
	ctx := f.dns.ctx
	raw, e := json.Marshal(biz.DNSCredentials{Credentials: map[string]string{"access_key": "FAKE_M403_MULTI_KEY", "secret_key": "FAKE_M403_MULTI_SECRET"}})
	require.NoError(t, e)
	a, e := f.dns.repo.CreateAccount(ctx, &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{Name: trans.Ptr("FAKE_M403 multiroot"), Provider: trans.Ptr("huaweicloud"), CredentialsJson: trans.Ptr(string(raw)), Ttl: trans.Ptr(uint32(600))}})
	require.NoError(t, e)
	root, e := f.dns.repo.CreateRoot(ctx, &pb.CreateRootDomainRequest{Data: &pb.RootDomain{Domain: trans.Ptr("multi.example.test"), DnsAccountId: trans.Ptr(a.Id)}})
	require.NoError(t, e)
	f.source.roots = []uint64{root.Id, f.dns.root.Id}
	main, backup := m403Input(f.nodes[0], "DEFAULT", false), m403Input(f.nodes[1], "DEFAULT", true)
	for _, enabled := range []bool{true, false, true} {
		main.Enabled = trans.Ptr(enabled)
		got := f.save(t, main, backup)
		f.drain(t)
		require.Equal(t, uint64(2), got.Group.RootDomainCount)
		require.Len(t, f.dns.provider.rows, 2)
		want := f.nodes[1].MainIP
		if enabled {
			want = f.nodes[0].MainIP
		}
		for _, record := range f.dns.provider.rows {
			require.Equal(t, []string{want}, record.Values)
			require.Equal(t, "DEFAULT", record.Line)
			if record.Weight != nil {
				require.Equal(t, int64(1), *record.Weight)
			}
		}
	}
}

func TestM403RejectedConfigurationRemainsReadable(t *testing.T) {
	f := newM403(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	m := m403Input(f.nodes[0], "DEFAULT", false)
	m.Weight = trans.Ptr(uint32(80))
	f.save(t, m)
	f.source.roots = []uint64{f.dns.root.Id}
	got, e := f.lines.Configuration(f.dns.ctx, f.group.Id)
	require.NoError(t, e)
	require.Equal(t, pb.LineValidationStatus_LINE_VALIDATION_STATUS_REJECTED, got.Group.ValidationStatus)
	require.Len(t, got.Members, 1)
	m.Weight = trans.Ptr(uint32(1))
	f.save(t, m)
	f.drain(t)
}

func TestM403RetiredRootDoesNotBlockUnboundEdits(t *testing.T) {
	f := newM403(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	ctx := f.dns.ctx
	f.source.roots = []uint64{f.dns.root.Id}
	m := m403Input(f.nodes[0], "DEFAULT", false)
	f.save(t, m)
	f.drain(t)
	f.source.roots = nil
	f.save(t, m)
	f.drain(t)
	require.NoError(t, f.dns.repo.DeleteRoot(ctx, f.dns.root.Id))
	m.Weight = trans.Ptr(uint32(80))
	got := f.save(t, m)
	require.Equal(t, pb.LineValidationStatus_LINE_VALIDATION_STATUS_PENDING_ROOT, got.Group.ValidationStatus)
	require.Empty(t, f.dns.provider.rows)
}
