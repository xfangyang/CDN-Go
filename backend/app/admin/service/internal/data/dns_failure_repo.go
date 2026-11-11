package data

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsreconcileaction"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/systemtask"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

// ListDNSFailures derives lifecycle fields from the same outbox, including orphan jobs.
func (r *DNSRepo) ListDNSFailures(ctx context.Context, q *paging.PagingRequest) (*pb.ListDNSFailuresResponse, error) {
	checked, e := listquery.Prepare(q, listquery.Policy{FilterFields: []string{"id", "status"}, SortFields: []string{"id", "created_at"}, UnsignedFields: map[string]int{"id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	recoverable, e := r.Nodes.client.DNSReconcileAction.Query().Where(dnsreconcileaction.StateIDEQ(0), dnsreconcileaction.IntentStartedEQ(true), dnsreconcileaction.ReadbackConfirmedEQ(false), dnsreconcileaction.ActionIn("DELETE", "VERIFY_DELETE")).All(ctx)
	if e != nil {
		return nil, e
	}
	ids := []string{"0"}
	for _, a := range recoverable {
		ids = append(ids, strconv.FormatUint(a.OutboxID, 10))
	}
	statuses := &paging.FilterExpr{Type: paging.ExprType_OR, Groups: []*paging.FilterExpr{{Type: paging.ExprType_AND, Conditions: []*paging.FilterCondition{{Field: "status", Op: paging.Operator_IN, Values: []string{"FAILED", "RETRY"}}}}, {Type: paging.ExprType_AND, Conditions: []*paging.FilterCondition{{Field: "status", Op: paging.Operator_EQ, ValueOneof: &paging.FilterCondition_Value{Value: "CANCELLED"}}, {Field: "id", Op: paging.Operator_IN, Values: ids}}}}}
	expr := &paging.FilterExpr{Type: paging.ExprType_AND, Groups: []*paging.FilterExpr{statuses}}
	if checked.GetFilterExpr() != nil && (len(checked.GetFilterExpr().Conditions) > 0 || len(checked.GetFilterExpr().Groups) > 0) {
		expr.Groups = append(expr.Groups, checked.GetFilterExpr())
	}
	checked.FilteringType = &paging.PagingRequest_FilterExpr{FilterExpr: expr}
	ctx = appViewer.NewSystemViewerContext(ctx)
	tasks, e := r.System.listSystemTasks(ctx, checked, systemtask.Or(systemtask.TypeEQ(biz.DNSRecordTaskType),
		systemtask.And(systemtask.TypeEQ(biz.PackageDNSJob), systemtask.HasOutboxWith(outbox.FirstFailedAtNotNil()))))
	if e != nil {
		return nil, e
	}
	result := &pb.ListDNSFailuresResponse{Items: []*pb.DNSFailure{}, Total: tasks.Total}
	for _, job := range tasks.Items {
		d := &pb.DNSFailure{Task: job}
		if job.Type == biz.PackageDNSJob {
			if e := r.describePackageDNSFailure(ctx, d); e != nil {
				return nil, e
			}
			result.Items = append(result.Items, d)
			continue
		}
		t, e := r.Nodes.client.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(job.Id)).Only(ctx)
		if e == nil {
			s, e := r.Nodes.client.DNSRecordState.Get(ctx, t.StateID)
			if e != nil {
				return nil, e
			}
			d.RootDomainId = t.RootDomainIDSnapshot
			d.StateId = t.StateID
			d.Fqdn = t.Fqdn
			d.Operation = string(t.Operation)
			d.Generation = t.Generation
			d.ReadbackGeneration = s.ReadbackGeneration
			d.RecordError = s.LastError
			d.Retryable = s.DesiredGeneration == t.Generation && s.TaskID == job.Id && s.ReadbackGeneration != s.DesiredGeneration
			if d.Retryable && s.Kind == "PACKAGE_CNAME" {
				var want dnsprovider.Record
				if e = json.Unmarshal(s.DesiredJSON, &want); e != nil {
					return nil, e
				}
				blocked, e := packageCNAMEAdmission(r.checkPackageCNAMEWrite(ctx, r.Nodes.client, s, want, string(s.Operation), nil))
				if e != nil {
					return nil, e
				}
				if blocked != "" {
					d.Retryable = s.IntentGeneration != 0
					d.RecoveryOnly = d.Retryable
					if d.RecordError == "" {
						d.RecordError = blocked
					}
				}
			}
		} else if ent.IsNotFound(e) {
			a, e := r.Nodes.client.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(job.Id)).Only(ctx)
			if e != nil {
				return nil, e
			}
			d.RootDomainId = a.RootDomainID
			d.Fqdn = a.Fqdn
			d.Operation = "ORPHAN_DELETE"
			successor, e := r.Nodes.client.Outbox.Query().Where(outbox.EventKeyEQ("dns-orphan-retry:" + strconv.FormatUint(job.Id, 10))).Exist(ctx)
			if e != nil {
				return nil, e
			}
			d.Retryable = !a.ReadbackConfirmed && !successor
			d.RecoveryOnly = a.IntentStarted || a.Action == "VERIFY_DELETE"
		} else {
			return nil, e
		}
		result.Items = append(result.Items, d)
	}
	return result, nil
}

// Retry never reopens a terminal outbox. Manual retry creates a new generation/job;
// unresolved native effects and explicit approvals remain attached and cannot be erased.
func (r *DNSRepo) RetryDNSFailure(ctx context.Context, q *pb.RetryDNSFailureRequest) (*pb.CdnSystemTask, error) {
	if q == nil || !biz.ValidNodeID(q.Id) || q.Revision == 0 {
		return nil, biz.DNSError("INVALID_CONFIRMATION")
	}
	var next uint64
	err := r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		o, e := taskRowLock(r.System.CustomerRepo, ctx, tx, q.Id)
		if e != nil {
			return e
		}
		if o.Type == biz.PackageDNSJob {
			next, e = r.retryPackageDNSFailureTx(ctx, tx, o, q.Revision)
			return e
		}
		if o.Type != biz.DNSRecordTaskType || o.Revision != q.Revision || !slices.Contains([]outbox.Status{outbox.StatusRETRY, outbox.StatusFAILED, outbox.StatusCANCELLED}, o.Status) {
			return biz.DNSError("CONFLICT_REVISION")
		}
		t, e := tx.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(o.ID)).Only(ctx)
		if e != nil && !ent.IsNotFound(e) {
			return e
		}
		var s *ent.DNSRecordState
		if t != nil {
			if o.Status == outbox.StatusCANCELLED {
				return biz.DNSError("CONFLICT_REVISION")
			}
			s, e = tx.DNSRecordState.Get(ctx, t.StateID)
			if e != nil {
				return e
			}
			if s.TaskID != o.ID || s.DesiredGeneration != t.Generation {
				return biz.DNSError("TARGET_CHANGED")
			}
			if s.Kind == "PACKAGE_CNAME" && s.IntentGeneration == 0 {
				var want dnsprovider.Record
				if e = json.Unmarshal(s.DesiredJSON, &want); e != nil {
					return e
				}
				if blocked, e := packageCNAMEAdmission(r.checkPackageCNAMEWrite(ctx, tx.Client(), s, want, string(s.Operation), nil)); e != nil {
					return e
				} else if blocked != "" {
					return kerrors.Conflict(blocked, "套餐解析当前不允许写入")
				}
			}
		}
		a, e := tx.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(o.ID)).Only(ctx)
		if e != nil && !ent.IsNotFound(e) {
			return e
		}
		if o.Status == outbox.StatusCANCELLED && (a == nil || a.StateID != 0 || !a.IntentStarted || a.ReadbackConfirmed || !slices.Contains([]string{"DELETE", "VERIFY_DELETE"}, a.Action)) {
			return biz.DNSError("CONFLICT_REVISION")
		}
		if o.Status == outbox.StatusRETRY {
			next = o.ID
			return tx.Outbox.UpdateOne(o).SetNextAttemptAt(r.Nodes.Now()).AddRevision(1).Exec(ctx)
		}
		if s != nil {
			var want dnsprovider.Record
			if e = json.Unmarshal(s.DesiredJSON, &want); e != nil {
				return e
			}
			if a != nil && s.IntentGeneration == 0 {
				account, e := dnsAccountRow(ctx, tx.Client(), s.DNSAccountID)
				if e != nil {
					return e
				}
				p, e := r.provider(account)
				if e != nil {
					return e
				}
				if _, e = r.prepareReconcileWrite(ctx, tx.Client(), s, p, dnsTarget(t), want, o.ID); e != nil {
					return e
				}
			}
			meta, e := tx.SystemTask.Get(ctx, o.ID)
			if e != nil {
				return e
			}
			updated, e := r.EnqueueTx(ctx, tx, biz.DNSDesired{Key: s.RecordKey, Kind: string(s.Kind), Operation: string(s.Operation), RootDomainID: s.RootDomainID, Record: want, NodeIDs: t.NodeIds, NodeIPIDs: t.NodeIPIds, DependsOn: meta.DependsOn, Force: true})
			if e != nil {
				return e
			}
			next = updated.TaskID
		} else {
			if a == nil || a.ReadbackConfirmed {
				return biz.DNSError("TARGET_CHANGED")
			}
			// One immutable retry successor per failed orphan task.
			key := "dns-orphan-retry:" + strconv.FormatUint(o.ID, 10)
			exists, e := tx.Outbox.Query().Where(outbox.EventKeyEQ(key)).Exist(ctx)
			if e != nil {
				return e
			}
			if exists {
				return biz.DNSError("TARGET_CHANGED")
			}
			sealed, e := r.Secrets.Seal(biz.NotificationAAD(key), []byte(`{"orphan":true}`))
			if e != nil {
				return e
			}
			job, e := tx.Outbox.Create().SetType(biz.DNSRecordTaskType).SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Nodes.Now()).Save(ctx)
			if e != nil {
				return e
			}
			next = job.ID
			if e = RecordSystemTaskTx(ctx, tx, job, biz.TaskOptions{Name: "DNS 孤儿对象删除重试", ResourceType: "dns_orphan", ResourceID: a.Fqdn}); e != nil {
				return e
			}
		}
		if a != nil {
			var snap biz.DNSReconcileSnapshot
			if e = json.Unmarshal(a.ApprovalJSON, &snap); e != nil {
				return e
			}
			if s != nil {
				snap.Generation = s.DesiredGeneration
			}
			raw, e := json.Marshal(snap)
			if e != nil {
				return e
			}
			action := a.Action
			if s == nil && a.IntentStarted {
				action = "VERIFY_DELETE"
			}
			_, e = tx.DNSReconcileAction.Create().SetOutboxID(next).SetRootDomainID(a.RootDomainID).SetDNSAccountID(a.DNSAccountID).SetStateID(a.StateID).SetAction(action).SetFqdn(a.Fqdn).SetObjectDigest(a.ObjectDigest).SetApprovalJSON(raw).SetActorID(a.ActorID).SetIntentStarted(a.IntentStarted).Save(ctx)
			return e
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.System.GetSystemTask(appViewer.NewSystemViewerContext(ctx), next)
}
