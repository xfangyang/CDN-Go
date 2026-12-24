package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/area"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodeip"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	"context"
	"errors"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"math"
	"strconv"
	"strings"
	"time"
)

// NodeReferenceChecks extends real inventory checks when M4/M5 add their tables.
// Implementations must inspect actual references inside the same transaction; no success-only adapters.
type NodeReferenceChecks interface {
	CheckAreaDeletion(context.Context, *ent.Client, uint64) error
	CheckIPDeletion(context.Context, *ent.Client, *ent.NodeIP) error
	DeleteIPMonitorTargets(context.Context, *ent.Client, *ent.NodeIP) error
}

// NodeIPReferenceChanges projects actual eligibility changes in the same inventory transaction.
type NodeIPReferenceChanges interface {
	NodeIPChangedTx(context.Context, *ent.Tx, *ent.NodeIP) error
}
type NodeRepo struct {
	client     *ent.Client
	driver     string
	License    *LicenseRuntimeRepo
	References []NodeReferenceChecks
	Now        func() time.Time
}

func NewNodeRepo(client *ent.Client, driver string, license *LicenseRuntimeRepo) *NodeRepo {
	return &NodeRepo{client: client, driver: driver, License: license, Now: func() time.Time { return time.Now().UTC() }}
}
func (r *NodeRepo) transaction(ctx context.Context, run func(context.Context, *ent.Tx) error) (err error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	if r.License != nil {
		if err = biz.GuardBusiness(ctx, r.License); err != nil {
			return err
		}
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if r.License != nil {
		if err = r.License.CheckWriteClient(ctx, tx.Client()); err != nil {
			return err
		}
	}
	if err = r.lockInventoryTx(ctx, tx); err != nil {
		return err
	}
	if err = run(ctx, tx); err != nil {
		return err
	}
	err = tx.Commit()
	committed = err == nil
	return err
}

// lockInventoryTx serializes inventory and reference changes across repositories.
func (r *NodeRepo) lockInventoryTx(ctx context.Context, tx *ent.Tx) error {
	if r.driver != "postgres" {
		return nil
	}
	_, err := tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(493921436752901))
	return err
}
func requireNodeArea(ctx context.Context, c *ent.Client, id uint64, enabled bool) error {
	if !biz.ValidNodeID(id) {
		return biz.NodeError("INVALID_AREA")
	}
	q := c.Area.Query().Where(area.IDEQ(id))
	if enabled {
		q.Where(area.EnabledEQ(true))
	}
	exists, err := q.Exist(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return biz.NodeError("INVALID_AREA")
	}
	return nil
}
func nodeRow(ctx context.Context, c *ent.Client, id uint64) (*ent.Node, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.NodeError("NOT_FOUND")
	}
	row, err := c.Node.Query().Where(node.IDEQ(id), node.DeletedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.NodeError("NOT_FOUND")
	}
	return row, err
}
func editableNode(ctx context.Context, c *ent.Client, id uint64) (*ent.Node, error) {
	row, err := nodeRow(ctx, c, id)
	if err == nil && row.Status == node.StatusDELETING {
		return nil, biz.NodeError("DELETING")
	}
	if err == nil && row.LifecycleOperationID != 0 {
		op, e := c.NodeLifecycleOperation.Get(ctx, row.LifecycleOperationID)
		if e != nil {
			return nil, e
		}
		if string(op.Status) != "DONE" {
			return nil, biz.LifecycleError("BUSY")
		}
	}
	return row, err
}
func mergeNodeFields(dst, src proto.Message, fields map[string]bool) {
	target, source := dst.ProtoReflect(), src.ProtoReflect()
	for name := range fields {
		fd := target.Descriptor().Fields().ByName(protoreflect.Name(name))
		if source.Has(fd) {
			target.Set(fd, source.Get(fd))
		} else {
			target.Clear(fd)
		}
	}
}
func nodeBaseDTO(n *ent.Node) *pb.Node {
	d := &pb.Node{Id: n.ID, Name: &n.Name, AreaId: &n.AreaID, MainIp: n.MainIP, Status: pb.NodeStatus(pb.NodeStatus_value["NODE_STATUS_"+string(n.Status)]), BandwidthLimitBps: &n.BandwidthLimitBps, MonthlyTrafficLimitBytes: n.MonthlyTrafficLimitBytes, CacheDir: n.CacheDir, CacheMaxSize: n.CacheMaxSize, LogDir: n.LogDir, Sort: &n.Sort, Remark: &n.Remark, Labels: append([]string{}, n.Labels...), Revision: n.Revision, AdditionalIps: []*pb.NodeIP{}, CreatedAt: timestamppb.New(n.CreatedAt), UpdatedAt: timestamppb.New(n.UpdatedAt)}
	if n.Type != nil {
		d.Type = trans.Ptr(pb.NodeType(pb.NodeType_value["NODE_TYPE_"+string(*n.Type)]))
	}
	return d
}
func nodeIPDTO(ip *ent.NodeIP) *pb.NodeIP {
	return &pb.NodeIP{Id: ip.ID, NodeId: ip.NodeID, Ip: ip.IP, Enabled: &ip.Enabled, Sort: &ip.Sort, Remark: &ip.Remark, Revision: ip.Revision}
}
func (r *NodeRepo) fillNodeDetails(ctx context.Context, c *ent.Client, items []*pb.Node) error {
	ids := []uint64{}
	byID := map[uint64]*pb.Node{}
	for _, item := range items {
		ids = append(ids, item.Id)
		byID[item.Id] = item
	}
	if len(ids) == 0 {
		return nil
	}
	ips, err := c.NodeIP.Query().Where(nodeip.NodeIDIn(ids...)).Order(nodeip.BySort(), nodeip.ByID()).All(ctx)
	if err != nil {
		return err
	}
	for _, ip := range ips {
		byID[ip.NodeID].AdditionalIps = append(byID[ip.NodeID].AdditionalIps, nodeIPDTO(ip))
	}
	agents, err := c.NodeAgent.Query().Where(nodeagent.NodeIDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	for _, a := range agents {
		d := byID[a.NodeID]
		d.AgentVersion = a.AgentVersion
		d.OpenrestyVersion = a.OpenrestyVersion
		if a.LastHeartbeatAt != nil {
			d.LastHeartbeatAt = timestamppb.New(*a.LastHeartbeatAt)
			d.Online = a.Online && !a.LastHeartbeatAt.Before(r.Now().Add(-60*time.Second))
		}
	}
	return nil
}
func (r *NodeRepo) Get(ctx context.Context, id uint64) (*pb.Node, error) {
	row, err := nodeRow(ctx, r.client, id)
	if err != nil {
		return nil, err
	}
	result := nodeBaseDTO(row)
	err = r.fillNodeDetails(ctx, r.client, []*pb.Node{result})
	return result, err
}
func (r *NodeRepo) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListNodesResponse, error) {
	fields := []string{"id", "name", "area_id", "main_ip", "type", "status", "sort", "created_at", "updated_at"}
	policy := listquery.Policy{FilterFields: append(append([]string{}, fields...), "ip"), SortFields: fields, UnsignedFields: map[string]int{"id": 64, "area_id": 64, "sort": 32}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	if err = validateNodeIDFilters(checked); err != nil {
		return nil, err
	}
	err = rewriteListConditions(checked.GetFilterExpr(), func(c *paging.FilterCondition) error {
		switch c.Field {
		case "ip":
			if c.Op != paging.Operator_EQ && c.Op != paging.Operator_CONTAINS {
				return biz.NodeError("INVALID_FILTER")
			}
			q := r.client.NodeIP.Query()
			nq := r.client.Node.Query().Where(node.DeletedAtIsNil())
			if c.Op == paging.Operator_EQ {
				q.Where(nodeip.IPEQ(c.GetValue()))
				nq.Where(node.MainIPEQ(c.GetValue()))
			} else {
				q.Where(nodeip.IPContains(c.GetValue()))
				nq.Where(node.MainIPContains(c.GetValue()))
			}
			ips, e := q.All(ctx)
			if e != nil {
				return e
			}
			ids, e := nq.IDs(ctx)
			if e != nil {
				return e
			}
			for _, ip := range ips {
				ids = append(ids, ip.NodeID)
			}
			nodeIDSetCondition(c, "id", ids)
		case "type", "status":
			prefix := "NODE_" + strings.ToUpper(c.Field) + "_"
			convert := func(v string) (string, error) {
				if !strings.HasPrefix(v, prefix) {
					return "", biz.NodeError("INVALID_FILTER")
				}
				v = strings.TrimPrefix(v, prefix)
				if c.Field == "type" && v != "L1" && v != "L2" || c.Field == "status" && v != "PENDING_INIT" && v != "ENABLED" && v != "DISABLED" && v != "DELETING" {
					return "", biz.NodeError("INVALID_FILTER")
				}
				return v, nil
			}
			if len(c.Values) > 0 {
				for i, v := range c.Values {
					c.Values[i], err = convert(v)
					if err != nil {
						return err
					}
				}
			} else {
				v, e := convert(c.GetValue())
				if e != nil {
					return e
				}
				c.ValueOneof = &paging.FilterCondition_Value{Value: v}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.Node, ent.Node]()
	repo := crud.NewRepository[ent.NodeQuery, ent.NodeSelect, ent.NodeCreate, ent.NodeCreateBulk, ent.NodeUpdate, ent.NodeUpdateOne, ent.NodeDelete, predicate.Node, pb.Node, ent.Node](m)
	q := r.client.Node.Query().Where(node.DeletedAtIsNil())
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	ids := []uint64{}
	for _, d := range ret.Items {
		ids = append(ids, d.Id)
	}
	rows, err := r.client.Node.Query().Where(node.IDIn(ids...), node.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[uint64]*ent.Node{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	result := &pb.ListNodesResponse{Total: ret.Total, Items: []*pb.Node{}}
	for _, id := range ids {
		if row := byID[id]; row != nil {
			result.Items = append(result.Items, nodeBaseDTO(row))
		}
	}
	err = r.fillNodeDetails(ctx, r.client, result.Items)
	return result, err
}
func (r *NodeRepo) Update(ctx context.Context, req *pb.UpdateNodeRequest) (result *pb.Node, err error) {
	if req == nil || !biz.ValidNodeID(req.Id) {
		return nil, biz.NodeError("INVALID_REQUEST")
	}
	if err = biz.CheckNodeEditableInput(req.Data); err != nil {
		return nil, err
	}
	fields, err := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "name", "area_id", "type", "bandwidth_limit_bps", "monthly_traffic_limit_bytes", "cache_dir", "cache_max_size", "log_dir", "sort", "remark", "labels")
	if err != nil {
		return nil, err
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		n, e := editableNode(ctx, tx.Client(), req.Id)
		if e != nil {
			return e
		}
		if n.Revision != req.Revision {
			return biz.NodeError("CONFLICT_REVISION")
		}
		d := nodeBaseDTO(n)
		mergeNodeFields(d, req.Data, fields)
		if e = biz.ValidateNode(d); e != nil {
			return e
		}
		if e = protectL2NodeType(ctx, tx.Client(), n.ID, strings.TrimPrefix(d.GetType().String(), "NODE_TYPE_")); e != nil {
			return e
		}
		if d.GetType() == pb.NodeType_NODE_TYPE_L2 && (n.Type == nil || *n.Type != node.TypeL2) {
			if e = requireOutsideLines(ctx, tx.Client(), n.ID); e != nil {
				return e
			}
		}
		if fields["area_id"] {
			if e = requireNodeArea(ctx, tx.Client(), d.GetAreaId(), true); e != nil {
				return e
			}
		}
		u := tx.Node.UpdateOne(n).SetName(d.GetName()).SetAreaID(d.GetAreaId()).SetBandwidthLimitBps(d.GetBandwidthLimitBps()).SetSort(d.GetSort()).SetRemark(d.GetRemark()).SetLabels(d.Labels).AddRevision(1)
		if d.Type == nil {
			if n.Status != node.StatusPENDING_INIT {
				return biz.NodeError("INVALID_TYPE")
			}
			u.ClearType()
		} else {
			u.SetType(node.Type(strings.TrimPrefix(d.GetType().String(), "NODE_TYPE_")))
		}
		if d.MonthlyTrafficLimitBytes == nil {
			u.ClearMonthlyTrafficLimitBytes()
		} else {
			u.SetMonthlyTrafficLimitBytes(*d.MonthlyTrafficLimitBytes)
		}
		if d.CacheDir == nil || *d.CacheDir == "" {
			u.ClearCacheDir()
		} else {
			u.SetCacheDir(*d.CacheDir)
		}
		if d.CacheMaxSize == nil {
			u.ClearCacheMaxSize()
		} else {
			u.SetCacheMaxSize(*d.CacheMaxSize)
		}
		if d.LogDir == nil || *d.LogDir == "" {
			u.ClearLogDir()
		} else {
			u.SetLogDir(*d.LogDir)
		}
		if e = syncLegacySettings(ctx, tx, n, d, fields); e != nil {
			return e
		}
		n, e = u.Save(ctx)
		if e != nil {
			return e
		}
		if _, e = getScoped(ctx, tx.Client(), &pb.GetScopedSettingRequest{Category: "NGINX", Scope: "NODE", ScopeId: n.ID}); e != nil {
			return e
		}
		if e = RecordConfigChangeTx(ctx, tx, "node", n.ID, "NODE_UPDATED", []uint64{n.ID}, r.Now()); e != nil {
			return e
		}
		if e = recordL2InventoryChangeTx(ctx, tx, "node", n.ID, "L2_NODE_UPDATED", r.Now()); e != nil {
			return e
		}
		result = nodeBaseDTO(n)
		for _, check := range r.References {
			if changed, ok := check.(interface {
				NodeChangedTx(context.Context, *ent.Tx, *ent.Node) error
			}); ok {
				if e = changed.NodeChangedTx(ctx, tx, n); e != nil {
					return e
				}
			}
		}
		return r.fillNodeDetails(ctx, tx.Client(), []*pb.Node{result})
	})
	return result, err
}

// M3-01 IDs are bigint; do not narrow through the GoWind uint32 virtual-field helper.
func nodeIDSetCondition(c *paging.FilterCondition, field string, ids []uint64) {
	*c = paging.FilterCondition{Field: field, Op: paging.Operator_IN}
	for _, id := range ids {
		c.Values = append(c.Values, strconv.FormatUint(id, 10))
	}
	if len(c.Values) == 0 {
		c.ValueOneof = &paging.FilterCondition_Value{Value: "[]"}
	}
}

// PostgreSQL bigint is signed even though the protobuf transport uses uint64.
func validateNodeIDFilters(req *paging.PagingRequest) error {
	return rewriteListConditions(req.GetFilterExpr(), func(c *paging.FilterCondition) error {
		if c.Field != "id" && c.Field != "area_id" && c.Field != "consumed_node_id" {
			return nil
		}
		if c.Op == paging.Operator_IS_NULL || c.Op == paging.Operator_IS_NOT_NULL || c.GetValue() == "[]" {
			return nil
		}
		values := c.Values
		if len(values) == 0 {
			values = []string{c.GetValue()}
		}
		for _, value := range values {
			id, err := strconv.ParseUint(value, 10, 64)
			if err != nil || id > math.MaxInt64 {
				return biz.NodeError("INVALID_FILTER")
			}
		}
		return nil
	})
}
