package biz

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestM303NodeSelection_R_CFG_02_R_PKG_20(t *testing.T) {
	lines := map[uint64][]uint64{1: {11, 12, 11}, 2: {12, 13}, 3: {14}}
	for _, phase := range []string{"PUBLISHING", "SWITCHING_DNS", "DRAINING", "COMPLETED", ""} {
		in := ConfigTargets{LineID: 1, BackupLineIDs: []uint64{2}, OldLineIDs: []uint64{3}, PackageChangePhase: phase, L2Enabled: true}
		got, e := SelectConfigNodes(in, lines, []uint64{15, 15})
		require.NoError(t, e)
		want := []uint64{11, 12, 13, 14, 15}
		if phase == "COMPLETED" || phase == "" {
			want = []uint64{11, 12, 13, 15}
		}
		require.Equal(t, want, got)
	}
	got, e := SelectConfigNodes(ConfigTargets{LineID: 1}, lines, []uint64{15})
	require.NoError(t, e)
	require.Equal(t, []uint64{11, 12}, got)
	for _, in := range []ConfigTargets{{LineID: 99}, {LineID: 0}, {LineID: 1, PackageChangePhase: "UNKNOWN"}} {
		_, e = SelectConfigNodes(in, lines, nil)
		require.Error(t, e)
	}
	_, e = SelectConfigNodes(ConfigTargets{LineID: 1}, map[uint64][]uint64{1: {0}}, nil)
	require.Error(t, e)
}
func TestM303PublicationAggregation_R_CFG_04(t *testing.T) {
	for _, tt := range []struct {
		states []string
		want   string
		failed int
	}{{nil, "SAVED", 0}, {[]string{"SYNCED", "SYNCED"}, "SYNCED", 0}, {[]string{"SYNCED", "PENDING"}, "PENDING", 0}, {[]string{"SYNCED", "APPLYING"}, "PENDING", 0}, {[]string{"PENDING", "FAILED"}, "FAILED", 1}, {[]string{"FAILED", "FAILED"}, "FAILED", 2}} {
		targets := []PublishTarget{}
		for i, s := range tt.states {
			targets = append(targets, PublishTarget{NodeID: uint64(i + 1), Status: s, Error: "TEST_ONLY_FAILURE"})
		}
		got, e := AggregatePublication(targets)
		require.NoError(t, e)
		require.Equal(t, tt.want, got.Status)
		require.Len(t, got.Failed, tt.failed)
	}
	_, e := AggregatePublication([]PublishTarget{{NodeID: 1, Status: "UNKNOWN"}})
	require.Error(t, e)
}
func TestM303RetentionWindowPlusPins_U041(t *testing.T) {
	versions := []uint64{}
	for i := uint64(1); i <= 25; i++ {
		versions = append(versions, i)
	}
	keep := RetainedConfigVersions(versions, 20, 1, 3, 25)
	require.Len(t, keep, 22)
	require.True(t, keep[1])
	require.True(t, keep[3])
	require.False(t, keep[2])
	require.True(t, keep[6])
	require.Len(t, RetainedConfigVersions(versions, 20, 25), 20)
	require.Empty(t, RetainedConfigVersions(versions, 0))
	require.Len(t, RetainedConfigVersions([]uint64{1, 1, 2}, 20), 2)
}
func TestM303ResultContract(t *testing.T) {
	require.NoError(t, ValidateConfigResult(&pb.ConfigResultRequest{Version: 1, Status: "APPLIED"}))
	require.NoError(t, ValidateConfigResult(&pb.ConfigResultRequest{Version: 2, Status: "FAILED", RollbackVersion: 1, ErrorCode: "OPENRESTY_TEST_FAILED", ErrorSummary: "TEST ONLY private output"}))
	for _, r := range []*pb.ConfigResultRequest{nil, {}, {Version: 1, Status: "UNKNOWN"}, {Version: 1, Status: "FAILED"}, {Version: 1, Status: "FAILED", RollbackVersion: 1, ErrorCode: "FAILED"}, {Version: 1, Status: "APPLIED", ErrorCode: "FAILED"}} {
		require.Error(t, ValidateConfigResult(r))
	}
	for _, code := range []string{"NOT_FOUND", "NOT_READY", "CAPABILITY_UNSUPPORTED", "RESULT_CONFLICT", "SIGNING_UNCONFIGURED", "INVALID_REQUEST"} {
		require.Error(t, ConfigError(code))
	}
}

type m303BuildRepo struct {
	ConfigRepository
	id  uint64
	err error
}

func (r m303BuildRepo) Build(context.Context, *TaskJob, ConfigBuildInput) (uint64, error) {
	return r.id, r.err
}

type m303Wake struct {
	AgentWakeup
	calls int
	err   error
}

func (w *m303Wake) Notify(context.Context, uint64) error { w.calls++; return w.err }
func TestM303DurablePublicationNotifiesAndRetries_U032(t *testing.T) {
	wake := &m303Wake{err: errors.New("TEST ONLY lost Redis wake")}
	u := ConfigBuild{Repository: m303BuildRepo{id: 1}, Wakeup: wake}
	require.Error(t, u.Execute(t.Context(), &TaskJob{}, ConfigBuildInput{}))
	require.Equal(t, 1, wake.calls)
	wake.err = nil
	require.NoError(t, u.Execute(t.Context(), &TaskJob{}, ConfigBuildInput{}))
	require.Equal(t, 2, wake.calls)
	u.Repository = m303BuildRepo{err: errors.New("TEST ONLY build failure")}
	require.Error(t, u.Execute(t.Context(), &TaskJob{}, ConfigBuildInput{}))
	require.Equal(t, 2, wake.calls)
	u.Repository = m303BuildRepo{}
	require.NoError(t, u.Execute(t.Context(), &TaskJob{}, ConfigBuildInput{}))
}
