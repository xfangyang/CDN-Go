package data

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsreconcileaction"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type dnsReconcileRow struct {
	item     *pb.DNSReconcileItem
	snapshot biz.DNSReconcileSnapshot
}

// R-DNS-02: this method performs database/provider reads only, including all native pages.
func (r *DNSRepo) reconcileRows(ctx context.Context, c *ent.Client, rootID uint64) ([]dnsReconcileRow, error) {
	root, err := dnsRootRow(ctx, c, rootID)
	if err != nil {
		return nil, err
	}
	a, err := dnsAccountRow(ctx, c, root.DNSAccountID)
	if err != nil {
		return nil, err
	}
	p, err := r.provider(a)
	if err != nil {
		return nil, err
	}
	z := dnsprovider.Zone{Provider: a.Provider, ID: root.ZoneID, Name: root.Domain}
	got, err := p.FindZone(ctx, root.Domain)
	if err != nil {
		return nil, dnsProviderFailure(err)
	}
	if got != z {
		return nil, biz.DNSError("TARGET_CHANGED")
	}
	actual, err := p.ListRecords(ctx, z, dnsprovider.RecordFilter{})
	if err != nil {
		return nil, dnsProviderFailure(err)
	}
	states, err := c.DNSRecordState.Query().Where(dnsrecordstate.RootDomainIDEQ(rootID)).Order(ent.Asc(dnsrecordstate.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	approvals, err := c.DNSReconcileAction.Query().Where(dnsreconcileaction.RootDomainIDEQ(rootID), dnsreconcileaction.ActionIn("DELETE", "VERIFY_DELETE"), dnsreconcileaction.ReadbackConfirmedEQ(false)).All(ctx)
	if err != nil {
		return nil, err
	}
	byName := map[string][]dnsprovider.Record{}
	for _, rec := range actual {
		if rec.ZoneID != z.ID || rec.Name != z.Name && !strings.HasSuffix(rec.Name, "."+z.Name) {
			return nil, biz.DNSError("TARGET_CHANGED")
		}
		byName[rec.Name] = append(byName[rec.Name], rec)
	}
	result := []dnsReconcileRow{}
	referenced := map[string]bool{}
	names, err := c.UserPackage.Query().Where(userpackage.RootDomainIDEQ(rootID)).Select(userpackage.FieldCnameFqdn).Strings(ctx)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		referenced[name] = true
	}
	ownedByName := map[string][]string{}
	for _, s := range states {
		if s.ProviderRecordID != "" {
			ownedByName[s.Fqdn] = append(ownedByName[s.Fqdn], s.ProviderRecordID)
		}
	}
	appendRow := func(key string, s biz.DNSReconcileSnapshot) error {
		class, action, blocked := biz.DNSReconcileAdmission(s, s.SameName)
		digest, e := biz.DNSReconcileDigest(s)
		if e != nil {
			return e
		}
		want, e := json.Marshal(biz.DNSCanonicalRecord(s.Desired))
		if e != nil {
			return e
		}
		current, e := json.Marshal(s.SameName)
		if e != nil {
			return e
		}
		item := &pb.DNSReconcileItem{RowKey: key, Classification: class, RootDomainId: rootID, StateId: s.StateID, Provider: z.Provider, ZoneId: z.ID, Fqdn: s.Desired.Name, ProviderRecordId: s.BoundID, Generation: s.Generation, ActualJson: string(current), DesiredJson: string(want), ObjectDigest: digest, AllowedAction: action, BlockedReason: blocked}
		if s.StateID == 0 {
			item.Fqdn = s.Actual.Name
			item.ProviderRecordId = s.Actual.ID
			item.DesiredJson = ""
			for _, approval := range approvals {
				var saved biz.DNSReconcileSnapshot
				if e = json.Unmarshal(approval.ApprovalJSON, &saved); e != nil {
					return e
				}
				if saved.Actual == nil || saved.Actual.ID != s.Actual.ID {
					continue
				}
				job, e := c.Outbox.Get(ctx, approval.OutboxID)
				if e != nil {
					return e
				}
				if approval.IntentStarted {
					item.AllowedAction = ""
					item.BlockedReason = "UNRESOLVED_INTENT"
				} else if !biz.TaskTerminal(string(job.Status)) {
					item.AllowedAction = ""
					item.BlockedReason = "PENDING_REMOVAL"
				}
			}
		}
		result = append(result, dnsReconcileRow{item: item, snapshot: s})
		return nil
	}
	for _, s := range states {
		// Fully withdrawn history is not a live reference or a fabricated expectation.
		if s.Operation == "DELETE" && s.ReadbackGeneration == s.DesiredGeneration && s.ProviderRecordID == "" && s.IntentGeneration == 0 {
			continue
		}
		if s.DNSAccountID != a.ID || s.Provider != z.Provider || s.ZoneID != z.ID || s.ZoneName != z.Name {
			return nil, biz.DNSError("TARGET_CHANGED")
		}
		var want dnsprovider.Record
		if err = json.Unmarshal(s.DesiredJSON, &want); err != nil {
			return nil, err
		}
		snap := biz.DNSReconcileSnapshot{Target: biz.DNSTarget{AccountID: a.ID, RootDomainID: rootID, Zone: z}, CredentialRevision: a.CredentialRevision, StateID: s.ID, Generation: s.DesiredGeneration, OriginalGeneration: s.DesiredGeneration, IntentGeneration: s.IntentGeneration, Operation: string(s.Operation), BoundID: s.ProviderRecordID, Desired: want, SameName: byName[s.Fqdn], OwnedIDs: ownedByName[s.Fqdn]}
		for i := range snap.SameName {
			if snap.SameName[i].ID == s.ProviderRecordID && s.ProviderRecordID != "" {
				if snap.Actual != nil {
					return nil, biz.DNSError("FOREIGN_RECORD")
				}
				rec := snap.SameName[i]
				snap.Actual = &rec
			}
		}
		referenced[s.Fqdn] = true
		if err = appendRow("state:"+strconv.FormatUint(s.ID, 10), snap); err != nil {
			return nil, err
		}
		item := result[len(result)-1].item
		if item.AllowedAction == "ADD" || item.AllowedAction == "UPDATE" {
			blocked, err := packageCNAMEAdmission(r.checkPackageCNAMEWrite(ctx, c, s, want, "UPSERT", nil))
			if err != nil {
				return nil, err
			}
			if blocked != "" {
				item.AllowedAction = ""
				item.BlockedReason = blocked
			}
		}
	}
	slices.SortFunc(actual, func(a, b dnsprovider.Record) int { return strings.Compare(a.Name+"\x00"+a.ID, b.Name+"\x00"+b.ID) })
	for _, rec := range actual {
		if referenced[rec.Name] || rec.Type != "A" && rec.Type != "CNAME" {
			continue
		}
		obj := rec
		snap := biz.DNSReconcileSnapshot{Target: biz.DNSTarget{AccountID: a.ID, RootDomainID: rootID, Zone: z}, CredentialRevision: a.CredentialRevision, Actual: &obj, SameName: byName[rec.Name]}
		if err = appendRow("orphan:"+rec.ID, snap); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (r *DNSRepo) ListReconcile(ctx context.Context, q *paging.PagingRequest) (*pb.ListDNSReconcileResponse, error) {
	checked, err := listquery.Prepare(q, listquery.Policy{FilterFields: []string{"root_domain_id"}, UnsignedFields: map[string]int{"root_domain_id": 64}}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	var root uint64
	err = rewriteListConditions(checked.GetFilterExpr(), func(c *paging.FilterCondition) error {
		if c.Field != "root_domain_id" || c.Op != paging.Operator_EQ || root != 0 {
			return biz.DNSError("INVALID_ROOT_FILTER")
		}
		id, e := strconv.ParseUint(c.GetValue(), 10, 64)
		if e != nil || !biz.ValidNodeID(id) {
			return biz.DNSError("INVALID_ROOT_FILTER")
		}
		root = id
		return nil
	})
	if err != nil {
		return nil, err
	}
	if root == 0 {
		return nil, biz.DNSError("INVALID_ROOT_FILTER")
	}
	rows, err := r.reconcileRows(appViewer.NewSystemViewerContext(ctx), r.Nodes.client, root)
	if err != nil {
		return nil, err
	}
	result := &pb.ListDNSReconcileResponse{Items: []*pb.DNSReconcileItem{}, Total: uint64(len(rows))}
	start, end := 0, len(rows)
	if !checked.GetNoPaging() {
		start = min(len(rows), int(uint64(checked.GetPage()-1)*uint64(checked.GetPageSize())))
		end = min(len(rows), start+int(checked.GetPageSize()))
	}
	for _, row := range rows[start:end] {
		result.Items = append(result.Items, row.item)
	}
	return result, nil
}

// ApplyReconcile validates a fresh read under the inventory/licence fence and only enqueues.
func (r *DNSRepo) ApplyReconcile(ctx context.Context, q *pb.ApplyDNSReconcileRequest, actor uint32) (*pb.CdnSystemTask, error) {
	if q == nil || !q.Confirmed || actor == 0 || len(q.ObjectDigest) != 64 || !slices.Contains([]string{"ADD", "UPDATE", "DELETE"}, q.Action) {
		return nil, biz.DNSError("INVALID_CONFIRMATION")
	}
	var jobID uint64
	err := r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		rows, e := r.reconcileRows(ctx, tx.Client(), q.RootDomainId)
		if e != nil {
			return e
		}
		var selected *dnsReconcileRow
		for i := range rows {
			if rows[i].item.RowKey == q.RowKey {
				if selected != nil {
					return biz.DNSError("FOREIGN_RECORD")
				}
				selected = &rows[i]
			}
		}
		if selected == nil || selected.item.ObjectDigest != q.ObjectDigest {
			return biz.DNSError("TARGET_CHANGED")
		}
		if selected.item.AllowedAction != q.Action {
			return biz.DNSError("FOREIGN_RECORD")
		}
		snap := selected.snapshot
		if snap.StateID != 0 {
			s, e := tx.DNSRecordState.Get(ctx, snap.StateID)
			if e != nil {
				return e
			}
			if blocked, e := packageCNAMEAdmission(r.checkPackageCNAMEWrite(ctx, tx.Client(), s, snap.Desired, "UPSERT", nil)); e != nil {
				return e
			} else if blocked != "" {
				return kerrors.Conflict(blocked, "套餐解析当前不允许写入")
			}
			last, e := tx.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(s.TaskID)).Only(ctx)
			if e != nil {
				return e
			}
			meta, e := tx.SystemTask.Get(ctx, s.TaskID)
			if e != nil {
				return e
			}
			if q.Action == "ADD" {
				// Exact absence permits replacement of a vanished old ID, never an unresolved intent.
				if e = tx.DNSRecordState.UpdateOne(s).SetProviderRecordID("").ClearAppliedJSON().Exec(ctx); e != nil {
					return e
				}
			}
			s, e = r.EnqueueTx(ctx, tx, biz.DNSDesired{Key: s.RecordKey, Kind: string(s.Kind), Operation: "UPSERT", RootDomainID: s.RootDomainID, Record: snap.Desired, NodeIDs: last.NodeIds, NodeIPIDs: last.NodeIPIds, DependsOn: meta.DependsOn, Force: true})
			if e != nil {
				return e
			}
			jobID = s.TaskID
		} else {
			// A deletion approval is not a long-lived managed state or an orphan claim.
			count, e := tx.DNSReconcileAction.Query().Where(dnsreconcileaction.ObjectDigestEQ(q.ObjectDigest)).Count(ctx)
			if e != nil {
				return e
			}
			key := "dns-orphan:" + q.ObjectDigest + ":" + strconv.Itoa(count)
			sealed, e := r.Secrets.Seal(biz.NotificationAAD(key), []byte(`{"orphan":true}`))
			if e != nil {
				return e
			}
			job, e := tx.Outbox.Create().SetType(biz.DNSRecordTaskType).SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Nodes.Now()).Save(ctx)
			if e != nil {
				return e
			}
			jobID = job.ID
			if e = RecordSystemTaskTx(ctx, tx, job, biz.TaskOptions{Name: "DNS 孤儿对象删除", ResourceType: "dns_orphan", ResourceID: q.RowKey}); e != nil {
				return e
			}
		}
		raw, e := json.Marshal(snap)
		if e != nil {
			return e
		}
		_, e = tx.DNSReconcileAction.Create().SetOutboxID(jobID).SetRootDomainID(q.RootDomainId).SetDNSAccountID(snap.Target.AccountID).SetStateID(snap.StateID).SetAction(q.Action).SetFqdn(selected.item.Fqdn).SetObjectDigest(q.ObjectDigest).SetApprovalJSON(raw).SetActorID(actor).Save(ctx)
		return e
	})
	if err != nil {
		return nil, err
	}
	return r.System.GetSystemTask(appViewer.NewSystemViewerContext(ctx), jobID)
}

