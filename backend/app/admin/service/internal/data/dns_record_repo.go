package data

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsreconcileaction"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/pkg/dnsprovider"
)

func unionDNSIDs(a, b []uint64) []uint64 {
	ids := append(slices.Clone(a), b...)
	slices.Sort(ids)
	return slices.Compact(ids)
}

// EnqueueTx shares the caller's inventory/licence transaction with its business change.
// No portal endpoint accepts this input. M4-03/M5 provide real line/package producers.
func (r *DNSRepo) EnqueueTx(ctx context.Context, tx *ent.Tx, d biz.DNSDesired) (*ent.DNSRecordState, error) {
	if e := biz.ValidateDNSDesired(&d); e != nil {
		return nil, e
	}
	root, e := dnsRootRow(ctx, tx.Client(), d.RootDomainID)
	if e != nil {
		return nil, e
	}
	if d.Record.Name == root.Domain || !strings.HasSuffix(d.Record.Name, "."+root.Domain) {
		return nil, biz.DNSError("INVALID_RECORD")
	}
	account, e := dnsAccountRow(ctx, tx.Client(), root.DNSAccountID)
	if e != nil {
		return nil, e
	}
	z := dnsprovider.Zone{Provider: account.Provider, ID: root.ZoneID, Name: root.Domain}
	if d.Record.ZoneID != "" && d.Record.ZoneID != z.ID {
		return nil, biz.DNSError("TARGET_CHANGED")
	}
	d.Record.ZoneID = z.ID
	p, e := r.provider(account)
	if e != nil {
		return nil, e
	}
	lines, e := p.Lines(ctx, z)
	if e != nil {
		return nil, dnsProviderFailure(e)
	}
	if len(lines) == 0 {
		return nil, biz.DNSError("PROVIDER_LINES_EMPTY")
	}
	if !slices.ContainsFunc(lines, func(l dnsprovider.Line) bool { return l.Code == d.Record.Line }) || d.Record.Weight != nil && !p.Capabilities().Weights {
		return nil, biz.DNSError("UNSUPPORTED_LINE_OR_WEIGHT")
	}
	if !p.Capabilities().RecordSets && len(d.Record.Values) != 1 {
		return nil, biz.DNSError("INVALID_RECORD")
	}
	state, e := tx.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyEQ(d.Key)).Only(ctx)
	if e != nil && !ent.IsNotFound(e) {
		return nil, e
	}
	if state != nil {
		if state.RootDomainID != root.ID || state.DNSAccountID != account.ID || state.ZoneID != z.ID || state.Provider != z.Provider || state.ZoneName != z.Name || state.Fqdn != d.Record.Name || string(state.Kind) != d.Kind {
			return nil, biz.DNSError("TARGET_CHANGED")
		}
		var prior dnsprovider.Record
		if e = json.Unmarshal(state.DesiredJSON, &prior); e != nil {
			return nil, e
		}
		if prior.Type != d.Record.Type || prior.Line != d.Record.Line {
			return nil, biz.DNSError("TARGET_CHANGED")
		}
		if d.Record.ID != "" && d.Record.ID != state.ProviderRecordID {
			return nil, biz.DNSError("FOREIGN_RECORD")
		}
		d.Record.ID = ""
	} else if d.Record.ID != "" || d.Operation == "DELETE" {
		return nil, biz.DNSError("FOREIGN_RECORD")
	}
	// New native records are enabled/DNS-only; updates retain established metadata.
	d.Record.Enabled = true
	if state != nil && len(state.AppliedJSON) > 0 {
		var prior dnsprovider.Record
		if e = json.Unmarshal(state.AppliedJSON, &prior); e != nil {
			return nil, e
		}
		d.Record.Enabled, d.Record.Proxied = prior.Enabled, prior.Proxied
	}
	raw, e := json.Marshal(d.Record)
	if e != nil {
		return nil, e
	}
	if !d.Force && state != nil && string(state.Operation) == d.Operation && dnsDesiredEqual(state.DesiredJSON, d.Record) {
		t, e := tx.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(state.TaskID)).Only(ctx)
		if e != nil {
			return nil, e
		}
		if slices.Equal(t.NodeIds, d.NodeIDs) && slices.Equal(t.NodeIPIds, d.NodeIPIDs) {
			return state, nil
		}
	}
	if state == nil {
		state, e = tx.DNSRecordState.Create().SetRecordKey(d.Key).SetRootDomainID(root.ID).SetDNSAccountID(account.ID).SetProvider(z.Provider).SetZoneID(z.ID).SetZoneName(z.Name).SetFqdn(d.Record.Name).SetKind(dnsrecordstate.Kind(d.Kind)).SetOperation(dnsrecordstate.Operation(d.Operation)).SetDesiredJSON(raw).SetNodeIds(d.NodeIDs).SetNodeIPIds(d.NodeIPIDs).Save(ctx)
	} else {
		if state.DesiredGeneration >= math.MaxInt64 {
			return nil, biz.DNSError("GENERATION_EXHAUSTED")
		}
		state, e = tx.DNSRecordState.UpdateOne(state).SetOperation(dnsrecordstate.Operation(d.Operation)).SetDesiredJSON(raw).AddDesiredGeneration(1).SetLastError("").SetNodeIds(unionDNSIDs(state.NodeIds, d.NodeIDs)).SetNodeIPIds(unionDNSIDs(state.NodeIPIds, d.NodeIPIDs)).Save(ctx)
	}
	if e != nil {
		return nil, e
	}
	key := "dns:" + strconv.FormatUint(state.ID, 10) + ":" + strconv.FormatUint(state.DesiredGeneration, 10)
	payload, e := json.Marshal(map[string]uint64{"state_id": state.ID})
	if e != nil {
		return nil, e
	}
	sealed, e := r.Secrets.Seal(biz.NotificationAAD(key), payload)
	if e != nil {
		return nil, e
	}
	job, e := tx.Outbox.Create().SetType(biz.DNSRecordTaskType).SetEventKey(key).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Nodes.Now()).Save(ctx)
	if e != nil {
		return nil, e
	}
	if e = RecordSystemTaskTx(ctx, tx, job, biz.TaskOptions{Name: "DNS 记录发布", ResourceType: "dns_record", ResourceID: strconv.FormatUint(state.ID, 10), DependsOn: d.DependsOn}); e != nil {
		return nil, e
	}
	_, e = tx.DNSRecordTask.Create().SetStateID(state.ID).SetOutboxID(job.ID).SetGeneration(state.DesiredGeneration).SetDNSAccountIDSnapshot(account.ID).SetRootDomainIDSnapshot(root.ID).SetProviderSnapshot(z.Provider).SetZoneIDSnapshot(z.ID).SetZoneNameSnapshot(z.Name).SetFqdn(d.Record.Name).SetKind(dnsrecordtask.Kind(d.Kind)).SetOperation(dnsrecordtask.Operation(d.Operation)).SetPayloadJSON(raw).SetNodeIds(d.NodeIDs).SetNodeIPIds(d.NodeIPIDs).Save(ctx)
	if e != nil {
		return nil, e
	}
	return tx.DNSRecordState.UpdateOne(state).SetTaskID(job.ID).Save(ctx)
}

