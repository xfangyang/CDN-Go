package data

import (
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/notificationtask"
	"cdn-go/app/admin/service/internal/data/ent/user"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/esx"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/mail"
	"slices"
	"strings"
)

type MonitorNoticePayload struct {
	LogID, AdminID                                                       uint64
	Event, Channel, Target, Title, Content, SMSTemplateID, Undeliverable string
}

func (r *MonitorRepo) validateNotifications(ctx context.Context, c *ent.Client, rules []*pb.MonitorNotificationRule) error {
	seen := map[string]bool{}
	for _, rule := range rules {
		if rule == nil || !slices.Contains([]string{"FAILED", "RECOVERED", "BANDWIDTH"}, rule.Event) || seen[rule.Event] || len(rule.Subject) > 200 || len(rule.Content) > 65536 || strings.ContainsAny(rule.Subject, "\r\n") || rule.Email && (strings.TrimSpace(rule.Subject) == "" || strings.TrimSpace(rule.Content) == "") || rule.Sms && strings.TrimSpace(rule.SmsTemplateId) == "" {
			return biz.MonitorFailure("INVALID_NOTIFICATION")
		}
		seen[rule.Event] = true
		if e := biz.ValidateMonitorIDs(rule.AdminIds); e != nil {
			return e
		}
		for _, id := range rule.AdminIds {
			if id > math.MaxUint32 {
				return biz.MonitorFailure("INVALID_RECIPIENT")
			}
			exists, e := c.User.Query().Where(user.IDEQ(uint32(id)), user.UserTypeEQ("ADMIN"), user.TenantIDEQ(0), user.StatusEQ(user.StatusNormal)).Exist(ctx)
			if e != nil {
				return e
			}
			if !exists {
				return biz.MonitorFailure("INVALID_RECIPIENT")
			}
		}
	}
	return nil
}
func (r *MonitorRepo) queueMonitorNoticesTx(ctx context.Context, tx *ent.Tx, log *ent.MonitorSwitchLog, s *ent.MonitorSetting) error {
	event := log.Event
	if event == "BANDWIDTH_RECOVERED" {
		event = "RECOVERED"
	}
	var rules []*pb.MonitorNotificationRule
	if len(s.NotificationsJSON) == 0 {
		return nil
	}
	if e := json.Unmarshal(s.NotificationsJSON, &rules); e != nil {
		return e
	}
	for _, rule := range rules {
		if rule.Event != event {
			continue
		}
		for _, id := range rule.AdminIds {
			u, e := tx.User.Query().Where(user.IDEQ(uint32(id)), user.UserTypeEQ("ADMIN"), user.TenantIDEQ(0)).Only(ctx)
			if e != nil {
				return e
			}
			for _, channel := range []string{"EMAIL", "SMS"} {
				if channel == "EMAIL" && !rule.Email || channel == "SMS" && !rule.Sms {
					continue
				}
				intent := MonitorNoticePayload{LogID: log.ID, AdminID: id, Event: event, Channel: channel, Title: rule.Subject, Content: fmt.Sprintf("%s\nIP: %s\n监控事件: %s\n日志: %d", rule.Content, log.IP, log.Event, log.ID), SMSTemplateID: rule.SmsTemplateId}
				if channel == "SMS" {
					intent.Undeliverable = "SMS_UNAVAILABLE"
				} else {
					intent.Target = valueString(u.Email)
					if address, e := mail.ParseAddress(intent.Target); e != nil || address.Address != intent.Target {
						intent.Undeliverable = "CONTACT_UNAVAILABLE"
					}
					available, e := r.System.mailConfigured(ctx, tx.Client())
					if e != nil {
						return e
					}
					if !available {
						intent.Undeliverable = "CHANNEL_UNCONFIGURED"
					}
				}
				key := fmt.Sprintf("monitor:notice:%d:%d:%s", log.ID, id, channel)
				outboxID, e := r.queueMonitorTaskTx(ctx, tx, biz.MonitorNoticeTask, key, intent, log.TargetID)
				if e != nil {
					return e
				}
				exists, e := tx.NotificationTask.Query().Where(notificationtask.EventKeyEQ(key)).Exist(ctx)
				if e != nil {
					return e
				}
				if !exists {
					if e = tx.NotificationTask.Create().SetEventKey(key).SetUserID(id).SetMessageType("MONITOR_" + event).SetChannel(channel).SetTargetMasked(biz.MaskNotificationTarget(intent.Target)).SetTitle(rule.Subject).SetOutboxID(outboxID).Exec(ctx); e != nil {
						return e
					}
				}
			}
		}
	}
	return nil
}
func (r *MonitorRepo) ExecuteNotice(ctx context.Context, job *biz.TaskJob) error {
	raw, e := r.System.LoadTaskPayload(ctx, job)
	if e != nil {
		return e
	}
	defer clear(raw)
	var notice MonitorNoticePayload
	if e = json.Unmarshal(raw, &notice); e != nil {
		return e
	}
	if notice.Undeliverable != "" {
		return &biz.TaskCancellation{Reason: "MONITOR_" + notice.Undeliverable}
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	u, e := r.Nodes.client.User.Query().Where(user.IDEQ(uint32(notice.AdminID)), user.UserTypeEQ("ADMIN"), user.StatusEQ(user.StatusNormal), user.TenantIDEQ(0)).Only(ctx)
	if ent.IsNotFound(e) {
		return &biz.TaskCancellation{Reason: "MONITOR_RECIPIENT_DISABLED"}
	}
	if e != nil {
		return e
	}
	if valueString(u.Email) != notice.Target {
		return &biz.TaskCancellation{Reason: "MONITOR_CONTACT_CHANGED"}
	}
	settings, e := r.GetSettings(ctx)
	if e != nil {
		return e
	}
	authorized := false
	for _, rule := range settings.Notifications {
		if rule.Event == notice.Event && slices.Contains(rule.AdminIds, notice.AdminID) && (notice.Channel == "EMAIL" && rule.Email || notice.Channel == "SMS" && rule.Sms) {
			authorized = true
		}
	}
	if !authorized {
		return &biz.TaskCancellation{Reason: "MONITOR_NOTIFICATION_REVOKED"}
	}
	if r.Nodes.License != nil {
		if e = biz.GuardBusiness(ctx, r.Nodes.License); e != nil {
			return e
		}
	}
	if r.DeliverNotice == nil {
		return biz.MonitorFailure("DELIVERY_UNAVAILABLE")
	}
	return r.DeliverNotice(ctx, notice)
}
func (r *MonitorRepo) projectResultTx(ctx context.Context, tx *ent.Tx, row *ent.MonitorResult) error {
	_, e := r.queueMonitorTaskTx(ctx, tx, biz.MonitorProjectionTask, fmt.Sprintf("monitor:project:%d", row.ID), struct {
		ResultID uint64 `json:"result_id"`
	}{row.ID}, row.TargetID)
	return e
}
func (r *MonitorRepo) ExecuteProjection(ctx context.Context, job *biz.TaskJob) error {
	raw, e := r.System.LoadTaskPayload(ctx, job)
	if e != nil {
		return e
	}
	defer clear(raw)
	var in struct {
		ResultID uint64 `json:"result_id"`
	}
	if e = json.Unmarshal(raw, &in); e != nil {
		return e
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	row, e := r.Nodes.client.MonitorResult.Get(ctx, in.ResultID)
	if e != nil {
		return e
	}
	round, e := r.Nodes.client.MonitorRound.Get(ctx, row.RoundID)
	if e != nil {
		return e
	}
	target, e := r.Nodes.client.MonitorTarget.Get(ctx, row.TargetID)
	if e != nil {
		return e
	}
	var snapshot biz.MonitorRoundSnapshot
	if e = json.Unmarshal(round.SnapshotJSON, &snapshot); e != nil {
		return e
	}
	v := new(wire.ProbeResult)
	if e = json.Unmarshal(row.ResultJSON, v); e != nil {
		return e
	}
	if r.Writer == nil {
		return biz.MonitorFailure("ES_UNCONFIGURED")
	}
	if row.EsIndex == "" {
		index, e := r.Writer.MonitorResultWriteIndex(ctx)
		if e != nil {
			return e
		}
		e = r.observe(ctx, func(ctx context.Context, tx *ent.Tx) error {
			current, e := tx.MonitorResult.Get(ctx, row.ID)
			if e != nil {
				return e
			}
			if current.EsIndex == "" {
				projectionCtx := context.WithValue(ctx, monitorProjectionKey{}, row.ID)
				if e = tx.MonitorResult.UpdateOne(current).SetEsIndex(index).Exec(projectionCtx); e != nil {
					return e
				}
				row.EsIndex = index
			} else {
				row.EsIndex = current.EsIndex
			}
			return nil
		})
		if e != nil {
			return e
		}
	}
	doc := esx.MonitorResultDocument{Index: row.EsIndex, ID: fmt.Sprint(row.ID), ReceivedAt: row.ReceivedAt, PointID: row.PointID, TargetID: row.TargetID, RoundID: row.RoundID, TargetVersion: round.TargetVersion, PolicyVersion: round.PolicyVersion, AssignmentVersion: round.AssignmentVersion, NodeID: target.NodeID, NodeIPID: target.NodeIPID, IP: snapshot.Assignment.Ip, Protocol: snapshot.Assignment.Protocol, Receipt: row.Receipt, ErrorCode: v.ErrorCode, Success: v.Success, LatencyMS: v.LatencyMs, CheckedAt: v.CheckedAt.AsTime()}
	return r.Writer.ProjectMonitorResults(ctx, []esx.MonitorResultDocument{doc})
}