// Reconcile approval is checked again at both actual write fences; ordinary tasks retain old guards.
func (r *DNSRepo) prepareReconcileWrite(ctx context.Context, c *ent.Client, s *ent.DNSRecordState, p dnsprovider.Provider, z dnsprovider.Zone, want dnsprovider.Record, jobID uint64) (bool, error) {
	a, err := c.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(jobID)).Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	var snap biz.DNSReconcileSnapshot
	if err = json.Unmarshal(a.ApprovalJSON, &snap); err != nil {
		return true, err
	}
	account, err := dnsAccountRow(ctx, c, a.DNSAccountID)
	if err != nil {
		return true, err
	}
	if s.ID != snap.StateID || s.DesiredGeneration != snap.Generation+1 || s.IntentGeneration != 0 && s.IntentGeneration != s.DesiredGeneration || account.CredentialRevision != snap.CredentialRevision || z != snap.Target.Zone || !biz.DNSRecordEqual(want, snap.Desired) {
		return true, biz.DNSError("TARGET_CHANGED")
	}
	rows, err := p.ListRecords(ctx, z, dnsprovider.RecordFilter{Name: s.Fqdn})
	if err != nil {
		return true, dnsProviderFailure(err)
	}
	if a.Action == "ADD" {
		if len(rows) != 0 || s.ProviderRecordID != "" {
			return true, biz.DNSError("FOREIGN_RECORD")
		}
		return true, nil
	}
	if a.Action != "UPDATE" || snap.Actual == nil || snap.BoundID == "" || s.ProviderRecordID != snap.BoundID {
		return true, biz.DNSError("FOREIGN_RECORD")
	}
	actual, err := exactDNSRecord(ctx, p, z, snap.BoundID)
	if err != nil {
		return true, err
	}
	if actual == nil || !dnsNativeEqual(*actual, *snap.Actual) {
		return true, biz.DNSError("TARGET_CHANGED")
	}
	current := snap
	current.Actual = actual
	current.SameName = rows
	owners, err := c.DNSRecordState.Query().Where(dnsrecordstate.RootDomainIDEQ(s.RootDomainID), dnsrecordstate.FqdnEQ(s.Fqdn), dnsrecordstate.ProviderRecordIDNEQ("")).All(ctx)
	if err != nil {
		return true, err
	}
	current.OwnedIDs = nil
	for _, owner := range owners {
		current.OwnedIDs = append(current.OwnedIDs, owner.ProviderRecordID)
	}
	before, err := biz.DNSReconcileDigest(snap)
	if err != nil {
		return true, err
	}
	now, err := biz.DNSReconcileDigest(current)
	if err != nil {
		return true, err
	}
	if before != now {
		return true, biz.DNSError("TARGET_CHANGED")
	}
	return true, nil
}

