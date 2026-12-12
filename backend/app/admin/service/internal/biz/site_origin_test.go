package biz

import (
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

func s4Server(address string, role pb.SiteOriginRole, weight uint32) *pb.SiteOriginServer {
	return &pb.SiteOriginServer{Address: address, Role: role.Enum(), Weight: trans.Ptr(weight)}
}

// §9.9 / R-SITE-03 / M6-slice S4: origin tab normalisation and defaults.
func TestS4NormalizeSiteOrigin(t *testing.T) {
	out, err := NormalizeSiteOrigin(&pb.SiteOrigin{Servers: []*pb.SiteOriginServer{{Address: " 192.0.2.10 "}}}, false)
	require.NoError(t, err)
	require.Equal(t, SiteOriginSettings{Servers: []SiteOriginServer{{Address: "192.0.2.10", Weight: 1, Role: "ONLINE"}},
		Protocol: "HTTP", HTTPPort: 80, HTTPSPort: 443, HostMode: "REQUEST_HOST", LoadMethod: "ROUND_ROBIN"}, out)

	reason := func(in *pb.SiteOrigin) string {
		t.Helper()
		_, err := NormalizeSiteOrigin(in, false)
		require.Error(t, err)
		return kerrors.Reason(err)
	}
	// Several IPs or one domain, never mixed; at least one ONLINE; weight 1..100.
	require.Equal(t, "SITE_INVALID_ORIGIN", reason(&pb.SiteOrigin{Servers: []*pb.SiteOriginServer{{Address: "192.0.2.10"}, {Address: "origin.example.test"}}}))
	require.Equal(t, "SITE_INVALID_ORIGIN", reason(&pb.SiteOrigin{Servers: []*pb.SiteOriginServer{{Address: "a.example.test"}, {Address: "b.example.test"}}}))
	require.Equal(t, "SITE_INVALID_ORIGIN", reason(&pb.SiteOrigin{Servers: []*pb.SiteOriginServer{s4Server("192.0.2.10", pb.SiteOriginRole_SITE_ORIGIN_ROLE_BACKUP, 1)}}))
	require.Equal(t, "SITE_INVALID_ORIGIN", reason(&pb.SiteOrigin{Servers: []*pb.SiteOriginServer{s4Server("192.0.2.10", pb.SiteOriginRole_SITE_ORIGIN_ROLE_ONLINE, 101)}}))
	require.Equal(t, "SITE_INVALID_ORIGIN", reason(&pb.SiteOrigin{Servers: []*pb.SiteOriginServer{{Address: "10.0.0.1"}}}), "private origin needs allowPrivate")

	// Weighted primaries with a backup under round robin.
	out, err = NormalizeSiteOrigin(&pb.SiteOrigin{Servers: []*pb.SiteOriginServer{
		s4Server("192.0.2.10", pb.SiteOriginRole_SITE_ORIGIN_ROLE_ONLINE, 3),
		s4Server("192.0.2.11", pb.SiteOriginRole_SITE_ORIGIN_ROLE_BACKUP, 1),
		s4Server("192.0.2.12", pb.SiteOriginRole_SITE_ORIGIN_ROLE_OFFLINE, 1),
	}}, false)
	require.NoError(t, err)
	require.Equal(t, []SiteOriginServer{{"192.0.2.10", 3, "ONLINE"}, {"192.0.2.11", 1, "BACKUP"}, {"192.0.2.12", 1, "OFFLINE"}}, out.Servers)

	// Nginx ip_hash has no backup servers.
	hash := &pb.SiteOrigin{LoadMethod: pb.SiteLoadMethod_SITE_LOAD_METHOD_IP_HASH.Enum(), Servers: []*pb.SiteOriginServer{
		s4Server("192.0.2.10", pb.SiteOriginRole_SITE_ORIGIN_ROLE_ONLINE, 1),
		s4Server("192.0.2.11", pb.SiteOriginRole_SITE_ORIGIN_ROLE_BACKUP, 1)}}
	require.Equal(t, "SITE_ORIGIN_BACKUP_WITH_IP_HASH", reason(hash))
	hash.Servers[1].Role = pb.SiteOriginRole_SITE_ORIGIN_ROLE_ONLINE.Enum()
	out, err = NormalizeSiteOrigin(hash, false)
	require.NoError(t, err)
	require.Equal(t, "IP_HASH", out.LoadMethod)
}
