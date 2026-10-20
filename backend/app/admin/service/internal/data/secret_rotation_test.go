package data

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	channelpb "cdn-go/api/gen/go/notification_channel/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/usermfafactor"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/crypto"
	appjwt "cdn-go/pkg/jwt"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/structpb"
)

func m208Keys(t *testing.T) (old, both, current *crypto.Keyring) {
	t.Helper()
	var err error
	oldBytes, newBytes := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	old, err = crypto.NewKeyring("test-old", map[string][]byte{"test-old": oldBytes})
	require.NoError(t, err)
	both, err = crypto.NewKeyring("test-new", map[string][]byte{"test-old": oldBytes, "test-new": newBytes})
	require.NoError(t, err)
	current, err = crypto.NewKeyring("test-new", map[string][]byte{"test-new": newBytes})
	require.NoError(t, err)
	return
}

func TestM208RotationResumesAndVerifiesAllPersistentScopes(t *testing.T) {
	runM208Rotation(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}

func runM208Rotation(t *testing.T, client *ent.Client, driver string) {
	t.Helper()
	ctx := enttest.NewSystemViewerCtx(t.Context())
	old, both, current := m208Keys(t)
	seal := func(aad string) string {
		value, err := old.Seal(aad, []byte("TEST ONLY original private value"))
		require.NoError(t, err)
		return value
	}
	_, err := client.UserMfaFactor.Create().SetTenantID(0).SetUserID(42).SetMethod(usermfafactor.MethodTotp).SetSecretHash(seal("master:totp:0:42")).Save(ctx)
	require.NoError(t, err)
	channel, err := client.NotificationChannel.Create().SetName("TEST ONLY encrypted channel").Save(ctx)
	require.NoError(t, err)
	require.NoError(t, client.NotificationChannel.UpdateOne(channel).SetSMTPPassword(seal(channelSecretAAD(channel.ID, "smtp"))).SetWebhookSecret(seal(channelSecretAAD(channel.ID, "webhook"))).SetWebhookURL(seal(channelSecretAAD(channel.ID, "url"))).Exec(ctx))
	for _, cfg := range []struct{ section, key, aad string }{{"mail", "smtp", masterSMTPAAD}, {"sms", "default", "master:settings:sms:secret"}} {
		require.NoError(t, client.CDNSetting.Create().SetSection(cfg.section).SetKey(cfg.key).SetValueJSON(map[string]any{}).SetSecretCiphertext(seal(cfg.aad)).Exec(ctx))
	}
	require.NoError(t, client.LicenseRuntime.Create().SetID(1).SetDeploymentID("test-only-deployment").SetCredentialCiphertext(seal("master:license-instance:test-only-deployment")).Exec(ctx))
	for _, kind := range []string{"MAIL", "INTERNAL_FANOUT"} {
		key := "test-only-event-" + kind
		aad := biz.NotificationAAD(key)
		if kind == "MAIL" {
			aad = "master:mail-outbox:" + key
		}
		require.NoError(t, client.Outbox.Create().SetType(kind).SetEventKey(key).SetPayloadCiphertext(seal(aad)).SetNextAttemptAt(time.Now()).Exec(ctx))
	}
	mini := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	enroll := NewMfaChallengeCacheForTest(cache, old)
	portalCtx := appjwt.WithAudience(ctx, appjwt.AudienceUser)
	operation, err := enroll.SetEnrollChallenge(portalCtx, "TEST ONLY cached TOTP", 0, 42)
	require.NoError(t, err)
	cacheKey := fmt.Sprintf(mfaEnrollChallengeKeyFmt, operation)
	mini.FastForward(time.Minute)
	ttlBefore := mini.TTL(cacheKey)
	repo := NewSecretRotationRepo(client, cache, driver)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, old))
	progress, err := (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 1, 1)
	require.NoError(t, err)
	require.False(t, progress.Complete)
	require.Equal(t, uint64(1), progress.Rewritten)
	require.Error(t, repo.ValidateStoredSecrets(ctx, current), "old key cannot be removed while other scopes still need it")
	// Reconstruct both the repository and keyring consumer to exercise persisted progress.
	repo = NewSecretRotationRepo(client, cache, driver)
	persisted, err := repo.Status(ctx)
	require.NoError(t, err)
	require.Equal(t, progress, persisted)
	progress, err = (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 1, 0)
	require.NoError(t, err)
	require.True(t, progress.Complete)
	require.Equal(t, uint64(10), progress.Rewritten)
	require.NoError(t, repo.ValidateStoredSecrets(ctx, current))
	require.Equal(t, ttlBefore, mini.TTL(cacheKey), "reencryption never extends the enrollment ticket")
	enroll.secrets = current
	resumed, err := enroll.PeekEnrollChallenge(portalCtx, operation)
	require.NoError(t, err)
	require.True(t, resumed.Secret == "TEST ONLY cached TOTP")
	for _, scope := range masterSecretScopes {
		rows, err := readSecretBatch(ctx, client, scope, 0, 100)
		require.NoError(t, err)
		for _, row := range rows {
			require.True(t, current.UsesActiveKey(row.Ciphertext), scope.name)
			plain, e := current.Open(row.AAD, row.Ciphertext)
			require.NoError(t, e)
			require.True(t, string(plain) == "TEST ONLY original private value")
			clear(plain)
		}
	}
	// Completion is an audit boundary, not permission to skip later explicit checks.
	require.NoError(t, client.NotificationChannel.UpdateOne(channel).SetSMTPPassword("TEST ONLY forbidden plaintext").Exec(ctx))
	_, err = (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 100, 0)
	require.Error(t, err)
	require.Contains(t, err.Error(), "scope=channel_smtp")
	require.NotContains(t, err.Error(), "TEST ONLY forbidden plaintext")
	require.Error(t, repo.ValidateStoredSecrets(ctx, both))
}

