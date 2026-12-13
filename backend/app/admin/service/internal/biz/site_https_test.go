package biz

import (
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

// §9.9 HTTPS / R-CERT-04 defaults / M6-slice S6.
func TestS6NormalizeSiteHTTPS(t *testing.T) {
	both := SitePorts{HTTPEnabled: true, HTTPPorts: []int{80}, HTTPSEnabled: true, HTTPSPorts: []int{443, 8443}}
	out, err := NormalizeSiteHTTPS(nil, both)
	require.NoError(t, err)
	require.Equal(t, SiteHTTPSSettings{HTTP2: true}, out, "HTTP/2 on, no force HTTPS, no HSTS")

	out, err = NormalizeSiteHTTPS(&pb.SiteHTTPS{ForceHttps: true, Hsts: true, Http2: trans.Ptr(false)}, both)
	require.NoError(t, err)
	require.Equal(t, SiteHTTPSSettings{ForceHTTPS: true, RedirectPort: 443, HSTS: true}, out, "first HTTPS port")
	out, err = NormalizeSiteHTTPS(&pb.SiteHTTPS{ForceHttps: true, RedirectPort: trans.Ptr(uint32(8443))}, both)
	require.NoError(t, err)
	require.Equal(t, 8443, out.RedirectPort)

	for _, c := range []struct {
		in    *pb.SiteHTTPS
		ports SitePorts
	}{
		{&pb.SiteHTTPS{ForceHttps: true, RedirectPort: trans.Ptr(uint32(9443))}, both},
		{&pb.SiteHTTPS{RedirectPort: trans.Ptr(uint32(443))}, both},
		{&pb.SiteHTTPS{ForceHttps: true}, SitePorts{HTTPSEnabled: true, HTTPSPorts: []int{443}}},
		{&pb.SiteHTTPS{ForceHttps: true}, SitePorts{HTTPEnabled: true, HTTPPorts: []int{80}}},
	} {
		_, err := NormalizeSiteHTTPS(c.in, c.ports)
		require.Equal(t, "SITE_INVALID_HTTPS", s6Reason(t, err))
	}
	require.Equal(t, out, func() SiteHTTPSSettings { v, _ := NormalizeSiteHTTPS(SiteHTTPSDTO(out), both); return v }())
}
