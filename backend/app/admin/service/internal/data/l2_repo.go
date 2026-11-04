package data

import (
	"context"
	"errors"
	"strconv"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/l2condition"
	"cdn-go/app/admin/service/internal/data/ent/l2config"
	"cdn-go/app/admin/service/internal/data/ent/l2member"
	"cdn-go/app/admin/service/internal/data/ent/linegroup"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	viewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/l2policy"
	"cdn-go/pkg/listquery"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const builtinOverseasExpression = `{"version":1,"match":{"is_overseas":true}}`

// L2ReferenceSource is supplied by the real M6 website producer, under the inventory fence.
// The production implementation has no sites until M6, never demonstration bindings. / U-037。
type L2ReferenceSource interface {
	ConfigUsed(context.Context, *ent.Client, uint64) (bool, error)
}

type L2Repo struct {
	Nodes      *NodeRepo
	References L2ReferenceSource
}

func NewL2Repo(nodes *NodeRepo) *L2Repo { return &L2Repo{Nodes: nodes} }

// EnsureBuiltin seeds immutable product data even before license activation. It does not edit existing rows.
func (r *L2Repo) EnsureBuiltin(ctx context.Context) (err error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	tx, err := r.Nodes.client.Tx(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if r.Nodes.driver == "postgres" {
		if _, err = tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(493921436752901)); err != nil {
			return err
		}
	}
	if err = tx.L2Condition.CreateBulk(tx.L2Condition.Create().SetName("海外节点").SetBuiltin(true).SetBuiltinKey("OVERSEAS").SetExpressionJSON(builtinOverseasExpression)).OnConflictColumns(l2condition.FieldBuiltinKey).DoNothing().Exec(ctx); err != nil {
		return err
	}
	row, err := tx.L2Condition.Query().Where(l2condition.BuiltinKeyEQ("OVERSEAS")).Only(ctx)
	if err != nil {
		return err
	}
	if !row.Builtin || row.ExpressionJSON != builtinOverseasExpression || row.Name != "海外节点" {
		return biz.L2Error("INVALID_BUILTIN")
	}
	err = tx.Commit()
	committed = err == nil
	return err
}

func l2ConfigRow(ctx context.Context, c *ent.Client, id uint64) (*ent.L2Config, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.L2Error("NOT_FOUND")
	}
	row, e := c.L2Config.Get(ctx, id)
	if ent.IsNotFound(e) {
		return nil, biz.L2Error("NOT_FOUND")
	}
	return row, e
}
func l2ConditionRow(ctx context.Context, c *ent.Client, id uint64) (*ent.L2Condition, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.L2Error("NOT_FOUND")
	}
	row, e := c.L2Condition.Get(ctx, id)
	if ent.IsNotFound(e) {
		return nil, biz.L2Error("NOT_FOUND")
	}
	return row, e
}
func l2ConfigDTO(row *ent.L2Config) *pb.L2Config {
	mode := pb.L2Mode(pb.L2Mode_value["L2_MODE_"+string(row.Mode)])
	load := pb.L2LoadMethod(pb.L2LoadMethod_value["L2_LOAD_METHOD_"+string(row.LoadMethod)])
	return &pb.L2Config{Id: row.ID, Name: &row.Name, AreaId: &row.AreaID, Mode: &mode, LoadMethod: &load, Revision: row.Revision, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
}
func l2ConditionDTO(row *ent.L2Condition) *pb.L2Condition {
	return &pb.L2Condition{Id: row.ID, Name: &row.Name, Builtin: row.Builtin, ExpressionJson: &row.ExpressionJSON, Revision: row.Revision, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
}
func (r *L2Repo) config(ctx context.Context, c *ent.Client, id uint64) (*pb.L2Config, error) {
	row, e := l2ConfigRow(ctx, c, id)
	if e != nil {
		return nil, e
	}
	d := l2ConfigDTO(row)
	members, e := c.L2Member.Query().Where(l2member.L2ConfigIDEQ(id)).Count(ctx)
	if e != nil {
		return nil, e
	}
	lines, e := c.LineGroup.Query().Where(linegroup.L2ConfigIDEQ(id)).Count(ctx)
	if e != nil {
		return nil, e
	}
	d.MemberCount, d.LineGroupCount = uint64(members), uint64(lines)
	return d, nil
}
func (r *L2Repo) condition(ctx context.Context, c *ent.Client, id uint64) (*pb.L2Condition, error) {
	row, e := l2ConditionRow(ctx, c, id)
	if e != nil {
		return nil, e
	}
	d := l2ConditionDTO(row)
	count, e := c.L2Member.Query().Where(l2member.ConditionIDEQ(id)).Count(ctx)
	d.MemberCount = uint64(count)
	return d, e
}
func (r *L2Repo) GetConfig(ctx context.Context, id uint64) (*pb.L2Config, error) {
	return r.config(ctx, r.Nodes.client, id)
}
func (r *L2Repo) GetCondition(ctx context.Context, id uint64) (*pb.L2Condition, error) {
	return r.condition(ctx, r.Nodes.client, id)
}

func (r *L2Repo) ListConfigs(ctx context.Context, req *paging.PagingRequest) (*pb.ListL2ConfigsResponse, error) {
	fields := []string{"id", "name", "area_id", "mode", "load_method", "created_at", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, UnsignedFields: map[string]int{"id": 64, "area_id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	if e = rewriteListConditions(checked.GetFilterExpr(), func(c *paging.FilterCondition) error {
		prefix := ""
		if c.Field == "mode" {
			prefix = "L2_MODE_"
		}
		if c.Field == "load_method" {
			prefix = "L2_LOAD_METHOD_"
		}
		if prefix == "" {
			return nil
		}
		convert := func(value string) (string, error) {
			if !strings.HasPrefix(value, prefix) {
				return "", biz.L2Error("INVALID_FILTER")
			}
			value = strings.TrimPrefix(value, prefix)
			if c.Field == "mode" && value != "CACHE_ONLY" && value != "GLOBAL" || c.Field == "load_method" && value != "ROUND_ROBIN" && value != "URL_HASH" {
				return "", biz.L2Error("INVALID_FILTER")
			}
			return value, nil
		}
		if len(c.Values) > 0 {
			for i, v := range c.Values {
				next, err := convert(v)
				if err != nil {
					return err
				}
				c.Values[i] = next
			}
		} else {
			next, err := convert(c.GetValue())
			if err != nil {
				return err
			}
			c.ValueOneof = &paging.FilterCondition_Value{Value: next}
		}
		return nil
	}); e != nil {
		return nil, e
	}
	repo := crud.NewRepository[ent.L2ConfigQuery, ent.L2ConfigSelect, ent.L2ConfigCreate, ent.L2ConfigCreateBulk, ent.L2ConfigUpdate, ent.L2ConfigUpdateOne, ent.L2ConfigDelete, predicate.L2Config, pb.L2Config, ent.L2Config](mapper.NewCopierMapper[pb.L2Config, ent.L2Config]())
	q := r.Nodes.client.L2Config.Query()
	ret, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	result := &pb.ListL2ConfigsResponse{Total: ret.Total, Items: []*pb.L2Config{}}
	for _, item := range ret.Items {
		d, e := r.GetConfig(ctx, item.Id)
		if e != nil {
			return nil, e
		}
		result.Items = append(result.Items, d)
	}
	return result, nil
}
func (r *L2Repo) ListConditions(ctx context.Context, req *paging.PagingRequest) (*pb.ListL2ConditionsResponse, error) {
	fields := []string{"id", "name", "builtin", "created_at", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, UnsignedFields: map[string]int{"id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	repo := crud.NewRepository[ent.L2ConditionQuery, ent.L2ConditionSelect, ent.L2ConditionCreate, ent.L2ConditionCreateBulk, ent.L2ConditionUpdate, ent.L2ConditionUpdateOne, ent.L2ConditionDelete, predicate.L2Condition, pb.L2Condition, ent.L2Condition](mapper.NewCopierMapper[pb.L2Condition, ent.L2Condition]())
	q := r.Nodes.client.L2Condition.Query()
	ret, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	result := &pb.ListL2ConditionsResponse{Total: ret.Total, Items: []*pb.L2Condition{}}
	for _, item := range ret.Items {
		d, e := r.GetCondition(ctx, item.Id)
		if e != nil {
			return nil, e
		}
		result.Items = append(result.Items, d)
	}
	return result, nil
}

func configWritable(d *pb.L2Config) bool {
	return d != nil && d.Id == 0 && d.Revision == 0 && d.MemberCount == 0 && d.LineGroupCount == 0 && d.CreatedAt == nil && d.UpdatedAt == nil
}
func conditionWritable(d *pb.L2Condition) bool {
	return d != nil && d.Id == 0 && d.Revision == 0 && !d.Builtin && d.MemberCount == 0 && d.CreatedAt == nil && d.UpdatedAt == nil
}
func (r *L2Repo) CreateConfig(ctx context.Context, req *pb.CreateL2ConfigRequest) (result *pb.L2Config, err error) {
	if req == nil || !configWritable(req.Data) {
		return nil, biz.L2Error("INVALID_REQUEST")
	}
	d := req.Data
	if e := biz.ValidateL2Config(d); e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := requireNodeArea(ctx, tx.Client(), d.GetAreaId(), true); e != nil {
			return e
		}
		row, e := tx.L2Config.Create().SetName(d.GetName()).SetAreaID(d.GetAreaId()).SetMode(l2config.Mode(strings.TrimPrefix(d.GetMode().String(), "L2_MODE_"))).SetLoadMethod(l2config.LoadMethod(strings.TrimPrefix(d.GetLoadMethod().String(), "L2_LOAD_METHOD_"))).Save(ctx)
		if e != nil {
			return e
		}
		if e = r.recordChange(ctx, tx, row.ID, "L2_CONFIG_CREATED"); e != nil {
			return e
		}
		result = l2ConfigDTO(row)
		return nil
	})
	return result, err
}
func (r *L2Repo) UpdateConfig(ctx context.Context, req *pb.UpdateL2ConfigRequest) (result *pb.L2Config, err error) {
	if req == nil || !configWritable(req.Data) || !biz.ValidNodeID(req.Id) || !biz.ValidNodeID(req.Revision) {
		return nil, biz.L2Error("INVALID_REQUEST")
	}
	fields, e := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "name", "area_id", "mode", "load_method")
	if e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := l2ConfigRow(ctx, tx.Client(), req.Id)
		if e != nil {
			return e
		}
		if row.Revision != req.Revision {
			return biz.L2Error("CONFLICT_REVISION")
		}
		d := l2ConfigDTO(row)
		mergeNodeFields(d, req.Data, fields)
		if e = biz.ValidateL2Config(d); e != nil {
			return e
		}
		if e = requireNodeArea(ctx, tx.Client(), d.GetAreaId(), true); e != nil {
			return e
		}
		row, e = tx.L2Config.UpdateOne(row).SetName(d.GetName()).SetAreaID(d.GetAreaId()).SetMode(l2config.Mode(strings.TrimPrefix(d.GetMode().String(), "L2_MODE_"))).SetLoadMethod(l2config.LoadMethod(strings.TrimPrefix(d.GetLoadMethod().String(), "L2_LOAD_METHOD_"))).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		if e = r.recordChange(ctx, tx, row.ID, "L2_CONFIG_UPDATED"); e != nil {
			return e
		}
		result, e = r.config(ctx, tx.Client(), row.ID)
		return e
	})
	return result, err
}
func (r *L2Repo) DeleteConfig(ctx context.Context, id, revision uint64) error {
	if !biz.ValidNodeID(id) || !biz.ValidNodeID(revision) {
		return biz.L2Error("INVALID_REQUEST")
	}
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := l2ConfigRow(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if row.Revision != revision {
			return biz.L2Error("CONFLICT_REVISION")
		}
		used, e := tx.LineGroup.Query().Where(linegroup.L2ConfigIDEQ(id)).Exist(ctx)
		if e != nil {
			return e
		}
		if used {
			return biz.L2Error("IN_USE")
		}
		if r.References != nil {
			used, e = r.References.ConfigUsed(ctx, tx.Client(), id)
			if e != nil {
				return e
			}
			if used {
				return biz.L2Error("IN_USE")
			}
		} else if e = checkL2FutureReferences(ctx, tx.Client(), r.Nodes.driver); e != nil {
			return e
		}
		if _, e = tx.L2Member.Delete().Where(l2member.L2ConfigIDEQ(id)).Exec(ctx); e != nil {
			return e
		}
		if e = tx.L2Config.DeleteOne(row).Exec(ctx); e != nil {
			return e
		}
		return r.recordChange(ctx, tx, id, "L2_CONFIG_DELETED")
	})
}
func (r *L2Repo) CreateCondition(ctx context.Context, req *pb.CreateL2ConditionRequest) (result *pb.L2Condition, err error) {
	if req == nil || !conditionWritable(req.Data) {
		return nil, biz.L2Error("INVALID_REQUEST")
	}
	d := req.Data
	if e := biz.ValidateL2Condition(d); e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := validateL2ConditionAreas(ctx, tx.Client(), d.GetExpressionJson()); e != nil {
			return e
		}
		row, e := tx.L2Condition.Create().SetName(d.GetName()).SetExpressionJSON(d.GetExpressionJson()).Save(ctx)
		if e == nil {
			result = l2ConditionDTO(row)
		}
		return e
	})
	return result, err
}
func (r *L2Repo) UpdateCondition(ctx context.Context, req *pb.UpdateL2ConditionRequest) (result *pb.L2Condition, err error) {
	if req == nil || !conditionWritable(req.Data) || !biz.ValidNodeID(req.Id) || !biz.ValidNodeID(req.Revision) {
		return nil, biz.L2Error("INVALID_REQUEST")
	}
	fields, e := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "name", "expression_json")
	if e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := l2ConditionRow(ctx, tx.Client(), req.Id)
		if e != nil {
			return e
		}
		if row.Builtin {
			return biz.L2Error("BUILTIN_READ_ONLY")
		}
		if row.Revision != req.Revision {
			return biz.L2Error("CONFLICT_REVISION")
		}
		d := l2ConditionDTO(row)
		mergeNodeFields(d, req.Data, fields)
		if e = biz.ValidateL2Condition(d); e != nil {
			return e
		}
		if e = validateL2ConditionAreas(ctx, tx.Client(), d.GetExpressionJson()); e != nil {
			return e
		}
		row, e = tx.L2Condition.UpdateOne(row).SetName(d.GetName()).SetExpressionJSON(d.GetExpressionJson()).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		if e = r.recordChange(ctx, tx, row.ID, "L2_CONDITION_UPDATED"); e != nil {
			return e
		}
		result, e = r.condition(ctx, tx.Client(), row.ID)
		return e
	})
	return result, err
}
func (r *L2Repo) DeleteCondition(ctx context.Context, id, revision uint64) error {
	if !biz.ValidNodeID(id) || !biz.ValidNodeID(revision) {
		return biz.L2Error("INVALID_REQUEST")
	}
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := l2ConditionRow(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if row.Builtin {
			return biz.L2Error("BUILTIN_READ_ONLY")
		}
		if row.Revision != revision {
			return biz.L2Error("CONFLICT_REVISION")
		}
		used, e := tx.L2Member.Query().Where(l2member.ConditionIDEQ(id)).Exist(ctx)
		if e != nil {
			return e
		}
		if used {
			return biz.L2Error("IN_USE")
		}
		return tx.L2Condition.DeleteOne(row).Exec(ctx)
	})
}

