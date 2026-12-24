package data

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/linegroup"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeip"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// LineReferenceSource is installed by actual package producers, under the inventory fence.
// Tests may supply explicit roots; production never creates demonstration bindings. / U-058。
type LineReferenceSource interface {
	// Roots includes protection and validation references (U-058, U-066).
	Roots(context.Context, *ent.Client, uint64) ([]uint64, error)
	// PublishingRoots is the subset that actually requires native records.
	PublishingRoots(context.Context, *ent.Client, uint64) ([]uint64, error)
	DeletionUsed(context.Context, *ent.Client, uint64) (bool, error)
	KnownTables() []string
}

type unboundLineReferences struct{ driver string }

func (s unboundLineReferences) Roots(ctx context.Context, c *ent.Client, _ uint64) ([]uint64, error) {
	if e := checkDNSFutureReferences(ctx, c, s.driver, []string{"cdn_line_group", "cdn_line_member"}); e != nil {
		return nil, e
	}
	return []uint64{}, nil
}
func (s unboundLineReferences) DeletionUsed(ctx context.Context, c *ent.Client, id uint64) (bool, error) {
	_, e := s.Roots(ctx, c, id)
	return false, e
}
func (s unboundLineReferences) PublishingRoots(ctx context.Context, c *ent.Client, id uint64) ([]uint64, error) {
	return s.Roots(ctx, c, id)
}
func (unboundLineReferences) KnownTables() []string { return nil }

type LineGroupRepo struct {
	DNS                 *DNSRepo
	References          LineReferenceSource
	MonitorAvailability func(context.Context, *ent.Client, uint64, uint64) (bool, error)
	Monitors            *MonitorRepo
}

func NewLineGroupRepo(dns *DNSRepo) *LineGroupRepo {
	return &LineGroupRepo{DNS: dns, References: unboundLineReferences{driver: dns.Nodes.driver}}
}

func lineGroupRow(ctx context.Context, c *ent.Client, id uint64) (*ent.LineGroup, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.LineError("NOT_FOUND")
	}
	row, e := c.LineGroup.Get(ctx, id)
	if ent.IsNotFound(e) {
		return nil, biz.LineError("NOT_FOUND")
	}
	return row, e
}

func memberKey(m biz.LineMember) string { return m.DNSLine + ":" + m.IPIdentity() }
func sameLineConfiguration(a, b biz.LineMember) bool {
	a.ID, a.Revision, a.Available = 0, 0, false
	b.ID, b.Revision, b.Available = 0, 0, false
	return a == b
}
func memberConfiguration(m biz.LineMember) *pb.LineMemberInput {
	role := pb.LineMemberRole_LINE_MEMBER_ROLE_PRIMARY
	if m.Role == "BACKUP" {
		role = pb.LineMemberRole_LINE_MEMBER_ROLE_BACKUP
	}
	return &pb.LineMemberInput{NodeId: m.NodeID, NodeIpId: m.NodeIPID, DnsLine: m.DNSLine, Role: &role, BackupDefault: trans.Ptr(m.BackupDefault), Weight: trans.Ptr(m.Weight), Enabled: trans.Ptr(m.Enabled)}
}

func lineNodeFrozen(ctx context.Context, c *ent.Client, n *ent.Node) (bool, error) {
	if n.Status == node.StatusDISABLED || n.Status == node.StatusDELETING || n.DeletedAt != nil {
		return true, nil
	}
	if n.LifecycleOperationID != 0 {
		op, e := c.NodeLifecycleOperation.Get(ctx, n.LifecycleOperationID)
		if e != nil {
			return false, e
		}
		return string(op.Status) != "DONE", nil
	}
	return false, nil
}

func lineNodeAvailable(ctx context.Context, c *ent.Client, n *ent.Node, operationID uint64) (bool, error) {
	if n.Status != node.StatusENABLED || n.DeletedAt != nil {
		return false, nil
	}
	frozen, e := lineNodeFrozen(ctx, c, n)
	if e != nil || !frozen {
		return !frozen, e
	}
	if operationID != 0 && operationID == n.LifecycleOperationID {
		op, e := c.NodeLifecycleOperation.Get(ctx, operationID)
		if e != nil {
			return false, e
		}
		return op.NodeID == n.ID && op.Stage == "RESTORE_DNS", nil
	}
	return false, nil
}

