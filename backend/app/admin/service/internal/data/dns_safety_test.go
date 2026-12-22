package data

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/dnsprovider"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

// R-DNS-07/R-TASK-01: a retry never erases uncertain creation or duplicates effects.
func TestM402TaskSafetyBoundaries(t *testing.T) {
	t.Run("cancel before dispatch", func(t *testing.T) {
		f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
		_, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
		require.NoError(t, e)
		job := f.claim(t)
		_, e = f.repo.System.CancelTask(f.ctx, &pb.CancelSystemTaskRequest{Id: job.ID, Revision: job.Revision})
		require.NoError(t, e)
		require.Error(t, f.run(t, job))
		require.Zero(t, f.provider.creates)
	})
	t.Run("lease and generation fences", func(t *testing.T) {
		f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
		_, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
		require.NoError(t, e)
		old := f.claim(t)
		_, e = f.repo.Enqueue(f.ctx, f.desired("192.0.2.11"))
		require.NoError(t, e)
		require.Error(t, f.run(t, old))
		require.Zero(t, f.provider.creates)
		job := f.claim(t)
		f.now = f.now.Add(biz.TaskLease)
		require.Error(t, f.repo.Execute(f.ctx, job))
		require.Zero(t, f.provider.creates)
		fresh := f.claim(t)
		require.NoError(t, f.run(t, fresh))
		require.Equal(t, 1, f.provider.creates)
	})
	t.Run("unknown create survives cancelled task and 24h failure", func(t *testing.T) {
		f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
		f.provider.loseCreate = true
		s, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
		require.NoError(t, e)
		require.Error(t, f.run(t, f.claim(t)))
		f.now = f.now.Add(24 * time.Hour)
		job, e := f.repo.System.ClaimTask(f.ctx, f.now, []string{biz.DNSRecordTaskType})
		require.NoError(t, e)
		require.Nil(t, job)
		task, e := f.repo.System.GetSystemTask(f.ctx, s.TaskID)
		require.NoError(t, e)
		require.Equal(t, "FAILED", task.Status)
		require.Equal(t, 1, f.provider.creates)
		count, e := f.repo.Nodes.client.Outbox.Query().Where(outbox.EventKeyEQ("task-failed:" + strconv.FormatUint(s.TaskID, 10))).Count(f.ctx)
		require.NoError(t, e)
		require.Equal(t, 1, count)
		p, e := f.repo.PreviewOwnership(f.ctx, &pb.PreviewDNSOwnershipRequest{Id: s.ID, ProviderRecordId: "native-1"})
		require.NoError(t, e)
		got, e := f.repo.ConfirmOwnership(f.ctx, &pb.ConfirmDNSOwnershipRequest{Id: s.ID, ExpectedGeneration: p.ExpectedGeneration, IntentGeneration: p.IntentGeneration, ProviderRecordId: p.ProviderRecordId, ObjectDigest: p.ObjectDigest, Confirmed: true}, 1)
		require.NoError(t, e)
		require.Equal(t, got.DesiredGeneration, got.ReadbackGeneration)
		task, e = f.repo.System.GetSystemTask(f.ctx, s.TaskID)
		require.NoError(t, e)
		require.Equal(t, "FAILED", task.Status, "confirmation preserves terminal task history")
	})
	t.Run("current credentials only", func(t *testing.T) {
		f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
		_, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
		require.NoError(t, e)
		sealed, e := f.repo.Secrets.Seal(dnsCredentialAAD(f.account.Id), []byte(m402Credentials("FAKE_M402_DENIED")))
		require.NoError(t, e)
		require.NoError(t, f.repo.Nodes.client.DNSAccount.UpdateOneID(f.account.Id).SetCredentialsCiphertext(sealed).Exec(f.ctx))
		require.Error(t, f.run(t, f.claim(t)))
		require.Zero(t, f.provider.creates)
	})
	t.Run("disabled waits without recording failure", func(t *testing.T) {
		f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
		s, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
		require.NoError(t, e)
		_, e = f.repo.UpdateAccount(f.ctx, &pb.UpdateDNSAccountRequest{Id: f.account.Id, Revision: f.account.Revision, Data: &pb.DNSAccount{Enabled: trans.Ptr(false)}, UpdateMask: m301Mask("enabled")})
		require.NoError(t, e)
		require.Error(t, f.run(t, f.claim(t)))
		require.Zero(t, f.provider.creates)
		task, e := f.repo.System.GetSystemTask(f.ctx, s.TaskID)
		require.NoError(t, e)
		require.Zero(t, task.Failures)
	})
}

