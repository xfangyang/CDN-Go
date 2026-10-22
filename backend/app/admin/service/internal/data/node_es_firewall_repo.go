package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodeip"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/esfirewall"
)

type NodeESFirewallState struct {
	Mode, Status, DesiredSHA256, AppliedSHA256, LastError string
	ConfirmedAt                                           string
	InputIdentity                                         string
	InputRevision                                         uint64 `json:",string"`
}

// Internal status uses an independent key, absent from the editable settings
// catalogue. Mode/driver/master IPs always come from trusted deployment config.
type NodeESFirewallRepo struct {
	Nodes  *NodeRepo
	System *SystemRepo
	Config esfirewall.Config
}

func NewNodeESFirewallRepo(nodes *NodeRepo, system *SystemRepo, config esfirewall.Config) *NodeESFirewallRepo {
	return &NodeESFirewallRepo{Nodes: nodes, System: system, Config: config}
}

func firewallConfigurationError(e error) bool {
	return e != nil && slices.Contains([]string{"ES_FIREWALL_CONFIGURATION_INVALID", "ES_FIREWALL_IP_INVALID"}, e.Error())
}

func (r *NodeESFirewallRepo) desired(ctx context.Context, c *ent.Client) (esfirewall.Desired, error) {
	if !slices.Contains([]string{esfirewall.External, esfirewall.Managed}, r.Config.Mode) || r.Config.Mode == esfirewall.Managed && len(r.Config.MasterIPs) == 0 {
		return esfirewall.Desired{}, fmt.Errorf("ES_FIREWALL_CONFIGURATION_INVALID")
	}
	ips := slices.Clone(r.Config.MasterIPs)
	agents, e := c.NodeAgent.Query().Where(nodeagent.CredentialRevokedAtIsNil()).All(ctx)
	if e != nil {
		return esfirewall.Desired{}, e
	}
	ids := make([]uint64, 0, len(agents))
	for _, a := range agents {
		ids = append(ids, a.NodeID)
	}
	if len(ids) == 0 {
		return esfirewall.NewDesired(ips)
	}
	nodes, e := c.Node.Query().Where(node.DeletedAtIsNil(), node.IDIn(ids...)).All(ctx)
	if e != nil {
		return esfirewall.Desired{}, e
	}
	ids = ids[:0]
	for _, n := range nodes {
		ips = append(ips, n.MainIP)
		ids = append(ids, n.ID)
	}
	if len(ids) != 0 {
		additional, e := c.NodeIP.Query().Where(nodeip.NodeIDIn(ids...)).All(ctx)
		if e != nil {
			return esfirewall.Desired{}, e
		}
		for _, a := range additional {
			ips = append(ips, a.IP)
		}
	}
	return esfirewall.NewDesired(ips)
}

func firewallSetting(ctx context.Context, c *ent.Client) (*ent.CDNSetting, error) {
	return c.CDNSetting.Query().Where(cdnsetting.SectionEQ("internal"), cdnsetting.KeyEQ("es_firewall")).Only(ctx)
}

