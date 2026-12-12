package data

import (
	"encoding/json"
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/pkg/configbundle"

	"github.com/stretchr/testify/require"
)

func s3Row() *ent.Site {
	return &ent.Site{ID: 7, UserID: 2101, UserPackageID: 9, Status: site.StatusENABLED, DisableReasons: []string{},
		HTTPEnabled: true, HTTPPorts: []int{80}, HTTPSEnabled: true, HTTPSPorts: []int{443}}
}

func s3Settings() biz.SiteSettings {
	return biz.SiteSettings{Origin: biz.SiteOriginSettings{
		Servers:  []biz.SiteOriginServer{{Address: "192.0.2.9", Weight: 1, Role: "BACKUP"}, {Address: "192.0.2.10", Weight: 1, Role: "ONLINE"}},
		Protocol: "HTTP", HTTPPort: 80, HTTPSPort: 443, HostMode: "REQUEST_HOST", LoadMethod: "ROUND_ROBIN"}}
}

// S3 / R-SITE-08: the runtime projection is always a valid schema-2 site.
func TestS3SiteBundlePolicy(t *testing.T) {
	p, ok := siteBundlePolicy(s3Row(), []string{"www.example.test"}, s3Settings())
	require.True(t, ok)
	require.Equal(t, "192.0.2.10", p.Origin.Address, "first ONLINE server")
	// M6-slice S4: primaries first, backups after, OFFLINE never sent.
	require.Equal(t, []configbundle.OriginServer{{Address: "192.0.2.10", Weight: 1}, {Address: "192.0.2.9", Weight: 1, Backup: true}}, p.Origin.Servers)
	require.Equal(t, "ROUND_ROBIN", p.Origin.LoadMethod)
	require.Empty(t, p.HTTPSPorts, "no certificate yet")
	require.Empty(t, p.CertificateID)
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	_, err = configbundle.ParseV2Site(raw)
	require.NoError(t, err)

	// HTTPS only and no certificate: nothing to listen on.
	row := s3Row()
	row.HTTPEnabled = false
	_, ok = siteBundlePolicy(row, []string{"www.example.test"}, s3Settings())
	require.False(t, ok)

	// A certificate enables the HTTPS ports.
	row = s3Row()
	row.CertificateID = 5
	p, ok = siteBundlePolicy(row, []string{"www.example.test"}, s3Settings())
	require.True(t, ok)
	require.Equal(t, []int{443}, p.HTTPSPorts)
	require.Equal(t, "5", p.CertificateID)

	// R-SITE-12: a disabled site without a stored reason counts as USER.
	row = s3Row()
	row.Status = site.StatusDISABLED
	p, ok = siteBundlePolicy(row, []string{"www.example.test"}, s3Settings())
	require.True(t, ok)
	require.Equal(t, []string{"USER"}, p.DisableReasons)

	offline := s3Settings()
	offline.Origin.Servers = append(offline.Origin.Servers, biz.SiteOriginServer{Address: "192.0.2.11", Weight: 1, Role: "OFFLINE"})
	p, ok = siteBundlePolicy(s3Row(), []string{"www.example.test"}, offline)
	require.True(t, ok)
	require.Len(t, p.Origin.Servers, 2)

	// No ONLINE origin or no host: skipped.
	settings := s3Settings()
	settings.Origin.Servers = settings.Origin.Servers[:1]
	_, ok = siteBundlePolicy(s3Row(), []string{"www.example.test"}, settings)
	require.False(t, ok)
	_, ok = siteBundlePolicy(s3Row(), nil, s3Settings())
	require.False(t, ok)

	require.True(t, needsTrustedCA(configbundle.HTTPSitePolicy{Origin: configbundle.OriginPolicy{Protocol: "HTTPS"}}))
	require.False(t, needsTrustedCA(configbundle.HTTPSitePolicy{Origin: configbundle.OriginPolicy{Protocol: "HTTP"}}))
}
