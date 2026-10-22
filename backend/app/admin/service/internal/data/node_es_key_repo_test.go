package data

import (
	"context"
	"fmt"
	"testing"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeeskey"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/esx"
	"github.com/stretchr/testify/require"
)

type m307KeyES struct {
	keys        map[string]bool
	created     int
	lostCreate  bool
	lostRevoke  bool
	beforeStore func()
}

func (*m307KeyES) EnsureNodeLogStreams(context.Context) error { return nil }
func (*m307KeyES) NodeEndpoint() (string, []byte, error) {
	return "https://TEST_ONLY_ES.invalid:9200", []byte("TEST_ONLY_PUBLIC_CA"), nil
}
func (f *m307KeyES) CreateNodeKey(_ context.Context, name string) (*esx.NodeKey, error) {
	f.created++
	f.keys[name] = true
	if f.beforeStore != nil {
		f.beforeStore()
	}
	if f.lostCreate {
		f.lostCreate = false
		return nil, fmt.Errorf("TEST_ONLY_COMMITTED_RESPONSE_LOST")
	}
	return &esx.NodeKey{ID: fmt.Sprintf("TEST_ONLY_ID_%d", f.created), Name: name, APIKey: fmt.Sprintf("TEST_ONLY_API_KEY_%d", f.created)}, nil
}
func (f *m307KeyES) RevokeNodeKeyName(_ context.Context, name string) error {
	f.keys[name] = false
	if f.lostRevoke {
		f.lostRevoke = false
		return fmt.Errorf("TEST_ONLY_REVOKE_READBACK_LOST")
	}
	return nil
}

func m307KeyOperation(t *testing.T, c *ent.Client, keys biz.SecretStore, n *ent.Node, action nodelifecycleoperation.Action, stage string, now time.Time) (*ent.NodeLifecycleOperation, *biz.TaskJob) {
	t.Helper()
	ctx := enttest.NewSystemViewerCtx(t.Context())
	event := fmt.Sprintf("TEST_ONLY_M307_KEY_%d_%d", n.ID, c.Outbox.Query().CountX(ctx))
	sealed, e := keys.Seal(biz.NotificationAAD(event), []byte("{}"))
	require.NoError(t, e)
	job := c.Outbox.Create().SetType(biz.NodeLifecycleTask).SetEventKey(event).SetPayloadCiphertext(sealed).SetStatus(outbox.StatusRUNNING).SetNextAttemptAt(now).SetLeaseUntil(now.Add(time.Minute)).SaveX(ctx)
	c.SystemTask.Create().SetID(job.ID).SetOutboxID(job.ID).SetType(biz.NodeLifecycleTask).SetName("TEST ONLY KEY LIFECYCLE").SetIdempotencyKey(event).SaveX(ctx)
	op := c.NodeLifecycleOperation.Create().SetNodeID(n.ID).SetAction(action).SetStage(stage).SetRequestRevision(n.Revision).SetTaskID(job.ID).SaveX(ctx)
	require.NoError(t, c.Node.UpdateOneID(n.ID).SetLifecycleOperationID(op.ID).Exec(ctx))
	return op, &biz.TaskJob{ID: job.ID, Revision: job.Revision, Kind: biz.NodeLifecycleTask}
}

func TestM307ESKeyLostResponseAndReenableNeverRevivesOldKey_R_NODE_02_03(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	ctx := enttest.NewSystemViewerCtx(t.Context())
	keys, _, _ := m208Keys(t)
	now := time.Now().UTC()
	n := c.Node.Create().SetAreaID(1).SetMainIP("192.0.2.77").SetStatus(node.StatusENABLED).SaveX(ctx)
	es := &m307KeyES{keys: map[string]bool{}, lostCreate: true}
	store := NewNodeRepo(c, "sqlite3", nil)
	store.Now = func() time.Time { return now }
	r := NewNodeESKeyRepo(store, keys, es)
	op, job := m307KeyOperation(t, c, keys, n, nodelifecycleoperation.ActionINITIALIZE, "ENSURE_KEY", now)
	jobCtx := WithNodeESKeyJob(ctx, job)
	require.Error(t, r.Ensure(jobCtx, n.ID, op.ID))
	pending := c.NodeESKey.Query().OnlyX(ctx)
	require.Equal(t, nodeeskey.StatusCREATING, pending.Status)
	require.Nil(t, pending.CredentialCiphertext)
	require.True(t, es.keys[pending.StableName])
	// A new repo instance recovers the same durable intent after process loss.
	r = NewNodeESKeyRepo(store, keys, es)
	require.NoError(t, r.Ensure(jobCtx, n.ID, op.ID))
	require.Equal(t, 2, es.created)
	require.Equal(t, 1, c.NodeESKey.Query().CountX(ctx))
	active := c.NodeESKey.Query().OnlyX(ctx)
	require.Equal(t, pending.StableName, active.StableName)
	require.NotContains(t, *active.CredentialCiphertext, "TEST_ONLY_API_KEY")
	value, e := r.Credential(ctx, n.ID)
	require.NoError(t, e)
	require.Equal(t, "TEST_ONLY_ID_2", value.KeyId)
	require.NoError(t, r.Ensure(jobCtx, n.ID, op.ID))
	require.Equal(t, 2, es.created)
	// Expired/replaced execution leases cannot mutate an already active key.
	stale := *job
	stale.Revision++
	require.Error(t, r.Ensure(WithNodeESKeyJob(ctx, &stale), n.ID, op.ID))
	require.Error(t, r.Revoke(WithNodeESKeyJob(ctx, &stale), n.ID))
	require.NoError(t, c.NodeLifecycleOperation.UpdateOne(op).SetStatus(nodelifecycleoperation.StatusDONE).Exec(ctx))
	stop, stopJob := m307KeyOperation(t, c, keys, n, nodelifecycleoperation.ActionDISABLE, "REVOKE_KEYS", now)
	require.NoError(t, c.Node.UpdateOneID(n.ID).SetStatus(node.StatusDISABLED).Exec(ctx))
	es.lostRevoke = true
	require.Error(t, r.Revoke(WithNodeESKeyJob(ctx, stopJob), n.ID))
	require.Equal(t, nodeeskey.StatusACTIVE, c.NodeESKey.GetX(ctx, active.ID).Status)
	require.False(t, es.keys[active.StableName])
	require.NoError(t, r.Revoke(WithNodeESKeyJob(ctx, stopJob), n.ID))
	require.NoError(t, r.Revoke(WithNodeESKeyJob(ctx, stopJob), n.ID))
	_, e = r.Credential(ctx, n.ID)
	require.Error(t, e)
	require.NoError(t, c.NodeLifecycleOperation.UpdateOne(stop).SetStatus(nodelifecycleoperation.StatusDONE).Exec(ctx))
	require.NoError(t, c.Node.UpdateOneID(n.ID).SetStatus(node.StatusENABLED).Exec(ctx))
	resume, resumeJob := m307KeyOperation(t, c, keys, n, nodelifecycleoperation.ActionENABLE, "ENSURE_KEY", now)
	require.NoError(t, r.Ensure(WithNodeESKeyJob(ctx, resumeJob), n.ID, resume.ID))
	value, e = r.Credential(ctx, n.ID)
	require.NoError(t, e)
	require.Equal(t, uint64(2), value.Generation)
	require.NotEqual(t, *active.KeyID, value.KeyId)
	require.False(t, es.keys[active.StableName])
	require.Error(t, r.Revoke(WithNodeESKeyJob(ctx, stopJob), n.ID), "an old operation cannot revoke the new generation")
}

