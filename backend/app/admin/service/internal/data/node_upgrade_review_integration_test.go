//go:build integration && m308_review

package data

import (
	"bytes"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/upgradebatch"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/agentproto"
	appcrypto "cdn-go/pkg/crypto"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"database/sql"
	"encoding/json"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

func m308ReviewClient(t *testing.T, key string) (*ent.Client, string) {
	t.Helper()
	file := os.Getenv("CDN_M308_DEPENDENCIES")
	require.NotEmpty(t, file)
	raw, e := os.ReadFile(file)
	require.NoError(t, e)
	var d map[string]string
	require.NoError(t, json.Unmarshal(raw, &d))
	require.NotEmpty(t, d[key])
	db, e := sql.Open("pgx", d[key])
	require.NoError(t, e)
	driver := entsql.OpenDB(dialect.Postgres, db)
	c := ent.NewClient(ent.Driver(driver))
	t.Cleanup(func() { require.NoError(t, c.Close()) })
	return c, filepath.Dir(file)
}

// R-NODE-07: real PostgreSQL inventory fence, atomic fixed targets, lease fencing and rollback receipt.
func TestM308PostgresUpgradePlanAndConcurrentScheduling(t *testing.T) {
	c, base := m308ReviewClient(t, "dsn")
	marker := filepath.Join(base, "CORE_SUCCESS")
	if _, e := os.Stat(marker); e == nil {
		require.Equal(t, 2, c.UpgradeBatch.Query().CountX(t.Context()))
		require.Equal(t, 1, c.UpgradeBatch.Query().Where(upgradebatch.StatusEQ("FAILED")).CountX(t.Context()))
		require.Equal(t, 1, c.UpgradeBatch.Query().Where(upgradebatch.StatusEQ("CANCELLED")).CountX(t.Context()))
		return
	}
	require.NoError(t, c.Schema.Create(t.Context()))
	f := runM308Canary(t, c, "postgres")
	var group sync.WaitGroup
	results := make(chan *pb.NodeUpgrade, 2)
	failures := make(chan error, 2)
	for range 2 {
		group.Go(func() {
			p, e := f.r.Create(t.Context(), &pb.CreateNodeUpgradeRequest{RequestId: uuid.NewString(), Version: "1.10.0", NodeIds: f.ids[2:4]})
			if e != nil {
				failures <- e
			} else {
				results <- p
			}
		})
	}
	group.Wait()
	close(results)
	close(failures)
	require.Len(t, results, 1)
	require.Len(t, failures, 1)
	p := <-results
	jobs := make(chan *biz.TaskJob, 2)
	for range 2 {
		group.Go(func() {
			j, e := f.f.tasks.System.ClaimTask(t.Context(), f.f.now, []string{biz.NodeUpgradeTask})
			require.NoError(t, e)
			if j != nil {
				jobs <- j
			}
		})
	}
	group.Wait()
	close(jobs)
	require.Len(t, jobs, 1)
	j := <-jobs
	e := f.r.Execute(t.Context(), j)
	require.ErrorAs(t, e, new(*biz.TaskDeferred))
	require.NoError(t, f.f.tasks.System.FinishTask(t.Context(), j, f.f.now, e, ""))
	row, e := f.f.tasks.System.GetSystemTask(t.Context(), p.TaskId)
	require.NoError(t, e)
	_, e = f.f.tasks.System.CancelTask(t.Context(), &pb.CancelSystemTaskRequest{Id: row.Id, Revision: row.Revision})
	require.NoError(t, e)
	require.NoError(t, f.r.Reconcile(t.Context()))
	require.NoError(t, os.WriteFile(marker, []byte("TEST ONLY real PG canary/failure/concurrency/cancel passed\n"), 0600))
}

// Test fixture creation is explicit and separate from the retained-database branch; no production seeding.
func TestM308PrepareUIFixture(t *testing.T) {
	c, base := m308ReviewClient(t, "ui_dsn")
	ui := filepath.Join(base, "ui")
	file := filepath.Join(ui, "test-only-m308-ui.json")
	if _, e := os.Stat(file); e == nil {
		return
	}
	ctx := appViewer.NewSystemViewerContext(context.Background())
	keys, e := appcrypto.LoadKeyringFile(filepath.Join(ui, "master-test-only-keys.json"))
	require.NoError(t, e)
	area, e := c.Area.Create().SetName("TEST ONLY M308 upgrade area").SetEnabled(true).Save(ctx)
	require.NoError(t, e)
	fixture := map[string]any{}
	for i, label := range []string{"upgrade", "old", "offline", "empty"} {
		id := uint64(9007199254742101 + i)
		name := "TEST ONLY M308 " + label
		_, e := c.Node.Create().SetID(id).SetAreaID(area.ID).SetMainIP("192.0.2.188").SetName(name).SetType(node.TypeL1).SetStatus(node.StatusENABLED).Save(ctx)
		require.NoError(t, e)
		credential := bytes.Repeat([]byte{0x54}, 32)
		sealed, e := keys.Seal(biz.NodeAgentCredentialAAD(id), credential)
		require.NoError(t, e)
		at := time.Now().UTC()
		if label == "offline" {
			at = at.Add(-2 * time.Minute)
		}
		v := "1.9.0"
		if label == "old" {
			v = "1.8.0"
		}
		_, e = c.NodeAgent.Create().SetNodeID(id).SetInstallationID(uuid.NewString()).SetRegistrationRequestID(uuid.NewString()).SetCredentialHash(agentproto.CredentialHash(credential)).SetCredentialCiphertext(sealed).SetAgentVersion(v).SetLastHeartbeatAt(at).SetOs("linux").SetArch("amd64").Save(ctx)
		require.NoError(t, e)
		fixture[label+"NodeId"] = strconv.FormatUint(id, 10)
		fixture[label+"NodeName"] = name
	}
	artifact, e := testnodeartifacts.Create(filepath.Join(ui, "test-only-m308-artifacts"))
	require.NoError(t, e)
	directory := filepath.Join(filepath.Dir(artifact.Directory), "1.10.0")
	require.NoError(t, os.Rename(artifact.Directory, directory))
	artifact.Directory = directory
	artifact.Manifest.Version = "1.10.0"
	artifact.Manifest.MinimumUpgradeVersion = "1.9.0"
	require.NoError(t, artifact.SaveManifest())
	raw, e := json.Marshal(nodeartifacts.Config{Releases: []nodeartifacts.Entry{{Version: "1.10.0", Components: nodeartifacts.Components{Agent: "test-only-agent.txt", OpenResty: "test-only-openresty.txt", Filebeat: "test-only-filebeat.txt"}}}})
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(artifact.ConfigFile, raw, 0600))
	fixture["catalog"] = artifact.ConfigFile
	fixture["publicKey"] = artifact.KeyFile
	raw, e = json.MarshalIndent(fixture, "", "  ")
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(file, raw, 0600))
}
