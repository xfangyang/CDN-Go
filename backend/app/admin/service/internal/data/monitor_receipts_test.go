package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorswitchlog"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"
	"context"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

// M4-05/§6.8: invalid persisted notification shape is an error, not an empty configuration.
func TestM405SettingsRejectCorruptNotificationShape(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := newM405(t, c, "sqlite3")
	require.NoError(t, c.MonitorSetting.UpdateOneID(1).SetNotificationsJSON(json.RawMessage(`{"event":"FAKE_M405_BROKEN_SHAPE"}`)).Exec(f.ctx()))
	_, err := f.repo.GetSettings(f.ctx())
	require.Error(t, err)
}

// U-063: a pending view reports the actual failed task while retaining desired/applied separation.
func TestM405FailedConvergenceReceiptVisibleWithoutMutation(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := newM405(t, c, "sqlite3")
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	log := c.MonitorSwitchLog.Query().Where(monitorswitchlog.TargetIDEQ(f.targetID)).Order(ent.Desc(monitorswitchlog.FieldID)).FirstX(f.ctx())
	require.NotNil(t, log.OutboxID)
	c.Outbox.UpdateOneID(*log.OutboxID).SetStatus(outbox.StatusFAILED).SetLastError("FAKE_M405_PROVIDER_DENIED").ExecX(f.ctx())
	target, e := f.repo.GetTarget(f.ctx(), f.targetID)
	require.NoError(t, e)
	require.Equal(t, "FAILED", target.DnsStatus)
	require.Equal(t, "FAKE_M405_PROVIDER_DENIED", target.LastError)
	require.True(t, target.DesiredPaused)
	require.False(t, target.AppliedPaused)
	require.True(t, target.Pending)
	dto, e := f.repo.GetSwitchLog(f.ctx(), log.ID)
	require.NoError(t, e)
	require.Equal(t, "FAILED", dto.DnsStatus)
	require.Equal(t, target.LastError, dto.ErrorCode)
	require.Equal(t, "PENDING", c.MonitorSwitchLog.GetX(f.ctx(), log.ID).DNSStatus)
	require.False(t, f.target(t).AppliedPaused)
}

// R-LIC-05/U-063: ES backing persistence has its own exact row/field scope, no inventory or result rewrite.
func TestM405ProjectionPersistenceNarrowReadOnlyScope(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := newM405(t, c, "sqlite3")
	f.round(t, true)
	rows := c.MonitorResult.Query().AllX(f.ctx())
	require.Len(t, rows, 3)
	license, key := m206Runtime(t, f.repo.System.CustomerRepo)
	m206Activate(t, license, key)
	f.repo.Nodes.License = license
	license.InstallWriteGuard()
	attempt, e := license.Begin(f.ctx())
	require.NoError(t, e)
	require.NoError(t, license.Accept(f.ctx(), attempt, "check", licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "SUSPENDED"}))
	clear(attempt.Credential)
	index := ".ds-cdn-monitor-result-2033.05.18-000001"
	for _, tc := range []struct {
		name  string
		write func(context.Context, *ent.Client) error
	}{
		{"no projection scope", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorResult.UpdateOne(rows[0]).SetEsIndex(index).Exec(ctx)
		}},
		{"different row", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorResult.UpdateOne(rows[1]).SetEsIndex(index).Exec(context.WithValue(ctx, monitorProjectionKey{}, rows[0].ID))
		}},
		{"result receipt", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorResult.UpdateOne(rows[0]).SetEsIndex(index).SetReceipt("LATE").Exec(context.WithValue(ctx, monitorProjectionKey{}, rows[0].ID))
		}},
		{"point identity", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorResult.UpdateOne(rows[0]).SetEsIndex(index).SetPointID(rows[1].PointID).Exec(context.WithValue(ctx, monitorProjectionKey{}, rows[0].ID))
		}},
		{"foreign index", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorResult.UpdateOne(rows[0]).SetEsIndex(".ds-cdn-node-metric-000001").Exec(context.WithValue(ctx, monitorProjectionKey{}, rows[0].ID))
		}},
		{"bulk", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorResult.Update().SetEsIndex(index).Exec(context.WithValue(ctx, monitorProjectionKey{}, rows[0].ID))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := f.repo.observe(f.ctx(), func(ctx context.Context, tx *ent.Tx) error { return tc.write(ctx, tx.Client()) })
			require.True(t, biz.IsLicenseReadOnly(e))
		})
	}
	require.NoError(t, f.repo.observe(f.ctx(), func(ctx context.Context, tx *ent.Tx) error {
		return tx.MonitorResult.UpdateOneID(rows[0].ID).SetEsIndex(index).Exec(context.WithValue(ctx, monitorProjectionKey{}, rows[0].ID))
	}))
	require.Equal(t, index, c.MonitorResult.GetX(f.ctx(), rows[0].ID).EsIndex)
	require.Empty(t, c.MonitorResult.GetX(f.ctx(), rows[1].ID).EsIndex)
}
