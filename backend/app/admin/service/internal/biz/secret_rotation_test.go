package biz

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"cdn-go/pkg/crypto"
	"github.com/stretchr/testify/require"
)

type rotationFake struct {
	rows        []SecretRecord
	next, calls int
	err         error
}

func (r *rotationFake) Status(context.Context) (RotationProgress, error) {
	return RotationProgress{}, r.err
}
func (r *rotationFake) Batch(_ context.Context, target string, size int, transform func(SecretRecord) (string, error)) (RotationProgress, error) {
	r.calls++
	if r.err != nil {
		return RotationProgress{}, r.err
	}
	limit := min(r.next+size, len(r.rows))
	for r.next < limit {
		value, err := transform(r.rows[r.next])
		if err != nil {
			return RotationProgress{}, err
		}
		r.rows[r.next].Ciphertext = value
		r.next++
	}
	return RotationProgress{TargetKeyID: target, Complete: r.next == len(r.rows)}, nil
}

func TestM208ReencryptBusinessBoundariesAndMetadataOnlyErrors(t *testing.T) {
	oldBytes, newBytes := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	old, err := crypto.NewKeyring("test-old", map[string][]byte{"test-old": oldBytes})
	require.NoError(t, err)
	keys, err := crypto.NewKeyring("test-new", map[string][]byte{"test-old": oldBytes, "test-new": newBytes})
	require.NoError(t, err)
	sealed, err := old.Seal("test-only:owner:1", []byte("TEST ONLY secret material"))
	require.NoError(t, err)
	repo := &rotationFake{rows: []SecretRecord{{Scope: "test-only", ID: 1, AAD: "test-only:owner:1", Ciphertext: sealed}, {Scope: "test-only", ID: 2, AAD: "test-only:owner:1", Ciphertext: sealed}}}
	u := SecretRotationUsecase{Repository: repo, Keys: keys}
	p, err := u.Reencrypt(t.Context(), 1, 1)
	require.NoError(t, err)
	require.False(t, p.Complete)
	p, err = u.Reencrypt(t.Context(), 1, 0)
	require.NoError(t, err)
	require.True(t, p.Complete)
	for _, row := range repo.rows {
		require.True(t, keys.UsesActiveKey(row.Ciphertext))
	}
	for _, value := range []string{"TEST ONLY plaintext", "enc:TEST-ONLY-legacy", "enc:v1:unknown:TEST-ONLY-invalid", sealed[:len(sealed)-3]} {
		repo := &rotationFake{rows: []SecretRecord{{Scope: "test-only", ID: 42, AAD: "test-only:wrong-owner", Ciphertext: value}}}
		_, err = (SecretRotationUsecase{Repository: repo, Keys: keys}).Reencrypt(t.Context(), 100, 0)
		require.Error(t, err)
		require.Contains(t, err.Error(), "scope=test-only id=42")
		require.NotContains(t, err.Error(), value)
	}
	for _, size := range []int{0, 1001} {
		_, err = u.Reencrypt(t.Context(), size, 0)
		require.Error(t, err)
	}
	_, err = u.Reencrypt(t.Context(), 1, -1)
	require.Error(t, err)
	_, err = (SecretRotationUsecase{}).Reencrypt(t.Context(), 1, 0)
	require.Error(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = u.Reencrypt(ctx, 1, 0)
	require.ErrorIs(t, err, context.Canceled)
	repo.err = errors.New("TEST ONLY repository failure")
	_, err = u.Reencrypt(t.Context(), 1, 0)
	require.ErrorIs(t, err, repo.err)
}