// U-054: updates and deletes must preserve the complete owned native value set.
func TestM402CompletePreimageAndOwnershipFences(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	sealed, e := f.repo.Secrets.Seal(dnsCredentialAAD(f.account.Id), []byte(`{"credentials":{"access_key":"FAKE_M402_ACCESS","secret_key":"FAKE_M402_SECRET"}}`))
	require.NoError(t, e)
	require.NoError(t, f.repo.Nodes.client.DNSAccount.UpdateOneID(f.account.Id).SetProvider("huaweicloud").SetCredentialsCiphertext(sealed).Exec(f.ctx))
	d := f.desired("192.0.2.10")
	d.Record.Values = append(d.Record.Values, "192.0.2.11")
	_, e = f.repo.Enqueue(f.ctx, d)
	require.NoError(t, e)
	require.NoError(t, f.run(t, f.claim(t)))
	d.Operation = "DELETE"
	d.Record.Values = d.Record.Values[:1]
	_, e = f.repo.Enqueue(f.ctx, d)
	require.NoError(t, e)
	require.Error(t, f.run(t, f.claim(t)))
	require.Zero(t, f.provider.deletes)
	d.Record.Values = append(d.Record.Values, "192.0.2.11")
	_, e = f.repo.Enqueue(f.ctx, d)
	require.NoError(t, e)
	row := f.provider.rows["native-1"]
	row.Values = append(row.Values, "192.0.2.99")
	f.provider.rows["native-1"] = row
	require.Error(t, f.run(t, f.claim(t)))
	require.Zero(t, f.provider.deletes)
}

// U-057: cancellation does not authorize blind resend; stale object/credential receipts fail CAS.
func TestM402CancelledCreationAndStaleReceipts(t *testing.T) {
	for _, scenario := range []string{"cancelled creation", "changed credentials", "changed complete object"} {
		t.Run(scenario, func(t *testing.T) {
			f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
			f.provider.loseCreate = true
			state, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
			require.NoError(t, e)
			require.Error(t, f.run(t, f.claim(t)))
			p, e := f.repo.PreviewOwnership(f.ctx, &pb.PreviewDNSOwnershipRequest{Id: state.ID, ProviderRecordId: "native-1"})
			require.NoError(t, e)
			q := &pb.ConfirmDNSOwnershipRequest{Id: state.ID, ExpectedGeneration: p.ExpectedGeneration, IntentGeneration: p.IntentGeneration, ProviderRecordId: p.ProviderRecordId, ObjectDigest: p.ObjectDigest, Confirmed: true}
			switch scenario {
			case "cancelled creation":
				task, e := f.repo.System.GetSystemTask(f.ctx, state.TaskID)
				require.NoError(t, e)
				_, e = f.repo.System.CancelTask(f.ctx, &pb.CancelSystemTaskRequest{Id: state.TaskID, Revision: task.Revision})
				require.NoError(t, e)
				_, e = f.repo.Enqueue(f.ctx, f.desired("192.0.2.20"))
				require.NoError(t, e)
				require.Error(t, f.run(t, f.claim(t)))
				require.Equal(t, 1, f.provider.creates)
			case "changed credentials":
				_, e = f.repo.UpdateAccount(f.ctx, &pb.UpdateDNSAccountRequest{Id: f.account.Id, Revision: f.account.Revision, Data: &pb.DNSAccount{CredentialsJson: trans.Ptr(m402Credentials("FAKE_M402_ROTATED"))}, UpdateMask: m301Mask("credentials_json")})
				require.NoError(t, e)
			case "changed complete object":
				row := f.provider.rows["native-1"]
				row.Values = append(row.Values, "192.0.2.99")
				f.provider.rows["native-1"] = row
			}
			_, e = f.repo.ConfirmOwnership(f.ctx, q, 1)
			require.Error(t, e)
			require.Equal(t, 1, f.provider.creates)
			require.Zero(t, f.provider.updates)
			state = f.repo.Nodes.client.DNSRecordState.GetX(f.ctx, state.ID)
			require.NotZero(t, state.IntentGeneration)
			require.Empty(t, state.ProviderRecordID)
		})
	}
}