func resolveLineIP(ctx context.Context, c *ent.Client, nodeID, ipID uint64, operationID uint64) (string, bool, error) {
	n, e := nodeRow(ctx, c, nodeID)
	if e != nil {
		return "", false, e
	}
	available, e := lineNodeAvailable(ctx, c, n, operationID)
	if e != nil {
		return "", false, e
	}
	if ipID == 0 {
		return n.MainIP, available, nil
	}
	ip, e := c.NodeIP.Query().Where(nodeip.IDEQ(ipID), nodeip.NodeIDEQ(nodeID)).Only(ctx)
	if ent.IsNotFound(e) {
		return "", false, biz.LineError("INVALID_MEMBER")
	}
	if e != nil {
		return "", false, e
	}
	return ip.IP, available && ip.Enabled, nil
}

func (r *LineGroupRepo) Members(ctx context.Context, c *ent.Client, id, operationID uint64) ([]biz.LineMember, error) {
	if e := (&DNSNodeReferences{DNS: r.DNS, Lines: r, Monitors: r.Monitors}).unknown(ctx, c); e != nil {
		return nil, e
	}
	rows, e := c.LineMember.Query().Where(linemember.LineGroupIDEQ(id)).Order(linemember.ByID()).All(ctx)
	if e != nil {
		return nil, e
	}
	result := make([]biz.LineMember, 0, len(rows))
	for _, m := range rows {
		ip, available, e := resolveLineIP(ctx, c, m.NodeID, m.NodeIPID, operationID)
		if e != nil {
			return nil, e
		}
		if available && r.MonitorAvailability != nil {
			available, e = r.MonitorAvailability(ctx, c, m.NodeID, m.NodeIPID)
			if e != nil {
				return nil, e
			}
		}
		if ip != m.IPSnapshot {
			return nil, biz.LineError("MEMBER_CONFLICT")
		}
		result = append(result, biz.LineMember{ID: m.ID, NodeID: m.NodeID, NodeIPID: m.NodeIPID, Revision: m.Revision, IP: ip, DNSLine: m.DNSLine, Role: string(m.Role), Weight: m.Weight, BackupDefault: m.BackupDefault, Enabled: m.Enabled, Available: available})
	}
	return result, biz.ValidateLineMembers(result)
}

