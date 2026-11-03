package data

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorgroup"
	"cdn-go/app/admin/service/internal/data/ent/monitorpoint"
	"cdn-go/app/admin/service/internal/data/ent/monitorpointgroup"
	"cdn-go/app/admin/service/internal/data/ent/monitorpolicy"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/esx"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type MonitorRepo struct {
	Nodes               *NodeRepo
	System              *SystemRepo
	Lines               *LineGroupRepo
	Artifacts           *MonitorArtifactCatalog
	Writer              *esx.Client
	InstallationPreview func() (string, string, string, []string)
	DeliverNotice       func(context.Context, MonitorNoticePayload) error
}

func NewMonitorRepo(nodes *NodeRepo, system *SystemRepo, lines *LineGroupRepo) *MonitorRepo {
	return &MonitorRepo{Nodes: nodes, System: system, Lines: lines}
}
func (r *MonitorRepo) Now() time.Time { return r.Nodes.Now().UTC() }

// Observations acquire the same license-row/inventory fence, but never authorize inventory or DNS writes.
type monitorObservationKey struct{}

func (r *MonitorRepo) observe(ctx context.Context, fn func(context.Context, *ent.Tx) error) error {
	ctx = context.WithValue(appViewer.NewSystemViewerContext(ctx), monitorObservationKey{}, true)
	return r.System.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if r.Nodes.driver == "postgres" {
			if _, e := tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(493921436752901)); e != nil {
				return e
			}
		}
		return fn(ctx, tx)
	})
}
func monitorJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Errorf("marshal typed monitor persistence: %w", err))
	}
	return raw
}
func monitorError(e error) error {
	if ent.IsNotFound(e) {
		return biz.MonitorFailure("NOT_FOUND")
	}
	return e
}
func (r *MonitorRepo) setting(ctx context.Context, c *ent.Client) (*ent.MonitorSetting, error) {
	return c.MonitorSetting.Get(ctx, 1)
}
func (r *MonitorRepo) ensureSetting(ctx context.Context, c *ent.Client) (*ent.MonitorSetting, error) {
	s, e := r.setting(ctx, c)
	if ent.IsNotFound(e) {
		return c.MonitorSetting.Create().SetID(1).Save(ctx)
	}
	return s, e
}
func (r *MonitorRepo) bumpConfiguration(ctx context.Context, tx *ent.Tx) error {
	s, e := r.ensureSetting(ctx, tx.Client())
	if e != nil {
		return e
	}
	_, e = tx.MonitorSetting.UpdateOne(s).AddConfigurationVersion(1).AddRevision(1).Save(ctx)
	if e != nil {
		return e
	}
	return r.syncTargetsTx(ctx, tx)
}
func monitorInput(d proto.Message, fields []string) error {
	if d == nil || !d.ProtoReflect().IsValid() {
		return biz.MonitorFailure("INVALID_REQUEST")
	}
	var e error
	d.ProtoReflect().Range(func(f protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		if !slices.Contains(fields, string(f.Name())) {
			e = biz.MonitorFailure("READ_ONLY_FIELD")
			return false
		}
		return true
	})
	return e
}

var monitorPointFields = []string{"name", "region_label", "enabled", "group_ids", "heartbeat_interval_seconds", "poll_interval_seconds", "request_timeout_ms", "concurrency"}
var monitorGroupFields = []string{"name", "minimum_valid_points", "failure_ratio"}
var monitorPolicyFields = []string{"name", "scope", "area_id", "node_id", "node_ip_id", "enabled", "protocol", "port", "path", "host", "expected_status", "timeout_ms", "interval_seconds", "consecutive_threshold", "action", "group_ids"}

