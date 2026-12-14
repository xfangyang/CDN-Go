package biz

import (
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
)

// R-SITE-02: a template keeps only template fields and fills what a create
// request leaves unset; WebSocket follows the package.
func TestRSITE02NormalizeAndApplyDefaults(t *testing.T) {
	any := func(int) bool { return true }
	_, err := NormalizeSiteDefaults(nil, any)
	require.Error(t, err)
	_, err = NormalizeSiteDefaults(&pb.Site{Origin: &pb.SiteOrigin{HostMode: pb.SiteOriginHostMode_SITE_ORIGIN_HOST_MODE_FIXED.Enum()}}, any)
	require.Error(t, err, "a fixed Host needs a host name")

	tpl, err := NormalizeSiteDefaults(&pb.Site{Domains: []string{"x.test"}, HttpPorts: []uint32{8080},
		Origin: &pb.SiteOrigin{Servers: []*pb.SiteOriginServer{{Address: "192.0.2.1"}}, LoadMethod: pb.SiteLoadMethod_SITE_LOAD_METHOD_IP_HASH.Enum(),
			HealthCheck: &pb.SiteHealthCheck{Path: "/ping"}, ReadTimeout: 120, Keepalive: true},
		Https:    &pb.SiteHTTPS{ForceHttps: true, Hsts: true},
		Advanced: &pb.SiteAdvanced{Websocket: true}}, any)
	require.NoError(t, err)
	require.Empty(t, tpl.Domains)
	require.Empty(t, tpl.Origin.Servers)
	require.False(t, tpl.Https.ForceHttps)
	require.Equal(t, []uint32{8080}, tpl.HttpPorts)

	req := &pb.Site{Origin: &pb.SiteOrigin{Servers: []*pb.SiteOriginServer{{Address: "192.0.2.10"}}, Protocol: pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_HTTPS.Enum()}}
	out := ApplySiteDefaults(req, tpl, false)
	require.Nil(t, req.HttpPorts, "the request is not modified")
	require.Equal(t, []uint32{8080}, out.HttpPorts)
	require.Equal(t, pb.SiteOriginProtocol_SITE_ORIGIN_PROTOCOL_HTTPS, out.Origin.GetProtocol(), "set fields win")
	require.Equal(t, pb.SiteLoadMethod_SITE_LOAD_METHOD_IP_HASH, out.Origin.GetLoadMethod())
	require.Equal(t, "/ping", out.Origin.GetHealthCheck().GetPath(), "M6-03 A3: the template carries the health check")
	require.EqualValues(t, 120, out.Origin.GetReadTimeout(), "M6-03 A3: and the origin tuning")
	require.True(t, out.Origin.GetKeepalive())
	require.True(t, out.Https.Hsts)
	require.False(t, out.Advanced.Websocket, "the package has no WebSocket")
	require.True(t, ApplySiteDefaults(req, tpl, true).Advanced.Websocket)

	builtin := BuiltinSiteDefaults()
	again, err := NormalizeSiteDefaults(builtin, any)
	require.NoError(t, err)
	require.Equal(t, builtin.HttpPorts, again.HttpPorts)
}
