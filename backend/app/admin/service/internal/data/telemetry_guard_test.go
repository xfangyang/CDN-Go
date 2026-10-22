package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

// M3-06 / R-LIC-05: ingestion exceptions never permit arbitrary task/inventory writes.
func TestM306TelemetryIngestGuard(t *testing.T) {
	c := ent.NewClient()
	ctx := biz.WithAgentIngest(t.Context())
	row := c.Outbox.Create().SetType(biz.TelemetryTask).SetEventKey("TEST_ONLY_EVENT").Mutation()
	require.True(t, licenseMutationExempt(ctx, row))
	require.False(t, licenseMutationExempt(t.Context(), row))
	meta := c.SystemTask.Create().SetType(biz.TelemetryTask).SetOutboxID(1).Mutation()
	require.True(t, licenseMutationExempt(ctx, meta))
	require.False(t, licenseMutationExempt(ctx, c.Outbox.Create().SetType("MAIL").Mutation()))
	require.False(t, licenseMutationExempt(ctx, c.Node.UpdateOneID(1).SetName("TEST ONLY FORBIDDEN").Mutation()))
	require.False(t, licenseMutationExempt(ctx, c.NodeAgent.UpdateOneID(1).SetCredentialCiphertext("TEST_ONLY_CREDENTIAL").Mutation()))
	require.True(t, licenseMutationExempt(ctx, c.TelemetryDocument.Create().SetID("TEST_ONLY_DOC").SetNodeID(1).SetDocument([]byte("{}")).Mutation()))
	deletion := c.TelemetryDocument.Create().Mutation()
	deletion.SetOp(ent.OpDelete)
	require.False(t, licenseMutationExempt(ctx, deletion))
}

func TestM306ReadOnlyHeartbeatProjectionAndFailureIntent(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m302Repository(t, c, "sqlite3")
	ctx := enttest.NewSystemViewerCtx(t.Context())
	id, e := f.agents.RegisterAgent(ctx, f.request(t, "T"))
	require.NoError(t, e)
	f.agents.Metrics = &NodeMetricRepo{System: f.tasks.System}
	original := f.license.Now
	f.license.Now = func() time.Time { return original().Add(40 * 24 * time.Hour) }
	require.True(t, biz.IsLicenseReadOnly(f.license.CheckWriteClient(ctx, c)))
	require.NoError(t, f.agents.HeartbeatAgent(ctx, id, m302Heartbeat()))
	require.Equal(t, 1, c.TelemetryDocument.Query().CountX(ctx))
	job, e := f.tasks.System.ClaimTask(ctx, f.now, []string{biz.TelemetryTask})
	require.NoError(t, e)
	require.NotNil(t, job)
	require.NoError(t, f.tasks.System.FinishTask(ctx, job, f.now, errors.New("TEST_ONLY_ES_UNAVAILABLE"), ""))
	job, e = f.tasks.System.ClaimTask(ctx, f.now.Add(25*time.Hour), []string{biz.TelemetryTask})
	require.NoError(t, e)
	require.Nil(t, job)
	parent := c.Outbox.Query().Where(outbox.TypeEQ(biz.TelemetryTask)).OnlyX(ctx)
	require.Equal(t, outbox.StatusFAILED, parent.Status)
	require.Equal(t, "ES_PROJECTION_RETRY_DEADLINE", parent.LastError)
	require.Equal(t, 1, c.NotificationTask.Query().CountX(ctx))
	require.Equal(t, 1, c.InternalMessage.Query().CountX(ctx))
	job, e = f.tasks.System.ClaimTask(ctx, f.now.Add(26*time.Hour), []string{biz.TelemetryTask})
	require.NoError(t, e)
	require.Nil(t, job)
	require.Equal(t, 1, c.NotificationTask.Query().CountX(ctx))
}
