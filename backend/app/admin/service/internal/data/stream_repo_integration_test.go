//go:build integration

package data

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/configvalue"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func m609Stream(pkg *ent.UserPackage, listen string) *pb.Stream {
	return &pb.Stream{UserPackageId: trans.Ptr(pkg.ID), Listen: trans.Ptr(listen),
		Origins: []*pb.StreamOrigin{{Ip: "192.0.2.20", Port: 8080}}}
}

func m609SetStreamLimit(t *testing.T, f *m506Fixture, pkg *ent.UserPackage, limit uint32) {
	t.Helper()
	row, err := f.c.UserPackage.Get(f.ctx, pkg.ID)
	require.NoError(t, err)
	snapshot, err := soldPackageBaseSnapshot(row)
	require.NoError(t, err)
	snapshot.StreamPortLimit = limit
	raw, err := protojson.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, f.c.UserPackage.UpdateOneID(pkg.ID).SetPlanSnapshotJSON(raw).Exec(f.ctx))
}

// M6-09 / R-STREAM-01, R-STREAM-02, R-STREAM-03: listening ports are unique
// per protocol, TCP never shares a site port (both directions), forbidden
// ports win, and the package's stream_port_limit caps the ports.
func TestRSTREAMPostgresRules(t *testing.T) {
	f := newM506(t)
	entitlements := NewPackageEntitlementsRepo(f.dns.repo.Nodes)
	streams := NewStreamRepo(f.repo, entitlements)
	sites := NewSiteRepo(f.repo, entitlements)
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)

	// Defaults: a bare port is TCP, round robin, no PROXY protocol, weight 1.
	created, err := streams.Create(f.ctx, m506Customer, m609Stream(pkg, "9000 9001/udp"))
	require.NoError(t, err)
	require.Equal(t, "9000/tcp 9001/udp", created.GetListen())
	require.Equal(t, pb.StreamBalance_STREAM_BALANCE_ROUND_ROBIN, created.GetBalance())
	require.False(t, created.GetProxyProtocol())
	require.Equal(t, uint32(1), created.Origins[0].Weight)
	require.Equal(t, pkg.CnameFqdn, created.Cname)

	// R-STREAM-01: (protocol, port) is unique; the other protocol is free.
	_, err = streams.Create(f.ctx, m506Customer, m609Stream(pkg, "9000/tcp"))
	require.Equal(t, "STREAM_PORT_TAKEN", s2Reason(t, err))
	other := f.open(t, m506Other, 72*time.Hour)
	_, err = streams.Create(f.ctx, m506Other, m609Stream(other, "9001/udp"))
	require.Equal(t, "STREAM_PORT_TAKEN", s2Reason(t, err), "uniqueness is global, not per user")
	udp, err := streams.Create(f.ctx, m506Customer, m609Stream(pkg, "9000/udp"))
	require.NoError(t, err)

	// R-STREAM-01: TCP may not use a site port, and a site may not take a TCP stream port.
	site := s2Site(pkg, "www.stream.test")
	site.HttpPorts = []uint32{8088}
	_, err = sites.Create(f.ctx, m506Customer, site)
	require.NoError(t, err)
	_, err = streams.Create(f.ctx, m506Customer, m609Stream(pkg, "8088"))
	require.Equal(t, "STREAM_PORT_USED_BY_SITE", s2Reason(t, err))
	_, err = streams.Create(f.ctx, m506Customer, m609Stream(pkg, "8088/udp"))
	require.NoError(t, err, "UDP does not collide with HTTP listeners")
	site2 := s2Site(pkg, "www2.stream.test")
	site2.HttpPorts = []uint32{9000}
	_, err = sites.Create(f.ctx, m506Customer, site2)
	require.Equal(t, "SITE_PORT_USED_BY_STREAM", s2Reason(t, err))

	// R-STREAM-03: 80 and 443 are forbidden by default; public forbidden ports win over allowed.
	_, err = streams.Create(f.ctx, m506Customer, m609Stream(pkg, "443/udp"))
	require.Equal(t, "STREAM_PORT_NOT_ALLOWED", s2Reason(t, err))
	require.NoError(t, f.c.ResourceLimit.Create().SetScope("GLOBAL").SetScopeID(0).
		SetValuesJSON(map[string]json.RawMessage{
			"common": configvalue.Raw(map[string]any{"allowed_ports": []string{"9000-9999"}, "forbidden_ports": []int{9500}}),
		}).SetUpdatedBy(1).Exec(f.ctx))
	_, err = streams.Create(f.ctx, m506Customer, m609Stream(pkg, "9500"))
	require.Equal(t, "STREAM_PORT_NOT_ALLOWED", s2Reason(t, err))
	_, err = streams.Create(f.ctx, m506Customer, m609Stream(pkg, "10000"))
	require.Equal(t, "STREAM_PORT_NOT_ALLOWED", s2Reason(t, err))

	// R-STREAM-02: 4 ports are in use (9000/tcp, 9001/udp, 9000/udp, 8088/udp).
	m609SetStreamLimit(t, f, pkg, 5)
	_, err = streams.Create(f.ctx, m506Customer, m609Stream(pkg, "9100 9101"))
	require.Equal(t, "STREAM_QUOTA_EXCEEDED", s2Reason(t, err))
	fifth, err := streams.Create(f.ctx, m506Customer, m609Stream(pkg, "9100"))
	require.NoError(t, err)
	// Growing an existing rule counts too; other edits stay possible.
	_, err = streams.Update(f.ctx, m506Customer, &pb.UpdateStreamRequest{Id: fifth.Id, Revision: fifth.Revision,
		Data: &pb.Stream{Listen: trans.Ptr("9100 9102")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"listen"}}})
	require.Equal(t, "STREAM_QUOTA_EXCEEDED", s2Reason(t, err))
	fifth, err = streams.Update(f.ctx, m506Customer, &pb.UpdateStreamRequest{Id: fifth.Id, Revision: fifth.Revision,
		Data:       &pb.Stream{Listen: trans.Ptr("9102"), Balance: pb.StreamBalance_STREAM_BALANCE_HASH_CLIENT_IP.Enum()},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"listen", "balance"}}})
	require.NoError(t, err)
	require.Equal(t, "9102/tcp", fifth.GetListen())

	// Package change and deletion see the stream ports. / U-085, R-PKG-13
	resources := PackageResources{Sites: sites, Streams: streams}
	usage, err := resources.Usage(f.ctx, f.c, uint64(m506Customer), pkg.ID)
	require.NoError(t, err)
	require.Equal(t, uint64(5), usage.StreamPorts)
	require.Equal(t, uint64(1), usage.Websites)
	refs, err := resources.References(f.ctx, f.c, pkg.ID)
	require.NoError(t, err)
	require.Len(t, refs, 5)
	require.Equal(t, biz.PackageDeleteStream, refs[len(refs)-1].Kind)

	// Delete frees the port for anyone.
	require.NoError(t, streams.Delete(f.ctx, m506Customer, udp.Id, udp.Revision))
	_, err = streams.Create(f.ctx, m506Other, m609Stream(other, "9000/udp"))
	require.NoError(t, err)

	// The user portal never sees another user's rule.
	_, err = streams.Get(f.ctx, m506Other, created.Id)
	require.Equal(t, "STREAM_NOT_FOUND", s2Reason(t, err))
	list, err := streams.List(f.ctx, m506Customer, &pb.ListStreamsRequest{Port: trans.Ptr(uint32(9001))})
	require.NoError(t, err)
	require.Equal(t, uint64(1), list.Total)
	require.Equal(t, created.Id, list.Items[0].Id)
}