func TestM208SecretCorruptionWrongAADAndMissingKeysFailClosed(t *testing.T) {
	ctx := enttest.NewSystemViewerCtx(t.Context())
	client := enttest.NewEntClientForTest(t).Client()
	old, both, _ := m208Keys(t)
	for _, value := range []string{"TEST ONLY plaintext", "enc:TEST-ONLY-old-format", "enc:v1:test-unknown:TEST-ONLY-invalid"} {
		row, err := client.UserMfaFactor.Create().SetTenantID(0).SetUserID(42).SetMethod(usermfafactor.MethodTotp).SetSecretHash(value).Save(ctx)
		require.NoError(t, err)
		repo := NewSecretRotationRepo(client, nil, "sqlite3")
		_, err = (biz.SecretRotationUsecase{Repository: repo, Keys: both}).Reencrypt(ctx, 100, 0)
		require.Error(t, err)
		require.NotContains(t, err.Error(), value)
		stored, e := client.UserMfaFactor.Get(ctx, row.ID)
		require.NoError(t, e)
		require.Equal(t, value, *stored.SecretHash, "invalid formats are never guessed or rewritten")
		require.NoError(t, client.UserMfaFactor.DeleteOne(row).Exec(ctx))
	}
	sealed, err := old.Seal("master:totp:0:42", []byte("TEST ONLY owner-bound secret"))
	require.NoError(t, err)
	row, err := client.UserMfaFactor.Create().SetTenantID(0).SetUserID(43).SetMethod(usermfafactor.MethodTotp).SetSecretHash(sealed).Save(ctx)
	require.NoError(t, err)
	repo := NewSecretRotationRepo(client, nil, "sqlite3")
	require.Error(t, repo.ValidateStoredSecrets(ctx, both), "moving ciphertext to another owner must fail")
	require.NoError(t, client.UserMfaFactor.UpdateOne(row).SetUserID(42).Exec(ctx))
	require.NoError(t, repo.ValidateStoredSecrets(ctx, both))
	require.NoError(t, client.UserMfaFactor.UpdateOne(row).SetSecretHash(sealed[:len(sealed)-3]).Exec(ctx))
	require.Error(t, repo.ValidateStoredSecrets(ctx, both))
}