func dnsNativeEqual(a, b dnsprovider.Record) bool {
	a = biz.DNSCanonicalRecord(a)
	b = biz.DNSCanonicalRecord(b)
	x, e := json.Marshal(a)
	if e != nil {
		return false
	}
	y, e := json.Marshal(b)
	return e == nil && string(x) == string(y)
}

// executeOrphan persists intent before deletion, then retries only exact readback.
func (r *DNSRepo) executeOrphan(ctx context.Context, job *biz.TaskJob) error {
	var effectErr error
	needsWrite := false
	attempted := false
	err := r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		a, e := tx.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(job.ID)).Only(ctx)
		if e != nil {
			return e
		}
		var snap biz.DNSReconcileSnapshot
		if e = json.Unmarshal(a.ApprovalJSON, &snap); e != nil {
			return e
		}
		o, e := tx.Outbox.Get(ctx, job.ID)
		if e != nil {
			return e
		}
		if o.Status != outbox.StatusRUNNING || o.Revision != job.Revision || o.LeaseUntil == nil || !r.Nodes.Now().Before(*o.LeaseUntil) {
			return biz.DNSError("TASK_LEASE_LOST")
		}
		meta, e := tx.SystemTask.Get(ctx, job.ID)
		if e != nil {
			return e
		}
		if meta.CancelRequestedAt != nil {
			return &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
		}
		if !slices.Contains([]string{"DELETE", "VERIFY_DELETE"}, a.Action) || snap.StateID != 0 || snap.Actual == nil {
			return biz.DNSError("INVALID_CONFIRMATION")
		}
		account, e := dnsAccountRow(ctx, tx.Client(), a.DNSAccountID)
		if e != nil {
			return e
		}
		root, e := dnsRootRow(ctx, tx.Client(), a.RootDomainID)
		if e != nil {
			return e
		}
		if root.Domain != snap.Target.Zone.Name || root.ZoneID != snap.Target.Zone.ID || root.DNSAccountID != account.ID || account.Provider != snap.Target.Zone.Provider {
			return biz.DNSError("TARGET_CHANGED")
		}
		if a.ReadbackConfirmed {
			return nil
		}
		readCtx, cancel := context.WithDeadline(ctx, *o.LeaseUntil)
		defer cancel()
		p, e := r.provider(account)
		if e != nil {
			return e
		}
		if a.IntentStarted {
			actual, e := exactDNSRecord(readCtx, p, snap.Target.Zone, snap.Actual.ID)
			if e != nil {
				return e
			}
			if actual != nil {
				return biz.DNSError("READBACK_PENDING")
			}
			// Retry successors share this exact known-ID deletion fact. Resolving it
			// releases earlier terminal receipts too, without reopening any outbox.
			return tx.DNSReconcileAction.Update().Where(dnsreconcileaction.ObjectDigestEQ(a.ObjectDigest), dnsreconcileaction.RootDomainIDEQ(a.RootDomainID), dnsreconcileaction.DNSAccountIDEQ(a.DNSAccountID), dnsreconcileaction.ActionIn("DELETE", "VERIFY_DELETE"), dnsreconcileaction.IntentStartedEQ(true)).SetReadbackConfirmed(true).Exec(ctx)
		}
		// Persisted VERIFY_DELETE successors are structurally read-only at the provider.
		if a.Action == "VERIFY_DELETE" {
			return biz.DNSError("READBACK_PENDING")
		}
		if account.CredentialRevision != snap.CredentialRevision {
			return biz.DNSError("TARGET_CHANGED")
		}
		rows, e := r.reconcileRows(readCtx, tx.Client(), a.RootDomainID)
		if e != nil {
			return e
		}
		found := false
		for _, row := range rows {
			_, action, _ := biz.DNSReconcileAdmission(row.snapshot, row.snapshot.SameName)
			if row.item.RowKey == "orphan:"+snap.Actual.ID && row.item.ObjectDigest == a.ObjectDigest && action == "DELETE" {
				found = true
			}
		}
		if !found {
			return &biz.TaskCancellation{Reason: "DNS_RECONCILE_SNAPSHOT_CHANGED"}
		}
		// Commit intent in its own transaction before an external effect.
		e = tx.DNSReconcileAction.UpdateOne(a).SetIntentStarted(true).Exec(ctx)
		needsWrite = e == nil
		return e
	})
	if err != nil {
		if needsWrite {
			err = errors.Join(err, r.clearDNSNoEffectReceipt(ctx, job))
		}
		return err
	}
	if !needsWrite {
		return nil
	}
	// A subsequent transaction rechecks permission, cancellation, snapshot and exact uniqueness.
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		a, e := tx.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(job.ID)).Only(ctx)
		if e != nil {
			return e
		}
		if a.ReadbackConfirmed {
			return nil
		}
		var snap biz.DNSReconcileSnapshot
		if e = json.Unmarshal(a.ApprovalJSON, &snap); e != nil {
			return e
		}
		o, e := tx.Outbox.Get(ctx, job.ID)
		if e != nil {
			return e
		}
		meta, e := tx.SystemTask.Get(ctx, job.ID)
		if e != nil {
			return e
		}
		abort := func(reason error) error {
			if slices.Contains([]string{"DNS_TARGET_CHANGED", "DNS_FOREIGN_RECORD"}, kerrors.Reason(reason)) {
				reason = &biz.TaskCancellation{Reason: "DNS_RECONCILE_SNAPSHOT_CHANGED"}
			}
			effectErr = reason
			return tx.DNSReconcileAction.UpdateOne(a).SetIntentStarted(false).Exec(ctx)
		}
		if o.Status != outbox.StatusRUNNING || o.Revision != job.Revision {
			return biz.DNSError("TASK_LEASE_LOST")
		}
		if o.LeaseUntil == nil || !r.Nodes.Now().Before(*o.LeaseUntil) {
			return abort(biz.DNSError("TASK_LEASE_LOST"))
		}
		if meta.CancelRequestedAt != nil {
			return abort(&biz.TaskCancellation{Reason: "TASK_CANCELLED"})
		}
		rows, e := r.reconcileRows(ctx, tx.Client(), a.RootDomainID)
		if e != nil {
			return abort(e)
		}
		found := false
		for _, row := range rows {
			_, action, _ := biz.DNSReconcileAdmission(row.snapshot, row.snapshot.SameName)
			if row.item.RowKey == "orphan:"+snap.Actual.ID && row.item.ObjectDigest == a.ObjectDigest && action == "DELETE" {
				found = true
			}
		}
		if !found {
			return abort(biz.DNSError("TARGET_CHANGED"))
		}
		account, e := dnsAccountRow(ctx, tx.Client(), a.DNSAccountID)
		if e != nil {
			return abort(e)
		}
		p, e := r.provider(account)
		if e != nil {
			return abort(e)
		}
		effectCtx, cancel := context.WithDeadline(ctx, *o.LeaseUntil)
		defer cancel()
		attempted = true
		effectErr = p.DeleteRecord(effectCtx, snap.Target.Zone, snap.Actual.ID)
		if effectErr != nil {
			var native *dnsprovider.Error
			if errors.As(effectErr, &native) && !native.Uncertain {
				return tx.DNSReconcileAction.UpdateOne(a).SetIntentStarted(false).Exec(ctx)
			}
		}
		return nil
	})
	if err != nil {
		if !attempted {
			err = errors.Join(err, r.clearDNSNoEffectReceipt(ctx, job))
		}
		return err
	}
	if effectErr != nil {
		var cancellation *biz.TaskCancellation
		if errors.As(effectErr, &cancellation) {
			return effectErr
		}
		return dnsProviderFailure(effectErr)
	}
	return r.confirmOrphanReadback(ctx, job)
}