func (r *LineGroupRepo) Targets(ctx context.Context, c *ent.Client, rootIDs []uint64) ([]biz.LineTarget, error) {
	ids := slices.Clone(rootIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	result := make([]biz.LineTarget, 0, len(ids))
	for _, id := range ids {
		root, e := dnsRootRow(ctx, c, id)
		if e != nil {
			return nil, e
		}
		a, e := dnsAccountRow(ctx, c, root.DNSAccountID)
		if e != nil {
			return nil, e
		}
		p, e := r.DNS.provider(a)
		if e != nil {
			return nil, e
		}
		z := dnsprovider.Zone{Provider: a.Provider, ID: root.ZoneID, Name: root.Domain}
		lines, e := p.Lines(ctx, z)
		if e != nil {
			return nil, dnsProviderFailure(e)
		}
		result = append(result, biz.LineTarget{RootDomainID: root.ID, Zone: z, TTL: int64(a.TTL), Capabilities: p.Capabilities(), Lines: lines})
	}
	return result, nil
}

func (r *LineGroupRepo) groupTargets(ctx context.Context, c *ent.Client, id uint64) ([]biz.LineTarget, error) {
	if r.References == nil {
		return nil, biz.LineError("REFERENCE_UNAVAILABLE")
	}
	ids, e := r.References.Roots(ctx, c, id)
	if e != nil {
		return nil, e
	}
	return r.Targets(ctx, c, ids)
}

// ValidateBindingTx must run BEFORE a future package's first reference becomes publishable.
func (r *LineGroupRepo) ValidateBindingTx(ctx context.Context, c *ent.Client, id uint64, roots []uint64) error {
	if _, e := lineGroupRow(ctx, c, id); e != nil {
		return e
	}
	members, e := r.Members(ctx, c, id, 0)
	if e != nil {
		return e
	}
	targets, e := r.Targets(ctx, c, roots)
	if e != nil {
		return e
	}
	for _, target := range targets {
		if e = biz.ValidateLineTarget(members, target); e != nil {
			return e
		}
	}
	return nil
}

func lineGroupDTO(row *ent.LineGroup, members []biz.LineMember, targets []biz.LineTarget) *pb.LineGroup {
	d := &pb.LineGroup{Id: row.ID, Name: &row.Name, AreaId: &row.AreaID, ResolveLabel: &row.ResolveLabel, L2ConfigId: &row.L2ConfigID, Sort: &row.Sort, Remark: &row.Remark, Revision: row.Revision, MemberStats: []*pb.LineMemberStats{}, ValidationStatus: pb.LineValidationStatus_LINE_VALIDATION_STATUS_PENDING_ROOT, RootDomainCount: uint64(len(targets)), CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
	if len(targets) > 0 {
		d.ValidationStatus = pb.LineValidationStatus_LINE_VALIDATION_STATUS_VERIFIED
		for _, target := range targets {
			if biz.ValidateLineTarget(members, target) != nil {
				d.ValidationStatus = pb.LineValidationStatus_LINE_VALIDATION_STATUS_REJECTED
				break
			}
		}
	}
	stats := map[string]*pb.LineMemberStats{}
	for _, m := range members {
		if stats[m.DNSLine] == nil {
			stats[m.DNSLine] = &pb.LineMemberStats{DnsLine: m.DNSLine}
		}
		if m.Role == "PRIMARY" {
			stats[m.DNSLine].Primary++
		} else {
			stats[m.DNSLine].Backup++
		}
	}
	for _, line := range biz.LineCodes() {
		if s := stats[line]; s != nil {
			d.MemberStats = append(d.MemberStats, s)
		}
	}
	return d
}

func (r *LineGroupRepo) get(ctx context.Context, c *ent.Client, id uint64) (*pb.LineGroup, error) {
	row, e := lineGroupRow(ctx, c, id)
	if e != nil {
		return nil, e
	}
	members, e := r.Members(ctx, c, id, 0)
	if e != nil {
		return nil, e
	}
	targets, e := r.groupTargets(ctx, c, id)
	if e != nil {
		return nil, e
	}
	return lineGroupDTO(row, members, targets), nil
}
func (r *LineGroupRepo) Get(ctx context.Context, id uint64) (*pb.LineGroup, error) {
	return r.get(appViewer.NewSystemViewerContext(ctx), r.DNS.Nodes.client, id)
}
func (r *LineGroupRepo) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListLineGroupsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "name", "area_id", "resolve_label", "l2_config_id", "sort", "created_at", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, UnsignedFields: map[string]int{"id": 64, "area_id": 64, "l2_config_id": 64, "sort": 32}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	repo := crud.NewRepository[ent.LineGroupQuery, ent.LineGroupSelect, ent.LineGroupCreate, ent.LineGroupCreateBulk, ent.LineGroupUpdate, ent.LineGroupUpdateOne, ent.LineGroupDelete, predicate.LineGroup, pb.LineGroup, ent.LineGroup](mapper.NewCopierMapper[pb.LineGroup, ent.LineGroup]())
	q := r.DNS.Nodes.client.LineGroup.Query()
	ret, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	result := &pb.ListLineGroupsResponse{Total: ret.Total, Items: []*pb.LineGroup{}}
	for _, row := range ret.Items {
		d, e := r.Get(ctx, row.Id)
		if e != nil {
			return nil, e
		}
		result.Items = append(result.Items, d)
	}
	return result, nil
}

func validateGroupInput(d *pb.LineGroup) error {
	if d == nil || d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil || len(d.MemberStats) != 0 || d.RootDomainCount != 0 || d.ValidationStatus != 0 || strings.TrimSpace(d.GetName()) == "" || len(d.GetName()) > 128 || len(d.GetRemark()) > 4096 {
		return biz.LineError("INVALID_REQUEST")
	}
	return nil
}

func (r *LineGroupRepo) Create(ctx context.Context, req *pb.CreateLineGroupRequest) (result *pb.LineGroup, err error) {
	if req == nil {
		return nil, biz.LineError("INVALID_REQUEST")
	}
	if err = validateGroupInput(req.Data); err != nil {
		return nil, err
	}
	d := req.Data
	label, e := biz.ResolveLabel(d.GetResolveLabel())
	if e != nil {
		return nil, e
	}
	err = r.DNS.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := requireNodeArea(ctx, tx.Client(), d.GetAreaId(), true); e != nil {
			return e
		}
		if e := requireL2Config(ctx, tx.Client(), d.GetL2ConfigId()); e != nil {
			return e
		}
		used, e := tx.LineGroup.Query().Where(linegroup.ResolveLabelEQ(label)).Exist(ctx)
		if e != nil {
			return e
		}
		if !used && r.DNS.PackageDNS != nil {
			used, e = tx.UserPackage.Query().Where(userpackage.CnameLabelEQ(label)).Exist(ctx)
			if e != nil {
				return e
			}
		}
		if used {
			return biz.LineError("LABEL_EXISTS")
		}
		row, e := tx.LineGroup.Create().SetName(strings.TrimSpace(d.GetName())).SetAreaID(d.GetAreaId()).SetResolveLabel(label).SetL2ConfigID(d.GetL2ConfigId()).SetSort(d.GetSort()).SetRemark(d.GetRemark()).Save(ctx)
		if e != nil {
			return e
		}
		result = lineGroupDTO(row, nil, nil)
		return nil
	})
	return result, err
}