// M6-09 / §9.15: 默认设置, 批量添加, 批量修改 and 分组.
func TestRSTREAMPostgresBatchDefaultsGroups(t *testing.T) {
	f := newM506(t)
	streams := NewStreamRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)

	d, err := streams.GetDefaults(f.ctx, m506Customer, 0)
	require.NoError(t, err)
	require.Equal(t, pb.StreamProtocol_STREAM_PROTOCOL_TCP, d.Protocol)
	_, err = streams.UpdateDefaults(f.ctx, m506Customer, &pb.StreamDefaults{Protocol: pb.StreamProtocol_STREAM_PROTOCOL_UDP,
		Balance: pb.StreamBalance_STREAM_BALANCE_HASH_CLIENT_IP, ProxyProtocol: true})
	require.NoError(t, err)

	group, err := streams.CreateGroup(f.ctx, m506Customer, &pb.StreamGroup{Name: "游戏"})
	require.NoError(t, err)
	res, err := streams.BatchCreate(f.ctx, m506Customer, &pb.BatchCreateStreamsRequest{UserPackageId: pkg.ID, GroupId: &group.Id,
		Lines: "7000 7001/tcp|192.0.2.30,192.0.2.31|8000\n# comment\n7000|bad|8000\n7002|192.0.2.30|8000", ContinueOnError: true})
	require.NoError(t, err)
	require.Equal(t, uint32(2), res.Created)
	require.Equal(t, uint32(1), res.Failed)
	require.Equal(t, "7000/udp 7001/tcp", res.Results[0].Listen, "a bare port takes the saved default protocol")
	require.Equal(t, uint32(3), res.Results[1].Line)
	require.Equal(t, "STREAM_INVALID_ORIGIN", res.Results[1].Reason)

	first, err := streams.Get(f.ctx, m506Customer, res.Results[0].GetStreamId())
	require.NoError(t, err)
	require.Equal(t, pb.StreamBalance_STREAM_BALANCE_HASH_CLIENT_IP, first.GetBalance())
	require.True(t, first.GetProxyProtocol())
	require.Len(t, first.Origins, 2)
	require.Equal(t, group.Id, first.GetGroupId())

	second, err := streams.Get(f.ctx, m506Customer, res.Results[2].GetStreamId())
	require.NoError(t, err)
	out, err := streams.BatchUpdate(f.ctx, m506Customer, &pb.BatchUpdateStreamsRequest{
		Items: []*pb.StreamRef{{Id: first.Id, Revision: first.Revision}, {Id: second.Id, Revision: second.Revision + 9}},
		Data: &pb.Stream{ConnLimitPerIp: trans.Ptr(uint32(20)), AclIpRules: []*pb.StreamACLRule{
			{Cidr: "198.51.100.7/24", Action: pb.StreamACLAction_STREAM_ACL_ACTION_DENY}}},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"connLimitPerIp", "aclIpRules"}}})
	require.NoError(t, err)
	require.Equal(t, uint32(1), out.Updated)
	require.Equal(t, "STREAM_CONFLICT_REVISION", out.Results[1].Reason)
	first, err = streams.Get(f.ctx, m506Customer, first.Id)
	require.NoError(t, err)
	require.Equal(t, uint32(20), first.GetConnLimitPerIp())
	require.Equal(t, "198.51.100.0/24", first.AclIpRules[0].Cidr, "ACL prefixes are stored canonically")

	groups, err := streams.ListGroups(f.ctx, m506Customer, 0)
	require.NoError(t, err)
	require.Equal(t, uint64(2), groups.Items[0].StreamCount)
	require.NoError(t, streams.DeleteGroup(f.ctx, m506Customer, group.Id))
	first, err = streams.Get(f.ctx, m506Customer, first.Id)
	require.NoError(t, err)
	require.Nil(t, first.GroupId)
}