// R-LIC-05/U-057: all write entrances honor read-only, previews remain read-only.
func TestM402ReadOnlyAndSecretRotation(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r := f.repo
	f.provider.loseCreate = true
	s, e := r.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	require.Error(t, f.run(t, f.claim(t)))
	preview, e := r.PreviewOwnership(f.ctx, &pb.PreviewDNSOwnershipRequest{Id: s.ID, ProviderRecordId: "native-1"})
	require.NoError(t, e)
	license, _ := m206Runtime(t, m202Repository(t, r.Nodes.client, "sqlite3"))
	r.Nodes.License = license
	_, e = r.CreateAccount(f.ctx, &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{Name: trans.Ptr("FAKE blocked"), Provider: trans.Ptr("cloudflare"), CredentialsJson: trans.Ptr(m402Credentials("FAKE_M402")), Ttl: trans.Ptr(uint32(600))}})
	require.True(t, biz.IsLicenseReadOnly(e))
	_, e = r.Enqueue(f.ctx, f.desired("192.0.2.20"))
	require.True(t, biz.IsLicenseReadOnly(e))
	_, e = r.ConfirmOwnership(f.ctx, &pb.ConfirmDNSOwnershipRequest{Id: s.ID, ExpectedGeneration: preview.ExpectedGeneration, IntentGeneration: preview.IntentGeneration, ProviderRecordId: preview.ProviderRecordId, ObjectDigest: preview.ObjectDigest, Confirmed: true}, 1)
	require.True(t, biz.IsLicenseReadOnly(e))
	require.NoError(t, r.TestConnection(f.ctx, f.account.Id))
	_, e = r.PreviewOwnership(f.ctx, &pb.PreviewDNSOwnershipRequest{Id: s.ID, ProviderRecordId: "native-1"})
	require.NoError(t, e)
	r.Nodes.License = nil
	// The license runtime fixture has its own test keyring; isolate the rotation corpus.
	f = newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r = f.repo
	rotation := NewSecretRotationRepo(r.Nodes.client, nil, "sqlite3")
	require.NoError(t, rotation.ValidateStoredSecrets(f.ctx, r.Secrets))
	newKeys, e := crypto.NewKeyring("new-fake", map[string][]byte{"new-fake": bytes.Repeat([]byte{43}, 32), "m402-fake": bytes.Repeat([]byte{42}, 32)})
	require.NoError(t, e)
	progress := biz.RotationProgress{}
	for batches := 0; !progress.Complete && batches < 100; batches++ {
		progress, e = rotation.Batch(f.ctx, newKeys.ActiveKeyID(), 1, func(record biz.SecretRecord) (string, error) {
			plain, e := newKeys.Open(record.AAD, record.Ciphertext)
			if e != nil {
				return "", e
			}
			defer clear(plain)
			if newKeys.UsesActiveKey(record.Ciphertext) {
				return record.Ciphertext, nil
			}
			return newKeys.Seal(record.AAD, plain)
		})
		require.NoError(t, e)
	}
	require.True(t, progress.Complete)
	require.Positive(t, progress.Rewritten)
	row := r.Nodes.client.DNSAccount.GetX(f.ctx, f.account.Id)
	require.True(t, newKeys.UsesActiveKey(row.CredentialsCiphertext))
	require.Error(t, rotation.ValidateStoredSecrets(f.ctx, r.Secrets))
	require.NoError(t, rotation.ValidateStoredSecrets(f.ctx, newKeys))

	var scope secretScope
	for _, candidate := range masterSecretScopes {
		if candidate.name == "dns_account" {
			scope = candidate
			break
		}
	}
	require.Equal(t, "dns_account", scope.name, "DNS credential scope must remain in the rotation inventory")
	records, e := readSecretBatch(context.Background(), r.Nodes.client, scope, 0, 10)
	require.NoError(t, e)
	require.Len(t, records, 1)
	require.Equal(t, dnsCredentialAAD(row.ID), records[0].AAD)
}

// M4-02 NodeLifecycleReferences queries real DNS rows, never manufactures a withdrawal.
func TestM402NodeAndFutureReferences(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := newM402(t, c, "sqlite3")
	refs := &DNSNodeReferences{DNS: f.repo}
	n := &ent.Node{ID: 9007199254740993}
	ip := &ent.NodeIP{ID: 9007199254740994}
	members, e := refs.Capture(f.ctx, c, n, []*ent.NodeIP{ip})
	require.NoError(t, e)
	require.Empty(t, members)
	require.NoError(t, refs.CheckIPDeletion(f.ctx, c, ip))
	d := f.desired("192.0.2.10")
	d.NodeIDs = []uint64{n.ID}
	d.NodeIPIDs = []uint64{ip.ID}
	s, e := f.repo.Enqueue(f.ctx, d)
	require.NoError(t, e)
	_, e = refs.Capture(f.ctx, c, n, []*ent.NodeIP{ip})
	require.Error(t, e)
	require.Error(t, refs.CheckIPDeletion(f.ctx, c, ip))
	require.NoError(t, f.run(t, f.claim(t)))
	require.Error(t, refs.CheckIPDeletion(f.ctx, c, ip))
	d.Operation = "DELETE"
	_, e = f.repo.Enqueue(f.ctx, d)
	require.NoError(t, e)
	require.NoError(t, f.run(t, f.claim(t)))
	require.NoError(t, refs.CheckIPDeletion(f.ctx, c, ip))
	got := c.DNSRecordState.Query().Where(dnsrecordstate.IDEQ(s.ID)).OnlyX(f.ctx)
	require.Zero(t, got.IntentGeneration)
	_, e = c.ExecContext(f.ctx, "CREATE TABLE cdn_dns_future (id integer)")
	require.NoError(t, e)
	require.NoError(t, refs.CheckIPDeletion(f.ctx, c, ip))
	_, e = c.ExecContext(f.ctx, "INSERT INTO cdn_dns_future VALUES (1)")
	require.NoError(t, e)
	require.Error(t, refs.CheckIPDeletion(f.ctx, c, ip))
	require.Error(t, f.repo.DeleteRoot(f.ctx, f.root.Id))
	raw, e := json.Marshal(got)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "FAKE_M402_TOKEN")
}

