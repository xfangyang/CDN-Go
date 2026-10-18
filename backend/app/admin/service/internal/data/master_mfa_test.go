package data

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/usermfafactor"
	"cdn-go/app/admin/service/internal/data/enttest"
	appjwt "cdn-go/pkg/jwt"
	"context"
	"fmt"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestM201MfaTickets_R_AUTH_01_02(t *testing.T) {
	ctx := appjwt.WithAudience(context.Background(), appjwt.AudienceUser)
	server := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
	repo := newUserMfaFactorRepoSqlite(t)
	cache := NewMfaChallengeCacheForTest(redisClient, repo.secrets)
	payload := &authenticationV1.UserTokenPayload{UserId: 42, Audience: appjwt.AudienceUser, UserType: appjwt.UserTypeCustomer, SecurityVersion: 1}
	op, err := cache.SetLoginChallenge(ctx, payload, authenticationV1.ClientType_app)
	require.NoError(t, err)
	for i := 1; i <= 5; i++ {
		require.Equal(t, i == 5, cache.RecordLoginFailure(ctx, op))
		if i < 5 {
			_, err = cache.PeekLoginChallenge(ctx, op)
			require.NoError(t, err)
		}
	}
	_, err = cache.PeekLoginChallenge(ctx, op)
	require.Error(t, err)
	require.False(t, cache.TakeLoginChallengeAtomic(ctx, op))
	op, err = cache.SetLoginChallenge(ctx, payload, authenticationV1.ClientType_app)
	require.NoError(t, err)
	var wins atomic.Int32
	var group sync.WaitGroup
	for i := 0; i < 8; i++ {
		group.Go(func() {
			if cache.TakeLoginChallengeAtomic(ctx, op) {
				wins.Add(1)
			}
		})
	}
	group.Wait()
	require.Equal(t, int32(1), wins.Load())
	op, err = cache.SetLoginChallenge(ctx, payload, authenticationV1.ClientType_app)
	require.NoError(t, err)
	server.FastForward(5 * time.Minute)
	_, err = cache.PeekLoginChallenge(ctx, op)
	require.Error(t, err)
	const secret = "JBSWY3DPEHPK3PXP" // Test-only TOTP material.
	op, err = cache.SetEnrollChallenge(ctx, secret, 0, 42)
	require.NoError(t, err)
	raw, err := server.Get(fmt.Sprintf(mfaEnrollChallengeKeyFmt, op))
	require.NoError(t, err)
	require.NotContains(t, raw, secret)
	require.Contains(t, raw, "enc:v1:")
	_, err = cache.PeekEnrollChallenge(context.Background(), op)
	require.Error(t, err)
	enroll, err := cache.PeekEnrollChallenge(ctx, op)
	require.NoError(t, err)
	require.True(t, enroll.Secret == secret)
	ticket, err := cache.SaveInitialPassword(ctx, biz.InitialPasswordTicket{UserID: 42, Audience: appjwt.AudienceUser, Version: 1})
	require.NoError(t, err)
	_, err = cache.InitialPassword(ctx, ticket)
	require.NoError(t, err)
	server.FastForward(5 * time.Minute)
	_, err = cache.InitialPassword(ctx, ticket)
	require.Error(t, err)
	_, err = cache.InitialPassword(ctx, "too-short")
	require.Error(t, err)
	// Rate-limit state is independent even when portal clients share an IP/name.
	limiter := NewLoginRateLimiterForTest(redisClient)
	for range 5 {
		_, _, _, err := limiter.CheckAndIncr(ctx, "192.0.2.42", "test-only-same-name")
		require.NoError(t, err)
	}
	locked, err := limiter.IsLocked(ctx, "192.0.2.42", "test-only-same-name")
	require.NoError(t, err)
	require.True(t, locked)
	locked, err = limiter.IsLocked(context.Background(), "192.0.2.42", "test-only-same-name")
	require.NoError(t, err)
	require.False(t, locked)
	// R-AUTH-01/08: a username containing the portal prefix must not collide.
	locked, err = limiter.IsLocked(context.Background(), "", appjwt.AudienceUser+":test-only-same-name")
	require.NoError(t, err)
	require.False(t, locked)
}

func TestM201TotpStorageAndLegacyConversion_R_AUTH_02(t *testing.T) {
	repo := newUserMfaFactorRepoSqlite(t)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	const secret = "JBSWY3DPEHPK3PXP" // Test-only legacy material.
	row, err := repo.entClient.Client().UserMfaFactor.Create().SetTenantID(0).SetUserID(42).SetMethod(usermfafactor.MethodTotp).SetSecretHash(secret).Save(ctx)
	require.NoError(t, err)
	_, _, err = repo.FindEnabledTotpForUser(ctx, 0, 42)
	require.Error(t, err, "normal reads must never fall back to plaintext")
	require.NoError(t, repo.MigrateLegacyTOTP(ctx, func(value string) (string, error) { return value, nil }))
	current, err := repo.entClient.Client().UserMfaFactor.Get(ctx, row.ID)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(*current.SecretHash, "enc:v1:"))
	require.NotContains(t, *current.SecretHash, secret)
	_, plain, err := repo.FindEnabledTotpForUser(ctx, 0, 42)
	require.NoError(t, err)
	require.True(t, plain == secret)
	require.NoError(t, repo.MigrateLegacyTOTP(ctx, func(string) (string, error) {
		t.Error("already converted factor called legacy decoder")
		return "", nil
	}))
	_, err = repo.secrets.Open("master:totp:0:43", *current.SecretHash)
	require.Error(t, err)
	repo.secrets = nil
	_, err = repo.CreateTotpFactor(ctx, 0, 43, secret, "test-only")
	require.Error(t, err)
}
