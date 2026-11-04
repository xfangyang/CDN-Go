package data

import (
	"bytes"
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorpoint"
	"cdn-go/app/admin/service/internal/data/ent/monitorswitchlog"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"testing"
	"time"
)

func TestM405IdentityStableRegistrationAndWriteOnlyCredentials(t *testing.T) {
	runM405Identity(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM405Identity(t *testing.T, c *ent.Client, driver string) {
	f := newM405(t, c, driver)
	point, e := f.repo.CreatePoint(f.ctx(), &pb.CreateMonitorPointRequest{Data: &pb.MonitorPoint{Name: trans.Ptr("FAKE_M405_REGISTER"), Enabled: trans.Ptr(true), HeartbeatIntervalSeconds: trans.Ptr(uint32(15)), PollIntervalSeconds: trans.Ptr(uint32(1)), RequestTimeoutMs: trans.Ptr(uint32(5000)), Concurrency: trans.Ptr(uint32(4))}})
	require.NoError(t, e)
	token := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{55}, 32))
	_, e = c.MonitorInstallToken.Create().SetPointID(point.Id).SetTokenHash(biz.InstallTokenHash(token)).SetExpiresAt(f.now().Add(time.Hour)).SetBindingJSON(monitorJSON(&wire.InstallationResponse{Version: "1.0.0-test-only"})).Save(f.ctx())
	require.NoError(t, e)
	request := &wire.RegisterRequest{InstallToken: token, InstallationId: uuid.NewString(), RegistrationRequestId: uuid.NewString(), Credential: bytes.Repeat([]byte{56}, 32), Hostname: "FAKE_M405_LOCAL", Os: "linux", Arch: "amd64", MonitorVersion: "1.0.0-test-only", Capabilities: []string{"monitor-v1"}}
	response, e := f.repo.Register(f.ctx(), request)
	require.NoError(t, e)
	require.Equal(t, point.Id, response.PointId)
	plain, e := f.repo.Credential(f.ctx(), point.Id)
	require.NoError(t, e)
	require.Equal(t, request.Credential, plain)
	clear(plain)
	f.line.dns.now = f.now().Add(2 * time.Hour)
	response, e = f.repo.Register(f.ctx(), request)
	require.NoError(t, e)
	require.Equal(t, point.Id, response.PointId, "expired consumed token is only an exact receipt retry")
	other := proto.Clone(request).(*wire.RegisterRequest)
	other.Credential[0]++
	_, e = f.repo.Register(f.ctx(), other)
	require.Error(t, e)
	d, e := f.repo.GetPoint(f.ctx(), point.Id)
	require.NoError(t, e)
	raw, e := json.Marshal(d)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "credential")
	require.NotContains(t, string(raw), "install_token")
	require.NotContains(t, string(raw), token)
	_, e = f.repo.UpdatePoint(f.ctx(), &pb.UpdateMonitorPointRequest{Id: point.Id, Revision: d.Revision, Data: &pb.MonitorPoint{Name: trans.Ptr("FAKE_M405 renamed")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}})
	require.NoError(t, e)
	row := c.MonitorPoint.GetX(f.ctx(), point.Id)
	require.NotEmpty(t, *row.CredentialCiphertext)
	require.NotEqual(t, base64.RawURLEncoding.EncodeToString(request.Credential), *row.CredentialCiphertext)
}

