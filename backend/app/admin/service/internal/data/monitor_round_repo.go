package data

import (
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorpoint"
	"cdn-go/app/admin/service/internal/data/ent/monitorpointgroup"
	"cdn-go/app/admin/service/internal/data/ent/monitorpolicy"
	"cdn-go/app/admin/service/internal/data/ent/monitorresult"
	"cdn-go/app/admin/service/internal/data/ent/monitorround"
	"cdn-go/app/admin/service/internal/data/ent/monitorswitchlog"
	"cdn-go/app/admin/service/internal/data/ent/monitortarget"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeip"
	"cdn-go/pkg/monitorproto"
	"context"
	"encoding/json"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"slices"
)

func (r *MonitorRepo) syncTargetsTx(ctx context.Context, tx *ent.Tx) error {
	setting, e := r.ensureSetting(ctx, tx.Client())
	if e != nil {
		return e
	}
	policies, e := tx.MonitorPolicy.Query().Where(monitorpolicy.EnabledEQ(true), monitorpolicy.DeletedAtIsNil()).All(ctx)
	if e != nil {
		return e
	}
	nodes, e := tx.Node.Query().Where(node.DeletedAtIsNil(), node.StatusNEQ(node.StatusDELETING)).All(ctx)
	if e != nil {
		return e
	}
	seen := map[uint64]bool{}
	for _, n := range nodes {
		ips, e := tx.NodeIP.Query().Where(nodeip.NodeIDEQ(n.ID)).All(ctx)
		if e != nil {
			return e
		}
		addresses := map[uint64]string{0: n.MainIP}
		for _, ip := range ips {
			addresses[ip.ID] = ip.IP
		}
		for ipID, address := range addresses {
			var effective *ent.MonitorPolicy
			rank := 0
			for _, p := range policies {
				candidate := 0
				switch p.Scope {
				case "GLOBAL":
					candidate = 1
				case "AREA":
					if p.AreaID == n.AreaID {
						candidate = 2
					}
				case "NODE":
					if p.NodeID == n.ID {
						candidate = 3
					}
				case "IP":
					if p.NodeID == n.ID && p.NodeIPID == ipID {
						candidate = 4
					}
				}
				if candidate > rank {
					rank = candidate
					effective = p
				}
			}
			target, e := tx.MonitorTarget.Query().Where(monitortarget.NodeIDEQ(n.ID), monitortarget.NodeIPIDEQ(ipID)).Only(ctx)
			if ent.IsNotFound(e) {
				if effective == nil {
					continue
				}
				target, e = tx.MonitorTarget.Create().SetNodeID(n.ID).SetNodeIPID(ipID).SetIP(address).Save(ctx)
			}
			if e != nil {
				return e
			}
			seen[target.ID] = true
			pid, pver := uint64(0), uint64(0)
			if effective != nil {
				pid, pver = effective.ID, effective.Revision
			}
			if target.PolicyID == pid && target.PolicyVersion == pver && target.AssignmentVersion == setting.ConfigurationVersion && target.IP == address && target.DeletedAt == nil {
				continue
			}
			u := tx.MonitorTarget.UpdateOne(target).SetIP(address).SetPolicyID(pid).SetPolicyVersion(pver).SetAssignmentVersion(setting.ConfigurationVersion).SetConsecutiveFailures(0).SetConsecutiveSuccesses(0).SetState("WAITING").SetLastRoundID(0).ClearQualifiedAt().ClearJudgedAt().ClearDeletedAt().AddRevision(1)
			if effective == nil {
				u.SetWithdrawn(true).SetAvailabilityPaused(false).SetBandwidthPaused(false).SetPending(target.AppliedPaused).SetDNSStatus("PENDING")
			} else {
				u.SetWithdrawn(false)
				if len(effective.GroupIds) == 0 {
					u.SetState("UNCONFIGURED")
				}
			}
			target, e = u.Save(ctx)
			if e != nil {
				return e
			}
			if effective == nil && target.AppliedPaused {
				if e = r.queueConvergenceTx(ctx, tx, target, "CONFIGURATION_WITHDRAWN"); e != nil {
					return e
				}
			}
		}
	}
	remaining, e := tx.MonitorTarget.Query().Where(monitortarget.DeletedAtIsNil()).All(ctx)
	if e != nil {
		return e
	}
	for _, t := range remaining {
		if seen[t.ID] {
			continue
		}
		if e = tx.MonitorTarget.UpdateOne(t).SetDeletedAt(r.Now()).SetWithdrawn(true).SetAvailabilityPaused(false).SetBandwidthPaused(false).SetPending(false).AddRevision(1).Exec(ctx); e != nil {
			return e
		}
	}
	return nil
}
func (r *MonitorRepo) createRoundTx(ctx context.Context, tx *ent.Tx, t *ent.MonitorTarget) error {
	if t.PolicyID == 0 || t.DeletedAt != nil || t.Withdrawn {
		return nil
	}
	p, e := tx.MonitorPolicy.Get(ctx, t.PolicyID)
	if e != nil {
		return e
	}
	if !p.Enabled || len(p.GroupIds) == 0 {
		return nil
	}
	start, deadline := biz.MonitorSlot(r.Now(), p.IntervalSeconds)
	exists, e := tx.MonitorRound.Query().Where(monitorround.TargetIDEQ(t.ID), monitorround.AssignmentVersionEQ(t.AssignmentVersion), monitorround.SlotStartEQ(start)).Exist(ctx)
	if e != nil || exists {
		return e
	}
	a := &wire.Assignment{TargetId: t.ID, TargetVersion: t.Revision, PolicyVersion: p.Revision, AssignmentVersion: t.AssignmentVersion, Ip: t.IP, Protocol: p.Protocol, Port: p.Port, Path: p.Path, Host: p.Host, ExpectedStatus: p.ExpectedStatus, TimeoutMs: p.TimeoutMs, Deadline: timestamppb.New(deadline)}
	snapshot := biz.MonitorRoundSnapshot{Assignment: a, ConsecutiveThreshold: p.ConsecutiveThreshold, Action: p.Action}
	unique := map[uint64]bool{}
	for _, gid := range p.GroupIds {
		g, e := tx.MonitorGroup.Get(ctx, gid)
		if e != nil {
			return e
		}
		item := biz.MonitorGroupSnapshot{ID: g.ID, Name: g.Name, Minimum: g.MinimumValidPoints, FailureRatio: g.FailureRatio}
		links, e := tx.MonitorPointGroup.Query().Where(monitorpointgroup.GroupIDEQ(gid)).All(ctx)
		if e != nil {
			return e
		}
		for _, l := range links {
			point, e := tx.MonitorPoint.Get(ctx, l.PointID)
			if e != nil {
				return e
			}
			if point.DeletedAt == nil && point.CredentialHash != nil && biz.MonitorPointValid(point.Enabled, point.LastHeartbeatAt, r.Now()) {
				item.Points = append(item.Points, point.ID)
				unique[point.ID] = true
			}
		}
		slices.Sort(item.Points)
		snapshot.Groups = append(snapshot.Groups, item)
	}
	for id := range unique {
		snapshot.Points = append(snapshot.Points, id)
	}
	slices.Sort(snapshot.Points)
	round, e := tx.MonitorRound.Create().SetTargetID(t.ID).SetTargetVersion(t.Revision).SetPolicyVersion(p.Revision).SetAssignmentVersion(t.AssignmentVersion).SetSlotStart(start).SetDeadline(deadline).SetSnapshotJSON(monitorJSON(snapshot)).Save(ctx)
	if e != nil {
		return e
	}
	a.RoundId = round.ID
	snapshot.Assignment = a
	if e = tx.MonitorRound.UpdateOne(round).SetSnapshotJSON(monitorJSON(snapshot)).Exec(ctx); e != nil {
		return e
	}
	return tx.MonitorTarget.UpdateOne(t).SetLastRoundID(round.ID).Exec(ctx)
}
func (r *MonitorRepo) settleRoundTx(ctx context.Context, tx *ent.Tx, round *ent.MonitorRound) error {
	if round.SettledAt != nil {
		return nil
	}
	target, e := tx.MonitorTarget.Get(ctx, round.TargetID)
	if e != nil {
		return e
	}
	if target.DeletedAt != nil || target.Withdrawn || target.PolicyVersion != round.PolicyVersion || target.AssignmentVersion != round.AssignmentVersion || target.Revision != round.TargetVersion {
		return tx.MonitorRound.UpdateOne(round).SetStatus("INVALIDATED").SetSettledAt(r.Now()).Exec(ctx)
	}
	var snapshot biz.MonitorRoundSnapshot
	if e = json.Unmarshal(round.SnapshotJSON, &snapshot); e != nil {
		return e
	}
	points, e := tx.MonitorPoint.Query().Where(monitorpoint.IDIn(snapshot.Points...)).All(ctx)
	if e != nil {
		return e
	}
	valid := map[uint64]bool{}
	for _, p := range points {
		valid[p.ID] = p.DeletedAt == nil && biz.MonitorPointValid(p.Enabled, p.LastHeartbeatAt, r.Now())
	}
	results, e := tx.MonitorResult.Query().Where(monitorresult.RoundIDEQ(round.ID), monitorresult.ReceiptEQ("ACCEPTED")).All(ctx)
	if e != nil {
		return e
	}
	observed := make([]biz.MonitorObservedResult, 0, len(results))
	for _, row := range results {
		v := new(wire.ProbeResult)
		if e = json.Unmarshal(row.ResultJSON, v); e != nil {
			return e
		}
		observed = append(observed, biz.MonitorObservedResult{PointID: row.PointID, ReceivedAt: row.ReceivedAt, Result: v})
	}
	judgement := biz.JudgeMonitorRound(snapshot, observed, valid, r.Now())
	if !judgement.Ready {
		return nil
	}
	if e = tx.MonitorRound.UpdateOne(round).SetStatus(judgement.State).SetSettledAt(r.Now()).SetEvidenceJSON(monitorJSON(judgement.Groups)).Exec(ctx); e != nil {
		return e
	}
	old := target.AvailabilityPaused
	counters := biz.AdvanceMonitorCounters(biz.MonitorCounters{Failures: target.ConsecutiveFailures, Successes: target.ConsecutiveSuccesses, Paused: old}, judgement.State, snapshot.Action, snapshot.ConsecutiveThreshold)
	u := tx.MonitorTarget.UpdateOne(target).SetState(judgement.State).SetJudgedAt(r.Now()).SetConsecutiveFailures(counters.Failures).SetConsecutiveSuccesses(counters.Successes).SetAvailabilityPaused(counters.Paused)
	if judgement.State != "INSUFFICIENT_POINTS" {
		u.SetQualifiedAt(r.Now()).SetBandwidthRevoked(false)
	}
	desired := counters.Paused || target.BandwidthPaused
	u.SetPending(desired != target.AppliedPaused)
	target, e = u.Save(ctx)
	if e != nil {
		return e
	}
	if judgement.State == "INSUFFICIENT_POINTS" {
		return nil
	}
	event := "RECONCILE"
	// R-MON-03: notification transitions are independent of the configured DNS action.
	if judgement.State == "JUDGED_FAILED" && counters.Failures >= snapshot.ConsecutiveThreshold && target.ConsecutiveFailures == snapshot.ConsecutiveThreshold {
		previous, err := tx.MonitorSwitchLog.Query().Where(monitorswitchlog.TargetIDEQ(target.ID), monitorswitchlog.EventIn("FAILED", "RECOVERED")).Order(ent.Desc(monitorswitchlog.FieldID)).First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return err
		}
		if previous == nil || previous.Event != "FAILED" {
			event = "FAILED"
		}
	} else if judgement.State == "HEALTHY" && counters.Successes >= snapshot.ConsecutiveThreshold {
		previous, err := tx.MonitorSwitchLog.Query().Where(monitorswitchlog.TargetIDEQ(target.ID), monitorswitchlog.EventIn("FAILED", "RECOVERED")).Order(ent.Desc(monitorswitchlog.FieldID)).First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return err
		}
		if previous != nil && previous.Event == "FAILED" {
			event = "RECOVERED"
		}
	}
	return r.queueConvergenceTx(ctx, tx, target, event)
}