// M4-02 / R-NODE-02/03: real DNS tables with no members do not disable normal node operations.
func TestM402ZeroDNSNodeLifecycleAdapter(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	dns := newM402(t, c, "sqlite3")
	f := m303Repository(t, c, "sqlite3")
	refs := &DNSNodeReferences{DNS: dns.repo}
	f.r.Store.References = append(f.r.Store.References, refs)
	ctx := t.Context()
	n := c.Node.GetX(ctx, f.id)
	added, e := f.r.Store.AddIPs(ctx, &pb.AddNodeIPsRequest{NodeId: f.id, Revision: n.Revision, Ips: []string{"192.0.2.88"}})
	require.NoError(t, e)
	require.Len(t, added.AdditionalIps, 1)
	ip := added.AdditionalIps[0]
	require.NoError(t, f.r.Store.DeleteIP(ctx, &pb.DeleteNodeIPRequest{NodeId: f.id, Id: ip.Id, Revision: ip.Revision}))
	events := []string{}
	lifecycle := NewNodeLifecycleRepo(f.r.Store, f.r, f.r.System, &m307Keys{events: &events})
	lifecycle.References = refs
	for _, action := range []biz.NodeLifecycleAction{biz.NodeDisable, biz.NodeEnable, biz.NodeDelete} {
		n = c.Node.GetX(ctx, f.id)
		_, e = lifecycle.Start(ctx, biz.NodeLifecycleInput{NodeID: f.id, Revision: n.Revision, Action: action})
		require.NoError(t, e)
		if action == biz.NodeEnable {
			m307Run(t, f, lifecycle, true)
			m307Apply(t, f)
		}
		m307Run(t, f, lifecycle, false)
		op, e := lifecycle.Get(ctx, f.id)
		require.NoError(t, e)
		require.Equal(t, "DONE", op.Stage)
	}
	require.NotNil(t, c.Node.GetX(ctx, f.id).DeletedAt)
	require.Zero(t, dns.provider.creates)
	require.Zero(t, dns.provider.deletes)
}

var _ dnsprovider.Provider = (*m402AccountProvider)(nil)

// R-DNS-01/06: unused roots/accounts can be removed; deletion never writes a provider.
func TestM402UnusedRootAndAccountDeletion(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	require.NoError(t, f.repo.DeleteRoot(f.ctx, f.root.Id))
	require.NoError(t, f.repo.DeleteAccount(f.ctx, f.account.Id))
	_, e := f.repo.GetRoot(f.ctx, f.root.Id)
	require.Error(t, e)
	_, e = f.repo.GetAccount(f.ctx, f.account.Id)
	require.Error(t, e)
	require.Zero(t, f.provider.deletes)
	require.Zero(t, f.provider.updates)
	require.Zero(t, f.provider.creates)
}

// R-DNS-03 / U-110: a record corrected by hand to the desired value is confirmed; other drift stays blocked.
func TestM402HandFixedRecordMatchingDesiredIsConfirmed(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	_, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	require.NoError(t, f.run(t, f.claim(t)))
	edit := func(value string) {
		row := f.provider.rows["native-1"]
		row.Values = []string{value}
		f.provider.rows["native-1"] = row
	}

	edit("192.0.2.20")
	state, e := f.repo.Enqueue(f.ctx, f.desired("192.0.2.20"))
	require.NoError(t, e)
	require.NoError(t, f.run(t, f.claim(t)))
	require.Equal(t, []string{"192.0.2.20"}, f.provider.rows["native-1"].Values)
	current, e := f.repo.Nodes.client.DNSRecordState.Get(f.ctx, state.ID)
	require.NoError(t, e)
	require.Equal(t, current.DesiredGeneration, current.ReadbackGeneration)

	edit("192.0.2.99")
	updates := f.provider.updates
	_, e = f.repo.Enqueue(f.ctx, f.desired("192.0.2.30"))
	require.NoError(t, e)
	require.Error(t, f.run(t, f.claim(t)))
	require.Equal(t, updates, f.provider.updates)
	require.Equal(t, []string{"192.0.2.99"}, f.provider.rows["native-1"].Values)
}