func TestM405LicenseReadOnlyObservationScope(t *testing.T) {
	runM405Guard(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}

// R-LIC-05/U-063: the first read-only sweep must not prevent ordinary tasks
// from persisting their license wait, and must not authorize monitor settings.
func TestM406FreshMonitorObservationPreservesLicenseTaskWait_R_LIC_05(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	customers := m202Repository(t, c, "sqlite3")
	license, key := m206Runtime(t, customers)
	system := NewSystemRepo(customers)
	id := m205Task(t, system, "FAKE_M406_fresh_monitor_license_wait", biz.TaskOptions{})
	nodes := NewNodeRepo(c, "sqlite3", license)
	nodes.Now = customers.Now
	monitor := NewMonitorRepo(nodes, system, nil)
	license.InstallWriteGuard()
	ctx := t.Context()
	require.Zero(t, c.MonitorSetting.Query().CountX(ctx))
	require.True(t, biz.IsLicenseReadOnly(c.MonitorSetting.Create().SetID(1).Exec(ctx)), "ordinary callers cannot seed settings while read-only")
	for _, tc := range []struct {
		name  string
		write func(context.Context, *ent.Client) error
	}{
		{"different ID", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorSetting.Create().SetID(2).Exec(ctx)
		}},
		{"DNS gate", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorSetting.Create().SetID(1).SetDNSAutoSwitchEnabled(true).Exec(ctx)
		}},
		{"notifications", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorSetting.Create().SetID(1).SetNotificationsJSON(json.RawMessage(`[]`)).Exec(ctx)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := monitor.observe(ctx, func(ctx context.Context, tx *ent.Tx) error { return tc.write(ctx, tx.Client()) })
			require.True(t, biz.IsLicenseReadOnly(err))
			require.Zero(t, c.MonitorSetting.Query().CountX(ctx))
		})
	}
	require.NoError(t, monitor.Sweep(ctx), "the private observation path may seed only the fixed metadata row")
	require.NoError(t, monitor.Sweep(ctx), "the default observation row is idempotent")
	setting := c.MonitorSetting.GetX(ctx, 1)
	require.Equal(t, 1, c.MonitorSetting.Query().CountX(ctx))
	require.Equal(t, uint64(1), setting.Revision)
	require.Equal(t, uint64(1), setting.ConfigurationVersion)
	require.Nil(t, setting.DNSAutoSwitchEnabled)
	require.Nil(t, setting.EnabledAt)
	require.Empty(t, setting.NotificationsJSON)
	require.True(t, biz.IsLicenseReadOnly(monitor.observe(ctx, func(ctx context.Context, tx *ent.Tx) error {
		return tx.MonitorSetting.UpdateOneID(1).SetDNSAutoSwitchEnabled(true).Exec(ctx)
	})))
	require.Zero(t, c.DNSRecordState.Query().CountX(ctx))
	require.Zero(t, c.DNSRecordTask.Query().CountX(ctx))
	require.Equal(t, 1, c.Outbox.Query().CountX(ctx), "sweeping an empty inventory must not queue a DNS or monitor action")
	job, err := system.ClaimTask(ctx, customers.Now(), nil)
	require.NoError(t, err)
	require.Nil(t, job)
	waiting := c.Outbox.GetX(ctx, id)
	require.Equal(t, outbox.StatusPENDING, waiting.Status)
	require.Equal(t, "LICENSE_READ_ONLY", waiting.LastError)
	require.Zero(t, waiting.Attempts)
	require.Nil(t, waiting.FirstFailedAt)
	require.NotNil(t, c.SystemTask.GetX(ctx, id).LicenseWaitStartedAt)
	m206Activate(t, license, key)
	job, err = system.ClaimTask(ctx, customers.Now(), nil)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, id, job.ID)
	require.NoError(t, system.FinishTask(ctx, job, customers.Now(), nil, ""))
	require.Equal(t, outbox.StatusSUCCEEDED, c.Outbox.GetX(ctx, id).Status)
	require.Nil(t, c.SystemTask.GetX(ctx, id).LicenseWaitStartedAt)
}