// Sweep is factual work: create persisted assignments, close expired rounds and retain convergence intents.
func (r *MonitorRepo) Sweep(ctx context.Context) error {
	return r.observe(ctx, func(ctx context.Context, tx *ent.Tx) error { return r.sweepTx(ctx, tx) })
}
func (r *MonitorRepo) sweepTx(ctx context.Context, tx *ent.Tx) error {
	if e := r.syncTargetsTx(ctx, tx); e != nil {
		return e
	}
	rounds, e := tx.MonitorRound.Query().Where(monitorround.SettledAtIsNil()).Order(monitorround.ByID()).All(ctx)
	if e != nil {
		return e
	}
	for _, round := range rounds {
		if e = r.settleRoundTx(ctx, tx, round); e != nil {
			return e
		}
	}
	targets, e := tx.MonitorTarget.Query().Where(monitortarget.DeletedAtIsNil()).Order(monitortarget.ByID()).All(ctx)
	if e != nil {
		return e
	}
	for _, target := range targets {
		if e = r.createRoundTx(ctx, tx, target); e != nil {
			return e
		}
	}
	return nil
}
func (r *MonitorRepo) Targets(ctx context.Context, pointID uint64) (out *wire.TargetsResponse, err error) {
	out = &wire.TargetsResponse{Assignments: []*wire.Assignment{}, ServerTime: timestamppb.New(r.Now())}
	err = r.observe(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := r.activePoint(ctx, tx.Client(), pointID); e != nil {
			return e
		}
		if e := r.sweepTx(ctx, tx); e != nil {
			return e
		}
		rounds, e := tx.MonitorRound.Query().Where(monitorround.SettledAtIsNil(), monitorround.DeadlineGT(r.Now())).Order(monitorround.ByID()).All(ctx)
		if e != nil {
			return e
		}
		for _, round := range rounds {
			var snap biz.MonitorRoundSnapshot
			if e = json.Unmarshal(round.SnapshotJSON, &snap); e != nil {
				return e
			}
			if slices.Contains(snap.Points, pointID) {
				out.Assignments = append(out.Assignments, proto.Clone(snap.Assignment).(*wire.Assignment))
			}
		}
		return nil
	})
	return out, err
}
func (r *MonitorRepo) Results(ctx context.Context, pointID uint64, req *wire.ResultsRequest) (out *wire.ResultsResponse, err error) {
	if e := monitorproto.ValidateResults(req); e != nil {
		return nil, biz.MonitorFailure("INVALID_RESULTS")
	}
	digest, e := monitorproto.ResultDigest(req)
	if e != nil {
		return nil, e
	}
	out = &wire.ResultsResponse{Sha256: digest, Receipts: []*wire.ResultReceipt{}}
	err = r.observe(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := r.activePoint(ctx, tx.Client(), pointID); e != nil {
			return e
		}
		setting, e := r.ensureSetting(ctx, tx.Client())
		if e != nil {
			return e
		}
		rounds := map[uint64]*ent.MonitorRound{}
		for _, item := range req.Results {
			round, e := tx.MonitorRound.Get(ctx, item.RoundId)
			if e != nil {
				return monitorError(e)
			}
			var snap biz.MonitorRoundSnapshot
			if e = json.Unmarshal(round.SnapshotJSON, &snap); e != nil {
				return e
			}
			if !slices.Contains(snap.Points, pointID) || item.TargetId != round.TargetID || item.TargetVersion != round.TargetVersion || item.PolicyVersion != round.PolicyVersion || item.AssignmentVersion != round.AssignmentVersion {
				return biz.MonitorFailure("ASSIGNMENT_MISMATCH")
			}
			itemDigest, e := monitorproto.ResultDigest(&wire.ResultsRequest{Results: []*wire.ProbeResult{item}})
			if e != nil {
				return e
			}
			previous, e := tx.MonitorResult.Query().Where(monitorresult.RoundIDEQ(round.ID), monitorresult.PointIDEQ(pointID)).Only(ctx)
			receipt := "ACCEPTED"
			if e == nil {
				if previous.Sha256 != itemDigest {
					return biz.MonitorFailure("RESULT_CONFLICT")
				}
				receipt = "DUPLICATE"
			} else if !ent.IsNotFound(e) {
				return e
			} else {
				if !r.Now().Before(round.Deadline) {
					receipt = "LATE"
				} else if round.Status == "INVALIDATED" || round.AssignmentVersion != setting.ConfigurationVersion {
					receipt = "INVALIDATED"
				}
				row, e := tx.MonitorResult.Create().SetRoundID(round.ID).SetTargetID(round.TargetID).SetPointID(pointID).SetSha256(itemDigest).SetResultJSON(monitorJSON(item)).SetReceivedAt(r.Now()).SetReceipt(receipt).Save(ctx)
				if e != nil {
					return e
				}
				if e = r.projectResultTx(ctx, tx, row); e != nil {
					return e
				}
			}
			out.Receipts = append(out.Receipts, &wire.ResultReceipt{TargetId: item.TargetId, RoundId: item.RoundId, Status: receipt})
			rounds[round.ID] = round
		}
		ids := make([]uint64, 0, len(rounds))
		for id := range rounds {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			if e = r.settleRoundTx(ctx, tx, rounds[id]); e != nil {
				return e
			}
		}
		return nil
	})
	return out, err
}
