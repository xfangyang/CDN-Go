package data

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestM302NonceAtomicTTLAndNodeNamespaces(t *testing.T) {
	cache := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: cache.Addr(), MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	nonces := &AgentNonceCache{Client: client}
	ctx := t.Context()
	first, err := nonces.Claim(ctx, 9007199254740993, "TEST-ONLY-NONCE", 10*time.Minute)
	require.NoError(t, err)
	require.True(t, first)
	duplicate, err := nonces.Claim(ctx, 9007199254740993, "TEST-ONLY-NONCE", 10*time.Minute)
	require.NoError(t, err)
	require.False(t, duplicate)
	independent, err := nonces.Claim(ctx, 9007199254740994, "TEST-ONLY-NONCE", 10*time.Minute)
	require.NoError(t, err)
	require.True(t, independent)
	cache.FastForward(10*time.Minute - time.Millisecond)
	duplicate, err = nonces.Claim(ctx, 9007199254740993, "TEST-ONLY-NONCE", 10*time.Minute)
	require.NoError(t, err)
	require.False(t, duplicate)
	cache.FastForward(time.Millisecond)
	fresh, err := nonces.Claim(ctx, 9007199254740993, "TEST-ONLY-NONCE", 10*time.Minute)
	require.NoError(t, err)
	require.True(t, fresh)
	cache.Close()
	_, err = nonces.Claim(ctx, 1, "TEST-ONLY-NONCE", 10*time.Minute)
	require.Error(t, err)
}