// Stable across scheduler ticks. A changed deployment program/configuration or
// changed canonical IP set is new input, time and retry attempts are not.
func (r *NodeESFirewallRepo) inputIdentity(desired esfirewall.Desired) string {
	masters := slices.Clone(r.Config.MasterIPs)
	if canonical, e := esfirewall.NewDesired(masters); e == nil {
		masters = canonical.SourceIPs
	} else {
		slices.Sort(masters)
		masters = slices.Compact(masters)
	}
	program := "UNAVAILABLE"
	if info, e := os.Lstat(r.Config.Driver); e == nil {
		program = fmt.Sprintf("%d:%d:%d", info.Size(), info.ModTime().UnixNano(), info.Mode())
		if stat, ok := info.Sys().(*syscall.Stat_t); ok {
			program += fmt.Sprintf(":%d:%d:%d:%d", stat.Dev, stat.Ino, stat.Uid, stat.Gid)
		}
	}
	raw, _ := json.Marshal(struct {
		Mode, Driver, Program, Desired string
		MasterIPs                      []string
	}{r.Config.Mode, r.Config.Driver, program, desired.SHA256, masters})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func (r *NodeESFirewallRepo) inputState(ctx context.Context, c *ent.Client, desired esfirewall.Desired) (state NodeESFirewallState, err error) {
	row, e := firewallSetting(ctx, c)
	if e == nil {
		raw, e := json.Marshal(row.ValueJSON)
		if e != nil || json.Unmarshal(raw, &state) != nil {
			return state, fmt.Errorf("ES_FIREWALL_STATE_INVALID")
		}
	} else if !ent.IsNotFound(e) {
		return state, e
	}
	identity := r.inputIdentity(desired)
	if identity != state.InputIdentity {
		if state.InputRevision >= math.MaxInt64 {
			return state, fmt.Errorf("ES_FIREWALL_STATE_INVALID")
		}
		state.InputIdentity, state.InputRevision = identity, state.InputRevision+1
		state.Status, state.LastError = "PENDING", ""
	}
	state.Mode, state.DesiredSHA256 = r.Config.Mode, desired.SHA256
	return state, nil
}

func (r *NodeESFirewallRepo) State(ctx context.Context) (*NodeESFirewallState, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	state := &NodeESFirewallState{Mode: r.Config.Mode, Status: "PENDING"}
	if r.Config.Mode == esfirewall.External {
		state.Status = "EXTERNALLY_MANAGED"
	}
	if r.Config.Mode == esfirewall.Managed && !filepath.IsAbs(r.Config.Driver) {
		state.Status, state.LastError = "FAILED", "ES_FIREWALL_DRIVER_REQUIRED"
		return state, nil
	}
	desired, e := r.desired(ctx, r.Nodes.client)
	if e != nil {
		if !firewallConfigurationError(e) {
			return nil, e
		}
		state.Status, state.LastError = "FAILED", "ES_FIREWALL_CONFIGURATION_INVALID"
		return state, nil
	}
	state.DesiredSHA256 = desired.SHA256
	row, e := firewallSetting(ctx, r.Nodes.client)
	if ent.IsNotFound(e) {
		return state, nil
	}
	if e != nil {
		return nil, e
	}
	raw, _ := json.Marshal(row.ValueJSON)
	var saved NodeESFirewallState
	if json.Unmarshal(raw, &saved) != nil {
		return nil, fmt.Errorf("ES_FIREWALL_STATE_INVALID")
	}
	if saved.Mode == state.Mode && saved.DesiredSHA256 == state.DesiredSHA256 && saved.InputIdentity == r.inputIdentity(desired) {
		return &saved, nil
	}
	return state, nil
}

func (r *NodeESFirewallRepo) save(ctx context.Context, c *ent.Client, state NodeESFirewallState) error {
	raw, e := json.Marshal(state)
	if e != nil {
		return e
	}
	var values map[string]any
	if e = json.Unmarshal(raw, &values); e != nil {
		return e
	}
	row, e := firewallSetting(ctx, c)
	if ent.IsNotFound(e) {
		return c.CDNSetting.Create().SetSection("internal").SetKey("es_firewall").SetValueJSON(values).Exec(ctx)
	}
	if e != nil {
		return e
	}
	return c.CDNSetting.UpdateOne(row).SetValueJSON(values).AddRevision(1).Exec(ctx)
}

func (r *NodeESFirewallRepo) job(ctx context.Context, c *ent.Client) error {
	job, ok := ctx.Value(nodeESKeyJobContext{}).(biz.TaskJob)
	if !ok || !slices.Contains([]string{biz.NodeLifecycleTask, biz.ESFirewallTask}, job.Kind) {
		return biz.CustomerError("TASK_LEASE_LOST")
	}
	row, e := c.Outbox.Get(ctx, job.ID)
	if e != nil {
		return e
	}
	if row.Type != job.Kind || row.Revision != job.Revision || row.Status != outbox.StatusRUNNING || row.LeaseUntil == nil || !r.Nodes.Now().Before(*row.LeaseUntil) {
		return biz.CustomerError("TASK_LEASE_LOST")
	}
	meta, e := c.SystemTask.Get(ctx, job.ID)
	if e != nil {
		return e
	}
	if meta.CancelRequestedAt != nil {
		return &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
	}
	if job.Kind == biz.NodeLifecycleTask {
		op, e := c.NodeLifecycleOperation.Query().Where(nodelifecycleoperation.TaskIDEQ(job.ID)).Only(ctx)
		if e != nil {
			return e
		}
		n, e := c.Node.Get(ctx, op.NodeID)
		if e != nil {
			return e
		}
		if op.Stage != "COMPLETE" || op.Status == nodelifecycleoperation.StatusDONE || n.LifecycleOperationID != op.ID {
			return biz.LifecycleError("CONFLICT_STAGE")
		}
	}
	return nil
}

// Sync is called outside lifecycle transactions, then takes the same inventory
// fence. A failed external readback is persisted, never labelled as rollback.
func (r *NodeESFirewallRepo) Sync(ctx context.Context) error {
	var failure error
	e := r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := r.job(ctx, tx.Client()); e != nil {
			return e
		}
		desired, e := r.desired(ctx, tx.Client())
		state, stateErr := r.inputState(ctx, tx.Client(), desired)
		if stateErr != nil {
			return stateErr
		}
		if e != nil {
			if !firewallConfigurationError(e) {
				return e
			}
			failure = fmt.Errorf("ES_FIREWALL_CONFIGURATION_INVALID")
		} else if r.Config.Mode == esfirewall.External {
			state.Status = "EXTERNALLY_MANAGED"
		} else {
			failure = (esfirewall.Driver{Path: r.Config.Driver}).Apply(ctx, desired)
			if e = r.job(ctx, tx.Client()); e != nil {
				return e
			}
			if failure == nil {
				if r.Nodes.License != nil {
					if e = r.Nodes.License.CheckWriteClient(ctx, tx.Client()); e != nil {
						return e
					}
				}
				state.Status, state.AppliedSHA256 = "APPLIED", desired.SHA256
				state.ConfirmedAt = r.Nodes.Now().UTC().Format(time.RFC3339Nano)
			}
		}
		if failure != nil {
			state.Status, state.LastError = "FAILED", failure.Error()
		}
		return r.save(ctx, tx.Client(), state)
	})
	if e != nil {
		return e
	}
	return failure
}