func (r *LineGroupRepo) Update(ctx context.Context, req *pb.UpdateLineGroupRequest) (result *pb.LineGroup, err error) {
	if req == nil || req.Data == nil || !biz.ValidNodeID(req.Id) || !biz.ValidNodeID(req.Revision) {
		return nil, biz.LineError("INVALID_REQUEST")
	}
	// Empty name is valid in a partial payload, but not in the merged row.
	d := req.Data
	if d.Id != 0 || d.Revision != 0 || d.CreatedAt != nil || d.UpdatedAt != nil || d.ResolveLabel != nil || len(d.MemberStats) != 0 || d.ValidationStatus != 0 || d.RootDomainCount != 0 {
		return nil, biz.LineError("INVALID_REQUEST")
	}
	fields, e := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "name", "area_id", "l2_config_id", "sort", "remark")
	if e != nil {
		return nil, e
	}
	err = r.DNS.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := lineGroupRow(ctx, tx.Client(), req.Id)
		if e != nil {
			return e
		}
		if row.Revision != req.Revision {
			return biz.LineError("CONFLICT_REVISION")
		}
		previousArea, previousL2 := row.AreaID, row.L2ConfigID
		merged := &pb.LineGroup{Name: &row.Name, AreaId: &row.AreaID, L2ConfigId: &row.L2ConfigID, Sort: &row.Sort, Remark: &row.Remark}
		mergeNodeFields(merged, d, fields)
		if e = validateGroupInput(merged); e != nil {
			return e
		}
		if e = requireNodeArea(ctx, tx.Client(), merged.GetAreaId(), true); e != nil {
			return e
		}
		if e = requireL2Config(ctx, tx.Client(), merged.GetL2ConfigId()); e != nil {
			return e
		}
		members, e := r.Members(ctx, tx.Client(), row.ID, 0)
		if e != nil {
			return e
		}
		if previousArea != merged.GetAreaId() || previousL2 != merged.GetL2ConfigId() {
			if e = r.protectChanges(ctx, tx.Client(), members, nil); e != nil {
				return e
			}
		}
		targets, e := r.groupTargets(ctx, tx.Client(), row.ID)
		if e != nil {
			return e
		}
		for _, t := range targets {
			if e = biz.ValidateLineTarget(members, t); e != nil {
				return e
			}
		}
		row, e = tx.LineGroup.UpdateOne(row).SetName(strings.TrimSpace(merged.GetName())).SetAreaID(merged.GetAreaId()).SetL2ConfigID(merged.GetL2ConfigId()).SetSort(merged.GetSort()).SetRemark(merged.GetRemark()).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		if previousL2 != row.L2ConfigID {
			if e = recordL2InventoryChangeTx(ctx, tx, "line_group", row.ID, "L2_LINE_UPDATED", r.DNS.Nodes.Now()); e != nil {
				return e
			}
		}
		result = lineGroupDTO(row, members, targets)
		return nil
	})
	return result, err
}