// Enqueue is the fenced entry for callers without an existing domain transaction.
func (r *DNSRepo) Enqueue(ctx context.Context, d biz.DNSDesired) (result *ent.DNSRecordState, err error) {
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		var e error
		result, e = r.EnqueueTx(ctx, tx, d)
		return e
	})
	return result, err
}

func (r *DNSRepo) guardDNSJob(ctx context.Context, c *ent.Client, job *biz.TaskJob, t *ent.DNSRecordTask) (*ent.DNSRecordState, *ent.DNSAccount, time.Time, error) {
	o, e := c.Outbox.Get(ctx, job.ID)
	if e != nil {
		return nil, nil, time.Time{}, e
	}
	if o.Type != biz.DNSRecordTaskType || o.Status != outbox.StatusRUNNING || o.Revision != job.Revision || o.LeaseUntil == nil || !r.Nodes.Now().Before(*o.LeaseUntil) {
		return nil, nil, time.Time{}, biz.DNSError("TASK_LEASE_LOST")
	}
	meta, e := c.SystemTask.Get(ctx, job.ID)
	if e != nil {
		return nil, nil, time.Time{}, e
	}
	if meta.CancelRequestedAt != nil {
		return nil, nil, time.Time{}, &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
	}
	s, e := c.DNSRecordState.Get(ctx, t.StateID)
	if e != nil {
		return nil, nil, time.Time{}, e
	}
	if t.Generation != s.DesiredGeneration {
		return nil, nil, time.Time{}, &biz.TaskCancellation{Reason: "DNS_GENERATION_SUPERSEDED"}
	}
	a, e := dnsAccountRow(ctx, c, t.DNSAccountIDSnapshot)
	if e != nil {
		return nil, nil, time.Time{}, e
	}
	root, e := dnsRootRow(ctx, c, t.RootDomainIDSnapshot)
	if e != nil {
		return nil, nil, time.Time{}, e
	}
	if a.Provider != t.ProviderSnapshot || root.DNSAccountID != a.ID || root.Domain != t.ZoneNameSnapshot || root.ZoneID != t.ZoneIDSnapshot || s.Fqdn != t.Fqdn || s.ZoneID != t.ZoneIDSnapshot || s.Provider != t.ProviderSnapshot || s.DNSAccountID != a.ID {
		return nil, nil, time.Time{}, biz.DNSError("TARGET_CHANGED")
	}
	if r.LineGuard != nil {
		if e = r.LineGuard(ctx, c, t); e != nil {
			return nil, nil, time.Time{}, e
		}
	}
	return s, a, *o.LeaseUntil, nil
}

