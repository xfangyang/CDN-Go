package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	legacy "cdn-go/api/gen/go/notification/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/notificationdelivery"
	"cdn-go/app/admin/service/internal/data/ent/notificationsubscription"
	"cdn-go/app/admin/service/internal/data/ent/notificationtask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	"context"
	"crypto/rand"
	"encoding/json"
	"entgo.io/ent/dialect/sql"
	"fmt"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	entFilter "github.com/tx7do/go-crud/entgo/filter"
	"google.golang.org/protobuf/types/known/timestamppb"
	"time"
)

const (
	systemNotificationKind = "CDN_NOTIFICATION"
	internalFanoutKind     = "INTERNAL_FANOUT"
	legacyNotificationKind = "LEGACY_NOTIFICATION"
)

type NotificationQueueResult struct {
	Queued bool
	TaskID uint64
	Reason string
}

func (r *SystemRepo) queueSystemPayload(ctx context.Context, tx *ent.Tx, key, kind string, payload biz.SystemPayload) (uint64, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	defer clear(raw)
	if r.secrets == nil {
		return 0, biz.CustomerError("MAIL_UNAVAILABLE")
	}
	sealed, err := r.secrets.Seal(biz.NotificationAAD(key), raw)
	if err != nil {
		return 0, err
	}
	row, err := tx.Outbox.Create().SetType(kind).SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Now()).Save(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// RecordNotificationTx is reusable by future business transactions. / 业务与通知意图由调用方同事务提交。
func (r *SystemRepo) RecordNotificationTx(ctx context.Context, tx *ent.Tx, event biz.NotificationSnapshot) (result NotificationQueueResult, err error) {
	if err = biz.ValidateNotification(event); err != nil {
		return result, err
	}
	if err = r.lock(ctx, tx, fmt.Sprintf("notification:%s:%d:%s", event.EventKey, event.UserID, event.Channel)); err != nil {
		return result, err
	}
	existing, e := tx.NotificationTask.Query().Where(notificationtask.EventKeyEQ(event.EventKey), notificationtask.UserIDEQ(event.UserID), notificationtask.ChannelEQ(event.Channel)).Only(ctx)
	if e == nil {
		return NotificationQueueResult{Queued: true, TaskID: existing.ID}, nil
	}
	if !ent.IsNotFound(e) {
		return result, e
	}
	row, err := r.subscriptionRow(ctx, tx.Client(), event.UserID, event.MessageType)
	if err != nil {
		return result, err
	}
	target, proof, err := r.notificationContact(ctx, tx.Client(), event.UserID, event.Channel)
	if err != nil {
		return result, err
	}
	configured, err := r.mailConfigured(ctx, tx.Client())
	if err != nil {
		return result, err
	}
	enabled, generation := row.EmailEnabled, row.EmailGeneration
	available := configured
	if event.Channel == "SMS" {
		enabled, generation, available = row.SmsEnabled, row.SmsGeneration, false
	}
	if reason := biz.DeliveryEligibility(enabled, target, proof != "", available); reason != "" {
		return NotificationQueueResult{Reason: reason}, nil
	}
	event.Target = target
	event.ContactProof = proof
	event.ConsentGeneration = generation
	key := fmt.Sprintf("notification:%s:%d:%s", event.EventKey, event.UserID, event.Channel)
	id, err := r.queueSystemPayload(ctx, tx, key, systemNotificationKind, biz.SystemPayload{Notification: event})
	if err != nil {
		return result, err
	}
	task, err := tx.NotificationTask.Create().SetEventKey(event.EventKey).SetUserID(event.UserID).SetMessageType(event.MessageType).SetChannel(event.Channel).SetTargetMasked(biz.MaskNotificationTarget(target)).SetTitle(event.Title).SetOutboxID(id).Save(ctx)
	if err == nil {
		result = NotificationQueueResult{Queued: true, TaskID: task.ID}
	}
	return result, err
}
func (r *SystemRepo) QueueNotification(ctx context.Context, event biz.NotificationSnapshot) (result NotificationQueueResult, err error) {
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		var e error
		result, e = r.RecordNotificationTx(ctx, tx, event)
		return e
	})
	return result, err
}
func (r *SystemRepo) mailConfigured(ctx context.Context, client *ent.Client) (bool, error) {
	row, err := client.CDNSetting.Query().Where(cdnsetting.SectionEQ("mail"), cdnsetting.KeyEQ("smtp")).Only(ctx)
	if err != nil {
		return false, err
	}
	cfg, err := mailDTO(row)
	return cfg != nil && cfg.Configured, err
}
func (r *SystemRepo) ClaimSystemNotification(ctx context.Context, now time.Time) (job *biz.SystemNotificationJob, err error) {
	for range 100 {
		found := false
		err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			q := tx.Outbox.Query().Where(outbox.TypeNEQ("MAIL"), outbox.Or(outbox.And(outbox.StatusIn(outbox.StatusPENDING, outbox.StatusRETRY), outbox.NextAttemptAtLTE(now)), outbox.And(outbox.StatusEQ(outbox.StatusRUNNING), outbox.LeaseUntilLTE(now)))).Order(ent.Asc(outbox.FieldID)).Limit(1)
			if r.driver == "postgres" {
				q.ForUpdate(sql.WithLockAction(sql.SkipLocked))
			}
			row, e := q.First(ctx)
			if ent.IsNotFound(e) {
				return nil
			}
			if e != nil {
				return e
			}
			found = true
			if row.FirstFailedAt != nil && !now.Before(row.FirstFailedAt.Add(24*time.Hour)) {
				return tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusFAILED).SetCompletedAt(now).ClearLeaseUntil().SetLastError("NOTIFICATION_RETRY_DEADLINE").Exec(ctx)
			}
			raw, e := r.secrets.Open(biz.NotificationAAD(row.EventKey), row.PayloadCiphertext)
			if e != nil {
				return e
			}
			defer clear(raw)
			payload := biz.SystemPayload{}
			if e = json.Unmarshal(raw, &payload); e != nil {
				return e
			}
			if row.Type == systemNotificationKind {
				reason, e := r.recheckNotification(ctx, tx.Client(), payload.Notification)
				if e != nil {
					return e
				}
				if reason != "" {
					return tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusCANCELLED).SetCompletedAt(now).ClearLeaseUntil().SetLastError(reason).AddRevision(1).Exec(ctx)
				}
			}
			if e = tx.Outbox.UpdateOneID(row.ID).SetStatus(outbox.StatusRUNNING).SetLeaseUntil(now.Add(time.Minute)).AddAttempts(1).AddRevision(1).Exec(ctx); e != nil {
				return e
			}
			job = &biz.SystemNotificationJob{ID: row.ID, Revision: row.Revision + 1, Kind: row.Type, Attempts: row.Attempts + 1, Payload: payload}
			return nil
		})
		if err != nil || job != nil || !found {
			return job, err
		}
	}
	return nil, nil
}
func (r *SystemRepo) recheckNotification(ctx context.Context, client *ent.Client, event biz.NotificationSnapshot) (string, error) {
	row, err := client.NotificationSubscription.Query().Where(notificationsubscription.UserIDEQ(event.UserID), notificationsubscription.MessageTypeEQ(notificationsubscription.MessageType(event.MessageType))).Only(ctx)
	if ent.IsNotFound(err) {
		return "SUBSCRIPTION_REVOKED", nil
	}
	if err != nil {
		return "", err
	}
	target, proof, err := r.notificationContact(ctx, client, event.UserID, event.Channel)
	if err != nil {
		return "", err
	}
	enabled, generation := row.EmailEnabled, row.EmailGeneration
	if event.Channel == "SMS" {
		enabled, generation = row.SmsEnabled, row.SmsGeneration
	}
	return biz.NotificationCancellation(event, enabled, target, proof, generation), nil
}
func (r *SystemRepo) RecheckSystemNotification(ctx context.Context, job *biz.SystemNotificationJob) (string, error) {
	if job == nil {
		return "", biz.CustomerError("INVALID_REQUEST")
	}
	if job.Kind != systemNotificationKind {
		return "", nil
	}
	return r.recheckNotification(ctx, r.client, job.Payload.Notification)
}
func (r *SystemRepo) FinishSystemNotification(ctx context.Context, job *biz.SystemNotificationJob, now time.Time, sendErr error, cancelReason string) error {
	if job == nil {
		return biz.CustomerError("INVALID_REQUEST")
	}
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		q := tx.Outbox.Query().Where(outbox.IDEQ(job.ID))
		if r.driver == "postgres" {
			q.ForUpdate()
		}
		row, err := q.Only(ctx)
		if err != nil {
			return err
		}
		if row.Status != outbox.StatusRUNNING || row.Revision != job.Revision {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		update := tx.Outbox.UpdateOneID(row.ID).ClearLeaseUntil().AddRevision(1)
		if cancelReason != "" {
			return update.SetStatus(outbox.StatusCANCELLED).SetCompletedAt(now).SetLastError(cancelReason).Exec(ctx)
		}
		if sendErr == nil {
			return update.SetStatus(outbox.StatusSUCCEEDED).SetCompletedAt(now).SetLastError("").Exec(ctx)
		}
		update.SetStatus(outbox.StatusRETRY).SetLastError("NOTIFICATION_DELIVERY_FAILED").SetNextAttemptAt(now.Add(biz.MailRetryDelay(row.Attempts)))
		if row.FirstFailedAt == nil {
			update.SetFirstFailedAt(now)
		} else if !now.Before(row.FirstFailedAt.Add(24 * time.Hour)) {
			update.SetStatus(outbox.StatusFAILED).SetCompletedAt(now)
		}
		return update.Exec(ctx)
	})
}
func notificationTaskDTO(row *ent.NotificationTask, state *ent.Outbox) *pb.CdnNotificationTask {
	d := &pb.CdnNotificationTask{Id: row.ID, EventKey: row.EventKey, MessageType: row.MessageType, Channel: row.Channel, TargetMasked: row.TargetMasked, Title: row.Title, Status: string(state.Status), Attempts: state.Attempts, NextAttemptAt: timestamppb.New(state.NextAttemptAt), LastError: state.LastError, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(state.UpdatedAt)}
	if row.UserID != nil {
		d.UserId = *row.UserID
	}
	if state.CompletedAt != nil {
		d.CompletedAt = timestamppb.New(*state.CompletedAt)
	}
	return d
}
func (r *SystemRepo) GetNotificationTask(ctx context.Context, id uint64) (*pb.CdnNotificationTask, error) {
	row, err := r.client.NotificationTask.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, biz.CustomerError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	state, err := r.client.Outbox.Get(ctx, row.OutboxID)
	if err != nil {
		return nil, err
	}
	return notificationTaskDTO(row, state), nil
}
func (r *SystemRepo) ListNotificationTasks(ctx context.Context, req *paging.PagingRequest) (*pb.ListNotificationTasksResponse, error) {
	fields := []string{"id", "user_id", "message_type", "channel", "status", "created_at"}
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: []string{"id", "created_at"}, UnsignedFields: map[string]int{"id": 64, "user_id": 64}}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	err = rewriteListConditions(checked.GetFilterExpr(), func(c *paging.FilterCondition) error {
		if c.Field != "status" {
			return nil
		}
		selectors, e := entFilter.NewStructuredFilter().BuildSelectors(&paging.FilterExpr{Type: paging.ExprType_AND, Conditions: []*paging.FilterCondition{c}})
		if e != nil {
			return e
		}
		ids, e := r.client.Outbox.Query().Modify(selectors...).IDs(ctx)
		if e != nil {
			return e
		}
		values := make([]string, len(ids))
		for i, id := range ids {
			values[i] = fmt.Sprint(id)
		}
		if len(values) == 0 {
			values = []string{"0"}
		}
		*c = paging.FilterCondition{Field: "outbox_id", Op: paging.Operator_IN, Values: values}
		return nil
	})
	if err != nil {
		return nil, err
	}
	repo := crud.NewRepository[ent.NotificationTaskQuery, ent.NotificationTaskSelect, ent.NotificationTaskCreate, ent.NotificationTaskCreateBulk, ent.NotificationTaskUpdate, ent.NotificationTaskUpdateOne, ent.NotificationTaskDelete, predicate.NotificationTask, pb.CdnNotificationTask, ent.NotificationTask](systemMapper[pb.CdnNotificationTask, ent.NotificationTask]())
	q := r.client.NotificationTask.Query().Order(ent.Desc(notificationtask.FieldID))
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	items := make([]*pb.CdnNotificationTask, 0, len(ret.Items))
	for _, d := range ret.Items {
		item, e := r.GetNotificationTask(ctx, d.Id)
		if e != nil {
			return nil, e
		}
		items = append(items, item)
	}
	return &pb.ListNotificationTasksResponse{Items: items, Total: ret.Total}, nil
}