func (r *LineGroupRepo) resolveInputs(ctx context.Context, c *ent.Client, inputs []*pb.LineMemberInput) ([]biz.LineMember, error) {
	result := make([]biz.LineMember, 0, len(inputs))
	for _, d := range inputs {
		if d == nil {
			return nil, biz.LineError("INVALID_MEMBER")
		}
		m := biz.LineMember{NodeID: d.NodeId, NodeIPID: d.NodeIpId, DNSLine: d.DnsLine, Role: "PRIMARY", Weight: 1, Enabled: true, BackupDefault: d.GetBackupDefault()}
		if d.Role != nil {
			switch *d.Role {
			case pb.LineMemberRole_LINE_MEMBER_ROLE_PRIMARY:
			case pb.LineMemberRole_LINE_MEMBER_ROLE_BACKUP:
				m.Role = "BACKUP"
			default:
				return nil, biz.LineError("INVALID_MEMBER")
			}
		}
		if d.Weight != nil {
			m.Weight = *d.Weight
		}
		if d.Enabled != nil {
			m.Enabled = *d.Enabled
		}
		var e error
		m.IP, m.Available, e = resolveLineIP(ctx, c, m.NodeID, m.NodeIPID, 0)
		if e != nil {
			return nil, e
		}
		if m.Available && r.MonitorAvailability != nil {
			m.Available, e = r.MonitorAvailability(ctx, c, m.NodeID, m.NodeIPID)
			if e != nil {
				return nil, e
			}
		}
		result = append(result, m)
	}
	return result, biz.ValidateLineMembers(result)
}

func (r *LineGroupRepo) protectChanges(ctx context.Context, c *ent.Client, before, after []biz.LineMember) error {
	frozen := map[uint64]bool{}
	for _, m := range append(slices.Clone(before), after...) {
		if _, seen := frozen[m.NodeID]; seen {
			continue
		}
		n, e := nodeRow(ctx, c, m.NodeID)
		if e != nil {
			return e
		}
		frozen[m.NodeID], e = lineNodeFrozen(ctx, c, n)
		if e != nil {
			return e
		}
	}
	return biz.ValidateFrozenLineChanges(before, after, frozen)
}