func dnsTarget(t *ent.DNSRecordTask) dnsprovider.Zone {
	return dnsprovider.Zone{Provider: t.ProviderSnapshot, ID: t.ZoneIDSnapshot, Name: t.ZoneNameSnapshot}
}
func exactDNSRecord(ctx context.Context, p dnsprovider.Provider, z dnsprovider.Zone, id string) (*dnsprovider.Record, error) {
	rows, e := p.ListRecords(ctx, z, dnsprovider.RecordFilter{ID: id})
	if e != nil {
		return nil, dnsProviderFailure(e)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	if len(rows) != 1 || rows[0].ID != id {
		return nil, biz.DNSError("FOREIGN_RECORD")
	}
	return &rows[0], nil
}
func (r *DNSRepo) prepareDNSWrite(ctx context.Context, c *ent.Client, s *ent.DNSRecordState, p dnsprovider.Provider, z dnsprovider.Zone, want dnsprovider.Record, operation string, jobID uint64) error {
	if r.MonitorGuard != nil {
		task, err := c.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(jobID)).Only(ctx)
		if err != nil {
			return err
		}
		if err = r.MonitorGuard(ctx, c, task); err != nil {
			return err
		}
	}
	if approved, err := r.prepareReconcileWrite(ctx, c, s, p, z, want, jobID); approved || err != nil {
		return err
	}
	if s.ProviderRecordID == "" {
		rows, e := p.ListRecords(ctx, z, dnsprovider.RecordFilter{Name: s.Fqdn})
		if e != nil {
			return dnsProviderFailure(e)
		}
		owned, e := c.DNSRecordState.Query().Where(dnsrecordstate.RootDomainIDEQ(s.RootDomainID), dnsrecordstate.FqdnEQ(s.Fqdn), dnsrecordstate.ProviderRecordIDNEQ("")).All(ctx)
		if e != nil {
			return e
		}
		for _, row := range rows {
			if !slices.ContainsFunc(owned, func(own *ent.DNSRecordState) bool { return own.ProviderRecordID == row.ID }) {
				return biz.DNSError("FOREIGN_RECORD")
			}
		}
		if operation == "DELETE" {
			return biz.DNSError("FOREIGN_RECORD")
		}
		return nil
	}
	actual, e := exactDNSRecord(ctx, p, z, s.ProviderRecordID)
	if e != nil {
		return e
	}
	if actual == nil {
		if operation == "DELETE" {
			return nil
		}
		return biz.DNSError("FOREIGN_RECORD")
	}
	var applied dnsprovider.Record
	if len(s.AppliedJSON) == 0 || json.Unmarshal(s.AppliedJSON, &applied) != nil || !biz.DNSRecordReady(*actual) {
		return biz.DNSError("FOREIGN_RECORD")
	}
	// 控制台里手工改过的记录：只有当它已经等于本次期望值时放行（仍是本系统持有的原生 ID，没有可被覆盖的内容）。
	// A hand-edited record that already equals the desired value has nothing left to protect.
	if !biz.DNSRecordEqual(*actual, applied) && (operation != "UPSERT" || !biz.DNSIntentMatches(*actual, want)) {
		return biz.DNSError("FOREIGN_RECORD")
	}
	if actual.Name != want.Name || actual.Type != want.Type || actual.Line != want.Line {
		return biz.DNSError("TARGET_CHANGED")
	}
	if operation == "DELETE" && !biz.DNSIntentMatches(applied, want) {
		return biz.DNSError("FOREIGN_RECORD")
	}
	return nil
}

