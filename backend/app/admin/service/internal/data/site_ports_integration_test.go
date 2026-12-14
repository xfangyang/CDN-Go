//go:build integration

package data

import (
	"encoding/json"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/configvalue"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// M6-04 / R-SITE-07, R-SITE-09, R-PKG-12: ports follow the resource
// configuration; non-standard ports and root domains count against the package.
func TestM604PostgresSitePortsAndQuotas(t *testing.T) {
	f := newM506(t)
	sites := NewSiteRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	withPorts := func(http ...uint32) *pb.Site {
		s := s2Site(pkg, "www.ports.test")
		s.HttpPorts = http
		return s
	}

	// R-SITE-07: the default resource configuration allows 1-65535 for sites.
	created, err := sites.Create(f.ctx, m506Customer, withPorts(80, 8080))
	require.NoError(t, err)
	require.Equal(t, []uint32{80, 8080}, created.HttpPorts)

	// Forbidden ports win over the allowed range; sites outside the range are refused.
	require.NoError(t, f.c.ResourceLimit.Create().SetScope("GLOBAL").SetScopeID(0).
		SetValuesJSON(map[string]json.RawMessage{
			"common": configvalue.Raw(map[string]any{"allowed_ports": []string{"8000-8999"}, "forbidden_ports": []int{8443}}),
			"site":   configvalue.Raw(map[string]any{"max_domains": 2, "default_ports": []int{8081}}),
		}).SetUpdatedBy(1).Exec(f.ctx))
	update := func(site *pb.Site, data *pb.Site, paths ...string) (*pb.Site, error) {
		return sites.Update(f.ctx, m506Customer, &pb.UpdateSiteRequest{Id: site.Id, Revision: site.Revision,
			Data: data, UpdateMask: &fieldmaskpb.FieldMask{Paths: paths}})
	}
	_, err = update(created, &pb.Site{HttpPorts: []uint32{9000}}, "httpPorts")
	require.Equal(t, "SITE_PORT_NOT_ALLOWED", s2Reason(t, err))
	_, err = update(created, &pb.Site{HttpPorts: []uint32{8443}}, "httpPorts")
	require.Equal(t, "SITE_PORT_NOT_ALLOWED", s2Reason(t, err))
	_, err = update(created, &pb.Site{HttpPorts: []uint32{80, 80}}, "httpPorts")
	require.Equal(t, "SITE_INVALID_PORT", s2Reason(t, err))
	// HTTP and HTTPS groups may not share a port.
	_, err = update(created, &pb.Site{HttpsEnabled: trans.Ptr(true), HttpsPorts: []uint32{8080}}, "httpsEnabled", "httpsPorts")
	require.Equal(t, "SITE_INVALID_PORT", s2Reason(t, err))

	// R-SITE-09: the per-site domain cap comes from the resource configuration.
	_, err = update(created, &pb.Site{Domains: []string{"a.ports.test", "b.ports.test", "c.ports.test"}}, "domains")
	require.Error(t, err)
	// New sites without ports use site.default_ports.
	second, err := sites.Create(f.ctx, m506Customer, s2Site(pkg, "img.ports.test"))
	require.NoError(t, err)
	require.Equal(t, []uint32{8081}, second.HttpPorts)

	// R-PKG-12: two non-standard ports are in use; a limit of 2 refuses a third.
	row, err := f.c.UserPackage.Get(f.ctx, pkg.ID)
	require.NoError(t, err)
	snapshot := &pb.UserPackageSnapshot{}
	require.NoError(t, protojson.Unmarshal(row.PlanSnapshotJSON, snapshot))
	snapshot.NonstdPortLimit, snapshot.RootDomainLimit = 2, 1
	raw, err := protojson.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, f.c.UserPackage.UpdateOneID(pkg.ID).SetPlanSnapshotJSON(raw).Exec(f.ctx))
	_, err = update(second, &pb.Site{HttpPorts: []uint32{8081, 8082}}, "httpPorts")
	require.Equal(t, "SITE_NONSTD_PORT_QUOTA_EXCEEDED", s2Reason(t, err))
	// Edits that leave domains and ports alone stay possible.
	second, err = update(second, &pb.Site{Remark: trans.Ptr("TEST ONLY")}, "remark")
	require.NoError(t, err)

	// Root domains: ports.test is in use; a second registrable domain is refused,
	// another subdomain of ports.test is not.
	_, err = update(second, &pb.Site{Domains: []string{"img.other.test"}}, "domains")
	require.Equal(t, "SITE_ROOT_DOMAIN_QUOTA_EXCEEDED", s2Reason(t, err))
	_, err = update(second, &pb.Site{Domains: []string{"cdn.ports.test"}}, "domains")
	require.NoError(t, err)
	usage, err := sites.Usage(f.ctx, f.c, pkg.UserID, pkg.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, usage.RootDomains)
	require.EqualValues(t, 2, usage.NonstdPorts)
}