func runM405Guard(t *testing.T, c *ent.Client, driver string) {
	f := newM405(t, c, driver)
	license, key := m206Runtime(t, f.repo.System.CustomerRepo)
	m206Activate(t, license, key)
	f.repo.Nodes.License = license
	license.InstallWriteGuard()
	attempt, e := license.Begin(f.ctx())
	require.NoError(t, e)
	require.NoError(t, license.Accept(f.ctx(), attempt, "check", licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "SUSPENDED"}))
	clear(attempt.Credential)
	_, e = f.repo.CreateGroup(f.ctx(), &pb.CreateMonitorGroupRequest{Data: &pb.MonitorGroup{Name: trans.Ptr("FAKE_M405 forbidden"), MinimumValidPoints: trans.Ptr(uint32(1)), FailureRatio: trans.Ptr(0.5)}})
	require.True(t, biz.IsLicenseReadOnly(e))
	forbidden := []struct {
		name  string
		write func(context.Context, *ent.Client) error
	}{
		{"inventory", func(ctx context.Context, c *ent.Client) error {
			return c.Node.UpdateOne(f.line.nodes[0]).SetName("FORBIDDEN").Exec(ctx)
		}},
		{"credential", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorPoint.UpdateOne(f.points[0]).SetCredentialCiphertext("FORBIDDEN").Exec(ctx)
		}},
		{"policy", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorPolicy.UpdateOneID(f.policy.Id).SetConsecutiveThreshold(1).Exec(ctx)
		}},
		{"gate", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorSetting.UpdateOneID(1).SetDNSAutoSwitchEnabled(true).Exec(ctx)
		}},
		{"group", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorGroup.UpdateOneID(f.group.Id).SetMinimumValidPoints(1).Exec(ctx)
		}},
		{"appliedRoute", func(ctx context.Context, c *ent.Client) error {
			return c.MonitorTarget.UpdateOneID(f.targetID).SetAppliedPaused(true).Exec(ctx)
		}},
		{"arbitraryOutbox", func(ctx context.Context, c *ent.Client) error {
			return c.Outbox.Create().SetType(biz.DNSRecordTaskType).SetEventKey("monitor:forbidden").SetPayloadCiphertext("FORBIDDEN").SetNextAttemptAt(f.now()).Exec(ctx)
		}},
	}
	for _, tc := range forbidden {
		t.Run(tc.name, func(t *testing.T) {
			err := f.repo.observe(f.ctx(), func(ctx context.Context, tx *ent.Tx) error { return tc.write(ctx, tx.Client()) })
			require.True(t, biz.IsLicenseReadOnly(err), "private observation scope does not authorize %s", tc.name)
		})
	}
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	require.True(t, f.target(t).AvailabilityPaused)
	require.False(t, f.target(t).AppliedPaused)
	require.Equal(t, 6, c.MonitorResult.Query().CountX(f.ctx()))
	require.Equal(t, 6, c.Outbox.Query().Where(outbox.TypeEQ(biz.MonitorProjectionTask)).CountX(f.ctx()))
	require.Greater(t, c.MonitorSwitchLog.Query().CountX(f.ctx()), 0)
	job, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.MonitorConvergeTask})
	require.NoError(t, e)
	require.Nil(t, job)
	require.Zero(t, f.line.dns.provider.creates)
	require.Zero(t, f.line.dns.provider.deletes)
	require.Equal(t, 3, c.MonitorPoint.Query().Where(monitorpoint.DeletedAtIsNil()).CountX(f.ctx()))
}

func TestM405GateWaitHasNoAttemptOrFailureWindow(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := newM405(t, c, "sqlite3")
	f.round(t, false)
	f.next(t)
	f.round(t, false)
	log := c.MonitorSwitchLog.Query().Where(monitorswitchlog.TargetIDEQ(f.targetID)).FirstX(f.ctx())
	jobID := *log.OutboxID
	first := f.now().Add(-23 * time.Hour)
	c.Outbox.UpdateOneID(jobID).SetFirstFailedAt(first).SetAttempts(4).ExecX(f.ctx())
	job, e := f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.MonitorConvergeTask})
	require.NoError(t, e)
	require.Nil(t, job)
	require.Equal(t, int32(4), c.Outbox.GetX(f.ctx(), jobID).Attempts)
	f.line.dns.now = f.now().Add(48 * time.Hour)
	job, e = f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.MonitorConvergeTask})
	require.NoError(t, e)
	require.Nil(t, job)
	row := c.Outbox.GetX(f.ctx(), jobID)
	require.Equal(t, int32(4), row.Attempts)
	require.Equal(t, outbox.StatusRETRY, row.Status)
	require.Equal(t, first, *row.FirstFailedAt)
	require.Equal(t, "MONITOR_SWITCH_DISABLED", row.LastError)
	setting, e := f.repo.GetSettings(f.ctx())
	require.NoError(t, e)
	_, e = f.repo.UpdateSettings(f.ctx(), &pb.UpdateMonitorSettingsRequest{Revision: setting.Revision, Data: &pb.MonitorSettings{DnsAutoSwitchEnabled: trans.Ptr(true)}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"dns_auto_switch_enabled"}}})
	require.NoError(t, e)
	f.next(t)
	f.round(t, false)
	job, e = f.repo.System.ClaimTask(f.ctx(), f.now(), []string{biz.MonitorConvergeTask})
	require.NoError(t, e)
	require.NotNil(t, job)
	meta := c.SystemTask.GetX(f.ctx(), job.ID)
	require.GreaterOrEqual(t, meta.LicenseWaitNanoseconds, int64(48*time.Hour))
	require.Equal(t, first, *c.Outbox.GetX(f.ctx(), jobID).FirstFailedAt)
}
