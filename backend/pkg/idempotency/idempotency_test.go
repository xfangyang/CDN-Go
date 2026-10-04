package idempotency

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
)

type testRepository struct {
	record             *Record
	err                error
	claims, saves      int
	savedScope         Scope
	savedFingerprint   string
	savedResult        []byte
	completed, expires time.Time
}

func (r *testRepository) Claim(_ context.Context, scope Scope, fingerprint string, _ time.Time) (*Record, error) {
	r.claims++
	r.savedScope, r.savedFingerprint = scope, fingerprint
	return r.record, r.err
}
func (r *testRepository) Save(_ context.Context, scope Scope, fingerprint string, result []byte, completed, expires time.Time) error {
	r.saves++
	r.savedResult = result
	r.savedScope, r.savedFingerprint, r.completed, r.expires = scope, fingerprint, completed, expires
	r.record = &Record{Fingerprint: fingerprint, Result: append([]byte(nil), result...), ExpiresAt: expires}
	return r.err
}

// M0-04：仅登记动作记录结果，业务失败不保存，过期窗口固定为 24 小时。 / Only registered actions store successful results for exactly 24 hours.
func TestExecutor_M0_04_RegisteredSuccessAndBusinessRollback(t *testing.T) {
	executor, err := New("master", "create-test")
	require.NoError(t, err)
	now := time.Date(2026, 10, 3, 8, 0, 0, 0, time.FixedZone("test", 8*3600))
	executor.now = func() time.Time { return now }
	request := Request{Identity: Identity{Kind: "user", ID: 42}, Key: "test-only-key", Action: "create-test", Normalized: []byte("normalized")}
	repo := &testRepository{}
	authorize := func(context.Context) error { return nil }
	work := func(context.Context) ([]byte, error) { return []byte("first result"), nil }
	outcome, err := executor.Execute(context.Background(), repo, request, authorize, work)
	require.NoError(t, err)
	require.False(t, outcome.Replayed)
	require.Equal(t, "first result", string(outcome.Result))
	require.Equal(t, 1, repo.saves)
	require.Equal(t, "master", repo.savedScope.Service)
	require.Equal(t, request.Identity, repo.savedScope.Identity)
	require.Equal(t, now.UTC(), repo.completed)
	require.Equal(t, Retention, repo.expires.Sub(repo.completed))
	repo = &testRepository{}
	rejected := errors.New("test-only business validation failure")
	_, err = executor.Execute(context.Background(), repo, request, authorize, func(context.Context) ([]byte, error) { return nil, rejected })
	require.ErrorIs(t, err, rejected)
	require.Zero(t, repo.saves)
	request.Action = "unregistered"
	_, err = executor.Execute(context.Background(), repo, request, authorize, work)
	require.ErrorIs(t, err, ErrInvalid)
	require.Equal(t, 1, repo.claims)
}

// M0-04：重放前重新授权，撤销权限后不得返回旧结果。 / Replays reauthorize and never return old results after permission revocation.
func TestExecutor_M0_04_ReplayReauthorizes(t *testing.T) {
	executor, err := New("master", "write")
	require.NoError(t, err)
	request := Request{Identity: Identity{Kind: "user", ID: 42}, Key: "test-only-key", Action: "write", Normalized: []byte("value")}
	repo := &testRepository{record: &Record{Fingerprint: Fingerprint(request.Action, request.Normalized), Result: []byte("committed"), ExpiresAt: time.Now().Add(time.Hour)}}
	calls := 0
	denied := errors.New("test-only permission denied")
	authorize := func(context.Context) error {
		calls++
		if calls > 1 {
			return denied
		}
		return nil
	}
	work := func(context.Context) ([]byte, error) { t.Fatal("replay executed business"); return nil, nil }
	outcome, err := executor.Execute(context.Background(), repo, request, authorize, work)
	require.NoError(t, err)
	require.True(t, outcome.Replayed)
	require.Equal(t, "committed", string(outcome.Result))
	outcome, err = executor.Execute(context.Background(), repo, request, authorize, work)
	require.ErrorIs(t, err, denied)
	require.Empty(t, outcome.Result)
	require.Equal(t, 1, repo.claims)
	require.Zero(t, repo.saves)
}