// Only the still-owning invocation that has not called DeleteRecord may clear
// its prepared intent, even if the business licence changes between fences.
func (r *DNSRepo) clearDNSNoEffectReceipt(ctx context.Context, job *biz.TaskJob) error {
	ctx, cancel := context.WithTimeout(biz.WithTaskLifecycle(context.WithoutCancel(ctx)), 20*time.Second)
	defer cancel()
	return r.System.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if r.Nodes.driver == "postgres" {
			if _, e := tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(493921436752901)); e != nil {
				return e
			}
		}
		o, e := tx.Outbox.Get(ctx, job.ID)
		if e != nil {
			return e
		}
		if o.Revision != job.Revision || o.Status != outbox.StatusRUNNING {
			return biz.DNSError("TASK_LEASE_LOST")
		}
		a, e := tx.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(job.ID)).Only(ctx)
		if e != nil {
			return e
		}
		if a.Action != "DELETE" || a.ReadbackConfirmed || !a.IntentStarted {
			return nil
		}
		return tx.DNSReconcileAction.UpdateOne(a).SetIntentStarted(false).Exec(ctx)
	})
}

func (r *DNSRepo) confirmOrphanReadback(ctx context.Context, job *biz.TaskJob) error {
	// Re-entry observes persisted intent and cannot resend a deletion, even after a lost response.
	return r.executeOrphan(ctx, job)
}