// M6-09 / R-STREAM-01, R-STREAM-04: a rule reaches exactly the L1 nodes its
// package is placed on, as a valid schema-2 stream; disable keeps the port
// refusing, delete removes it.
func TestRSTREAMPostgresSnapshot(t *testing.T) {
	f := newM506(t)
	streams := NewStreamRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	configs := &NodeConfigRepo{Store: f.dns.repo.Nodes, System: f.dns.repo.System,
		Sources: []ConfigSnapshotSource{ScopedSnapshot{}, L2SnapshotSource{}, SiteSnapshotSource{Packages: f.repo}, StreamSnapshotSource{Packages: f.repo}}}
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	snapshot := func(n *ent.Node) configbundle.Bundle {
		t.Helper()
		row, err := nodeRow(f.ctx, f.c, n.ID)
		require.NoError(t, err)
		b, _, err := configs.snapshotInputs(f.ctx, f.c, row, configbundle.Keys{})
		require.NoError(t, err)
		return b
	}
	require.Empty(t, snapshot(f.nodes[0]).Streams)

	input := m609Stream(pkg, "6000 6001/udp")
	input.ProxyProtocol, input.ConnLimitPerIp = trans.Ptr(true), trans.Ptr(uint32(5))
	input.AclIpRules = []*pb.StreamACLRule{{Cidr: "203.0.113.9", Action: pb.StreamACLAction_STREAM_ACL_ACTION_DENY}}
	created, err := streams.Create(f.ctx, m506Customer, input)
	require.NoError(t, err)

	b := snapshot(f.nodes[0])
	require.Equal(t, configbundle.L2SchemaVersion, b.SchemaVersion)
	require.Len(t, b.Streams, 1)
	s, err := configbundle.ParseV2Stream(b.Streams[0])
	require.NoError(t, err)
	require.Equal(t, []configbundle.StreamListen{{Port: 6000, Protocol: "TCP"}, {Port: 6001, Protocol: "UDP"}}, s.Listens)
	require.Equal(t, []configbundle.StreamOrigin{{IP: "192.0.2.20", Port: 8080, Weight: 1}}, s.Origins)
	require.True(t, s.ProxyProtocol)
	require.Equal(t, uint32(5), s.ConnLimitPerIP)
	require.Equal(t, []configbundle.StreamACLRule{{CIDR: "203.0.113.9", Action: "DENY"}}, s.ACL)
	require.False(t, s.Disabled)
	b.Keys = configbundle.Keys{Day: "2026-12-13", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x55}, 32))} // Test-only key.
	require.NoError(t, b.Validate())
	require.Contains(t, configbundle.RequiredCapabilities(b), configbundle.StreamCapability)

	// A node outside the package's lines never receives the rule.
	require.Empty(t, snapshot(f.nodes[2]).Streams)

	disabled, err := streams.SetEnabled(f.ctx, m506Customer, created.Id, created.Revision, false)
	require.NoError(t, err)
	require.Equal(t, []pb.StreamDisableReason{pb.StreamDisableReason_STREAM_DISABLE_REASON_USER}, disabled.DisableReasons)
	s, err = configbundle.ParseV2Stream(snapshot(f.nodes[0]).Streams[0])
	require.NoError(t, err)
	require.True(t, s.Disabled)

	// R-STREAM-04: an exhausted package stops forwarding (billing bytes then stay 0).
	enabled, err := streams.SetEnabled(f.ctx, m506Customer, created.Id, disabled.Revision, true)
	require.NoError(t, err)
	require.NoError(t, f.c.UserPackage.UpdateOneID(pkg.ID).SetDisableReasons([]string{"TRAFFIC_EXHAUSTED"}).Exec(f.ctx))
	s, err = configbundle.ParseV2Stream(snapshot(f.nodes[0]).Streams[0])
	require.NoError(t, err)
	require.True(t, s.Disabled)
	require.NoError(t, f.c.UserPackage.UpdateOneID(pkg.ID).SetDisableReasons([]string{}).Exec(f.ctx))

	require.NoError(t, streams.Delete(f.ctx, m506Customer, created.Id, enabled.Revision))
	b = snapshot(f.nodes[0])
	require.Empty(t, b.Streams)
	require.Equal(t, configbundle.SchemaVersion, b.SchemaVersion)
}