// QueueLegacyNotification preserves the existing ledger identity while persisting the complete intent. / Redis 故障不丢通知。
func (r *SystemRepo) QueueLegacyNotification(ctx context.Context, req *legacy.SendDirectNotificationRequest, ch legacy.Channel) (uint32, error) {
	var id uint32
	err := r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		key := rand.Text()
		target := biz.MaskNotificationTarget(req.GetTarget())
		if ch == legacy.Channel_INTERNAL {
			target = req.GetTarget()
		}
		row, e := tx.NotificationDelivery.Create().SetEventType(notificationdelivery.EventType(req.GetEventType().String())).SetChannel(notificationdelivery.Channel(ch.String())).SetNillableChannelID(req.ChannelId).SetNillableRecipientUserID(req.RecipientUserId).SetNillableRelatedID(req.RelatedId).SetRequestID(key).SetTarget(target).SetStatus(notificationdelivery.StatusSending).SetNillableCreatedBy(req.OperatorUserId).Save(appViewer.NewSystemViewerContext(ctx))
		if e != nil {
			return e
		}
		id = row.ID
		req.Channel = &ch
		outboxID, e := r.queueSystemPayload(ctx, tx, "legacy:"+key, legacyNotificationKind, biz.SystemPayload{Legacy: req, DeliveryID: id})
		if e != nil {
			return e
		}
		create := tx.NotificationTask.Create().SetEventKey("legacy:" + key).SetMessageType(req.GetEventType().String()).SetChannel(ch.String()).SetTargetMasked(target).SetTitle(req.GetTitle()).SetOutboxID(outboxID)
		if req.GetRecipientUserId() != 0 {
			create.SetUserID(uint64(req.GetRecipientUserId()))
		}
		return create.Exec(ctx)
	})
	return id, err
}