// M0-04：接口或规范化请求不同均冲突，相同执行中的请求保持独立错误。 / Different actions or normalized bodies conflict; matching in-flight requests keep a distinct error.
func TestExecutor_M0_04_ConflictAndInProgress(t *testing.T) {
	executor, err := New("master", "first", "second")
	require.NoError(t, err)
	base := Request{Identity: Identity{Kind: "user", ID: 42}, Key: "test-only-key", Action: "first", Normalized: []byte("first")}
	for _, request := range []Request{{Identity: base.Identity, Key: base.Key, Action: "second", Normalized: base.Normalized}, {Identity: base.Identity, Key: base.Key, Action: base.Action, Normalized: []byte("second")}} {
		repo := &testRepository{record: &Record{Fingerprint: Fingerprint(base.Action, base.Normalized), ExpiresAt: time.Now().Add(time.Hour)}}
		_, err = executor.Execute(context.Background(), repo, request, func(context.Context) error { return nil }, func(context.Context) ([]byte, error) { t.Fatal("conflict executed business"); return nil, nil })
		require.ErrorIs(t, err, ErrConflict)
	}
	_, err = executor.Execute(context.Background(), &testRepository{err: ErrInProgress}, base, func(context.Context) error { return nil }, func(context.Context) ([]byte, error) { t.Fatal("in-progress executed business"); return nil, nil })
	require.ErrorIs(t, err, ErrInProgress)
}

// M0-04：没有幂等键时不访问仓储，但仍授权。 / Requests without a key bypass storage but still authorize.
func TestExecutor_M0_04_NoKey(t *testing.T) {
	executor, err := New("master", "write")
	require.NoError(t, err)
	calls := 0
	result, err := executor.Execute(context.Background(), nil, Request{Identity: Identity{Kind: "user", ID: 1}, Action: "write"}, func(context.Context) error { calls++; return nil }, func(context.Context) ([]byte, error) { return []byte("new"), nil })
	require.NoError(t, err)
	require.Equal(t, 1, calls)
	require.False(t, result.Replayed)
}

// M0-04：对象字段顺序不影响规范化指纹，大整数不经过浮点转换。 / Field ordering does not change normalized fingerprints; integer payloads never pass through floating point.
func TestNormalizeProto_M0_04_Deterministic(t *testing.T) {
	first, err := structpb.NewStruct(map[string]any{"b": "9007199254740993", "a": "test"})
	require.NoError(t, err)
	second, err := structpb.NewStruct(map[string]any{"a": "test", "b": "9007199254740993"})
	require.NoError(t, err)
	a, err := NormalizeProto(first)
	require.NoError(t, err)
	b, err := NormalizeProto(second)
	require.NoError(t, err)
	require.Equal(t, a, b)
	require.Equal(t, Fingerprint("write", a), Fingerprint("write", b))
	require.NotEqual(t, Fingerprint("ab", []byte("c")), Fingerprint("a", []byte("bc")))
	_, err = NormalizeProto(nil)
	require.ErrorIs(t, err, ErrInvalid)
}

// M0-R1：空结果写非 NULL，版本前缀不超过既有列宽。 / Persist empty bytes and version the fingerprint within the existing column width.
func TestM0R1IdempotencyNilResultAndFingerprintVersion(t *testing.T) {
	executor, err := New("master", "write")
	require.NoError(t, err)
	repo := &testRepository{}
	req := Request{Identity: Identity{Kind: "test-user", ID: 1}, Action: "write", Key: "test-only-key"}
	_, err = executor.Execute(context.Background(), repo, req, func(context.Context) error { return nil }, func(context.Context) ([]byte, error) { return nil, nil })
	require.NoError(t, err)
	require.NotNil(t, repo.savedResult)
	require.Empty(t, repo.savedResult)
	require.True(t, strings.HasPrefix(repo.savedFingerprint, "v1:"))
	require.LessOrEqual(t, len(repo.savedFingerprint), 64)
	req.Key = "invalid key"
	_, err = executor.Execute(context.Background(), repo, req, func(context.Context) error { return nil }, func(context.Context) ([]byte, error) { t.Fatal("invalid key executed work"); return nil, nil })
	require.ErrorIs(t, err, ErrInvalid)
}