func TestM208ChannelCredentialsAreWriteOnlyAndCannotDowngrade(t *testing.T) {
	ctx := enttest.NewSystemViewerCtx(context.Background())
	client := enttest.NewEntClientForTest(t)
	repo := NewNotificationChannelRepoForTest(client)
	password, secret, address := "TEST ONLY smtp password abcd", "TEST ONLY signing secret efgh", "https://hooks.example.invalid/callback?key=TEST-ONLY-token-ijkl"
	id, err := repo.Create(ctx, &channelpb.CreateNotificationChannelRequest{Data: &channelpb.NotificationChannel{Name: trans.Ptr("TEST ONLY channel"), Type: channelpb.NotificationChannel_WEBHOOK.Enum(), WebhookUrl: &address}, Password: &password, WebhookSecret: &secret}, 1)
	require.NoError(t, err)
	dto, err := repo.Get(ctx, id)
	require.NoError(t, err)
	require.True(t, dto.GetHasPassword() && dto.GetHasWebhookSecret() && dto.GetHasWebhookUrl())
	require.Equal(t, "abcd", dto.GetPasswordLastFour())
	require.Equal(t, "efgh", dto.GetWebhookSecretLastFour())
	require.Equal(t, "ijkl", dto.GetWebhookUrlLastFour())
	require.Nil(t, dto.WebhookUrl)
	raw, err := protojson.Marshal(dto)
	require.NoError(t, err)
	for _, value := range []string{password, secret, address, "enc:v1:"} {
		require.NotContains(t, string(raw), value)
	}
	account, err := repo.GetDecryptedWebhookAccount(ctx, id)
	require.NoError(t, err)
	require.True(t, account.URL == address && account.Secret == secret)
	row, err := client.Client().NotificationChannel.Get(ctx, id)
	require.NoError(t, err)
	require.NotEqual(t, password, *row.SMTPPassword)
	require.NotEqual(t, address, *row.WebhookURL)
	repo.secrets = nil
	_, err = repo.Get(ctx, id)
	require.Error(t, err)
	_, err = repo.Create(ctx, &channelpb.CreateNotificationChannelRequest{Data: &channelpb.NotificationChannel{Name: trans.Ptr("TEST ONLY must rollback")}, Password: &password}, 1)
	require.Error(t, err)
	count, err := client.Client().NotificationChannel.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestM208_U029_RuntimeDomainsOverrideHistoricalDisplayAndRejectWrites(t *testing.T) {
	ctx := enttest.NewSystemViewerCtx(t.Context())
	client := enttest.NewEntClientForTest(t).Client()
	repo := NewSystemRepo(m202Repository(t, client, "sqlite3"))
	repo.SetPortalDomains("admin.cdn.test", "user.cdn.test")
	row, err := client.CDNSetting.Query().Where(cdnsetting.SectionEQ("site")).Only(ctx)
	require.NoError(t, err)
	history := row.ValueJSON
	history["adminDomain"], history["userDomain"] = "historical-admin.invalid", "historical-user.invalid"
	require.NoError(t, client.CDNSetting.UpdateOne(row).SetValueJSON(history).Exec(ctx))
	config, err := repo.GetSection(ctx, "site")
	require.NoError(t, err)
	require.Equal(t, "admin.cdn.test", config.Values.AsMap()["adminDomain"])
	require.Equal(t, "user.cdn.test", config.Values.AsMap()["userDomain"])
	for _, field := range []string{"adminDomain", "userDomain"} {
		values, e := structpb.NewStruct(map[string]any{field: "replacement.cdn.test"})
		require.NoError(t, e)
		_, e = repo.UpdateSection(ctx, &pb.UpdateSystemSettingRequest{Section: "site", Revision: config.Revision, Data: &pb.SystemSetting{Values: values}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{field}}})
		require.Error(t, e)
	}
	values, err := structpb.NewStruct(map[string]any{"name": "TEST ONLY new site name"})
	require.NoError(t, err)
	_, err = repo.UpdateSection(ctx, &pb.UpdateSystemSettingRequest{Section: "site", Revision: config.Revision, Data: &pb.SystemSetting{Values: values}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}})
	require.NoError(t, err)
	after, err := client.CDNSetting.Get(ctx, row.ID)
	require.NoError(t, err)
	require.Equal(t, "historical-admin.invalid", after.ValueJSON["adminDomain"])
	require.Equal(t, "historical-user.invalid", after.ValueJSON["userDomain"])
	require.Equal(t, "TEST ONLY new site name", after.ValueJSON["name"])
}

func TestM208RedisRotationDoesNotRecreateConsumedTicketsOrOverwriteConcurrentChanges(t *testing.T) {
	for _, consumed := range []bool{true, false} {
		t.Run(fmt.Sprint(consumed), func(t *testing.T) {
			old, both, current := m208Keys(t)
			mini := miniredis.RunT(t)
			cache := redis.NewClient(&redis.Options{Addr: mini.Addr()})
			t.Cleanup(func() { require.NoError(t, cache.Close()) })
			ctx := appjwt.WithAudience(t.Context(), appjwt.AudienceUser)
			op, err := NewMfaChallengeCacheForTest(cache, old).SetEnrollChallenge(ctx, "TEST ONLY enrollment original", 0, 42)
			require.NoError(t, err)
			key := fmt.Sprintf(mfaEnrollChallengeKeyFmt, op)
			repo := NewSecretRotationRepo(nil, cache, "sqlite3")
			var concurrent string
			_, _, _, err = repo.cacheBatch(ctx, 0, 100, func(record biz.SecretRecord) (string, error) {
				if consumed {
					require.NoError(t, cache.Del(ctx, key).Err())
				} else {
					concurrent, err = current.Seal(record.AAD, []byte("TEST ONLY concurrent replacement"))
					require.NoError(t, err)
					raw, e := json.Marshal(MfaEnrollChallengeContext{UserID: 42, Audience: string(appjwt.AudienceUser), Secret: concurrent})
					require.NoError(t, e)
					require.NoError(t, cache.Set(ctx, key, raw, time.Minute).Err())
				}
				return both.Seal(record.AAD, []byte("TEST ONLY stale rotation snapshot"))
			})
			if consumed {
				require.NoError(t, err)
				require.False(t, mini.Exists(key), "consumption must not be undone by rotation")
			} else {
				require.ErrorContains(t, err, "CAS_CONFLICT")
				raw, e := cache.Get(ctx, key).Bytes()
				require.NoError(t, e)
				var stored MfaEnrollChallengeContext
				require.NoError(t, json.Unmarshal(raw, &stored))
				require.Equal(t, concurrent, stored.Secret)
			}
		})
	}
}
