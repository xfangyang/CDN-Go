package data

import (
	msg "cdn-go/api/gen/go/internal_message/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/internalmessage"
	"cdn-go/app/admin/service/internal/data/ent/user"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"
)

// QueueInternalMessage commits the body and fanout intent together. / 收件及广播不再依赖 Redis 首次入队成功。
func (r *SystemRepo) QueueInternalMessage(ctx context.Context, req *msg.SendMessageRequest, operator uint32) (id uint32, err error) {
	if req == nil || strings.TrimSpace(req.GetTitle()) == "" || len(req.GetTitle()) > 200 || len(req.GetContent()) > 65536 || (!req.GetTargetAll() && req.GetRecipientUserId() == 0 && len(req.TargetUserIds) == 0) {
		return 0, biz.CustomerError("INVALID_REQUEST")
	}
	targets := slices.Clone(req.TargetUserIds)
	if req.GetRecipientUserId() != 0 {
		targets = append(targets, req.GetRecipientUserId())
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if !req.GetTargetAll() {
			for _, uid := range targets {
				exists, e := tx.User.Query().Where(user.IDEQ(uid), user.TenantIDEQ(0)).Exist(ctx)
				if e != nil {
					return e
				}
				if !exists {
					return biz.CustomerError("NOT_FOUND")
				}
			}
		}
		row, e := tx.InternalMessage.Create().SetTenantID(0).SetSenderID(operator).SetTitle(req.GetTitle()).SetContent(req.GetContent()).SetType(internalmessage.Type(req.GetType().String())).SetStatus(internalmessage.StatusPublished).SetNillableCategoryID(req.CategoryId).SetCreatedBy(operator).SetCreatedAt(time.Now()).Save(ctx)
		if e != nil {
			return e
		}
		id = row.ID
		key := "internal:" + rand.Text()
		outboxID, e := r.queueSystemPayload(ctx, tx, key, internalFanoutKind, biz.SystemPayload{MessageID: id, Recipients: targets, Broadcast: req.GetTargetAll()})
		if e != nil {
			return e
		}
		return tx.NotificationTask.Create().SetEventKey(key).SetMessageType("INTERNAL_MESSAGE").SetChannel("INTERNAL").SetTitle(req.GetTitle()).SetOutboxID(outboxID).Exec(ctx)
	})
	return id, err
}

// PersistInternalCustomerCopy gives customers their own owned inbox, with event/recipient uniqueness. / 不转调平台收件箱。
func (r *SystemRepo) PersistInternalCustomerCopy(ctx context.Context, uid, id uint32, title, content string) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	u, err := r.client.User.Query().Where(user.IDEQ(uid), user.UserTypeEQ("CUSTOMER"), user.TenantIDEQ(0)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		return persistCustomerMessage(ctx, tx, biz.NotificationSnapshot{UserID: uint64(u.ID), EventKey: fmt.Sprintf("internal:%d", id), MessageType: "INTERNAL_MESSAGE", Title: title, Content: content})
	})
}