func (r *LineGroupRepo) SaveMembers(ctx context.Context, req *pb.SaveLineMembersRequest) (result *pb.LineConfiguration, err error) {
	if req == nil || !biz.ValidNodeID(req.Id) || !biz.ValidNodeID(req.Revision) {
		return nil, biz.LineError("INVALID_REQUEST")
	}
	err = r.DNS.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		group, e := lineGroupRow(ctx, tx.Client(), req.Id)
		if e != nil {
			return e
		}
		if group.Revision != req.Revision {
			return biz.LineError("CONFLICT_REVISION")
		}
		before, e := r.Members(ctx, tx.Client(), group.ID, 0)
		if e != nil {
			return e
		}
		after, e := r.resolveInputs(ctx, tx.Client(), req.Members)
		if e != nil {
			return e
		}
		if e = r.protectChanges(ctx, tx.Client(), before, after); e != nil {
			return e
		}
		targets, e := r.groupTargets(ctx, tx.Client(), group.ID)
		if e != nil {
			return e
		}
		for _, t := range targets {
			if e = biz.ValidateLineTarget(after, t); e != nil {
				return e
			}
		}
		ids := []uint64{}
		prior := map[string]biz.LineMember{}
		for _, m := range before {
			prior[memberKey(m)] = m
		}
		for _, m := range after {
			old, exists := prior[memberKey(m)]
			delete(prior, memberKey(m))
			if exists {
				if sameLineConfiguration(old, m) {
					continue
				}
				ids = append(ids, m.NodeID)
				if e = tx.LineMember.UpdateOneID(old.ID).SetIPSnapshot(m.IP).SetRole(linemember.Role(m.Role)).SetBackupDefault(m.BackupDefault).SetWeight(m.Weight).SetEnabled(m.Enabled).AddRevision(1).Exec(ctx); e != nil {
					return e
				}
			} else {
				joining, e := nodeRow(ctx, tx.Client(), m.NodeID)
				if e != nil {
					return e
				}
				if joining.Type != nil && *joining.Type == node.TypeL2 {
					return biz.LineError("L2_NODE")
				}
				ids = append(ids, m.NodeID)
				if e = tx.LineMember.Create().SetLineGroupID(group.ID).SetNodeID(m.NodeID).SetNodeIPID(m.NodeIPID).SetIPSnapshot(m.IP).SetDNSLine(m.DNSLine).SetRole(linemember.Role(m.Role)).SetBackupDefault(m.BackupDefault).SetWeight(m.Weight).SetEnabled(m.Enabled).Exec(ctx); e != nil {
					return e
				}
			}
		}
		for _, m := range prior {
			ids = append(ids, m.NodeID)
			if e = tx.LineMember.DeleteOneID(m.ID).Exec(ctx); e != nil {
				return e
			}
		}
		if e = tx.LineGroup.UpdateOne(group).AddRevision(1).Exec(ctx); e != nil {
			return e
		}
		if _, _, e = r.ReconcileTx(ctx, tx, group, after, targets); e != nil {
			return e
		}
		if len(ids) > 0 {
			now := r.DNS.Nodes.Now()
			if e = r.rememberPackageSwitchMembers(ctx, tx.Client(), []uint64{group.ID}, ids, now); e != nil {
				return e
			}
			byLimit, e := r.limitedPackagePlacements(ctx, tx.Client(), group.ID, now)
			if e != nil {
				return e
			}
			peers, e := packageConnectionPeers(ctx, tx.Client(), byLimit, before, after)
			if e != nil {
				return e
			}
			if e = RecordConfigChangeTx(ctx, tx, "line_group", group.ID, "LINE_MEMBERS_UPDATED", append(ids, peers...), now); e != nil {
				return e
			}
		}
		result, e = r.configuration(ctx, tx.Client(), group.ID)
		return e
	})
	return result, err
}

func (r *LineGroupRepo) configuration(ctx context.Context, c *ent.Client, id uint64) (*pb.LineConfiguration, error) {
	row, e := lineGroupRow(ctx, c, id)
	if e != nil {
		return nil, e
	}
	members, e := r.Members(ctx, c, id, 0)
	if e != nil {
		return nil, e
	}
	targets, e := r.groupTargets(ctx, c, id)
	if e != nil {
		return nil, e
	}
	result := &pb.LineConfiguration{Group: lineGroupDTO(row, members, targets), Members: []*pb.LineMember{}, Candidates: []*pb.LineCandidateIP{}, InternalDnsLines: biz.LineCodes(), Targets: []*pb.LineTargetCapability{}}
	for _, m := range members {
		n, e := nodeRow(ctx, c, m.NodeID)
		if e != nil {
			return nil, e
		}
		frozen, e := lineNodeFrozen(ctx, c, n)
		if e != nil {
			return nil, e
		}
		result.Members = append(result.Members, &pb.LineMember{Id: m.ID, Configuration: memberConfiguration(m), Ip: m.IP, Available: m.Available, Revision: m.Revision, Frozen: frozen})
	}
	nodes, e := c.Node.Query().Where(node.DeletedAtIsNil(), node.StatusNEQ(node.StatusDELETING)).Order(node.ByID()).All(ctx)
	if e != nil {
		return nil, e
	}
	for _, n := range nodes {
		// R-L2-04: a second layer cannot join, so it is not offered.
		if n.Type != nil && *n.Type == node.TypeL2 {
			continue
		}
		frozen, e := lineNodeFrozen(ctx, c, n)
		if e != nil {
			return nil, e
		}
		available, e := lineNodeAvailable(ctx, c, n, 0)
		if e != nil {
			return nil, e
		}
		result.Candidates = append(result.Candidates, &pb.LineCandidateIP{NodeId: n.ID, Ip: n.MainIP, NodeName: n.Name, Available: available, Frozen: frozen})
		ips, e := c.NodeIP.Query().Where(nodeip.NodeIDEQ(n.ID)).Order(nodeip.ByID()).All(ctx)
		if e != nil {
			return nil, e
		}
		for _, ip := range ips {
			result.Candidates = append(result.Candidates, &pb.LineCandidateIP{NodeId: n.ID, NodeIpId: ip.ID, Ip: ip.IP, NodeName: n.Name, Available: available && ip.Enabled, Frozen: frozen})
		}
	}
	for _, t := range targets {
		d := &pb.LineTargetCapability{RootDomainId: t.RootDomainID, Domain: t.Zone.Name, Provider: t.Zone.Provider, Weights: t.Capabilities.Weights}
		for _, l := range t.Lines {
			d.DnsLines = append(d.DnsLines, l.Code)
		}
		result.Targets = append(result.Targets, d)
	}
	return result, nil
}
func (r *LineGroupRepo) Configuration(ctx context.Context, id uint64) (*pb.LineConfiguration, error) {
	return r.configuration(appViewer.NewSystemViewerContext(ctx), r.DNS.Nodes.client, id)
}