// Execute persists intent before crossing the process boundary. Ambiguous creates
// without an ID never adopt a same-name record or blindly repeat (U-054/R-DNS-07).
func (r *DNSRepo) Execute(ctx context.Context, job *biz.TaskJob) error {
	raw, e := r.System.LoadTaskPayload(ctx, job)
	if e != nil {
		return e
	}
	defer clear(raw)
	var payload struct {
		StateID uint64 `json:"state_id"`
		Orphan  bool   `json:"orphan"`
	}
	if e = json.Unmarshal(raw, &payload); e != nil {
		return e
	}
	if payload.Orphan {
		return r.executeOrphan(ctx, job)
	}
	t, e := r.Nodes.client.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(job.ID)).Only(ctx)
	if e != nil {
		return e
	}
	if t.StateID != payload.StateID {
		return biz.DNSError("TARGET_CHANGED")
	}
	var want dnsprovider.Record
	if e = json.Unmarshal(t.PayloadJSON, &want); e != nil {
		return e
	}
	needsWrite := false
	e = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		s, a, deadline, e := r.guardDNSJob(ctx, tx.Client(), job, t)
		if e != nil {
			return e
		}
		if s.IntentGeneration != 0 || s.ReadbackGeneration == s.DesiredGeneration {
			return nil
		}
		// An explicit retry may follow a recovered older effect that already matches
		// the current desired object. Verify the known ID again without another write.
		if t.Operation == dnsrecordtask.OperationUPSERT && s.ProviderRecordID != "" && len(s.AppliedJSON) > 0 {
			var applied dnsprovider.Record
			if e = json.Unmarshal(s.AppliedJSON, &applied); e != nil {
				return e
			}
			if biz.DNSIntentMatches(applied, want) {
				approval, e := tx.DNSReconcileAction.Query().Where(dnsreconcileaction.OutboxIDEQ(job.ID)).Only(ctx)
				if e != nil && !ent.IsNotFound(e) {
					return e
				}
				if approval != nil {
					var snapshot biz.DNSReconcileSnapshot
					if e = json.Unmarshal(approval.ApprovalJSON, &snapshot); e != nil {
						return e
					}
					if snapshot.Generation > snapshot.OriginalGeneration && s.WrittenGeneration > snapshot.OriginalGeneration {
						return tx.DNSRecordState.UpdateOne(s).SetIntentGeneration(t.Generation).SetIntentOperation("UPSERT").SetIntentJSON(t.PayloadJSON).Exec(ctx)
					}
				}
			}
		}
		if e = r.checkPackageCNAMEWrite(ctx, tx.Client(), s, want, string(t.Operation), nil); e != nil {
			return e
		}
		// No ID and no unresolved intent proves this system never created an object,
		// or already confirmed its deletion. Superseding an unexecuted creation must
		// not issue a DELETE against an unknown/foreign object. / M4-03。
		if t.Operation == dnsrecordtask.OperationDELETE && s.ProviderRecordID == "" {
			return tx.DNSRecordState.UpdateOne(s).SetWrittenGeneration(t.Generation).SetReadbackGeneration(t.Generation).SetLastError("").SetNodeIds(t.NodeIds).SetNodeIPIds(t.NodeIPIds).Exec(ctx)
		}
		root, e := dnsRootRow(ctx, tx.Client(), t.RootDomainIDSnapshot)
		if e != nil {
			return e
		}
		if t.Operation == dnsrecordtask.OperationUPSERT && (!root.Enabled || !a.Enabled) {
			return &biz.TaskDeferred{Reason: "DNS_TARGET_DISABLED", Delay: time.Minute}
		}
		effectCtx, cancel := context.WithDeadline(ctx, deadline)
		defer cancel()
		p, e := r.provider(a)
		if e != nil {
			return e
		}
		if e = r.prepareDNSWrite(effectCtx, tx.Client(), s, p, dnsTarget(t), want, string(t.Operation), job.ID); e != nil {
			return e
		}
		_, e = tx.DNSRecordState.UpdateOne(s).SetIntentGeneration(t.Generation).SetIntentOperation(string(t.Operation)).SetIntentJSON(t.PayloadJSON).SetLastError("").Save(ctx)
		needsWrite = e == nil
		return e
	})
	if e != nil {
		if needsWrite {
			e = errors.Join(e, r.clearDNSRecordNoEffectReceipt(ctx, job, t))
		}
		return e
	}
	if needsWrite {
		var effectErr error
		attempted := false
		e = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
			s, a, deadline, e := r.guardDNSJob(ctx, tx.Client(), job, t)
			if e != nil {
				return e
			}
			if s.IntentGeneration != t.Generation {
				return biz.DNSError("TARGET_CHANGED")
			}
			effectCtx, cancel := context.WithDeadline(ctx, deadline)
			defer cancel()
			p, e := r.provider(a)
			if e != nil {
				return e
			}
			// Recheck both complete preimage and eligibility at the actual effect boundary.
			root, e := dnsRootRow(ctx, tx.Client(), t.RootDomainIDSnapshot)
			if e != nil {
				return e
			}
			if t.Operation == dnsrecordtask.OperationUPSERT && (!root.Enabled || !a.Enabled) {
				effectErr = &biz.TaskDeferred{Reason: "DNS_TARGET_DISABLED", Delay: time.Minute}
				return tx.DNSRecordState.UpdateOneID(s.ID).SetIntentGeneration(0).SetIntentOperation("").ClearIntentJSON().Exec(ctx)
			}
			if e = r.prepareDNSWrite(effectCtx, tx.Client(), s, p, dnsTarget(t), want, string(t.Operation), job.ID); e != nil {
				effectErr = e
				return tx.DNSRecordState.UpdateOneID(s.ID).SetIntentGeneration(0).SetIntentOperation("").ClearIntentJSON().Exec(ctx)
			}
			if _, _, _, e = r.guardDNSJob(ctx, tx.Client(), job, t); e != nil {
				effectErr = e
				return tx.DNSRecordState.UpdateOneID(s.ID).SetIntentGeneration(0).SetIntentOperation("").ClearIntentJSON().Exec(ctx)
			}
			if e = r.checkPackageCNAMEWrite(effectCtx, tx.Client(), s, want, string(t.Operation), p); e != nil {
				effectErr = e
				return tx.DNSRecordState.UpdateOneID(s.ID).SetIntentGeneration(0).SetIntentOperation("").ClearIntentJSON().Exec(ctx)
			}
			// Current credentials are constructed again inside the effect fence (U-056).
			if t.Operation == dnsrecordtask.OperationDELETE {
				actual, e := exactDNSRecord(effectCtx, p, dnsTarget(t), s.ProviderRecordID)
				if e != nil {
					return e
				}
				if actual != nil {
					attempted = true
					effectErr = p.DeleteRecord(effectCtx, dnsTarget(t), s.ProviderRecordID)
				}
			} else {
				if _, _, _, e = r.guardDNSJob(ctx, tx.Client(), job, t); e != nil {
					effectErr = e
					return tx.DNSRecordState.UpdateOneID(s.ID).SetIntentGeneration(0).SetIntentOperation("").ClearIntentJSON().Exec(ctx)
				}
				want.ID = s.ProviderRecordID
				attempted = true
				result, e := p.UpsertRecord(effectCtx, dnsTarget(t), want)
				effectErr = e
				if result.ID != "" {
					if e = tx.DNSRecordState.UpdateOne(s).SetProviderRecordID(result.ID).Exec(ctx); e != nil {
						return e
					}
				}
			}
			if effectErr != nil {
				var native *dnsprovider.Error
				if errors.As(effectErr, &native) && !native.Uncertain {
					// A definitive rejection did not mutate anything; permit the scheduled retry.
					return tx.DNSRecordState.UpdateOneID(s.ID).SetIntentGeneration(0).SetIntentOperation("").ClearIntentJSON().SetLastError("DNS_PROVIDER_REJECTED").Exec(ctx)
				}
				return tx.DNSRecordState.UpdateOneID(s.ID).SetLastError("DNS_UNCERTAIN_EFFECT").Exec(ctx)
			}
			return tx.DNSRecordState.UpdateOneID(s.ID).SetWrittenGeneration(t.Generation).Exec(ctx)
		})
		if e != nil {
			if !attempted {
				e = errors.Join(e, r.clearDNSRecordNoEffectReceipt(ctx, job, t))
			}
			return e
		}
		if effectErr != nil {
			var cancellation *biz.TaskCancellation
			var deferred *biz.TaskDeferred
			if errors.As(effectErr, &cancellation) || errors.As(effectErr, &deferred) {
				return effectErr
			}
			return dnsProviderFailure(effectErr)
		}
	}
	return r.readbackDNS(ctx, job, t)
}

