package service

import (
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/nodeartifacts"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"
)

// M3-10/U-038: old/unconfigured deployments remain usable for parameter-only
// intents, while current readiness is re-evaluated on every catalogue request.
func TestM310InstallationCatalogReadinessRechecked(t *testing.T) {
	f, err := testnodeartifacts.Create(t.TempDir())
	require.NoError(t, err)
	catalog, err := nodeartifacts.Load(f.ConfigFile, f.Public)
	require.NoError(t, err)
	u := &biz.InstallTokenUsecase{Catalog: catalog, TTL: time.Hour}
	s := NewInstallTokenService(nil, u)
	result, err := s.Releases(t.Context(), &emptypb.Empty{})
	require.NoError(t, err)
	require.True(t, result.Configured)
	require.False(t, result.InstallationReady)
	require.Len(t, result.Items, 1)
	require.Nil(t, result.Bootstrap)
	u.Bootstrap = func() (*pb.NodeInstallationBootstrap, string) {
		return &pb.NodeInstallationBootstrap{MasterUrl: "https://TEST-ONLY.invalid:18443"}, ""
	}
	result, err = s.Releases(t.Context(), &emptypb.Empty{})
	require.NoError(t, err)
	require.True(t, result.InstallationReady)
	u.Bootstrap = func() (*pb.NodeInstallationBootstrap, string) { return nil, "INSTALLATION_TRUST_INVALID" }
	result, err = s.Releases(t.Context(), &emptypb.Empty{})
	require.NoError(t, err)
	require.False(t, result.InstallationReady)
	require.Equal(t, "INSTALLATION_TRUST_INVALID", result.Reason)
	u.Catalog = nil
	result, err = s.Releases(t.Context(), &emptypb.Empty{})
	require.NoError(t, err)
	require.False(t, result.Configured)
	require.False(t, result.InstallationReady)
	require.Equal(t, "NODE_ARTIFACTS_UNCONFIGURED", result.Reason)
}