func (r *LineGroupRepo) publishingTargets(ctx context.Context, c *ent.Client, id uint64, checked []biz.LineTarget) ([]biz.LineTarget, error) {
	if r.References == nil {
		return nil, biz.LineError("REFERENCE_UNAVAILABLE")
	}
	roots, e := r.References.PublishingRoots(ctx, c, id)
	if e != nil {
		return nil, e
	}
	if checked == nil {
		return r.Targets(ctx, c, roots)
	}
	byRoot := make(map[uint64]biz.LineTarget, len(checked))
	for _, target := range checked {
		byRoot[target.RootDomainID] = target
	}
	publishing := make([]biz.LineTarget, 0, len(roots))
	for _, root := range unionDNSIDs(nil, roots) {
		target, ok := byRoot[root]
		if !ok {
			return nil, biz.LineError("REFERENCE_UNAVAILABLE")
		}
		publishing = append(publishing, target)
	}
	return publishing, nil
}

// ReconcileTx stores expectations and withdrawals for publishable roots. Membership
// changes pass all validation targets, while monitor recomputations need only publishable roots.
func (r *LineGroupRepo) ReconcileTx(ctx context.Context, tx *ent.Tx, g *ent.LineGroup, members []biz.LineMember, targets []biz.LineTarget) ([]*ent.DNSRecordState, bool, error) {
	for _, target := range targets {
		if e := biz.ValidateLineTarget(members, target); e != nil {
			return nil, false, e
		}
	}
	publishing, e := r.publishingTargets(ctx, tx.Client(), g.ID, targets)
	if e != nil {
		return nil, false, e
	}
	states, e := r.reconcilePublishingTx(ctx, tx, g, members, publishing, 0)
	return states, len(publishing) != 0, e
}

