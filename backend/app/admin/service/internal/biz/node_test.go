package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"math"
	"strings"
	"testing"
	"time"
)

func TestM301NodeValidation_R_NODE_01_04(t *testing.T) {
	ips, err := AdditionalIPv4("192.0.2.1", []string{"192.0.2.2", "192.0.2.2", " 192.0.2.3 "})
	require.NoError(t, err)
	require.Equal(t, []string{"192.0.2.2", "192.0.2.3"}, ips)
	for _, value := range []string{"192.0.2.1", "::ffff:192.0.2.2", "2001:db8::1", "1.2.3", "192.000.2.2", "example.invalid"} {
		_, err = AdditionalIPv4("192.0.2.1", []string{value})
		require.Error(t, err)
	}
	_, err = AdditionalIPv4("192.0.2.1", nil)
	require.Error(t, err)
	require.False(t, ValidNodeID(0))
	require.False(t, ValidNodeID(math.MaxUint64))
	require.True(t, ValidNodeID(math.MaxInt64))
	require.Error(t, ValidateArea(nil))
	require.Error(t, ValidateArea(&pb.Area{Name: trans.Ptr("TEST ONLY"), L2ProbePort: trans.Ptr(uint32(65536))}))
	require.NoError(t, ValidateArea(&pb.Area{Name: trans.Ptr(" TEST ONLY "), L2ProbePort: trans.Ptr(uint32(80))}))
	for _, value := range []string{"relative/cache", "/tmp/../cache", "/data/cache\ninvalid"} {
		require.Error(t, ValidateNode(&pb.Node{Name: trans.Ptr("TEST ONLY"), AreaId: trans.Ptr(uint64(1)), CacheDir: &value}))
	}
	require.Error(t, ValidateNode(nil))
	require.Error(t, ValidateNode(&pb.Node{Name: trans.Ptr("TEST ONLY"), AreaId: trans.Ptr(uint64(1)), BandwidthLimitBps: trans.Ptr(uint64(math.MaxUint64))}))
	require.Error(t, ValidateNode(&pb.Node{Name: trans.Ptr("TEST ONLY"), AreaId: trans.Ptr(uint64(1)), Type: pb.NodeType_NODE_TYPE_UNSPECIFIED.Enum()}))
	require.NoError(t, ValidateNode(&pb.Node{Name: trans.Ptr(" TEST ONLY "), AreaId: trans.Ptr(uint64(1)), CacheDir: trans.Ptr("/data/cdn-cache"), LogDir: trans.Ptr("/var/log/cdn-go")}))
	require.Error(t, CheckNodeEditableInput(nil))
	require.Error(t, CheckNodeEditableInput(&pb.Node{MainIp: "192.0.2.1"}))
	require.NoError(t, CheckNodeEditableInput(&pb.Node{Name: trans.Ptr("TEST ONLY")}))
	_, err = NodeUpdateFields(nil, "name")
	require.Error(t, err)
	_, err = NodeUpdateFields([]string{"name", "name"}, "name")
	require.Error(t, err)
	_, err = NodeUpdateFields([]string{"status"}, "name")
	require.Error(t, err)
	fields, err := NodeUpdateFields([]string{"areaId"}, "area_id")
	require.NoError(t, err)
	require.True(t, fields["area_id"])
	require.Equal(t, "master:node-agent:9007199254740993", NodeAgentCredentialAAD(9007199254740993))
}

type m301IssueRepository struct {
	calls int
	hash  string
}

func (r *m301IssueRepository) Issue(_ context.Context, _, _ uint64, hash string, release nodeartifacts.Release, now, expires time.Time) (*pb.InstallToken, error) {
	r.calls++
	r.hash = hash
	return &pb.InstallToken{ManifestSha256: release.ManifestSHA256}, nil
}
func TestM301IssueDefaultBoundariesAndNoPreallocation_R_NODE_06_R_LIC_05(t *testing.T) {
	f, err := testnodeartifacts.Create(t.TempDir())
	require.NoError(t, err)
	catalog, err := nodeartifacts.Load(f.ConfigFile, f.Public)
	require.NoError(t, err)
	repo := &m301IssueRepository{}
	u := InstallTokenUsecase{Repository: repo, Catalog: catalog, TTL: DefaultInstallTokenTTL, Now: time.Now}
	req := &pb.IssueInstallTokenRequest{AreaId: 1, ReleaseVersion: testnodeartifacts.Version}
	result, err := u.Issue(t.Context(), 1, req)
	require.NoError(t, err)
	require.Equal(t, 1, repo.calls)
	require.Equal(t, InstallTokenHash(result.Token), repo.hash)
	require.NotEqual(t, result.Token, repo.hash)
	require.False(t, result.InstallationReady)
	// M3-10: issuance rechecks readiness without changing hash-only/no-count rules.
	u.Bootstrap = func() (*pb.NodeInstallationBootstrap, string) {
		return &pb.NodeInstallationBootstrap{MasterUrl: "https://TEST-ONLY.invalid:18443"}, ""
	}
	result, err = u.Issue(t.Context(), 1, req)
	require.NoError(t, err)
	require.True(t, result.InstallationReady)
	require.Equal(t, InstallTokenHash(result.Token), repo.hash)
	u.Bootstrap = func() (*pb.NodeInstallationBootstrap, string) { return nil, "INSTALLATION_TRUST_INVALID" }
	result, err = u.Issue(t.Context(), 1, req)
	require.NoError(t, err)
	require.False(t, result.InstallationReady)
	require.Nil(t, result.Bootstrap)
	require.Equal(t, "INSTALLATION_TRUST_INVALID", result.Reason)
	for _, request := range []*pb.IssueInstallTokenRequest{nil, {AreaId: 0, ReleaseVersion: testnodeartifacts.Version}, {AreaId: 1, ReleaseVersion: "not-listed"}} {
		_, err = u.Issue(t.Context(), 1, request)
		require.Error(t, err)
	}
	_, err = u.Issue(t.Context(), 0, req)
	require.Error(t, err)
	u.TTL = 0
	_, err = u.Issue(t.Context(), 1, req)
	require.Error(t, err)
	u.TTL = DefaultInstallTokenTTL
	u.Catalog = nil
	_, err = u.Issue(t.Context(), 1, req)
	require.Error(t, err)
	require.False(t, InstallTokenUsable(time.Now().Add(-time.Second), nil, time.Now()))
	for _, reason := range []string{"NOT_FOUND", "AREA_IN_USE", "IP_IN_USE", "CONFLICT_REVISION", "RELEASE_CHANGED", "ARTIFACTS_UNAVAILABLE", "INVALID_MASK"} {
		require.True(t, strings.Contains(NodeError(reason).Error(), "NODE_"+reason))
	}
}
