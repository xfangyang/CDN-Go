package data

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/configblob"
	"cdn-go/app/admin/service/internal/data/ent/configstate"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodeconfigversion"
	"cdn-go/app/admin/service/internal/data/ent/secretrotation"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/configbundle"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

type m303Fixture struct {
	f      *m302Fixture
	r      *NodeConfigRepo
	c      *ent.Client
	id     uint64
	public ed25519.PublicKey
}

func m303Repository(t *testing.T, c *ent.Client, driver string) *m303Fixture {
	t.Helper()
	f := m302Repository(t, c, driver)
	request := f.request(t, "C")
	request.AgentVersion = "TEST ONLY M303"
	id, e := f.agents.RegisterAgent(t.Context(), request)
	require.NoError(t, e)
	require.NoError(t, c.Node.UpdateOneID(id).SetStatus(node.StatusENABLED).SetType(node.TypeL1).Exec(t.Context()))
	public, private, e := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, e)
	r := NewNodeConfigRepo(f.agents.Store, f.tasks.System, private)
	f.agents.Versions = r
	return &m303Fixture{f: f, r: r, c: c, id: id, public: public}
}
func (f *m303Fixture) next(t *testing.T) *biz.TaskJob {
	t.Helper()
	f.f.now = f.f.now.Add(2 * time.Second)
	require.NoError(t, f.r.Merge(t.Context()))
	job, e := f.r.System.ClaimTask(t.Context(), f.f.now, []string{biz.ConfigBuildTask})
	require.NoError(t, e)
	require.NotNil(t, job)
	return job
}
func (f *m303Fixture) input(t *testing.T, job *biz.TaskJob) biz.ConfigBuildInput {
	t.Helper()
	raw, e := f.r.System.LoadTaskPayload(t.Context(), job)
	require.NoError(t, e)
	defer clear(raw)
	var in biz.ConfigBuildInput
	require.NoError(t, json.Unmarshal(raw, &in))
	return in
}
func (f *m303Fixture) run(t *testing.T) uint64 {
	t.Helper()
	job := f.next(t)
	id, e := f.r.Build(t.Context(), job, f.input(t, job))
	require.NoError(t, e)
	require.Equal(t, f.id, id)
	require.NoError(t, f.r.System.FinishTask(t.Context(), job, f.f.now, nil, ""))
	v, e := f.r.DesiredVersion(t.Context(), f.id)
	require.NoError(t, e)
	return v
}
func (f *m303Fixture) edit(t *testing.T, name string) {
	t.Helper()
	n, e := f.f.agents.Store.Get(t.Context(), f.id)
	require.NoError(t, e)
	_, e = f.f.agents.Store.Update(t.Context(), &pb.UpdateNodeRequest{Id: f.id, Revision: n.Revision, Data: &pb.Node{Name: proto.String(name)}, UpdateMask: m301Mask("name")})
	require.NoError(t, e)
}
func TestM303AtomicChangeMergeAndRecovery(t *testing.T) {
	runM303Atomic(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM303Atomic(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	ctx := t.Context()
	f := m303Repository(t, c, driver)
	empty, e := f.r.GetPublication(ctx, f.id)
	require.NoError(t, e)
	require.Equal(t, "SAVED", empty.Status)
	fail := true
	c.ChangeOutbox.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail {
				return nil, errors.New("TEST ONLY outbox write rejected")
			}
			return next.Mutate(ctx, m)
		})
	})
	original := c.Node.GetX(ctx, f.id).Name
	n, e := f.f.agents.Store.Get(ctx, f.id)
	require.NoError(t, e)
	_, e = f.f.agents.Store.Update(ctx, &pb.UpdateNodeRequest{Id: f.id, Revision: n.Revision, Data: &pb.Node{Name: proto.String("TEST ONLY rollback")}, UpdateMask: m301Mask("name")})
	require.Error(t, e)
	require.Equal(t, original, c.Node.GetX(ctx, f.id).Name)
	require.Zero(t, c.ChangeOutbox.Query().CountX(ctx))
	fail = false
	f.edit(t, "TEST ONLY first change")
	f.edit(t, "TEST ONLY second change")
	require.NoError(t, f.r.Merge(ctx))
	require.Zero(t, c.SystemTask.Query().CountX(ctx), "two-second window is not ready")
	job := f.next(t)
	require.Equal(t, 1, c.SystemTask.Query().CountX(ctx), "changes for one node share one durable build")
	in := f.input(t, job)
	_, e = f.r.Build(ctx, job, in)
	require.NoError(t, e)
	_, e = f.r.Build(ctx, job, in)
	require.NoError(t, e)
	require.Equal(t, 1, c.NodeConfigVersion.Query().CountX(ctx))
	version, e := f.r.DesiredVersion(ctx, f.id)
	require.NoError(t, e)
	require.Equal(t, uint64(1), version)
	// Crash after publication commit but before finishing the queue lease: reclaimed work keeps the same version.
	f.f.now = f.f.now.Add(biz.TaskLease)
	reclaimed, e := f.r.System.ClaimTask(ctx, f.f.now, []string{biz.ConfigBuildTask})
	require.NoError(t, e)
	require.NotNil(t, reclaimed)
	require.Greater(t, reclaimed.Revision, job.Revision)
	_, e = f.r.Build(ctx, job, in)
	require.Error(t, e, "stale worker cannot publish or fail a current projection")
	_, e = f.r.Build(ctx, reclaimed, in)
	require.NoError(t, e)
	require.Equal(t, 1, c.NodeConfigVersion.Query().CountX(ctx))
	require.NoError(t, f.r.System.FinishTask(ctx, reclaimed, f.f.now, nil, ""))
	file, e := f.r.Download(ctx, f.id, 1)
	require.NoError(t, e)
	require.NoError(t, configbundle.Verify(f.public, file.Metadata, file.Content))
	b, e := configbundle.Decode(file.Content)
	require.NoError(t, e)
	require.Equal(t, "TEST ONLY second change", b.Node.Name)
	require.Empty(t, b.Sites)
	require.Len(t, b.Digests, 12)
	stored := c.ConfigBlob.GetX(ctx, file.Metadata.SHA256)
	require.True(t, strings.HasPrefix(stored.ContentCiphertext, "enc:v1:"))
	require.NotContains(t, stored.ContentCiphertext, b.Keys.Current)
	clear(file.Content)
	require.NoError(t, f.r.Result(ctx, f.id, &agentpb.ConfigResultRequest{Version: 1, Status: "APPLIED"}))
	effective, e := f.r.GetPublication(ctx, f.id)
	require.NoError(t, e)
	require.Equal(t, "SYNCED", effective.Status)
	require.Equal(t, uint64(1), effective.AppliedVersion)
}
func TestM303OldResultsCapabilityReadOnlyAndDeduplication(t *testing.T) {
	runM303Reports(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM303Reports(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	ctx := t.Context()
	f := m303Repository(t, c, driver)
	require.NoError(t, f.r.RetryPublication(ctx, f.id))
	require.Equal(t, uint64(1), f.run(t))
	file, e := f.r.Download(ctx, f.id, 1)
	require.NoError(t, e)
	clear(file.Content)
	// The second identical snapshot reuses the encrypted blob, but its signature is version-bound.
	require.NoError(t, f.r.RetryPublication(ctx, f.id))
	require.Equal(t, uint64(2), f.run(t))
	require.Equal(t, 1, c.ConfigBlob.Query().CountX(ctx))
	old := &agentpb.ConfigResultRequest{Version: 1, Status: "APPLIED"}
	require.NoError(t, f.r.Result(ctx, f.id, old))
	require.NoError(t, f.r.Result(ctx, f.id, old))
	state, e := f.r.GetPublication(ctx, f.id)
	require.NoError(t, e)
	require.Equal(t, uint64(2), state.DesiredVersion)
	require.Zero(t, state.AppliedVersion)
	require.Equal(t, "PENDING", state.Status, "old result updates history only")
	require.Error(t, f.r.Result(ctx, f.id, &agentpb.ConfigResultRequest{Version: 1, Status: "FAILED", ErrorCode: "TEST_ONLY_CHANGED"}))
	_, e = f.r.Download(ctx, f.id+1000, 2)
	require.Error(t, e)
	_, e = f.r.Download(ctx, f.id, 99)
	require.Error(t, e)
	file, e = f.r.Download(ctx, f.id, 2)
	require.NoError(t, e)
	clear(file.Content)
	require.NoError(t, c.LicenseRuntime.UpdateOneID(1).SetBlockedReason("SUSPENDED").Exec(ctx))
	require.True(t, biz.IsLicenseReadOnly(f.r.RetryPublication(ctx, f.id)))
	require.True(t, biz.IsLicenseReadOnly(f.r.Merge(ctx)))
	file, e = f.r.Download(ctx, f.id, 2)
	require.NoError(t, e, "read-only keeps already-published configuration readable")
	clear(file.Content)
	failed := &agentpb.ConfigResultRequest{Version: 2, Status: "FAILED", RollbackVersion: 1, ErrorCode: "OPENRESTY_TEST_FAILED", ErrorSummary: "TEST ONLY private diagnostics"}
	require.NoError(t, f.r.Result(ctx, f.id, failed), "read-only still records bounded apply results")
	state, e = f.r.GetPublication(ctx, f.id)
	require.NoError(t, e)
	require.Equal(t, "FAILED", state.Status)
	require.Equal(t, uint64(1), state.AppliedVersion)
	row, e := f.r.version(ctx, c, f.id, 2)
	require.NoError(t, e)
	require.NotContains(t, row.ResultCiphertext, "private diagnostics")
	require.True(t, strings.HasPrefix(row.ResultCiphertext, "enc:v1:"))
	require.Error(t, c.ConfigState.Update().Where(configstate.NodeIDEQ(f.id)).SetDesiredVersion(99).Exec(biz.WithAgentIngest(ctx)), "ingest cannot write desired versions")
	require.Error(t, c.ConfigBlob.Create().SetID(strings.Repeat("a", 64)).SetSize(1).SetContentCiphertext("TEST ONLY").Exec(biz.WithAgentIngest(ctx)), "ingest cannot create blobs")
	m206Activate(t, f.f.license, f.f.signer)
	agent, e := c.NodeAgent.Query().Where(nodeagent.NodeIDEQ(f.id)).Only(ctx)
	require.NoError(t, e)
	require.NoError(t, c.NodeAgent.UpdateOne(agent).SetSupportedSchemaVersions([]uint32{2}).Exec(ctx))
	require.Error(t, f.r.RetryPublication(ctx, f.id))
	require.NoError(t, c.NodeAgent.UpdateOne(agent).SetSupportedSchemaVersions([]uint32{1}).Exec(ctx))
	require.NoError(t, f.r.RetryPublication(ctx, f.id))
	job := f.next(t)
	require.NoError(t, c.NodeAgent.UpdateOne(agent).SetSupportedSchemaVersions([]uint32{2}).Exec(ctx))
	_, e = f.r.Build(ctx, job, f.input(t, job))
	require.Error(t, e)
	require.Equal(t, 2, c.NodeConfigVersion.Query().CountX(ctx))
	state, e = f.r.GetPublication(ctx, f.id)
	require.NoError(t, e)
	require.Equal(t, "CAPABILITY_UNSUPPORTED", state.LastError)
	require.NoError(t, c.NodeAgent.UpdateOne(agent).SetSupportedSchemaVersions([]uint32{1}).Exec(ctx))
	saved := f.r.Signer
	f.r.Signer = nil
	_, e = f.r.Build(ctx, job, f.input(t, job))
	require.Error(t, e)
	require.Equal(t, 2, c.NodeConfigVersion.Query().CountX(ctx))
	f.r.Signer = saved
	require.NoError(t, f.r.System.FinishTask(ctx, job, f.f.now, e, ""))
	require.NoError(t, c.NodeAgent.UpdateOne(agent).SetCredentialRevokedAt(f.f.now).Exec(ctx))
	_, e = f.r.Download(ctx, f.id, 1)
	require.Error(t, e)
	require.Error(t, f.r.Result(ctx, f.id, old))
}
func TestM303ProtectedRetentionAndDailyKeys_U041(t *testing.T) {
	runM303Retention(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM303Retention(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	ctx := t.Context()
	f := m303Repository(t, c, driver)
	require.NoError(t, f.r.RetryPublication(ctx, f.id))
	f.run(t)
	file, e := f.r.Download(ctx, f.id, 1)
	require.NoError(t, e)
	b, e := configbundle.Decode(file.Content)
	require.NoError(t, e)
	clear(file.Content)
	require.NoError(t, f.r.Result(ctx, f.id, &agentpb.ConfigResultRequest{Version: 1, Status: "APPLIED"}))
	for version := 2; version <= 22; version++ {
		f.edit(t, "TEST ONLY version "+string(rune('A'+version)))
		require.Equal(t, uint64(version), f.run(t))
	}
	require.Equal(t, 21, c.NodeConfigVersion.Query().CountX(ctx), "latest 20 plus the protected applied v1")
	_, e = f.r.version(ctx, c, f.id, 1)
	require.NoError(t, e)
	_, e = f.r.version(ctx, c, f.id, 2)
	require.Error(t, e)
	file, e = f.r.Download(ctx, f.id, 22)
	require.NoError(t, e)
	latest, e := configbundle.Decode(file.Content)
	require.NoError(t, e)
	clear(file.Content)
	require.Equal(t, b.Keys, latest.Keys)
	require.NoError(t, f.r.Result(ctx, f.id, &agentpb.ConfigResultRequest{Version: 22, Status: "APPLIED"}))
	f.edit(t, "TEST ONLY release old reference")
	f.run(t)
	require.Equal(t, 20, c.NodeConfigVersion.Query().CountX(ctx))
	_, e = f.r.version(ctx, c, f.id, 1)
	require.Error(t, e)
	require.Equal(t, 20, c.ConfigBlob.Query().CountX(ctx), "unreferenced blobs are collected with their versions")
	// A new UTC day schedules a durable change without an API edit, retaining exactly the previously used key.
	f.f.now = f.f.now.Add(24 * time.Hour)
	m206Activate(t, f.f.license, f.f.signer)
	require.NoError(t, f.r.Merge(ctx))
	require.Equal(t, uint64(24), f.run(t))
	file, e = f.r.Download(ctx, f.id, 24)
	require.NoError(t, e)
	rotated, e := configbundle.Decode(file.Content)
	require.NoError(t, e)
	clear(file.Content)
	require.NotEqual(t, b.Keys.Current, rotated.Keys.Current)
	require.Equal(t, b.Keys.Current, rotated.Keys.Previous)
	// GC respects references from every node, even though normal per-node payloads rarely deduplicate across nodes.
	s, e := configStateRow(ctx, c, f.id, false)
	require.NoError(t, e)
	old, e := f.r.version(ctx, c, f.id, 5)
	require.NoError(t, e)
	require.NoError(t, c.NodeConfigVersion.Create().SetNodeID(f.id+100).SetVersion(1).SetGeneration(1).SetBlobSha256(old.BlobSha256).SetSchemaVersion(1).SetSignature("TEST ONLY reference pin").Exec(ctx))
	for i := 0; i < 3; i++ {
		f.edit(t, "TEST ONLY GC reference "+string(rune('a'+i)))
		f.run(t)
	}
	_, e = c.ConfigBlob.Get(ctx, old.BlobSha256)
	require.NoError(t, e, "other node reference keeps shared blob")
	require.Positive(t, s.DesiredVersion)
}
func TestM303SHAKeyRotationResumesAndRejectsCorruption(t *testing.T) {
	runM303Rotation(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM303Rotation(t *testing.T, c *ent.Client, driver string) {
	t.Helper()
	ctx := enttest.NewSystemViewerCtx(t.Context())
	old, both, current := m208Keys(t)
	for _, sha := range []string{strings.Repeat("a", 64), strings.Repeat("b", 64)} {
		sealed, e := old.Seal(biz.ConfigBlobAAD(sha), []byte("TEST ONLY compressed content"))
		require.NoError(t, e)
		require.NoError(t, c.ConfigBlob.Create().SetID(sha).SetSize(1).SetContentCiphertext(sealed).Exec(ctx))
	}
	sealed, e := old.Seal(biz.ConfigKeysAAD(7), []byte("TEST ONLY keys"))
	require.NoError(t, e)
	require.NoError(t, c.ConfigState.Create().SetNodeID(7).SetKeysCiphertext(sealed).Exec(ctx))
	sealed, e = old.Seal(biz.ConfigResultAAD(7, 1), []byte("TEST ONLY result"))
	require.NoError(t, e)
	require.NoError(t, c.NodeConfigVersion.Create().SetNodeID(7).SetVersion(1).SetGeneration(1).SetBlobSha256(strings.Repeat("a", 64)).SetSchemaVersion(1).SetSignature("TEST ONLY").SetResultCiphertext(sealed).Exec(ctx))
	repo := NewSecretRotationRepo(c, nil, driver)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, old))
	require.NoError(t, c.SecretRotation.Create().SetID(1).SetTargetKeyID(both.ActiveKeyID()).SetScope(10).Exec(ctx))
	progress, e := (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 1, 1)
	require.NoError(t, e)
	require.Equal(t, strings.Repeat("a", 64), progress.CursorKey)
	require.Zero(t, progress.Cursor)
	repo = NewSecretRotationRepo(c, nil, driver)
	status, e := repo.Status(ctx)
	require.NoError(t, e)
	require.Equal(t, progress, status)
	progress, e = (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 1, 0)
	require.NoError(t, e)
	require.True(t, progress.Complete)
	require.Equal(t, uint64(4), progress.Rewritten)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, current))
	sha := strings.Repeat("a", 64)
	require.NoError(t, c.ConfigBlob.UpdateOneID(sha).SetContentCiphertext("TEST ONLY forbidden plaintext").Exec(ctx))
	e = repo.ValidateStoredSecrets(ctx, current)
	require.Error(t, e)
	require.Contains(t, e.Error(), "key="+sha)
	require.NotContains(t, e.Error(), "forbidden plaintext")
	_, e = (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 10, 0)
	require.Error(t, e)
	require.Equal(t, secretrotation.StatusRUNNING, c.SecretRotation.GetX(ctx, 1).Status)
	require.Equal(t, 2, c.ConfigBlob.Query().Where(configblob.SizeEQ(1)).CountX(ctx))
	require.Equal(t, 1, c.NodeConfigVersion.Query().Where(nodeconfigversion.NodeIDEQ(7)).CountX(ctx))
}

func TestM303CancelledBuildIsVisibleAndRetryable(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	ctx := t.Context()
	require.NoError(t, f.r.RetryPublication(ctx, f.id))
	f.f.now = f.f.now.Add(2 * time.Second)
	require.NoError(t, f.r.Merge(ctx))
	task, e := c.SystemTask.Query().Only(ctx)
	require.NoError(t, e)
	queued, e := f.r.System.GetSystemTask(ctx, task.ID)
	require.NoError(t, e)
	_, e = f.r.System.CancelTask(ctx, &pb.CancelSystemTaskRequest{Id: queued.Id, Revision: queued.Revision})
	require.NoError(t, e)
	state, e := f.r.GetPublication(ctx, f.id)
	require.NoError(t, e)
	require.Equal(t, "FAILED", state.Status)
	require.Equal(t, "TASK_CANCELLED", state.LastError)
	require.NoError(t, f.r.RetryPublication(ctx, f.id))
	require.Equal(t, uint64(1), f.run(t))
}

type m303SnapshotClock struct{ run func() }

func (s m303SnapshotClock) Snapshot(context.Context, *ent.Client, *configbundle.Bundle) ([]string, error) {
	s.run()
	return nil, nil
}

// R-CFG-03 / M2 task fences: an expired lease cannot commit a configuration even if encoding finished.
func TestM303LeaseIsRecheckedBeforePublication(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	ctx := t.Context()
	require.NoError(t, f.r.RetryPublication(ctx, f.id))
	job := f.next(t)
	f.r.Sources = []ConfigSnapshotSource{m303SnapshotClock{run: func() { f.f.now = f.f.now.Add(biz.TaskLease) }}}
	_, e := f.r.Build(ctx, job, f.input(t, job))
	require.Error(t, e)
	require.Zero(t, c.NodeConfigVersion.Query().CountX(ctx))
	require.Zero(t, c.ConfigBlob.Query().CountX(ctx))
}
