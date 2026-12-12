package data

import (
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/installtoken"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/nodeartifacts"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

// M3-10/U-038/U-050: token reads end at consumption; exact node binding follows
// terminal per-node history only, and never grants an earlier Agent version.
func TestM310CurrentRepairBindingAndArtifactBoundary(t *testing.T) {
	runM310CurrentBinding(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM310CurrentBinding(t *testing.T, c *ent.Client, driver string) {
	f := m302Repository(t, c, driver)
	ctx := t.Context()
	artifact, e := testnodeartifacts.Create(t.TempDir())
	require.NoError(t, e)
	require.NoError(t, artifact.AddUpgrade())
	// Give the upgraded Agent a distinct filename to make grant assertions precise.
	dir := filepath.Join(filepath.Dir(artifact.Directory), "1.10.0")
	signedRaw, e := os.ReadFile(filepath.Join(dir, "manifest.json"))
	require.NoError(t, e)
	signed, e := licenseproto.DecodeSignedRelease(signedRaw)
	require.NoError(t, e)
	m, e := licenseproto.VerifyRelease(signed, artifact.Public)
	require.NoError(t, e)
	require.NoError(t, os.Rename(filepath.Join(dir, m.Files[0].Name), filepath.Join(dir, "test-only-agent-v2.txt")))
	m.Files[0].Name = "test-only-agent-v2.txt"
	signed, e = licenseproto.SignRelease(m, artifact.Private)
	require.NoError(t, e)
	signedRaw, e = json.Marshal(signed)
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), signedRaw, 0600))
	raw, e := os.ReadFile(artifact.ConfigFile)
	require.NoError(t, e)
	var catalogConfig nodeartifacts.Config
	require.NoError(t, json.Unmarshal(raw, &catalogConfig))
	catalogConfig.Releases[1].Components.Agent = m.Files[0].Name
	raw, e = json.Marshal(catalogConfig)
	require.NoError(t, e)
	require.NoError(t, os.WriteFile(artifact.ConfigFile, raw, 0600))
	catalog, e := nodeartifacts.Load(artifact.ConfigFile, artifact.Public)
	require.NoError(t, e)
	f.agents.Catalog = catalog
	request := f.request(t, "T")
	initial, e := f.agents.Installation(ctx, 0, request.InstallToken)
	require.NoError(t, e)
	require.Len(t, initial, 3)
	id, e := f.agents.RegisterAgent(ctx, request)
	require.NoError(t, e)
	_, e = f.agents.Installation(ctx, 0, request.InstallToken)
	require.Error(t, e)
	current, e := f.agents.Installation(ctx, id, "")
	require.NoError(t, e)
	require.Equal(t, initial, current)
	next, e := catalog.Get("1.10.0")
	require.NoError(t, e)
	agent := next.Files[0]
	batch, e := c.UpgradeBatch.Create().SetRequestID(uuid.NewString()).SetVersion(next.Version).SetMinimumVersion(next.MinimumUpgradeVersion).SetManifestSha256(next.ManifestSHA256).SetAgentName(agent.Name).SetAgentSha256(agent.SHA256).SetAgentSize(agent.Size).SetTargetCount(1).SetBatchSize(1).Save(ctx)
	require.NoError(t, e)
	target, e := c.UpgradeTarget.Create().SetBatchID(batch.ID).SetNodeID(id).SetSourceVersion(initial[0].Version).SetPosition(0).SetBatchNumber(0).SetStatus("HEALTHY").SetStartedAt(f.now).SetHealthyAt(f.now).Save(ctx)
	require.NoError(t, e)
	_, e = f.agents.Installation(ctx, id, "")
	require.Error(t, e, "inflight upgrade cannot be repaired")
	confirmed, pending, e := f.agents.InstallationMetadata(ctx, id, "")
	require.NoError(t, e)
	require.True(t, pending)
	require.Equal(t, initial, confirmed, "metadata still exposes only confirmed proofs so a previous terminal executor can release its journal")
	require.NoError(t, c.UpgradeTarget.UpdateOneID(target.ID).SetStatus("SUCCEEDED").Exec(ctx))
	current, e = f.agents.Installation(ctx, id, "")
	require.NoError(t, e)
	require.Equal(t, "1.10.0", current[0].Version)
	require.Equal(t, initial[1:], current[1:])
	downloaded, e := f.agents.OpenArtifact(ctx, id, "", agent.Name)
	require.NoError(t, e)
	require.NoError(t, downloaded.File.Close())
	_, e = f.agents.OpenArtifact(ctx, id, "", initial[0].File.Name)
	require.Error(t, e, "old Agent binding must not remain a grant")
	other := f.request(t, "S")
	otherID, e := f.agents.RegisterAgent(ctx, other)
	require.NoError(t, e)
	_, e = f.agents.OpenArtifact(ctx, otherID, "", agent.Name)
	require.Error(t, e, "another node must not inherit an upgrade")
	// A confirmed rollback keeps the initial combination.
	require.NoError(t, c.UpgradeTarget.UpdateOneID(target.ID).SetStatus("ROLLED_BACK").SetRollbackVersion(initial[0].Version).Exec(ctx))
	current, e = f.agents.Installation(ctx, id, "")
	require.NoError(t, e)
	require.Equal(t, initial, current)
	// Missing/conflicting installation proof cannot be inferred from heartbeat text.
	token, e := c.InstallToken.Query().Where(installtoken.ConsumedNodeIDEQ(id)).Only(ctx)
	require.NoError(t, e)
	query := "UPDATE cdn_install_token SET manifest_sha256=? WHERE id=?"
	if driver == "postgres" {
		query = "UPDATE cdn_install_token SET manifest_sha256=$1 WHERE id=$2"
	}
	_, e = c.ExecContext(ctx, query, "TEST_ONLY_MISMATCH", token.ID)
	require.NoError(t, e)
	_, e = f.agents.Installation(ctx, id, "")
	require.Error(t, e)
}
