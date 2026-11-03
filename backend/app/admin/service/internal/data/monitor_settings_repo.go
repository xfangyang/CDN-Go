package data

import (
	agent "cdn-go/api/gen/go/cdn/agent/service/v1"
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorbandwidthstate"
	"cdn-go/app/admin/service/internal/data/ent/monitorresult"
	"cdn-go/app/admin/service/internal/data/ent/monitorround"
	"cdn-go/app/admin/service/internal/data/ent/monitortarget"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"encoding/json"
	"google.golang.org/protobuf/types/known/timestamppb"
	"slices"
)

func monitorSettingsDTO(s *ent.MonitorSetting) (*pb.MonitorSettings, error) {
	d := &pb.MonitorSettings{Revision: s.Revision, Notifications: []*pb.MonitorNotificationRule{}}
	if s.DNSAutoSwitchEnabled != nil {
		// 可编辑 DTO 不共享实体指针 / Editable DTOs must preserve the pre-merge entity value.
		enabled := *s.DNSAutoSwitchEnabled
		d.DnsAutoSwitchEnabled = &enabled
	}
	if s.EnabledAt != nil {
		d.EnabledAt = timestamppb.New(*s.EnabledAt)
	}
	if len(s.NotificationsJSON) > 0 {
		if err := json.Unmarshal(s.NotificationsJSON, &d.Notifications); err != nil {
			return nil, err
		}
	}
	return d, nil
}
func (r *MonitorRepo) GetSettings(ctx context.Context) (*pb.MonitorSettings, error) {
	s, e := r.setting(appViewer.NewSystemViewerContext(ctx), r.Nodes.client)
	if ent.IsNotFound(e) {
		return &pb.MonitorSettings{Notifications: []*pb.MonitorNotificationRule{}}, nil
	}
	if e != nil {
		return nil, e
	}
	return monitorSettingsDTO(s)
}
func (r *MonitorRepo) UpdateSettings(ctx context.Context, req *pb.UpdateMonitorSettingsRequest) (out *pb.MonitorSettings, err error) {
	if req == nil || req.Data == nil {
		return nil, biz.MonitorFailure("INVALID_REQUEST")
	}
	if e := monitorInput(req.Data, []string{"dns_auto_switch_enabled", "notifications"}); e != nil {
		return nil, e
	}
	fields, e := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "dns_auto_switch_enabled", "notifications")
	if e != nil {
		return nil, e
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		s, e := r.setting(ctx, tx.Client())
		created := ent.IsNotFound(e)
		if created {
			s, e = r.ensureSetting(ctx, tx.Client())
		}
		if e != nil {
			return e
		}
		if (!created || req.Revision != 0) && s.Revision != req.Revision {
			return biz.MonitorFailure("REVISION_CONFLICT")
		}
		wasEnabled := s.DNSAutoSwitchEnabled != nil && *s.DNSAutoSwitchEnabled
		d, e := monitorSettingsDTO(s)
		if e != nil {
			return e
		}
		mergeNodeFields(d, req.Data, fields)
		if e = r.validateNotifications(ctx, tx.Client(), d.Notifications); e != nil {
			return e
		}
		u := tx.MonitorSetting.UpdateOne(s).AddRevision(1)
		if fields["notifications"] {
			u.SetNotificationsJSON(monitorJSON(d.Notifications))
		}
		if fields["dns_auto_switch_enabled"] {
			if d.DnsAutoSwitchEnabled == nil {
				u.ClearDNSAutoSwitchEnabled().ClearEnabledAt()
			} else {
				u.SetDNSAutoSwitchEnabled(*d.DnsAutoSwitchEnabled)
				if *d.DnsAutoSwitchEnabled && !wasEnabled {
					u.SetEnabledAt(r.Now())
				}
			}
		}
		s, e = u.Save(ctx)
		if e != nil {
			return e
		}
		out, e = monitorSettingsDTO(s)
		return e
	})
	return out, err
}
func monitorBandwidthDTO(s *ent.MonitorBandwidthState, n *ent.Node) (*pb.MonitorBandwidth, error) {
	d := &pb.MonitorBandwidth{NodeId: n.ID, LimitBps: n.BandwidthLimitBps, State: "UNCONFIGURED"}
	if s == nil {
		return d, nil
	}
	previous, err := decodeMonitorBandwidthReceipt(s)
	if err != nil {
		return nil, err
	}
	d.ConsecutiveThreshold = s.ConsecutiveThreshold
	d.Revision = s.Revision
	d.ConsecutiveExceeded = s.ConsecutiveExceeded
	d.ConsecutiveRecovered = s.ConsecutiveRecovered
	d.Paused = s.Paused
	d.State = s.State
	d.SampledTxBps = s.SampledTxBps
	if s.SampledAt != nil {
		d.SampledAt = timestamppb.New(previous.SampledAt)
	}
	return d, nil
}
func (r *MonitorRepo) GetBandwidth(ctx context.Context, id uint64) (*pb.MonitorBandwidth, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	n, e := nodeRow(ctx, r.Nodes.client, id)
	if e != nil {
		return nil, e
	}
	s, e := r.Nodes.client.MonitorBandwidthState.Query().Where(monitorbandwidthstate.NodeIDEQ(id)).Only(ctx)
	if ent.IsNotFound(e) {
		return monitorBandwidthDTO(nil, n)
	}
	if e != nil {
		return nil, e
	}
	return monitorBandwidthDTO(s, n)
}
func (r *MonitorRepo) UpdateBandwidth(ctx context.Context, req *pb.UpdateMonitorBandwidthRequest) (out *pb.MonitorBandwidth, err error) {
	if req == nil || req.Data == nil {
		return nil, biz.MonitorFailure("INVALID_REQUEST")
	}
	if e := monitorInput(req.Data, []string{"consecutive_threshold"}); e != nil {
		return nil, e
	}
	fields, e := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "consecutive_threshold")
	if e != nil || !fields["consecutive_threshold"] {
		return nil, biz.MonitorFailure("INVALID_REQUEST")
	}
	if req.Data.ConsecutiveThreshold != nil && *req.Data.ConsecutiveThreshold == 0 {
		return nil, biz.MonitorFailure("INVALID_THRESHOLD")
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		n, e := nodeRow(ctx, tx.Client(), req.NodeId)
		if e != nil {
			return e
		}
		s, e := tx.MonitorBandwidthState.Query().Where(monitorbandwidthstate.NodeIDEQ(n.ID)).Only(ctx)
		created := ent.IsNotFound(e)
		if created {
			s, e = tx.MonitorBandwidthState.Create().SetNodeID(n.ID).Save(ctx)
		}
		if e != nil {
			return e
		}
		if (!created || req.Revision != 0) && s.Revision != req.Revision {
			return biz.MonitorFailure("REVISION_CONFLICT")
		}
		u := tx.MonitorBandwidthState.UpdateOne(s).SetConsecutiveExceeded(0).SetConsecutiveRecovered(0).SetState("UNCONFIGURED").ClearQualifiedAt().AddRevision(1)
		if req.Data.ConsecutiveThreshold == nil {
			u.ClearConsecutiveThreshold().SetPaused(false)
		} else {
			u.SetConsecutiveThreshold(*req.Data.ConsecutiveThreshold)
		}
		s, e = u.Save(ctx)
		if e != nil {
			return e
		}
		if req.Data.ConsecutiveThreshold == nil {
			if e = r.revokeBandwidthTx(ctx, tx, n.ID); e != nil {
				return e
			}
		}
		out, e = monitorBandwidthDTO(s, n)
		return e
	})
	return out, err
}
func (r *MonitorRepo) targetQuorumReady(ctx context.Context, c *ent.Client, t *ent.MonitorTarget) (bool, error) {
	if t.LastRoundID == 0 || t.PolicyID == 0 || t.Withdrawn {
		return false, nil
	}
	// 新 OPEN 指派不覆盖已结算判定；最新不足仍冻结 / OPEN assignments do not erase settled evidence.
	round, e := c.MonitorRound.Query().Where(
		monitorround.TargetIDEQ(t.ID), monitorround.TargetVersionEQ(t.Revision),
		monitorround.PolicyVersionEQ(t.PolicyVersion), monitorround.AssignmentVersionEQ(t.AssignmentVersion),
		monitorround.SettledAtNotNil(),
	).Order(ent.Desc(monitorround.FieldID)).First(ctx)
	if ent.IsNotFound(e) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if round.SettledAt == nil || !slices.Contains([]string{"HEALTHY", "JUDGED_FAILED"}, round.Status) || round.AssignmentVersion != t.AssignmentVersion || round.TargetVersion != t.Revision {
		return false, nil
	}
	var snap biz.MonitorRoundSnapshot
	if e = json.Unmarshal(round.SnapshotJSON, &snap); e != nil {
		return false, e
	}
	points := map[uint64]bool{}
	for _, id := range snap.Points {
		p, e := c.MonitorPoint.Get(ctx, id)
		if e != nil {
			return false, e
		}
		points[id] = p.DeletedAt == nil && biz.MonitorPointValid(p.Enabled, p.LastHeartbeatAt, r.Now())
	}
	rows, e := c.MonitorResult.Query().Where(monitorresult.RoundIDEQ(round.ID), monitorresult.ReceiptEQ("ACCEPTED")).All(ctx)
	if e != nil {
		return false, e
	}
	observed := []biz.MonitorObservedResult{}
	for _, row := range rows {
		v := new(wire.ProbeResult)
		if e = json.Unmarshal(row.ResultJSON, v); e != nil {
			return false, e
		}
		observed = append(observed, biz.MonitorObservedResult{PointID: row.PointID, ReceivedAt: row.ReceivedAt, Result: v})
	}
	j := biz.JudgeMonitorRound(snap, observed, points, r.Now())
	return j.Ready && j.State != "INSUFFICIENT_POINTS", nil
}

