package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorpoint"
	"cdn-go/app/admin/service/internal/data/ent/monitorpolicy"
	"cdn-go/app/admin/service/internal/data/ent/monitorswitchlog"
	"cdn-go/app/admin/service/internal/data/ent/monitortarget"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	"context"
	"encoding/json"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (r *MonitorRepo) ListPoints(ctx context.Context, req *paging.PagingRequest) (*pb.ListMonitorPointsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "name", "region_label", "enabled", "created_at", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, UnsignedFields: map[string]int{"id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	repo := crud.NewRepository[ent.MonitorPointQuery, ent.MonitorPointSelect, ent.MonitorPointCreate, ent.MonitorPointCreateBulk, ent.MonitorPointUpdate, ent.MonitorPointUpdateOne, ent.MonitorPointDelete, predicate.MonitorPoint, pb.MonitorPoint, ent.MonitorPoint](mapper.NewCopierMapper[pb.MonitorPoint, ent.MonitorPoint]())
	q := r.Nodes.client.MonitorPoint.Query().Where(monitorpoint.DeletedAtIsNil())
	ret, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	out := &pb.ListMonitorPointsResponse{Total: ret.Total, Items: []*pb.MonitorPoint{}}
	for _, v := range ret.Items {
		d, e := r.GetPoint(ctx, v.Id)
		if e != nil {
			return nil, e
		}
		out.Items = append(out.Items, d)
	}
	return out, nil
}

func (r *MonitorRepo) ListGroups(ctx context.Context, req *paging.PagingRequest) (*pb.ListMonitorGroupsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "name", "minimum_valid_points", "failure_ratio", "created_at", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, UnsignedFields: map[string]int{"id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	repo := crud.NewRepository[ent.MonitorGroupQuery, ent.MonitorGroupSelect, ent.MonitorGroupCreate, ent.MonitorGroupCreateBulk, ent.MonitorGroupUpdate, ent.MonitorGroupUpdateOne, ent.MonitorGroupDelete, predicate.MonitorGroup, pb.MonitorGroup, ent.MonitorGroup](mapper.NewCopierMapper[pb.MonitorGroup, ent.MonitorGroup]())
	q := r.Nodes.client.MonitorGroup.Query()
	ret, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	out := &pb.ListMonitorGroupsResponse{Total: ret.Total, Items: []*pb.MonitorGroup{}}
	for _, v := range ret.Items {
		d, e := r.GetGroup(ctx, v.Id)
		if e != nil {
			return nil, e
		}
		out.Items = append(out.Items, d)
	}
	return out, nil
}

func (r *MonitorRepo) ListPolicies(ctx context.Context, req *paging.PagingRequest) (*pb.ListMonitorPoliciesResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "name", "scope", "area_id", "node_id", "node_ip_id", "enabled", "protocol", "created_at", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, UnsignedFields: map[string]int{"id": 64, "area_id": 64, "node_id": 64, "node_ip_id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	repo := crud.NewRepository[ent.MonitorPolicyQuery, ent.MonitorPolicySelect, ent.MonitorPolicyCreate, ent.MonitorPolicyCreateBulk, ent.MonitorPolicyUpdate, ent.MonitorPolicyUpdateOne, ent.MonitorPolicyDelete, predicate.MonitorPolicy, pb.MonitorPolicy, ent.MonitorPolicy](mapper.NewCopierMapper[pb.MonitorPolicy, ent.MonitorPolicy]())
	q := r.Nodes.client.MonitorPolicy.Query().Where(monitorpolicy.DeletedAtIsNil())
	ret, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	out := &pb.ListMonitorPoliciesResponse{Total: ret.Total, Items: []*pb.MonitorPolicy{}}
	for _, v := range ret.Items {
		d, e := r.GetPolicy(ctx, v.Id)
		if e != nil {
			return nil, e
		}
		out.Items = append(out.Items, d)
	}
	return out, nil
}

func (r *MonitorRepo) ListTargets(ctx context.Context, req *paging.PagingRequest) (*pb.ListMonitorTargetsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "node_id", "node_ip_id", "ip", "policy_id", "state", "pending", "dns_status", "created_at", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, UnsignedFields: map[string]int{"id": 64, "node_id": 64, "node_ip_id": 64, "policy_id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	repo := crud.NewRepository[ent.MonitorTargetQuery, ent.MonitorTargetSelect, ent.MonitorTargetCreate, ent.MonitorTargetCreateBulk, ent.MonitorTargetUpdate, ent.MonitorTargetUpdateOne, ent.MonitorTargetDelete, predicate.MonitorTarget, pb.MonitorTarget, ent.MonitorTarget](mapper.NewCopierMapper[pb.MonitorTarget, ent.MonitorTarget]())
	q := r.Nodes.client.MonitorTarget.Query().Where(monitortarget.DeletedAtIsNil())
	ret, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	out := &pb.ListMonitorTargetsResponse{Total: ret.Total, Items: []*pb.MonitorTarget{}}
	for _, v := range ret.Items {
		d, e := r.GetTarget(ctx, v.Id)
		if e != nil {
			return nil, e
		}
		out.Items = append(out.Items, d)
	}
	return out, nil
}

func (r *MonitorRepo) ListSwitchLogs(ctx context.Context, req *paging.PagingRequest) (*pb.ListMonitorSwitchLogsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "target_id", "node_id", "node_ip_id", "ip", "event", "dns_status", "created_at", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, UnsignedFields: map[string]int{"id": 64, "target_id": 64, "node_id": 64, "node_ip_id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	repo := crud.NewRepository[ent.MonitorSwitchLogQuery, ent.MonitorSwitchLogSelect, ent.MonitorSwitchLogCreate, ent.MonitorSwitchLogCreateBulk, ent.MonitorSwitchLogUpdate, ent.MonitorSwitchLogUpdateOne, ent.MonitorSwitchLogDelete, predicate.MonitorSwitchLog, pb.MonitorSwitchLog, ent.MonitorSwitchLog](mapper.NewCopierMapper[pb.MonitorSwitchLog, ent.MonitorSwitchLog]())
	q := r.Nodes.client.MonitorSwitchLog.Query()
	ret, e := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	out := &pb.ListMonitorSwitchLogsResponse{Total: ret.Total, Items: []*pb.MonitorSwitchLog{}}
	for _, v := range ret.Items {
		d, e := r.GetSwitchLog(ctx, v.Id)
		if e != nil {
			return nil, e
		}
		out.Items = append(out.Items, d)
	}
	return out, nil
}

func (r *MonitorRepo) GetTarget(ctx context.Context, id uint64) (*pb.MonitorTarget, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	t, e := r.Nodes.client.MonitorTarget.Query().Where(monitortarget.IDEQ(id), monitortarget.DeletedAtIsNil()).Only(ctx)
	if e != nil {
		return nil, monitorError(e)
	}
	d := &pb.MonitorTarget{Id: t.ID, NodeId: t.NodeID, NodeIpId: t.NodeIPID, Ip: t.IP, PolicyId: t.PolicyID, State: t.State, ConsecutiveFailures: t.ConsecutiveFailures, ConsecutiveSuccesses: t.ConsecutiveSuccesses, PauseReasons: monitorReasons(t), DesiredPaused: t.AvailabilityPaused || t.BandwidthPaused, AppliedPaused: t.AppliedPaused, Pending: t.Pending, DnsStatus: t.DNSStatus, LastError: t.LastError, Revision: t.Revision, PolicyVersion: t.PolicyVersion, AssignmentVersion: t.AssignmentVersion, RoundId: t.LastRoundID, Groups: []*pb.MonitorGroupEvidence{}}
	if t.JudgedAt != nil {
		d.JudgedAt = timestamppb.New(*t.JudgedAt)
	}
	n, e := r.Nodes.client.Node.Get(ctx, t.NodeID)
	if e != nil {
		return nil, e
	}
	d.NodeName = n.Name
	if t.Pending {
		log, err := r.Nodes.client.MonitorSwitchLog.Query().Where(monitorswitchlog.TargetIDEQ(t.ID), monitorswitchlog.TargetRevisionEQ(t.Revision), monitorswitchlog.DesiredPausedEQ(d.DesiredPaused)).Order(ent.Desc(monitorswitchlog.FieldID)).First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return nil, err
		}
		if log != nil {
			d.DnsStatus, d.LastError, e = r.monitorLogStatus(ctx, log)
			if e != nil {
				return nil, e
			}
		}
	}
	if t.LastRoundID != 0 {
		round, e := r.Nodes.client.MonitorRound.Get(ctx, t.LastRoundID)
		if e != nil {
			return nil, e
		}
		d.Deadline = timestamppb.New(round.Deadline)
		if len(round.EvidenceJSON) > 0 {
			if e = json.Unmarshal(round.EvidenceJSON, &d.Groups); e != nil {
				return nil, e
			}
		}
	}
	return d, nil
}
func (r *MonitorRepo) GetSwitchLog(ctx context.Context, id uint64) (*pb.MonitorSwitchLog, error) {
	row, e := r.Nodes.client.MonitorSwitchLog.Get(appViewer.NewSystemViewerContext(ctx), id)
	if e != nil {
		return nil, monitorError(e)
	}
	status, reason, e := r.monitorLogStatus(appViewer.NewSystemViewerContext(ctx), row)
	if e != nil {
		return nil, e
	}
	return &pb.MonitorSwitchLog{Id: row.ID, TargetId: row.TargetID, NodeId: row.NodeID, NodeIpId: row.NodeIPID, Ip: row.IP, Event: row.Event, PauseReasons: row.PauseReasons, DesiredPaused: row.DesiredPaused, DnsStatus: status, ErrorCode: reason, LineGroupIds: row.LineGroupIds, DnsTaskIds: row.DNSTaskIds, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}, nil
}

// Read task receipts without mutating desired/applied routing facts or hiding failed provider work.
func (r *MonitorRepo) monitorLogStatus(ctx context.Context, row *ent.MonitorSwitchLog) (string, string, error) {
	status, reason := row.DNSStatus, row.ErrorCode
	ids := append([]uint64{}, row.DNSTaskIds...)
	if row.OutboxID != nil {
		ids = append(ids, *row.OutboxID)
	}
	for _, id := range ids {
		task, e := r.Nodes.client.Outbox.Get(ctx, id)
		if e != nil {
			return "", "", e
		}
		if task.Status == outbox.StatusFAILED {
			return "FAILED", task.LastError, nil
		}
		if task.Status == outbox.StatusCANCELLED {
			status, reason = "CANCELLED", task.LastError
		}
		if (task.Status == outbox.StatusRETRY || task.Status == outbox.StatusRUNNING) && status != "CANCELLED" && status != "VERIFIED" {
			status, reason = string(task.Status), task.LastError
		}
	}
	return status, reason, nil
}
