package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
)

type dnsOwnershipReceipt struct {
	ActorID          uint32          `json:"actor_id"`
	At               time.Time       `json:"at"`
	Generation       uint64          `json:"generation"`
	IntentGeneration uint64          `json:"intent_generation"`
	ProviderRecordID string          `json:"provider_record_id"`
	ObjectDigest     string          `json:"object_digest"`
	Object           json.RawMessage `json:"object"`
}

func (r *DNSRepo) ownershipPreview(ctx context.Context, c *ent.Client, id uint64, recordID string) (*pb.DNSOwnershipPreview, *ent.DNSRecordState, *dnsprovider.Record, error) {
	if !biz.ValidNodeID(id) || recordID == "" {
		return nil, nil, nil, biz.DNSError("INVALID_CONFIRMATION")
	}
	s, e := c.DNSRecordState.Get(ctx, id)
	if ent.IsNotFound(e) {
		return nil, nil, nil, biz.DNSError("NOT_FOUND")
	}
	if e != nil {
		return nil, nil, nil, e
	}
	if s.IntentGeneration == 0 || s.IntentOperation != "UPSERT" || s.ProviderRecordID != "" {
		return nil, nil, nil, biz.DNSError("TARGET_CHANGED")
	}
	a, e := dnsAccountRow(ctx, c, s.DNSAccountID)
	if e != nil {
		return nil, nil, nil, e
	}
	root, e := dnsRootRow(ctx, c, s.RootDomainID)
	if e != nil {
		return nil, nil, nil, e
	}
	if a.Provider != s.Provider || root.DNSAccountID != a.ID || root.Domain != s.ZoneName || root.ZoneID != s.ZoneID {
		return nil, nil, nil, biz.DNSError("TARGET_CHANGED")
	}
	used, e := c.DNSRecordState.Query().Where(dnsrecordstate.IDNEQ(s.ID), dnsrecordstate.ProviderEQ(s.Provider), dnsrecordstate.ZoneIDEQ(s.ZoneID), dnsrecordstate.ProviderRecordIDEQ(recordID)).Exist(ctx)
	if e != nil {
		return nil, nil, nil, e
	}
	if used {
		return nil, nil, nil, biz.DNSError("FOREIGN_RECORD")
	}
	p, e := r.provider(a)
	if e != nil {
		return nil, nil, nil, e
	}
	actual, e := exactDNSRecord(ctx, p, dnsprovider.Zone{Provider: s.Provider, ID: s.ZoneID, Name: s.ZoneName}, recordID)
	if e != nil {
		return nil, nil, nil, e
	}
	var intent dnsprovider.Record
	if e = json.Unmarshal(s.IntentJSON, &intent); e != nil {
		return nil, nil, nil, e
	}
	if actual == nil || actual.ZoneID != s.ZoneID || !biz.DNSRecordReady(*actual) || !biz.DNSIntentMatches(*actual, intent) {
		return nil, nil, nil, biz.DNSError("FOREIGN_RECORD")
	}
	object := *actual
	object.Values = slices.Clone(actual.Values)
	slices.Sort(object.Values)
	raw, e := json.Marshal(object)
	if e != nil {
		return nil, nil, nil, e
	}
	// Digest commits both visible object and current/intent generations and desired content.
	bound, e := json.Marshal(struct {
		ID, Generation, IntentGeneration, Credentials uint64
		Provider, Zone, Name                          string
		Intent, Desired, Object                       json.RawMessage
	}{s.ID, s.DesiredGeneration, s.IntentGeneration, a.CredentialRevision, s.Provider, s.ZoneID, s.ZoneName, s.IntentJSON, s.DesiredJSON, raw})
	if e != nil {
		return nil, nil, nil, e
	}
	digest := sha256.Sum256(bound)
	return &pb.DNSOwnershipPreview{Id: s.ID, ExpectedGeneration: s.DesiredGeneration, IntentGeneration: s.IntentGeneration, ProviderRecordId: actual.ID, ObjectJson: string(raw), ObjectDigest: hex.EncodeToString(digest[:]), DesiredJson: string(s.DesiredJSON), IntentJson: string(s.IntentJSON)}, s, actual, nil
}

