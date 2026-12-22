package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/internalmessage"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/role"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/ent/userrole"
	"context"
	"fmt"
	"time"
)

// Failure + exactly one alert intent commit together; alert failures never recursively alert.
func (r *SystemRepo) queueTaskFailureAlert(ctx context.Context, tx *ent.Tx, id uint64, now time.Time) error {
	job, err := tx.Outbox.Get(ctx, id)
	if err != nil {
		return err
	}
	if job.Type == biz.TelemetryTask || job.Type == biz.MonitorProjectionTask {
		ctx = context.WithValue(ctx, telemetryFailureAlertKey{}, id)
	}
	key := fmt.Sprintf("task-failed:%d", id)
	exists, err := tx.Outbox.Query().Where(outbox.EventKeyEQ(key)).Exist(ctx)
	if err != nil || exists {
		return err
	}
	roles, err := tx.Role.Query().Where(role.CodeEQ("super_admin"), role.TenantIDEQ(0)).IDs(ctx)
	if err != nil {
		return err
	}
	links, err := tx.UserRole.Query().Where(userrole.RoleIDIn(roles...), userrole.StatusEQ(userrole.StatusActive), userrole.Or(userrole.StartAtIsNil(), userrole.StartAtLTE(now)), userrole.Or(userrole.EndAtIsNil(), userrole.EndAtGT(now))).All(ctx)
	if err != nil {
		return err
	}
	ids := make([]uint32, 0, len(links))
	for _, link := range links {
		if link.UserID != nil {
			ids = append(ids, *link.UserID)
		}
	}
	recipients, err := tx.User.Query().Where(user.IDIn(ids...), user.UserTypeEQ("ADMIN"), user.StatusEQ(user.StatusNormal), user.TenantIDEQ(0)).IDs(ctx)
	if err != nil {
		return err
	}
	title := "后台任务执行失败"
	description := fmt.Sprintf("任务 %d 已达到 24 小时重试期限，请在后台任务页查看。", id)
	if job.LastError == "UNSUPPORTED_TASK" {
		description = fmt.Sprintf("节点不支持任务 %d，执行已失败，请在后台任务页查看。", id)
	}
	message, err := tx.InternalMessage.Create().SetTenantID(0).SetSenderID(0).SetTitle(title).SetContent(description).SetType(internalmessage.TypeNotification).SetStatus(internalmessage.StatusPublished).SetCreatedAt(time.Now()).Save(ctx)
	if err != nil {
		return err
	}
	queued, err := r.queueSystemPayload(ctx, tx, key, internalFanoutKind, biz.SystemPayload{MessageID: message.ID, Recipients: recipients})
	if err != nil {
		return err
	}
	if err = tx.SystemTask.UpdateOneID(queued).SetFailureAlert(true).SetResourceType("system_task").SetResourceID(fmt.Sprint(id)).Exec(ctx); err != nil {
		return err
	}
	return tx.NotificationTask.Create().SetEventKey(key).SetMessageType("TASK_FAILED").SetChannel("INTERNAL").SetTitle(title).SetOutboxID(queued).Exec(ctx)
}