func validateL2ConditionAreas(ctx context.Context, c *ent.Client, raw string) error {
	expr, e := l2policy.ParseExpression([]byte(raw))
	if e != nil {
		return biz.L2Error("INVALID_EXPRESSION")
	}
	for _, value := range expr.AreaIDs() {
		id, e := strconv.ParseUint(value, 10, 64)
		if e != nil {
			return biz.L2Error("INVALID_AREA")
		}
		if e = requireNodeArea(ctx, c, id, false); e != nil {
			return e
		}
	}
	return nil
}

func (r *L2Repo) configuration(ctx context.Context, c *ent.Client, id uint64) (*pb.L2Configuration, error) {
	d, e := r.config(ctx, c, id)
	if e != nil {
		return nil, e
	}
	result := &pb.L2Configuration{Config: d, Members: []*pb.L2Member{}, Candidates: []*pb.L2Candidate{}, Conditions: []*pb.L2Condition{}}
	rows, e := c.L2Member.Query().Where(l2member.L2ConfigIDEQ(id)).Order(l2member.ByID()).All(ctx)
	if e != nil {
		return nil, e
	}
	for _, m := range rows {
		n, e := nodeRow(ctx, c, m.NodeID)
		if e != nil {
			return nil, e
		}
		if n.Type == nil || *n.Type != node.TypeL2 {
			return nil, biz.L2Error("INVALID_MEMBER")
		}
		available, e := lineNodeAvailable(ctx, c, n, 0)
		if e != nil {
			return nil, e
		}
		result.Members = append(result.Members, &pb.L2Member{Id: m.ID, Configuration: &pb.L2MemberInput{NodeId: m.NodeID, ConditionId: m.ConditionID, Weight: &m.Weight}, MainIp: n.MainIP, NodeName: n.Name, Available: available, Revision: m.Revision})
	}
	nodes, e := c.Node.Query().Where(node.TypeEQ(node.TypeL2), node.DeletedAtIsNil()).Order(node.BySort(), node.ByID()).All(ctx)
	if e != nil {
		return nil, e
	}
	for _, n := range nodes {
		available, e := lineNodeAvailable(ctx, c, n, 0)
		if e != nil {
			return nil, e
		}
		result.Candidates = append(result.Candidates, &pb.L2Candidate{NodeId: n.ID, MainIp: n.MainIP, NodeName: n.Name, AreaId: n.AreaID, Available: available})
	}
	conditions, e := c.L2Condition.Query().Order(l2condition.ByID()).All(ctx)
	if e != nil {
		return nil, e
	}
	for _, condition := range conditions {
		result.Conditions = append(result.Conditions, l2ConditionDTO(condition))
	}
	return result, nil
}
func (r *L2Repo) Configuration(ctx context.Context, id uint64) (*pb.L2Configuration, error) {
	return r.configuration(ctx, r.Nodes.client, id)
}
func (r *L2Repo) SaveMembers(ctx context.Context, req *pb.SaveL2MembersRequest) (result *pb.L2Configuration, err error) {
	if req == nil || !biz.ValidNodeID(req.Id) || !biz.ValidNodeID(req.Revision) {
		return nil, biz.L2Error("INVALID_REQUEST")
	}
	inputs, e := biz.NormalizeL2Members(req.Members)
	if e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := l2ConfigRow(ctx, tx.Client(), req.Id)
		if e != nil {
			return e
		}
		if row.Revision != req.Revision {
			return biz.L2Error("CONFLICT_REVISION")
		}
		for _, in := range inputs {
			n, e := editableNode(ctx, tx.Client(), in.NodeId)
			if e != nil {
				return e
			}
			if n.Type == nil || *n.Type != node.TypeL2 {
				return biz.L2Error("INVALID_MEMBER")
			}
			if in.ConditionId != 0 {
				condition, e := l2ConditionRow(ctx, tx.Client(), in.ConditionId)
				if e != nil {
					return e
				}
				if e = validateL2ConditionAreas(ctx, tx.Client(), condition.ExpressionJSON); e != nil {
					return e
				}
			}
		}
		existing, e := tx.L2Member.Query().Where(l2member.L2ConfigIDEQ(row.ID)).All(ctx)
		if e != nil {
			return e
		}
		byKey := map[[2]uint64]*ent.L2Member{}
		for _, m := range existing {
			byKey[[2]uint64{m.NodeID, m.ConditionID}] = m
		}
		keep := []uint64{}
		for _, in := range inputs {
			key := [2]uint64{in.NodeId, in.ConditionId}
			if old := byKey[key]; old != nil {
				if old.Weight != in.GetWeight() {
					if e = tx.L2Member.UpdateOne(old).SetWeight(in.GetWeight()).AddRevision(1).Exec(ctx); e != nil {
						return e
					}
				}
				keep = append(keep, old.ID)
			} else {
				m, e := tx.L2Member.Create().SetL2ConfigID(row.ID).SetNodeID(in.NodeId).SetConditionID(in.ConditionId).SetWeight(in.GetWeight()).Save(ctx)
				if e != nil {
					return e
				}
				keep = append(keep, m.ID)
			}
		}
		remove := tx.L2Member.Delete().Where(l2member.L2ConfigIDEQ(row.ID))
		if len(keep) > 0 {
			remove.Where(l2member.IDNotIn(keep...))
		}
		if _, e = remove.Exec(ctx); e != nil {
			return e
		}
		if e = tx.L2Config.UpdateOne(row).AddRevision(1).Exec(ctx); e != nil {
			return e
		}
		if e = r.recordChange(ctx, tx, row.ID, "L2_MEMBERS_UPDATED"); e != nil {
			return e
		}
		result, e = r.configuration(ctx, tx.Client(), row.ID)
		return e
	})
	return result, err
}

func (r *L2Repo) recordChange(ctx context.Context, tx *ent.Tx, id uint64, reason string) error {
	ids, e := tx.Node.Query().Where(node.DeletedAtIsNil(), node.TypeNotNil(), node.StatusEQ(node.StatusENABLED)).IDs(ctx)
	if e != nil {
		return e
	}
	return RecordConfigChangeTx(ctx, tx, "l2", id, reason, ids, r.Nodes.Now())
}