// The caller reaches this helper only after preparing this generation and
// proving that it never called an external write. Unknown effects stay intact.
func (r *DNSRepo) clearDNSRecordNoEffectReceipt(ctx context.Context, job *biz.TaskJob, t *ent.DNSRecordTask) error {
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
		if o.Status != outbox.StatusRUNNING || o.Revision != job.Revision {
			return biz.DNSError("TASK_LEASE_LOST")
		}
		s, e := tx.DNSRecordState.Get(ctx, t.StateID)
		if e != nil {
			return e
		}
		var intent dnsprovider.Record
		if e = json.Unmarshal(t.PayloadJSON, &intent); e != nil {
			return e
		}
		if s.IntentGeneration != t.Generation || s.IntentOperation != string(t.Operation) || !dnsDesiredEqual(s.IntentJSON, intent) {
			return biz.DNSError("TARGET_CHANGED")
		}
		return tx.DNSRecordState.UpdateOne(s).SetIntentGeneration(0).SetIntentOperation("").ClearIntentJSON().Exec(ctx)
	})
}

func (r *DNSRepo) readbackDNS(ctx context.Context, job *biz.TaskJob, t *ent.DNSRecordTask) error {
	var observedError error
	e := r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		s, a, deadline, e := r.guardDNSJob(ctx, tx.Client(), job, t)
		if e != nil {
			return e
		}
		if s.ReadbackGeneration == s.DesiredGeneration {
			if r.MonitorReadback != nil {
				return r.MonitorReadback(ctx, tx, t)
			}
			return nil
		}
		if s.IntentGeneration == 0 {
			return biz.DNSError("UNCERTAIN_EFFECT")
		}
		var expected dnsprovider.Record
		if e = json.Unmarshal(s.IntentJSON, &expected); e != nil {
			return e
		}
		if s.ProviderRecordID == "" {
			observedError = biz.DNSError("UNCERTAIN_EFFECT")
			return tx.DNSRecordState.UpdateOne(s).SetLastError("DNS_CREATE_ID_UNCONFIRMED").Exec(ctx)
		}
		readCtx, cancel := context.WithDeadline(ctx, deadline)
		defer cancel()
		p, e := r.provider(a)
		if e != nil {
			return e
		}
		actual, e := exactDNSRecord(readCtx, p, dnsTarget(t), s.ProviderRecordID)
		if e != nil {
			return e
		}
		matched := actual == nil && s.IntentOperation == "DELETE" || actual != nil && s.IntentOperation == "UPSERT" && biz.DNSRecordReady(*actual) && biz.DNSIntentMatches(*actual, expected)
		if !matched {
			observedError = biz.DNSError("READBACK_PENDING")
			return tx.DNSRecordState.UpdateOne(s).SetLastError("DNS_READBACK_PENDING").Exec(ctx)
		}
		generation := s.IntentGeneration
		update := tx.DNSRecordState.UpdateOne(s).SetWrittenGeneration(generation).SetIntentGeneration(0).SetIntentOperation("").ClearIntentJSON().SetLastError("")
		if actual != nil {
			applied, e := json.Marshal(actual)
			if e != nil {
				return e
			}
			update.SetAppliedJSON(applied)
		} else {
			update.SetProviderRecordID("").ClearAppliedJSON()
		}
		if generation == s.DesiredGeneration {
			update.SetReadbackGeneration(generation).SetNodeIds(t.NodeIds).SetNodeIPIds(t.NodeIPIds)
		}
		if e = update.Exec(ctx); e != nil {
			return e
		}
		if generation != s.DesiredGeneration {
			observedError = &biz.TaskDeferred{Reason: "DNS_PRIOR_EFFECT_CONFIRMED", Delay: time.Second}
		}
		if generation == s.DesiredGeneration && r.MonitorReadback != nil {
			return r.MonitorReadback(ctx, tx, t)
		}
		return nil
	})
	if e != nil {
		return e
	}
	return observedError
}

// PostgreSQL jsonb normalizes field order/whitespace; idempotence compares the value.
func dnsDesiredEqual(raw json.RawMessage, want dnsprovider.Record) bool {
	var prior dnsprovider.Record
	return json.Unmarshal(raw, &prior) == nil && reflect.DeepEqual(prior, want)
}