func (r *DNSRepo) PreviewOwnership(ctx context.Context, q *pb.PreviewDNSOwnershipRequest) (*pb.DNSOwnershipPreview, error) {
	if q == nil {
		return nil, biz.DNSError("INVALID_CONFIRMATION")
	}
	preview, _, _, e := r.ownershipPreview(appViewer.NewSystemViewerContext(ctx), r.Nodes.client, q.Id, q.ProviderRecordId)
	return preview, e
}

func (r *DNSRepo) ConfirmOwnership(ctx context.Context, q *pb.ConfirmDNSOwnershipRequest, actor uint32) (*pb.DNSRecordState, error) {
	if q == nil || !q.Confirmed || actor == 0 || len(q.ObjectDigest) != 64 {
		return nil, biz.DNSError("INVALID_CONFIRMATION")
	}
	e := r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		preview, s, actual, e := r.ownershipPreview(ctx, tx.Client(), q.Id, q.ProviderRecordId)
		if e != nil {
			return e
		}
		if s.DesiredGeneration != q.ExpectedGeneration || s.IntentGeneration != q.IntentGeneration || preview.ObjectDigest != q.ObjectDigest {
			return biz.DNSError("CONFLICT_REVISION")
		}
		var receipts []dnsOwnershipReceipt
		if len(s.OwnershipConfirmations) > 0 {
			if e = json.Unmarshal(s.OwnershipConfirmations, &receipts); e != nil {
				return e
			}
		}
		receipts = append(receipts, dnsOwnershipReceipt{ActorID: actor, At: r.Nodes.Now(), Generation: s.DesiredGeneration, IntentGeneration: s.IntentGeneration, ProviderRecordID: actual.ID, ObjectDigest: preview.ObjectDigest, Object: json.RawMessage(preview.ObjectJson)})
		audit, e := json.Marshal(receipts)
		if e != nil {
			return e
		}
		update := tx.DNSRecordState.UpdateOne(s).SetProviderRecordID(actual.ID).SetAppliedJSON(json.RawMessage(preview.ObjectJson)).SetWrittenGeneration(s.IntentGeneration).SetIntentGeneration(0).SetIntentOperation("").ClearIntentJSON().SetLastError("").SetOwnershipConfirmations(audit)
		if s.IntentGeneration == s.DesiredGeneration {
			task, err := tx.DNSRecordTask.Query().Where(dnsrecordtask.StateIDEQ(s.ID), dnsrecordtask.GenerationEQ(s.IntentGeneration)).Only(ctx)
			if err != nil {
				return err
			}
			update.SetReadbackGeneration(s.IntentGeneration).SetNodeIds(task.NodeIds).SetNodeIPIds(task.NodeIPIds)
		}
		current, e := update.Save(ctx)
		if e != nil {
			return e
		}
		// Preserve old terminal jobs. Explicit recovery may enqueue a fresh generation.
		job, e := tx.Outbox.Get(ctx, current.TaskID)
		if e != nil {
			return e
		}
		if biz.TaskTerminal(string(job.Status)) && current.ReadbackGeneration != current.DesiredGeneration {
			t, e := tx.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(current.TaskID)).Only(ctx)
			if e != nil {
				return e
			}
			var desired dnsprovider.Record
			if e = json.Unmarshal(current.DesiredJSON, &desired); e != nil {
				return e
			}
			_, e = r.EnqueueTx(ctx, tx, biz.DNSDesired{Key: current.RecordKey, Kind: string(current.Kind), Operation: string(current.Operation), RootDomainID: current.RootDomainID, Record: desired, NodeIDs: t.NodeIds, NodeIPIDs: t.NodeIPIds, Force: true})
			return e
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return r.GetRecord(ctx, q.Id)
}