func (r *MonitorRepo) checkGroups(ctx context.Context, c *ent.Client, ids []uint64) error {
	if e := biz.ValidateMonitorIDs(ids); e != nil {
		return e
	}
	n, e := c.MonitorGroup.Query().Where(monitorgroup.IDIn(ids...)).Count(ctx)
	if e != nil {
		return e
	}
	if n != len(ids) {
		return biz.MonitorFailure("INVALID_GROUPS")
	}
	return nil
}
func (r *MonitorRepo) pointGroups(ctx context.Context, c *ent.Client, id uint64) ([]uint64, error) {
	rows, e := c.MonitorPointGroup.Query().Where(monitorpointgroup.PointIDEQ(id)).All(ctx)
	if e != nil {
		return nil, e
	}
	ids := make([]uint64, 0, len(rows))
	for _, g := range rows {
		ids = append(ids, g.GroupID)
	}
	slices.Sort(ids)
	return ids, nil
}
func (r *MonitorRepo) savePointGroups(ctx context.Context, c *ent.Client, id uint64, ids []uint64) error {
	if e := r.checkGroups(ctx, c, ids); e != nil {
		return e
	}
	if _, e := c.MonitorPointGroup.Delete().Where(monitorpointgroup.PointIDEQ(id)).Exec(ctx); e != nil {
		return e
	}
	for _, g := range ids {
		if e := c.MonitorPointGroup.Create().SetPointID(id).SetGroupID(g).Exec(ctx); e != nil {
			return e
		}
	}
	return nil
}
func (r *MonitorRepo) pointDTO(ctx context.Context, c *ent.Client, p *ent.MonitorPoint) (*pb.MonitorPoint, error) {
	ids, e := r.pointGroups(ctx, c, p.ID)
	if e != nil {
		return nil, e
	}
	d := &pb.MonitorPoint{Id: p.ID, Name: &p.Name, RegionLabel: &p.RegionLabel, Enabled: &p.Enabled, GroupIds: ids, HeartbeatIntervalSeconds: &p.HeartbeatIntervalSeconds, PollIntervalSeconds: &p.PollIntervalSeconds, RequestTimeoutMs: &p.RequestTimeoutMs, Concurrency: &p.Concurrency, Revision: p.Revision, Registered: p.CredentialHash != nil, Valid: biz.MonitorPointValid(p.Enabled, p.LastHeartbeatAt, r.Now()), MonitorVersion: p.MonitorVersion, Hostname: p.Hostname, Os: p.Os, Arch: p.Arch, Capabilities: p.Capabilities, CreatedAt: timestamppb.New(p.CreatedAt), UpdatedAt: timestamppb.New(p.UpdatedAt)}
	if p.LastHeartbeatAt != nil {
		d.LastHeartbeatAt = timestamppb.New(*p.LastHeartbeatAt)
	}
	return d, nil
}
func (r *MonitorRepo) GetPoint(ctx context.Context, id uint64) (*pb.MonitorPoint, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	p, e := r.Nodes.client.MonitorPoint.Query().Where(monitorpoint.IDEQ(id), monitorpoint.DeletedAtIsNil()).Only(ctx)
	if e != nil {
		return nil, monitorError(e)
	}
	return r.pointDTO(ctx, r.Nodes.client, p)
}
func (r *MonitorRepo) CreatePoint(ctx context.Context, req *pb.CreateMonitorPointRequest) (out *pb.MonitorPoint, err error) {
	if req == nil || req.Data == nil {
		return nil, biz.MonitorFailure("INVALID_REQUEST")
	}
	d := req.Data
	if e := monitorInput(d, monitorPointFields); e != nil {
		return nil, e
	}
	if e := biz.ValidateMonitorPoint(d); e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := r.checkGroups(ctx, tx.Client(), d.GroupIds); e != nil {
			return e
		}
		p, e := tx.MonitorPoint.Create().SetName(strings.TrimSpace(d.GetName())).SetRegionLabel(d.GetRegionLabel()).SetEnabled(d.GetEnabled()).SetHeartbeatIntervalSeconds(d.GetHeartbeatIntervalSeconds()).SetPollIntervalSeconds(d.GetPollIntervalSeconds()).SetRequestTimeoutMs(d.GetRequestTimeoutMs()).SetConcurrency(d.GetConcurrency()).Save(ctx)
		if e != nil {
			return e
		}
		if e = r.savePointGroups(ctx, tx.Client(), p.ID, d.GroupIds); e != nil {
			return e
		}
		if e = r.bumpConfiguration(ctx, tx); e != nil {
			return e
		}
		out, e = r.pointDTO(ctx, tx.Client(), p)
		return e
	})
	return out, err
}
func (r *MonitorRepo) UpdatePoint(ctx context.Context, req *pb.UpdateMonitorPointRequest) (out *pb.MonitorPoint, err error) {
	if req == nil || req.Data == nil || req.Revision == 0 {
		return nil, biz.MonitorFailure("INVALID_REQUEST")
	}
	if e := monitorInput(req.Data, monitorPointFields); e != nil {
		return nil, e
	}
	fields, e := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), monitorPointFields...)
	if e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		p, e := tx.MonitorPoint.Query().Where(monitorpoint.IDEQ(req.Id), monitorpoint.DeletedAtIsNil()).Only(ctx)
		if e != nil {
			return monitorError(e)
		}
		if p.Revision != req.Revision {
			return biz.MonitorFailure("REVISION_CONFLICT")
		}
		d, e := r.pointDTO(ctx, tx.Client(), p)
		if e != nil {
			return e
		}
		mergeNodeFields(d, req.Data, fields)
		if e = biz.ValidateMonitorPoint(d); e != nil {
			return e
		}
		if e = r.checkGroups(ctx, tx.Client(), d.GroupIds); e != nil {
			return e
		}
		p, e = tx.MonitorPoint.UpdateOne(p).SetName(strings.TrimSpace(d.GetName())).SetRegionLabel(d.GetRegionLabel()).SetEnabled(d.GetEnabled()).SetHeartbeatIntervalSeconds(d.GetHeartbeatIntervalSeconds()).SetPollIntervalSeconds(d.GetPollIntervalSeconds()).SetRequestTimeoutMs(d.GetRequestTimeoutMs()).SetConcurrency(d.GetConcurrency()).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		if fields["group_ids"] {
			if e = r.savePointGroups(ctx, tx.Client(), p.ID, d.GroupIds); e != nil {
				return e
			}
		}
		if e = r.bumpConfiguration(ctx, tx); e != nil {
			return e
		}
		out, e = r.pointDTO(ctx, tx.Client(), p)
		return e
	})
	return out, err
}
func (r *MonitorRepo) DeletePoint(ctx context.Context, id, revision uint64) error {
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		p, e := tx.MonitorPoint.Query().Where(monitorpoint.IDEQ(id), monitorpoint.DeletedAtIsNil()).Only(ctx)
		if e != nil {
			return monitorError(e)
		}
		if revision == 0 || p.Revision != revision {
			return biz.MonitorFailure("REVISION_CONFLICT")
		}
		if e = tx.MonitorPoint.UpdateOne(p).SetEnabled(false).SetDeletedAt(r.Now()).AddRevision(1).Exec(ctx); e != nil {
			return e
		}
		if _, e = tx.MonitorPointGroup.Delete().Where(monitorpointgroup.PointIDEQ(id)).Exec(ctx); e != nil {
			return e
		}
		return r.bumpConfiguration(ctx, tx)
	})
}
func (r *MonitorRepo) groupDTO(ctx context.Context, c *ent.Client, g *ent.MonitorGroup) (*pb.MonitorGroup, error) {
	links, e := c.MonitorPointGroup.Query().Where(monitorpointgroup.GroupIDEQ(g.ID)).All(ctx)
	if e != nil {
		return nil, e
	}
	d := &pb.MonitorGroup{Id: g.ID, Name: &g.Name, MinimumValidPoints: &g.MinimumValidPoints, FailureRatio: &g.FailureRatio, Revision: g.Revision, PointCount: uint32(len(links)), CreatedAt: timestamppb.New(g.CreatedAt), UpdatedAt: timestamppb.New(g.UpdatedAt)}
	for _, l := range links {
		p, e := c.MonitorPoint.Get(ctx, l.PointID)
		if e != nil {
			return nil, e
		}
		if p.DeletedAt == nil && biz.MonitorPointValid(p.Enabled, p.LastHeartbeatAt, r.Now()) {
			d.ValidPoints++
		}
	}
	return d, nil
}
func (r *MonitorRepo) GetGroup(ctx context.Context, id uint64) (*pb.MonitorGroup, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	g, e := r.Nodes.client.MonitorGroup.Get(ctx, id)
	if e != nil {
		return nil, monitorError(e)
	}
	return r.groupDTO(ctx, r.Nodes.client, g)
}
func (r *MonitorRepo) CreateGroup(ctx context.Context, req *pb.CreateMonitorGroupRequest) (out *pb.MonitorGroup, err error) {
	if req == nil || req.Data == nil {
		return nil, biz.MonitorFailure("INVALID_REQUEST")
	}
	d := req.Data
	if e := monitorInput(d, monitorGroupFields); e != nil {
		return nil, e
	}
	if e := biz.ValidateMonitorGroup(d); e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		g, e := tx.MonitorGroup.Create().SetName(strings.TrimSpace(d.GetName())).SetMinimumValidPoints(d.GetMinimumValidPoints()).SetFailureRatio(d.GetFailureRatio()).Save(ctx)
		if e != nil {
			return e
		}
		if e = r.bumpConfiguration(ctx, tx); e != nil {
			return e
		}
		out, e = r.groupDTO(ctx, tx.Client(), g)
		return e
	})
	return out, err
}
func (r *MonitorRepo) UpdateGroup(ctx context.Context, req *pb.UpdateMonitorGroupRequest) (out *pb.MonitorGroup, err error) {
	if req == nil || req.Data == nil || req.Revision == 0 {
		return nil, biz.MonitorFailure("INVALID_REQUEST")
	}
	if e := monitorInput(req.Data, monitorGroupFields); e != nil {
		return nil, e
	}
	fields, e := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), monitorGroupFields...)
	if e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		g, e := tx.MonitorGroup.Get(ctx, req.Id)
		if e != nil {
			return monitorError(e)
		}
		if g.Revision != req.Revision {
			return biz.MonitorFailure("REVISION_CONFLICT")
		}
		d, e := r.groupDTO(ctx, tx.Client(), g)
		if e != nil {
			return e
		}
		mergeNodeFields(d, req.Data, fields)
		if e = biz.ValidateMonitorGroup(d); e != nil {
			return e
		}
		g, e = tx.MonitorGroup.UpdateOne(g).SetName(strings.TrimSpace(d.GetName())).SetMinimumValidPoints(d.GetMinimumValidPoints()).SetFailureRatio(d.GetFailureRatio()).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		if e = r.bumpConfiguration(ctx, tx); e != nil {
			return e
		}
		out, e = r.groupDTO(ctx, tx.Client(), g)
		return e
	})
	return out, err
}
func (r *MonitorRepo) DeleteGroup(ctx context.Context, id, revision uint64) error {
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		g, e := tx.MonitorGroup.Get(ctx, id)
		if e != nil {
			return monitorError(e)
		}
		if revision == 0 || g.Revision != revision {
			return biz.MonitorFailure("REVISION_CONFLICT")
		}
		used, e := tx.MonitorPointGroup.Query().Where(monitorpointgroup.GroupIDEQ(id)).Exist(ctx)
		if e != nil {
			return e
		}
		if used {
			return biz.MonitorFailure("GROUP_IN_USE")
		}
		policies, e := tx.MonitorPolicy.Query().Where(monitorpolicy.DeletedAtIsNil()).All(ctx)
		if e != nil {
			return e
		}
		for _, p := range policies {
			if slices.Contains(p.GroupIds, id) {
				return biz.MonitorFailure("GROUP_IN_USE")
			}
		}
		if e = tx.MonitorGroup.DeleteOne(g).Exec(ctx); e != nil {
			return e
		}
		return r.bumpConfiguration(ctx, tx)
	})
}
func monitorPolicyDTO(p *ent.MonitorPolicy) *pb.MonitorPolicy {
	return &pb.MonitorPolicy{Id: p.ID, Name: &p.Name, Scope: &p.Scope, AreaId: &p.AreaID, NodeId: &p.NodeID, NodeIpId: &p.NodeIPID, Enabled: &p.Enabled, Protocol: &p.Protocol, Port: &p.Port, Path: &p.Path, Host: &p.Host, ExpectedStatus: &p.ExpectedStatus, TimeoutMs: &p.TimeoutMs, IntervalSeconds: &p.IntervalSeconds, ConsecutiveThreshold: &p.ConsecutiveThreshold, Action: &p.Action, GroupIds: p.GroupIds, Revision: p.Revision, CreatedAt: timestamppb.New(p.CreatedAt), UpdatedAt: timestamppb.New(p.UpdatedAt)}
}
func (r *MonitorRepo) GetPolicy(ctx context.Context, id uint64) (*pb.MonitorPolicy, error) {
	p, e := r.Nodes.client.MonitorPolicy.Query().Where(monitorpolicy.IDEQ(id), monitorpolicy.DeletedAtIsNil()).Only(appViewer.NewSystemViewerContext(ctx))
	if e != nil {
		return nil, monitorError(e)
	}
	return monitorPolicyDTO(p), nil
}
func (r *MonitorRepo) checkPolicy(ctx context.Context, c *ent.Client, d *pb.MonitorPolicy, exclude uint64) error {
	if e := biz.ValidateMonitorPolicy(d); e != nil {
		return e
	}
	if e := r.checkGroups(ctx, c, d.GroupIds); e != nil {
		return e
	}
	if d.GetAreaId() != 0 {
		if e := requireNodeArea(ctx, c, d.GetAreaId(), false); e != nil {
			return e
		}
	}
	if d.GetNodeId() != 0 {
		if _, _, e := resolveLineIP(ctx, c, d.GetNodeId(), d.GetNodeIpId(), 0); e != nil {
			return e
		}
	}
	used, e := c.MonitorPolicy.Query().Where(monitorpolicy.IDNEQ(exclude), monitorpolicy.DeletedAtIsNil(), monitorpolicy.ScopeEQ(d.GetScope()), monitorpolicy.AreaIDEQ(d.GetAreaId()), monitorpolicy.NodeIDEQ(d.GetNodeId()), monitorpolicy.NodeIPIDEQ(d.GetNodeIpId())).Exist(ctx)
	if e != nil {
		return e
	}
	if used {
		return biz.MonitorFailure("DUPLICATE_SCOPE")
	}
	return nil
}
func (r *MonitorRepo) CreatePolicy(ctx context.Context, req *pb.CreateMonitorPolicyRequest) (out *pb.MonitorPolicy, err error) {
	if req == nil || req.Data == nil {
		return nil, biz.MonitorFailure("INVALID_REQUEST")
	}
	d := req.Data
	if e := monitorInput(d, monitorPolicyFields); e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := r.checkPolicy(ctx, tx.Client(), d, 0); e != nil {
			return e
		}
		p, e := tx.MonitorPolicy.Create().SetName(d.GetName()).SetScope(d.GetScope()).SetAreaID(d.GetAreaId()).SetNodeID(d.GetNodeId()).SetNodeIPID(d.GetNodeIpId()).SetEnabled(d.GetEnabled()).SetProtocol(d.GetProtocol()).SetPort(d.GetPort()).SetPath(d.GetPath()).SetHost(d.GetHost()).SetExpectedStatus(d.GetExpectedStatus()).SetTimeoutMs(d.GetTimeoutMs()).SetIntervalSeconds(d.GetIntervalSeconds()).SetConsecutiveThreshold(d.GetConsecutiveThreshold()).SetAction(d.GetAction()).SetGroupIds(d.GroupIds).Save(ctx)
		if e != nil {
			return e
		}
		if e = r.bumpConfiguration(ctx, tx); e != nil {
			return e
		}
		out = monitorPolicyDTO(p)
		return nil
	})
	return out, err
}
func (r *MonitorRepo) UpdatePolicy(ctx context.Context, req *pb.UpdateMonitorPolicyRequest) (out *pb.MonitorPolicy, err error) {
	if req == nil || req.Data == nil || req.Revision == 0 {
		return nil, biz.MonitorFailure("INVALID_REQUEST")
	}
	if e := monitorInput(req.Data, monitorPolicyFields); e != nil {
		return nil, e
	}
	fields, e := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), monitorPolicyFields...)
	if e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		p, e := tx.MonitorPolicy.Query().Where(monitorpolicy.IDEQ(req.Id), monitorpolicy.DeletedAtIsNil()).Only(ctx)
		if e != nil {
			return monitorError(e)
		}
		if p.Revision != req.Revision {
			return biz.MonitorFailure("REVISION_CONFLICT")
		}
		d := monitorPolicyDTO(p)
		mergeNodeFields(d, req.Data, fields)
		if e = r.checkPolicy(ctx, tx.Client(), d, p.ID); e != nil {
			return e
		}
		p, e = tx.MonitorPolicy.UpdateOne(p).SetName(d.GetName()).SetScope(d.GetScope()).SetAreaID(d.GetAreaId()).SetNodeID(d.GetNodeId()).SetNodeIPID(d.GetNodeIpId()).SetEnabled(d.GetEnabled()).SetProtocol(d.GetProtocol()).SetPort(d.GetPort()).SetPath(d.GetPath()).SetHost(d.GetHost()).SetExpectedStatus(d.GetExpectedStatus()).SetTimeoutMs(d.GetTimeoutMs()).SetIntervalSeconds(d.GetIntervalSeconds()).SetConsecutiveThreshold(d.GetConsecutiveThreshold()).SetAction(d.GetAction()).SetGroupIds(d.GroupIds).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		if e = r.bumpConfiguration(ctx, tx); e != nil {
			return e
		}
		out = monitorPolicyDTO(p)
		return nil
	})
	return out, err
}
func (r *MonitorRepo) DeletePolicy(ctx context.Context, id, revision uint64) error {
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		p, e := tx.MonitorPolicy.Query().Where(monitorpolicy.IDEQ(id), monitorpolicy.DeletedAtIsNil()).Only(ctx)
		if e != nil {
			return monitorError(e)
		}
		if revision == 0 || p.Revision != revision {
			return biz.MonitorFailure("REVISION_CONFLICT")
		}
		if e = tx.MonitorPolicy.UpdateOne(p).SetEnabled(false).SetDeletedAt(r.Now()).AddRevision(1).Exec(ctx); e != nil {
			return e
		}
		return r.bumpConfiguration(ctx, tx)
	})
}
