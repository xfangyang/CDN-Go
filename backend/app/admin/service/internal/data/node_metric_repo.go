package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/telemetrydocument"
	"cdn-go/pkg/esx"
)

type NodeMetricRepo struct {
	System *SystemRepo
	Writer *esx.Client
}

// record joins the caller's PG transaction; only execution lives in master-task.
func (r *NodeMetricRepo) record(ctx context.Context, tx *ent.Tx, nodeID uint64, stream, key string, document map[string]any) error {
	if r == nil || r.System == nil || r.System.secrets == nil {
		return biz.AgentError("UNAVAILABLE")
	}
	raw, e := json.Marshal(document)
	if e != nil {
		return e
	}
	idHash := sha256.Sum256([]byte(stream + ":" + key))
	id := hex.EncodeToString(idHash[:])
	bodyHash := sha256.Sum256(raw)
	digest := hex.EncodeToString(bodyHash[:])
	q := tx.TelemetryDocument.Query().Where(telemetrydocument.IDEQ(id))
	if r.System.driver == "postgres" {
		q.ForUpdate()
	}
	previous, e := q.Only(ctx)
	if e != nil && !ent.IsNotFound(e) {
		return e
	}
	revision := int64(1)
	if previous != nil {
		if previous.Sha256 == digest {
			return nil
		}
		revision = previous.Revision + 1
		if revision <= 0 {
			return biz.AgentError("UNAVAILABLE")
		}
		if e = tx.TelemetryDocument.UpdateOneID(id).SetDocument(raw).SetSha256(digest).SetRevision(revision).Exec(ctx); e != nil {
			return e
		}
	} else if e = tx.TelemetryDocument.Create().SetID(id).SetNodeID(nodeID).SetStream(telemetrydocument.Stream(stream)).SetDocument(raw).SetSha256(digest).Exec(ctx); e != nil {
		return e
	}
	payload, e := json.Marshal(struct {
		DocumentID string `json:"document_id"`
	}{id})
	if e != nil {
		return e
	}
	event := fmt.Sprintf("telemetry:%s:%d", id, revision)
	sealed, e := r.System.secrets.Seal(biz.NotificationAAD(event), payload)
	if e != nil {
		return e
	}
	task, e := tx.Outbox.Create().SetType(biz.TelemetryTask).SetEventKey(event).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.System.Now()).Save(ctx)
	if e != nil {
		return e
	}
	return RecordSystemTaskTx(ctx, tx, task, telemetryTaskOptions(nodeID))
}

// telemetryTaskOptions makes statistics projection the lowest priority: it is retried indefinitely while Elasticsearch is
// unreachable, and the queue is claimed oldest-first, so at equal priority thousands of failing projections starve
// configuration builds (found on the M7-05 real-node run).
func telemetryTaskOptions(nodeID uint64) biz.TaskOptions {
	return biz.TaskOptions{Name: "同步节点统计到 ES", ResourceType: "node", ResourceID: strconv.FormatUint(nodeID, 10), Priority: biz.TelemetryTaskPriority}
}

func (r *NodeMetricRepo) HeartbeatTx(ctx context.Context, tx *ent.Tx, nodeID uint64, req *pb.HeartbeatRequest, received time.Time) error {
	m := req.Metrics
	stamp := received.UTC()
	if m.SampledAt != nil {
		stamp = m.SampledAt.AsTime().UTC()
	}
	doc := map[string]any{"@timestamp": stamp.Format(time.RFC3339Nano), "node_id": strconv.FormatUint(nodeID, 10), "cpu_percent": m.CpuPercent, "load_one": m.LoadOne, "memory_total_bytes": m.MemoryTotalBytes, "memory_used_bytes": m.MemoryUsedBytes, "disk_total_bytes": m.DiskTotalBytes, "disk_used_bytes": m.DiskUsedBytes, "connections": m.Connections, "network_received_bytes": m.NetworkReceivedBytes, "network_sent_bytes": m.NetworkSentBytes, "network_counter_reset": m.NetworkCounterReset, "network_interval_ms": m.NetworkIntervalMs, "boot_id": m.BootId, "agent_version": req.AgentVersion, "openresty_version": req.OpenrestyVersion, "applied_version": req.AppliedVersion}
	if m.NetworkReceivedBps != nil {
		doc["network_received_bps"] = *m.NetworkReceivedBps
	}
	if m.NetworkSentBps != nil {
		doc["network_sent_bps"] = *m.NetworkSentBps
	}
	return r.record(ctx, tx, nodeID, "cdn-node-metric", fmt.Sprintf("%d:%s:%s", nodeID, m.BootId, stamp.Format(time.RFC3339Nano)), doc)
}

// Execute reads the latest committed PG projection under a per-document fence.
// TSDS routes retries to the same timestamp/dimension identity across rollover.
func (r *NodeMetricRepo) Execute(ctx context.Context, job *biz.TaskJob) error {
	if r == nil || r.Writer == nil {
		return fmt.Errorf("ES_UNCONFIGURED")
	}
	raw, e := r.System.LoadTaskPayload(ctx, job)
	if e != nil {
		return e
	}
	defer clear(raw)
	var in struct {
		DocumentID string `json:"document_id"`
	}
	if e = json.Unmarshal(raw, &in); e != nil || len(in.DocumentID) != 64 {
		return biz.AgentError("INVALID_REQUEST")
	}
	ctx = biz.WithAgentIngest(ctx)
	if e = r.Writer.Ensure(ctx); e != nil {
		return e
	}
	return r.System.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		q := tx.TelemetryDocument.Query().Where(telemetrydocument.IDEQ(in.DocumentID))
		if r.System.driver == "postgres" {
			q.ForUpdate()
		}
		doc, e := q.Only(ctx)
		if e != nil {
			return e
		}
		return r.Writer.Write(ctx, string(doc.Stream), doc.ID, doc.Revision, doc.Document)
	})
}