// BandwidthTx runs inside the real Agent heartbeat transaction and never reads ES-derived aggregates.
func (r *MonitorRepo) BandwidthTx(ctx context.Context, tx *ent.Tx, nodeID uint64, req *agent.HeartbeatRequest) error {
	ctx = context.WithValue(ctx, monitorObservationKey{}, true)
	n, e := nodeRow(ctx, tx.Client(), nodeID)
	if e != nil {
		return e
	}
	targets, e := tx.MonitorTarget.Query().Where(monitortarget.NodeIDEQ(nodeID), monitortarget.DeletedAtIsNil(), monitortarget.WithdrawnEQ(false)).All(ctx)
	if e != nil {
		return e
	}
	if len(targets) == 0 {
		return nil
	}
	state, e := tx.MonitorBandwidthState.Query().Where(monitorbandwidthstate.NodeIDEQ(nodeID)).Only(ctx)
	if ent.IsNotFound(e) {
		state, e = tx.MonitorBandwidthState.Create().SetNodeID(nodeID).Save(ctx)
	}
	if e != nil {
		return e
	}
	ready := true
	for _, t := range targets {
		ok, e := r.targetQuorumReady(ctx, tx.Client(), t)
		if e != nil {
			return e
		}
		ready = ready && ok
	}
	previous, e := decodeMonitorBandwidthReceipt(state)
	if e != nil {
		return e
	}
	var sample biz.MonitorBandwidthSample
	var threshold uint32
	if state.ConsecutiveThreshold != nil {
		threshold = *state.ConsecutiveThreshold
	}
	if req != nil && req.Metrics != nil {
		m := req.Metrics
		sample.BootID = m.BootId
		sample.IntervalMS = m.NetworkIntervalMs
		sample.Reset = m.NetworkCounterReset || m.NetworkSentBps == nil
		if m.SampledAt != nil {
			sample.SampledAt = m.SampledAt.AsTime()
		}
		if m.NetworkSentBps != nil {
			sample.TX = *m.NetworkSentBps
		}
	}
	next, status := biz.AdvanceMonitorBandwidth(previous, sample, r.Now(), n.BandwidthLimitBps, threshold, ready)
	if slices.Contains([]string{"DUPLICATE", "CONFLICT", "LATE", "INVALID_SAMPLE"}, status) {
		return nil
	}
	receipt, e := encodeMonitorBandwidthReceipt(nodeID, next)
	if e != nil {
		return e
	}
	u := tx.MonitorBandwidthState.UpdateOne(state).SetState(status).SetPaused(next.Paused).SetConsecutiveExceeded(next.Exceeded).SetConsecutiveRecovered(next.Recovered).SetBootID(next.BootID).SetSampleDigest(receipt)
	if !next.SampledAt.IsZero() {
		u.SetSampledAt(next.SampledAt).SetSampledTxBps(sample.TX)
	}
	if status == "EXCEEDED" || status == "RECOVERED" || status == "DISABLED" {
		u.SetQualifiedAt(r.Now())
	}
	if _, e = u.Save(ctx); e != nil {
		return e
	}
	for _, t := range targets {
		if t.BandwidthPaused == next.Paused {
			continue
		}
		t, e = tx.MonitorTarget.UpdateOne(t).SetBandwidthPaused(next.Paused).SetBandwidthRevoked(status == "DISABLED").SetPending((next.Paused || t.AvailabilityPaused) != t.AppliedPaused).Save(ctx)
		if e != nil {
			return e
		}
		event := "BANDWIDTH_RECOVERED"
		if status == "DISABLED" {
			event = "BANDWIDTH_WITHDRAWN"
		}
		if next.Paused {
			event = "BANDWIDTH"
		}
		if e = r.queueConvergenceTx(ctx, tx, t, event); e != nil {
			return e
		}
	}
	return nil
}
