//go:build integration

package data

import (
	"slices"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configbundle"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// M6-03 A3 / §9.9 HTTP/3: gated by the package feature, counted for R-PKG-17
// and published with the node http3 capability.
func TestM603PostgresSiteHTTP3(t *testing.T) {
	f := newM506(t)
	now := f.dns.repo.Nodes.Now()
	ca := newS6TestCA(t, now)
	certs := NewCertificateRepo(f.repo)
	certs.Roots = ca.pool
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	configs := &NodeConfigRepo{Store: f.dns.repo.Nodes, System: f.dns.repo.System,
		Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}, SiteSnapshotSource{Packages: f.repo, Certificates: certs}}}
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	c, k := ca.issue(t, 30, now, 90*24*time.Hour, "www.h3.test")
	cert, err := certs.Create(f.ctx, m506Customer, &pb.Certificate{Name: trans.Ptr("TEST ONLY"), CertificatePem: &c, PrivateKeyPem: &k})
	require.NoError(t, err)

	in := s2Site(pkg, "www.h3.test")
	in.HttpsEnabled, in.HttpsPorts, in.CertificateId = trans.Ptr(true), []uint32{443}, trans.Ptr(cert.Id)
	in.Https = &pb.SiteHTTPS{Http3: true}
	_, err = sites.Create(f.ctx, m506Customer, in)
	require.Equal(t, "SITE_HTTP3_NOT_ALLOWED", s2Reason(t, err))

	// Without HTTP/3 the site is created; turning it on is refused too.
	in.Https.Http3 = false
	created, err := sites.Create(f.ctx, m506Customer, in)
	require.NoError(t, err)
	on := &pb.UpdateSiteRequest{Id: created.Id, Revision: created.Revision,
		Data: &pb.Site{Https: &pb.SiteHTTPS{Http3: true}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"https"}}}
	_, err = sites.Update(f.ctx, m506Customer, on)
	require.Equal(t, "SITE_HTTP3_NOT_ALLOWED", s2Reason(t, err))

	row, err := f.c.UserPackage.Get(f.ctx, pkg.ID)
	require.NoError(t, err)
	snapshot := &pb.UserPackageSnapshot{}
	require.NoError(t, protojson.Unmarshal(row.PlanSnapshotJSON, snapshot))
	snapshot.Http3 = true
	raw, err := protojson.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, f.c.UserPackage.UpdateOneID(pkg.ID).SetPlanSnapshotJSON(raw).Exec(f.ctx))
	updated, err := sites.Update(f.ctx, m506Customer, on)
	require.NoError(t, err)
	require.True(t, updated.Https.GetHttp3())

	usage, err := sites.Usage(f.ctx, f.c, pkg.UserID, pkg.ID)
	require.NoError(t, err)
	require.True(t, usage.HTTP3, "R-PKG-17 sees HTTP/3 in use")

	node, err := nodeRow(f.ctx, f.c, f.nodes[0].ID)
	require.NoError(t, err)
	b, required, err := configs.snapshotInputs(f.ctx, f.c, node, configbundle.Keys{})
	require.NoError(t, err)
	site, err := configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.True(t, site.HTTPS.HTTP3)
	require.True(t, slices.Contains(required, configbundle.HTTP3Capability))
	require.False(t, slices.Contains(required, configbundle.SiteTLSCapability), "recommended TLS keeps the node default")

	// SSL 配置、OCSP and origin tuning reach the node with their capabilities. / M6-03 A3
	origin := updated.Origin
	origin.LoadMethod, origin.ConnectTimeout, origin.ReadTimeout = pb.SiteLoadMethod_SITE_LOAD_METHOD_LEAST_CONN.Enum(), 10, 300
	origin.Keepalive, origin.SslProtocols = true, []string{"TLSv1.2", "TLSv1.3"}
	updated, err = sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: created.Id, Revision: updated.Revision,
		Data:       &pb.Site{Origin: origin, Https: &pb.SiteHTTPS{Http3: true, SslMode: pb.SiteSslMode_SITE_SSL_MODE_COMPATIBLE, OcspStapling: true}},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"origin", "https"}}})
	require.NoError(t, err)
	require.Equal(t, pb.SiteSslMode_SITE_SSL_MODE_COMPATIBLE, updated.Https.GetSslMode())
	require.True(t, updated.Origin.GetKeepalive())
	b, required, err = configs.snapshotInputs(f.ctx, f.c, node, configbundle.Keys{})
	require.NoError(t, err)
	site, err = configbundle.ParseV2Site(b.Sites[0])
	require.NoError(t, err)
	require.Equal(t, configbundle.TLSProtocols, site.HTTPS.SSLProtocols)
	require.True(t, site.HTTPS.OCSPStapling)
	require.Equal(t, "LEAST_CONN", site.Origin.LoadMethod)
	require.Equal(t, 300, site.Origin.ReadTimeout)
	require.True(t, slices.Contains(required, configbundle.SiteTLSCapability))
	require.True(t, slices.Contains(required, configbundle.OriginTuningCapability))
}