func TestM307ESKeySecretsParticipateInRotationAndAAD(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	ctx := enttest.NewSystemViewerCtx(t.Context())
	old, both, current := m208Keys(t)
	sealed, e := old.Seal(NodeESKeyAAD(7, 1), []byte("TEST_ONLY_SECRET"))
	require.NoError(t, e)
	row := c.NodeESKey.Create().SetNodeID(7).SetGeneration(1).SetOperationID(19).SetStableName("TEST_ONLY_INTENT").SetCredentialCiphertext(sealed).SaveX(ctx)
	repo := NewSecretRotationRepo(c, nil, "sqlite3")
	require.NoError(t, repo.ValidateStoredSecrets(ctx, old))
	require.Error(t, repo.ValidateStoredSecrets(ctx, current))
	p, e := (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 1, 0)
	require.NoError(t, e)
	require.True(t, p.Complete)
	require.Equal(t, uint64(1), p.Rewritten)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, current))
	require.NoError(t, c.NodeESKey.UpdateOne(row).SetGeneration(2).Exec(ctx))
	require.Error(t, repo.ValidateStoredSecrets(ctx, current), "node/generation AAD prevents transplant")
}

func TestM307ESKeyReadonlyCanReadExistingButCannotMint_R_LIC_05(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	ctx := enttest.NewSystemViewerCtx(t.Context())
	f := m302Repository(t, c, "sqlite3")
	n := c.Node.Create().SetAreaID(f.area).SetMainIP("192.0.2.178").SetStatus(node.StatusENABLED).SaveX(ctx)
	op, job := m307KeyOperation(t, c, f.agents.Secrets, n, nodelifecycleoperation.ActionINITIALIZE, "ENSURE_KEY", f.now)
	es := &m307KeyES{keys: map[string]bool{}}
	r := NewNodeESKeyRepo(f.agents.Store, f.agents.Secrets, es)
	require.NoError(t, r.Ensure(WithNodeESKeyJob(ctx, job), n.ID, op.ID))
	require.Equal(t, 1, es.created)
	require.NoError(t, c.SystemTask.UpdateOneID(job.ID).SetCancelRequestedAt(f.now).Exec(ctx))
	var cancelled *biz.TaskCancellation
	require.ErrorAs(t, r.Ensure(WithNodeESKeyJob(ctx, job), n.ID, op.ID), &cancelled)
	require.Equal(t, 1, es.created)
	require.NoError(t, c.SystemTask.UpdateOneID(job.ID).ClearCancelRequestedAt().Exec(ctx))
	f.license.Now = func() time.Time { return f.now.Add(40 * 24 * time.Hour) }
	require.True(t, biz.IsLicenseReadOnly(r.Ensure(WithNodeESKeyJob(ctx, job), n.ID, op.ID)))
	require.Equal(t, 1, es.created)
	value, e := r.Credential(ctx, n.ID)
	require.NoError(t, e)
	require.Equal(t, uint64(1), value.Generation)
	require.False(t, licenseMutationExempt(biz.WithAgentIngest(ctx), c.NodeESKey.Create().SetNodeID(n.ID).Mutation()))
	missing := NewNodeESKeyRepo(f.agents.Store, f.agents.Secrets, nil)
	require.Error(t, missing.Ensure(WithNodeESKeyJob(ctx, job), n.ID, op.ID))
	var typedNil *esx.Client
	missing = NewNodeESKeyRepo(f.agents.Store, f.agents.Secrets, typedNil)
	require.Nil(t, missing.ES)
	require.ErrorContains(t, missing.Ensure(WithNodeESKeyJob(ctx, job), n.ID, op.ID), "ES_NODE_KEY_UNAVAILABLE")
}