// A sold package can converge its one already validated root independently.
func (r *LineGroupRepo) reconcilePublishingTx(ctx context.Context, tx *ent.Tx, g *ent.LineGroup, members []biz.LineMember, publishing []biz.LineTarget, rootID uint64) ([]*ent.DNSRecordState, error) {
	desired, e := biz.LineDNSDesired(g.ID, g.ResolveLabel, members, publishing)
	if e != nil {
		return nil, e
	}
	query := tx.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyHasPrefix("line:" + strconv.FormatUint(g.ID, 10) + ":"))
	if rootID != 0 {
		query.Where(dnsrecordstate.RootDomainIDEQ(rootID))
	}
	states, e := query.All(ctx)
	if e != nil {
		return nil, e
	}
	for _, s := range states {
		owner, own := managedLineGroup(s.RecordKey)
		var record dnsprovider.Record
		if !own || owner != g.ID || string(s.Kind) != "LINE_A" || json.Unmarshal(s.DesiredJSON, &record) != nil || record.Type != "A" || len(record.Values) != 1 {
			return nil, biz.DNSError("FOREIGN_RECORD")
		}
	}
	want := map[string]bool{}
	result := []*ent.DNSRecordState{}
	for _, d := range desired {
		want[d.Key] = true
		s, e := r.DNS.EnqueueTx(ctx, tx, d)
		if e != nil {
			return nil, e
		}
		result = append(result, s)
	}
	for _, s := range states {
		if want[s.RecordKey] {
			continue
		}
		// A confirmed retired object is history, not a new publication target.
		// Its old root/account may have been legally removed after withdrawal.
		if string(s.Operation) == "DELETE" && s.ProviderRecordID == "" && s.IntentGeneration == 0 && s.ReadbackGeneration == s.DesiredGeneration {
			continue
		}
		var record dnsprovider.Record
		if e = json.Unmarshal(s.DesiredJSON, &record); e != nil {
			return nil, e
		}
		d := biz.DNSDesired{Key: s.RecordKey, Kind: "LINE_A", Operation: "DELETE", RootDomainID: s.RootDomainID, Record: record}
		// Reference IDs in a withdrawal retain the owning node until confirmed deletion.
		d.NodeIDs, d.NodeIPIDs = s.NodeIds, s.NodeIPIds
		updated, e := r.DNS.EnqueueTx(ctx, tx, d)
		if e != nil {
			return nil, e
		}
		result = append(result, updated)
	}
	return result, nil
}

func (r *LineGroupRepo) Delete(ctx context.Context, id, revision uint64) error {
	if !biz.ValidNodeID(id) || !biz.ValidNodeID(revision) {
		return biz.LineError("INVALID_REQUEST")
	}
	return r.DNS.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		g, e := lineGroupRow(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if g.Revision != revision {
			return biz.LineError("CONFLICT_REVISION")
		}
		if r.References == nil {
			return biz.LineError("REFERENCE_UNAVAILABLE")
		}
		used, e := r.References.DeletionUsed(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if used {
			return biz.LineError("IN_USE")
		}
		protected, e := lineSnapshotUsed(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if protected {
			return biz.LineError("MEMBER_FROZEN")
		}
		members, e := r.Members(ctx, tx.Client(), id, 0)
		if e != nil {
			return e
		}
		if e = r.protectChanges(ctx, tx.Client(), members, nil); e != nil {
			return e
		}
		if _, _, e = r.ReconcileTx(ctx, tx, g, nil, nil); e != nil {
			return e
		}
		if _, e = tx.LineMember.Delete().Where(linemember.LineGroupIDEQ(id)).Exec(ctx); e != nil {
			return e
		}
		return tx.LineGroup.DeleteOne(g).Exec(ctx)
	})
}

func (r *LineGroupRepo) KnownTables() []string {
	tables := []string{"cdn_line_group", "cdn_line_member"}
	if r.References != nil {
		tables = append(tables, r.References.KnownTables()...)
	}
	return tables
}
func (r *LineGroupRepo) RootReferenced(ctx context.Context, c *ent.Client, id uint64) (bool, error) {
	groups, e := c.LineGroup.Query().IDs(ctx)
	if e != nil {
		return false, e
	}
	for _, g := range groups {
		if r.References == nil {
			return false, biz.LineError("REFERENCE_UNAVAILABLE")
		}
		ids, e := r.References.Roots(ctx, c, g)
		if e != nil {
			return false, e
		}
		if slices.Contains(ids, id) {
			return true, nil
		}
	}
	return false, nil
}
func (r *LineGroupRepo) AccountReferenced(ctx context.Context, c *ent.Client, id uint64) (bool, error) {
	roots, e := c.RootDomain.Query().All(ctx)
	if e != nil {
		return false, e
	}
	for _, root := range roots {
		if root.DNSAccountID == id {
			used, e := r.RootReferenced(ctx, c, root.ID)
			if e != nil || used {
				return used, e
			}
		}
	}
	return false, nil
}
