package data

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/stream"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/configbundle"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// StreamSnapshotSource projects live 四层转发 rules into the node's signed
// bundle. It runs inside the configuration snapshot fence after the site
// source and only reads. Streams reach only L1 (entry) nodes. / M6-09, U-083
type StreamSnapshotSource struct {
	Packages *UserPackageRepo
}

// streamBundlePolicy maps a stored rule to the runtime policy. A rule
// disabled by its owner or an administrator stays in the bundle with
// Disabled set, so the port keeps refusing instead of falling to another
// listener. / R-SITE-12 的四层对应
func streamBundlePolicy(row *ent.Stream, listens []biz.StreamListen) configbundle.StreamRuntimePolicy {
	out := configbundle.StreamRuntimePolicy{
		StreamPolicy: configbundle.StreamPolicy{
			ID: strconv.FormatUint(row.ID, 10), UserID: strconv.FormatUint(row.UserID, 10),
			UserPackageID: strconv.FormatUint(row.UserPackageID, 10), Listens: []configbundle.StreamListen{},
			Disabled: row.Status == stream.StatusDISABLED || len(row.DisableReasons) > 0,
		},
		Origins: []configbundle.StreamOrigin{}, Balance: string(row.Balance), ProxyProtocol: row.ProxyProtocol,
		ConnLimitPerIP: row.ConnLimitPerIP, ACL: []configbundle.StreamACLRule{},
	}
	for _, l := range listens {
		out.Listens = append(out.Listens, configbundle.StreamListen{Port: l.Port, Protocol: l.Protocol})
	}
	for _, o := range row.Origins {
		out.Origins = append(out.Origins, configbundle.StreamOrigin{IP: o.IP, Port: o.Port, Weight: o.Weight})
	}
	for _, a := range row.ACLIPRules {
		out.ACL = append(out.ACL, configbundle.StreamACLRule{CIDR: a.CIDR, Action: a.Action})
	}
	return out
}

func (s StreamSnapshotSource) Snapshot(ctx context.Context, c *ent.Client, b *configbundle.Bundle) ([]string, error) {
	if b.Node.Type != "L1" {
		return nil, nil
	}
	nodeID, err := agentproto.ParseID(b.Node.ID)
	if err != nil {
		return nil, err
	}
	rows, err := c.Stream.Query().Where(stream.DeletedAtIsNil()).Order(stream.ByID()).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	sitePorts := map[int]bool{}
	for _, raw := range b.Sites {
		site, err := configbundle.ParseV2Site(raw)
		if err != nil {
			return nil, err
		}
		for _, p := range slices.Concat(site.HTTPPorts, site.HTTPSPorts) {
			sitePorts[p] = true
		}
	}
	now := s.Packages.dns.Nodes.Now()
	var placed [][]byte
	for _, row := range rows {
		listens, err := streamListens(ctx, c, row.ID)
		if err != nil {
			return nil, err
		}
		if len(listens) == 0 || len(row.Origins) == 0 ||
			slices.ContainsFunc(listens, func(l biz.StreamListen) bool { return l.Protocol == "TCP" && sitePorts[l.Port] }) {
			continue
		}
		policy := streamBundlePolicy(row, listens)
		on, err := s.Packages.ProjectPackageStream(ctx, c, nodeID, &policy, now)
		if kerrors.Reason(err) == "USER_PACKAGE_NOT_FOUND" {
			continue // A dangling package must not stop the node's other rules.
		}
		if err != nil {
			return nil, err
		}
		if !on {
			continue
		}
		raw, err := json.Marshal(policy)
		if err != nil {
			return nil, err
		}
		placed = append(placed, raw)
	}
	if len(placed) == 0 {
		return nil, nil
	}
	if err = ensureL2NodePolicy(ctx, c, b); err != nil {
		return nil, err
	}
	for _, raw := range placed {
		b.Streams = append(b.Streams, raw)
	}
	return nil, nil
}

var _ ConfigSnapshotSource = StreamSnapshotSource{}

// ProjectPackageStream places a rule on the node only where its package is
// placed, and disables it for the package's effective reasons (expired,
// traffic exhausted, arrears). / R-STREAM-04, R-PKG-08
func (r *UserPackageRepo) ProjectPackageStream(ctx context.Context, c *ent.Client, nodeID uint64, policy *configbundle.StreamRuntimePolicy, now time.Time) (bool, error) {
	if policy == nil {
		return false, configbundle.ErrInvalid
	}
	owner, err := agentproto.ParseID(policy.UserID)
	if err != nil || owner > math.MaxUint32 {
		return false, biz.UserPackageError("NOT_FOUND")
	}
	packageID, err := agentproto.ParseID(policy.UserPackageID)
	if err != nil {
		return false, biz.UserPackageError("NOT_FOUND")
	}
	pkg, primaries, err := userPackageConfigAtNode(ctx, c, nodeID, packageID, uint32(owner), now)
	if err != nil || len(primaries) == 0 {
		return false, err
	}
	if len(biz.PackageResourceReasons(nil, packageEffectiveReasons(pkg, now))) > 0 {
		policy.Disabled = true
	}
	return true, nil
}