// M6-09 / R-STREAM-04, U-077, U-086: stream (and site) minutes are owned by
// the rule's user and package; minutes outside the rule's life keep raw
// telemetry only, unknown resources are refused.
func TestRSTREAM04PostgresUsageOwnership(t *testing.T) {
	f := newM506(t)
	streams := NewStreamRepo(f.repo, NewPackageEntitlementsRepo(f.dns.repo.Nodes))
	pkg := f.open(t, m506Customer, 72*time.Hour)
	f.publish(t, pkg)
	created, err := streams.Create(f.ctx, m506Customer, m609Stream(pkg, "6100"))
	require.NoError(t, err)
	row, err := f.c.Stream.Get(f.ctx, created.Id)
	require.NoError(t, err)
	source := ResourceUsageOwnership{}

	user, packageID, ok, err := source.Owner(f.ctx, f.c, f.nodes[0].ID, "stream", created.Id, row.CreatedAt.Add(time.Minute))
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, uint64(m506Customer), user)
	require.Equal(t, pkg.ID, packageID)

	user, packageID, ok, err = source.Owner(f.ctx, f.c, f.nodes[0].ID, "stream", created.Id, row.CreatedAt.Add(-time.Minute))
	require.NoError(t, err)
	require.True(t, ok)
	require.Zero(t, user+packageID, "before creation: raw telemetry only")

	_, _, ok, err = source.Owner(f.ctx, f.c, f.nodes[0].ID, "stream", created.Id+1000, row.CreatedAt)
	require.NoError(t, err)
	require.False(t, ok)
	_, _, ok, err = source.Owner(f.ctx, f.c, f.nodes[0].ID, "site", created.Id, row.CreatedAt)
	require.NoError(t, err)
	require.False(t, ok, "resource types never cross")

	f.dns.now = f.dns.now.Add(time.Hour) // The rule lives an hour before deletion.
	require.NoError(t, streams.Delete(f.ctx, m506Customer, created.Id, created.Revision))
	deleted, err := f.c.Stream.Get(f.ctx, created.Id)
	require.NoError(t, err)
	user, _, ok, err = source.Owner(f.ctx, f.c, f.nodes[0].ID, "stream", created.Id, deleted.DeletedAt.Add(-time.Microsecond))
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, uint64(m506Customer), user, "a late report for a minute before deletion still counts")
	user, _, ok, err = source.Owner(f.ctx, f.c, f.nodes[0].ID, "stream", created.Id, deleted.DeletedAt.Add(time.Minute))
	require.NoError(t, err)
	require.True(t, ok)
	require.Zero(t, user, "a minute ending after deletion keeps raw telemetry only")
}