// Merge is run by master-task's periodic dispatcher; live rows are re-read for
// each execution. It shares SystemTask cancellation, lease, retry and alerts.
func (r *NodeESFirewallRepo) Merge(ctx context.Context) error {
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if r.Config.Mode == esfirewall.External {
			desired, e := r.desired(ctx, tx.Client())
			if e != nil {
				return e
			}
			state, e := r.inputState(ctx, tx.Client(), desired)
			if e != nil {
				return e
			}
			row, e := firewallSetting(ctx, tx.Client())
			if e == nil && row.ValueJSON["Mode"] == esfirewall.External && row.ValueJSON["DesiredSHA256"] == desired.SHA256 && row.ValueJSON["InputIdentity"] == state.InputIdentity {
				return nil
			}
			if e != nil && !ent.IsNotFound(e) {
				return e
			}
			state.Status = "EXTERNALLY_MANAGED"
			return r.save(ctx, tx.Client(), state)
		}
		if r.System == nil || r.System.secrets == nil {
			return fmt.Errorf("ES_FIREWALL_TASK_UNAVAILABLE")
		}
		desired, e := r.desired(ctx, tx.Client())
		if e != nil && !firewallConfigurationError(e) {
			return e
		}
		state, e := r.inputState(ctx, tx.Client(), desired)
		if e != nil {
			return e
		}
		if state.Status == "APPLIED" && state.AppliedSHA256 == desired.SHA256 {
			return nil
		}
		if e = r.save(ctx, tx.Client(), state); e != nil {
			return e
		}
		pending, e := tx.Outbox.Query().Where(outbox.TypeEQ(biz.ESFirewallTask), outbox.StatusIn(outbox.StatusPENDING, outbox.StatusRETRY, outbox.StatusRUNNING)).Exist(ctx)
		if e != nil || pending {
			return e
		}
		event := fmt.Sprintf("es-firewall:%s:%d", state.InputIdentity, state.InputRevision)
		exists, e := tx.Outbox.Query().Where(outbox.EventKeyEQ(event)).Exist(ctx)
		if e != nil || exists {
			return e // Preserve FAILED/CANCELLED and their original retry window.
		}
		sealed, e := r.System.secrets.Seal(biz.NotificationAAD(event), []byte("{}"))
		if e != nil {
			return e
		}
		task, e := tx.Outbox.Create().SetType(biz.ESFirewallTask).SetEventKey(event).SetPayloadCiphertext(sealed).SetNextAttemptAt(r.Nodes.Now()).Save(ctx)
		if e != nil {
			return e
		}
		return RecordSystemTaskTx(ctx, tx, task, biz.TaskOptions{Name: "同步 ES 9200 白名单", ResourceType: "es_firewall"})
	})
}

func (r *NodeESFirewallRepo) Execute(ctx context.Context, job *biz.TaskJob) error {
	if r.System == nil || job == nil || job.Kind != biz.ESFirewallTask {
		return fmt.Errorf("ES_FIREWALL_TASK_INVALID")
	}
	raw, e := r.System.LoadTaskPayload(ctx, job)
	if e != nil {
		return e
	}
	clear(raw)
	return r.Sync(WithNodeESKeyJob(ctx, job))
}
