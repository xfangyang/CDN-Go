package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorbandwidthstate"
	"cdn-go/app/admin/service/internal/data/ent/monitorpolicy"
	"cdn-go/app/admin/service/internal/data/ent/monitortarget"
	"context"
)

var monitorKnownTables = []string{"cdn_monitor_point", "cdn_monitor_point_group", "cdn_monitor_install_token", "cdn_monitor_group", "cdn_monitor_policy", "cdn_monitor_setting", "cdn_monitor_target", "cdn_monitor_round", "cdn_monitor_result", "cdn_monitor_bandwidth", "cdn_monitor_switch_log", "cdn_monitor_dns_fence"}

func (r *MonitorRepo) checkAreaDeletion(ctx context.Context, c *ent.Client, id uint64) error {
	used, e := c.MonitorPolicy.Query().Where(monitorpolicy.AreaIDEQ(id), monitorpolicy.DeletedAtIsNil()).Exist(ctx)
	if e != nil {
		return e
	}
	if used {
		return biz.NodeError("AREA_IN_USE")
	}
	return nil
}
func (r *MonitorRepo) deleteNodeTargets(ctx context.Context, c *ent.Client, id uint64) error {
	if e := c.MonitorTarget.Update().Where(monitortarget.NodeIDEQ(id), monitortarget.DeletedAtIsNil()).SetDeletedAt(r.Now()).SetWithdrawn(true).SetPending(false).Exec(ctx); e != nil {
		return e
	}
	e := c.MonitorPolicy.Update().Where(monitorpolicy.NodeIDEQ(id), monitorpolicy.DeletedAtIsNil()).SetDeletedAt(r.Now()).SetEnabled(false).Exec(ctx)
	return e
}
func (r *MonitorRepo) deleteIPTargets(ctx context.Context, c *ent.Client, ip *ent.NodeIP) error {
	if e := c.MonitorTarget.Update().Where(monitortarget.NodeIDEQ(ip.NodeID), monitortarget.NodeIPIDEQ(ip.ID), monitortarget.DeletedAtIsNil()).SetDeletedAt(r.Now()).SetWithdrawn(true).SetPending(false).Exec(ctx); e != nil {
		return e
	}
	e := c.MonitorPolicy.Update().Where(monitorpolicy.ScopeEQ("IP"), monitorpolicy.NodeIDEQ(ip.NodeID), monitorpolicy.NodeIPIDEQ(ip.ID), monitorpolicy.DeletedAtIsNil()).SetDeletedAt(r.Now()).SetEnabled(false).Exec(ctx)
	return e
}
func (r *DNSNodeReferences) NodeChangedTx(ctx context.Context, tx *ent.Tx, n *ent.Node) error {
	if r.Monitors == nil {
		return nil
	}
	if e := r.Monitors.syncTargetsTx(ctx, tx); e != nil {
		return e
	}
	if n.BandwidthLimitBps == 0 {
		return r.Monitors.revokeBandwidthTx(ctx, tx, n.ID)
	}
	return nil
}
func (r *MonitorRepo) revokeBandwidthTx(ctx context.Context, tx *ent.Tx, nodeID uint64) error {
	n, e := nodeRow(ctx, tx.Client(), nodeID)
	if e != nil {
		return e
	}
	state := "UNCONFIGURED"
	if n.BandwidthLimitBps == 0 {
		state = "DISABLED"
	}
	if e = tx.MonitorBandwidthState.Update().Where(monitorbandwidthstate.NodeIDEQ(nodeID)).SetPaused(false).SetConsecutiveExceeded(0).SetConsecutiveRecovered(0).SetState(state).Exec(ctx); e != nil {
		return e
	}
	targets, e := tx.MonitorTarget.Query().Where(monitortarget.NodeIDEQ(nodeID), monitortarget.DeletedAtIsNil(), monitortarget.BandwidthPausedEQ(true)).All(ctx)
	if e != nil {
		return e
	}
	for _, t := range targets {
		t, e = tx.MonitorTarget.UpdateOne(t).SetBandwidthPaused(false).SetBandwidthRevoked(true).SetPending(t.AvailabilityPaused != t.AppliedPaused).Save(ctx)
		if e != nil {
			return e
		}
		if e = r.queueConvergenceTx(ctx, tx, t, "BANDWIDTH_WITHDRAWN"); e != nil {
			return e
		}
	}
	return nil
}
