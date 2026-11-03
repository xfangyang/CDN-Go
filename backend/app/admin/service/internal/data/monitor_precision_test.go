package data

import (
	agent "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorbandwidthstate"
	"cdn-go/app/admin/service/internal/data/enttest"
	"context"
	"strings"
	"testing"
	"time"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// R-MON-04/U-063: full timestamp identity survives SQL storage and rebuilding repositories.
func TestM405BandwidthNanosecondIdentityAndReceiptRecovery(t *testing.T) {
	runM405BandwidthPrecision(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM405BandwidthPrecision(t *testing.T, c *ent.Client, driver string) {
	f := newM405(t, c, driver)
	f.round(t, true)
	_, err := f.repo.UpdateBandwidth(f.ctx(), &pb.UpdateMonitorBandwidthRequest{NodeId: f.line.nodes[0].ID, Data: &pb.MonitorBandwidth{ConsecutiveThreshold: trans.Ptr(uint32(3))}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"consecutive_threshold"}}})
	require.NoError(t, err)
	require.NoError(t, c.Node.UpdateOne(f.line.nodes[0]).SetBandwidthLimitBps(100).Exec(f.ctx()))
	exact := f.now().Add(time.Second).Add(123456789 * time.Nanosecond)
	f.line.dns.now = f.now().Add(5 * time.Second)
	boot := "00000000-0000-4000-8000-000000000405"
	send := func(repo *MonitorRepo, stamp time.Time, txValue float64) error {
		rx := 0.0
		return repo.observe(f.ctx(), func(ctx context.Context, tx *ent.Tx) error {
			return repo.BandwidthTx(ctx, tx, f.line.nodes[0].ID, &agent.HeartbeatRequest{Metrics: &agent.Metrics{BootId: boot, SampledAt: timestamppb.New(stamp), NetworkIntervalMs: 1000, NetworkReceivedBps: &rx, NetworkSentBps: &txValue}})
		})
	}
	state := func() *ent.MonitorBandwidthState {
		return c.MonitorBandwidthState.Query().Where(monitorbandwidthstate.NodeIDEQ(f.line.nodes[0].ID)).OnlyX(f.ctx())
	}
	unchanged := func(before *ent.MonitorBandwidthState) {
		t.Helper()
		after := state()
		require.Equal(t, before.ConsecutiveExceeded, after.ConsecutiveExceeded)
		require.Equal(t, before.ConsecutiveRecovered, after.ConsecutiveRecovered)
		require.Equal(t, before.Paused, after.Paused)
		require.Equal(t, before.SampleDigest, after.SampleDigest)
		require.True(t, before.SampledAt.Equal(*after.SampledAt))
	}
	require.NoError(t, send(f.repo, exact, 101))
	first := state()
	require.Equal(t, uint32(1), first.ConsecutiveExceeded)
	if driver == "postgres" {
		require.True(t, first.SampledAt.Equal(exact.Truncate(time.Microsecond)))
		require.False(t, first.SampledAt.Equal(exact))
	}
	reopened := NewMonitorRepo(f.repo.Nodes, f.repo.System, f.repo.Lines)
	require.NoError(t, send(reopened, exact, 101))
	unchanged(first)
	require.NoError(t, send(reopened, exact, 102))
	unchanged(first)
	dto, err := reopened.GetBandwidth(f.ctx(), f.line.nodes[0].ID)
	require.NoError(t, err)
	require.True(t, dto.SampledAt.AsTime().Equal(exact), "API observation retains the complete timestamp")
	later := exact.Add(100 * time.Nanosecond)
	require.True(t, later.Truncate(time.Microsecond).Equal(exact.Truncate(time.Microsecond)))
	require.NoError(t, send(reopened, later, 101))
	second := state()
	require.Equal(t, uint32(2), second.ConsecutiveExceeded)
	require.False(t, second.Paused)
	require.NoError(t, send(reopened, later, 101))
	unchanged(second)
	lastExact := later.Add(time.Nanosecond)
	require.NoError(t, send(reopened, lastExact, 101))
	last := state()
	require.Equal(t, uint32(3), last.ConsecutiveExceeded)
	require.True(t, last.Paused)
	require.NoError(t, send(reopened, exact.Add(-time.Nanosecond), 101))
	unchanged(last)

	// Corrupt only this new fixture's known row, verify fail-closed, then restore exact known values.
	knownReceipt, knownColumn, knownBoot := last.SampleDigest, *last.SampledAt, last.BootID
	previous, err := decodeMonitorBandwidthReceipt(last)
	require.NoError(t, err)
	require.True(t, previous.SampledAt.Equal(lastExact))
	transplanted, err := encodeMonitorBandwidthReceipt(last.NodeID+1, previous)
	require.NoError(t, err)
	parts := strings.Split(knownReceipt, "|")
	badChecksum := knownReceipt[:len(knownReceipt)-1] + "0"
	if badChecksum == knownReceipt {
		badChecksum = knownReceipt[:len(knownReceipt)-1] + "1"
	}
	logCount, taskCount := c.MonitorSwitchLog.Query().CountX(f.ctx()), c.Outbox.Query().CountX(f.ctx())
	for _, tc := range []struct {
		name, receipt string
		column        time.Time
		boot          string
	}{
		{"unknown version", strings.Replace(knownReceipt, monitorBandwidthReceiptVersion, "unknown-bw-v9", 1), knownColumn, knownBoot},
		{"truncated receipt", strings.Join(parts[:3], "|"), knownColumn, knownBoot},
		{"corrupt checksum", badChecksum, knownColumn, knownBoot},
		{"different node", transplanted, knownColumn, knownBoot},
		{"column mismatch", knownReceipt, knownColumn.Add(time.Microsecond), knownBoot},
		{"boot mismatch", knownReceipt, knownColumn, "00000000-0000-4000-8000-000000000406"},
		{"unrecoverable legacy fraction", previous.Digest, knownColumn, knownBoot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, c.MonitorBandwidthState.UpdateOneID(last.ID).SetSampleDigest(tc.receipt).SetSampledAt(tc.column).SetBootID(tc.boot).Exec(f.ctx()))
			err := send(reopened, lastExact.Add(time.Microsecond), 101)
			require.Error(t, err)
			require.Equal(t, 503, kerrors.Code(err))
			_, err = reopened.GetBandwidth(f.ctx(), last.NodeID)
			require.Error(t, err)
			require.Equal(t, uint32(3), state().ConsecutiveExceeded)
			require.True(t, state().Paused)
			require.Equal(t, logCount, c.MonitorSwitchLog.Query().CountX(f.ctx()))
			require.Equal(t, taskCount, c.Outbox.Query().CountX(f.ctx()))
			require.NoError(t, c.MonitorBandwidthState.UpdateOneID(last.ID).SetSampleDigest(knownReceipt).SetSampledAt(knownColumn).SetBootID(knownBoot).Exec(f.ctx()))
			restored, err := decodeMonitorBandwidthReceipt(state())
			require.NoError(t, err)
			require.True(t, restored.SampledAt.Equal(lastExact))
			require.Equal(t, previous.Digest, restored.Digest)
			t.Log("invalid receipt rejected; exact prior row identity restored without advancing counters or tasks")
		})
	}
	for i := range 3 {
		require.NoError(t, send(reopened, lastExact.Add(time.Duration(i+1)*time.Microsecond), 100))
	}
	require.False(t, state().Paused)
	require.Equal(t, uint32(3), state().ConsecutiveRecovered)

	// Compatibility is limited to the explicitly retained whole-second legacy identity.
	whole := exact.Truncate(time.Second).Add(time.Second)
	require.NoError(t, send(reopened, whole, 101))
	wholeState := state()
	require.Equal(t, uint32(1), wholeState.ConsecutiveExceeded)
	legacy := biz.MonitorBandwidthSample{BootID: boot, SampledAt: whole, TX: 101, IntervalMS: 1000}.Digest()
	require.NoError(t, c.MonitorBandwidthState.UpdateOneID(wholeState.ID).SetSampleDigest(legacy).Exec(f.ctx()))
	require.NoError(t, send(NewMonitorRepo(f.repo.Nodes, f.repo.System, f.repo.Lines), whole, 101))
	require.Equal(t, uint32(1), state().ConsecutiveExceeded)
	require.Equal(t, legacy, state().SampleDigest)
	require.NoError(t, send(reopened, whole.Add(time.Nanosecond), 101))
	final := state()
	require.Equal(t, uint32(2), final.ConsecutiveExceeded)
	require.True(t, strings.HasPrefix(final.SampleDigest, monitorBandwidthReceiptVersion+"|"))
	require.NoError(t, send(NewMonitorRepo(f.repo.Nodes, f.repo.System, f.repo.Lines), whole.Add(time.Nanosecond), 101))
	unchanged(final)
	decoded, err := decodeMonitorBandwidthReceipt(final)
	require.NoError(t, err)
	require.True(t, decoded.SampledAt.Equal(whole.Add(time.Nanosecond)))
	require.Zero(t, f.line.dns.provider.creates)
	require.Zero(t, f.line.dns.provider.deletes)
	t.Log("precision dataset finished with a valid versioned receipt, exact 1ns identity, and no native DNS effects")
}
