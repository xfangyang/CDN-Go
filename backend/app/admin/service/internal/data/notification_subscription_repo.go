package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/notificationsubscription"
	"cdn-go/app/admin/service/internal/data/ent/user"
	appViewer "cdn-go/pkg/entgo/viewer"
	appjwt "cdn-go/pkg/jwt"
	"context"
	"fmt"
	"math"
	"time"
)

func (r *SystemRepo) subscriptionRow(ctx context.Context, client *ent.Client, uid uint64, kind string) (*ent.NotificationSubscription, error) {
	if uid == 0 || uid > math.MaxUint32 {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	// The unique owner/type key also serializes initial concurrent saves. / 不采用全局租户视角过滤。
	if err := client.NotificationSubscription.CreateBulk(client.NotificationSubscription.Create().SetUserID(uid).SetMessageType(notificationsubscription.MessageType(kind))).OnConflictColumns(notificationsubscription.FieldUserID, notificationsubscription.FieldMessageType).DoNothing().Exec(ctx); err != nil {
		return nil, err
	}
	return client.NotificationSubscription.Query().Where(notificationsubscription.UserIDEQ(uid), notificationsubscription.MessageTypeEQ(notificationsubscription.MessageType(kind))).Only(ctx)
}
func (r *SystemRepo) notificationContact(ctx context.Context, client *ent.Client, uid uint64, channel string) (target, proof string, err error) {
	if uid == 0 || uid > math.MaxUint32 {
		return "", "", biz.CustomerError("INVALID_REQUEST")
	}
	u, err := client.User.Query().Where(user.IDEQ(uint32(uid)), user.UserTypeEQ("CUSTOMER"), user.TenantIDEQ(0)).Only(appViewer.NewSystemViewerContext(ctx))
	if ent.IsNotFound(err) {
		return "", "", biz.CustomerError("NOT_FOUND")
	}
	if err != nil {
		return "", "", err
	}
	// M2 has no verified phone binding or production SMS adapter. / 不把普通手机号字段当作已验证联系人。
	if channel == "SMS" {
		return "", "", nil
	}
	target = valueString(u.Email)
	p, err := client.CustomerProfile.Query().Where(customerprofile.UserIDEQ(uid)).Only(ctx)
	if err != nil {
		return "", "", err
	}
	if p.EmailVerifiedAt == nil {
		return target, "", nil
	}
	owner, err := r.emailOwner(ctx, client, target, appjwt.AudienceUser)
	if err != nil {
		return "", "", err
	}
	if owner != nil && owner.ID == uint32(uid) {
		proof = p.EmailVerifiedAt.UTC().Format(time.RFC3339Nano)
	}
	return target, proof, nil
}
func (r *SystemRepo) subscriptionDTO(ctx context.Context, client *ent.Client, row *ent.NotificationSubscription) (*pb.CdnNotificationSubscription, error) {
	target, proof, err := r.notificationContact(ctx, client, row.UserID, "EMAIL")
	if err != nil {
		return nil, err
	}
	configured, err := r.mailConfigured(ctx, client)
	if err != nil {
		return nil, err
	}
	emailReason := biz.DeliveryEligibility(row.EmailEnabled, target, proof != "", configured)
	smsReason := biz.DeliveryEligibility(row.SmsEnabled, "", false, false)
	return &pb.CdnNotificationSubscription{MessageType: biz.NotificationTypeEnum(string(row.MessageType)), EmailEnabled: row.EmailEnabled, SmsEnabled: row.SmsEnabled, Revision: row.Revision, EmailDeliverable: emailReason == "", SmsDeliverable: smsReason == "", EmailReason: emailReason, SmsReason: smsReason}, nil
}
func (r *SystemRepo) ListSubscriptions(ctx context.Context, uid uint64) (*pb.ListNotificationSubscriptionsResponse, error) {
	result := &pb.ListNotificationSubscriptionsResponse{Items: []*pb.CdnNotificationSubscription{}}
	for _, kind := range biz.NotificationTypes {
		row, err := r.subscriptionRow(ctx, r.client, uid, kind)
		if err != nil {
			return nil, err
		}
		dto, err := r.subscriptionDTO(ctx, r.client, row)
		if err != nil {
			return nil, err
		}
		result.Items = append(result.Items, dto)
	}
	return result, nil
}
func (r *SystemRepo) UpdateSubscription(ctx context.Context, uid uint64, req *pb.UpdateNotificationSubscriptionRequest) (result *pb.CdnNotificationSubscription, err error) {
	if req == nil || req.Data == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	kind, err := biz.NotificationType(req.MessageType)
	if err != nil {
		return nil, err
	}
	if req.Data.MessageType != pb.MessageType_MESSAGE_TYPE_UNSPECIFIED && req.Data.MessageType != req.MessageType {
		return nil, biz.CustomerError("INVALID_MESSAGE_TYPE")
	}
	fields, err := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), "email_enabled", "sms_enabled")
	if err != nil {
		return nil, err
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if err := r.lock(ctx, tx, fmt.Sprintf("subscription:%d:%s", uid, kind)); err != nil {
			return err
		}
		row, e := r.subscriptionRow(ctx, tx.Client(), uid, kind)
		if e != nil {
			return e
		}
		if row.Revision != req.Revision {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		if _, _, e = r.notificationContact(ctx, tx.Client(), uid, "EMAIL"); e != nil {
			return e
		}
		update := tx.NotificationSubscription.UpdateOneID(row.ID).AddRevision(1)
		if fields["email_enabled"] {
			update.SetEmailEnabled(req.Data.EmailEnabled)
			if row.EmailEnabled != req.Data.EmailEnabled {
				update.AddEmailGeneration(1)
			}
		}
		if fields["sms_enabled"] {
			update.SetSmsEnabled(req.Data.SmsEnabled)
			if row.SmsEnabled != req.Data.SmsEnabled {
				update.AddSmsGeneration(1)
			}
		}
		row, e = update.Save(ctx)
		if e != nil {
			return e
		}
		result, e = r.subscriptionDTO(ctx, tx.Client(), row)
		return e
	})
	return result, err
}
