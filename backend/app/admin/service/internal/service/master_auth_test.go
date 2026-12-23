package service

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/pkg/constants"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	"context"
	"fmt"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"net/http"
	"strings"
	"testing"
	"time"
)

func masterMFAForTest(t *testing.T) (*authSvcEnv, *MfaService, *authenticationV1.UserTokenPayload, string) {
	t.Helper()
	e := newAuthenticationServiceForTest(t)
	uid := uint32(7802)
	name := "test-only-m201-auth"
	permission := e.seedBackendAccessPermission(t)
	role := e.seedRole(t, trans.Ptr(uint32(0)), permissionV1.Role_SYSTEM, "test-only-security-role", []uint32{permission}, nil, nil)
	e.seedStubUser(uid, trans.Ptr(uint32(0)), name, identityV1.User_NORMAL, []uint32{role})
	e.seedCredential(t, trans.Ptr(uint32(0)), uid, name, authenticationV1.UserCredential_ENABLED)
	payload := &authenticationV1.UserTokenPayload{UserId: uid, Username: trans.Ptr(name), Audience: appjwt.AudienceAdmin, UserType: appjwt.UserTypeAdmin, TokenPurpose: appjwt.PurposeAccess, SecurityVersion: 1}
	svc := &MfaService{log: e.svc.log, userRepo: e.stub, mfaFactorRepo: e.svc.mfaFactorRepo, mfaChallengeCache: e.svc.mfaChallengeCache, authenticator: e.svc.authenticator, authentication: e.svc, rateLimiter: e.svc.rateLimiter}
	return e, svc, payload, "JBSWY3DPEHPK3PXP"
}

func TestM201MfaRemovalRequiresBothProofs_R_AUTH_02(t *testing.T) {
	e, svc, payload, secret := masterMFAForTest(t)
	id, err := e.svc.mfaFactorRepo.CreateTotpFactor(e.ctx, 0, payload.UserId, secret, "test-only")
	require.NoError(t, err)
	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	ctx := auth.NewContext(e.ctx, payload)
	encoded := encryptLoginPassword(t, constants.DefaultUserPassword)
	for _, test := range []struct{ password, code string }{{"", code}, {encoded, ""}, {encryptLoginPassword(t, "Test-only-wrong-password7!"), code}, {encoded, "bad-code"}} {
		_, err := svc.DisableMFA(ctx, &authenticationV1.DisableMFARequest{Method: authenticationV1.MFAMethod_TOTP.Enum(), CurrentPassword: test.password, Verifier: &authenticationV1.DisableMFARequest_TotpCode{TotpCode: test.code}})
		require.Error(t, err)
		_, err = svc.RevokeMFADevice(ctx, &authenticationV1.RevokeMFADeviceRequest{CredentialId: fmt.Sprint(id), CurrentPassword: test.password, TotpCode: test.code})
		require.Error(t, err)
	}
	exists, err := e.svc.mfaFactorRepo.HasEnabledTotp(e.ctx, 0, payload.UserId)
	require.NoError(t, err)
	require.True(t, exists)
	payload.IsPlatformAdmin = trans.Ptr(true)
	_, err = svc.DisableMFA(ctx, &authenticationV1.DisableMFARequest{UserId: trans.Ptr(uint32(999)), Method: authenticationV1.MFAMethod_TOTP.Enum(), CurrentPassword: encoded, Verifier: &authenticationV1.DisableMFARequest_TotpCode{TotpCode: code}})
	require.Error(t, err)
	_, err = svc.RevokeMFADevice(ctx, &authenticationV1.RevokeMFADeviceRequest{CredentialId: fmt.Sprint(id), CurrentPassword: encoded, TotpCode: code})
	require.NoError(t, err)
	exists, err = e.svc.mfaFactorRepo.HasEnabledTotp(e.ctx, 0, payload.UserId)
	require.NoError(t, err)
	require.False(t, exists)
}

func TestM201MfaProofRevisionAndCurrentRoles_R_AUTH_01_02(t *testing.T) {
	e, svc, payload, secret := masterMFAForTest(t)
	_, err := e.svc.mfaFactorRepo.CreateTotpFactor(e.ctx, 0, payload.UserId, secret, "test-only")
	require.NoError(t, err)
	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	payload.IsPlatformAdmin = trans.Ptr(true)
	payload.Roles = []string{"super_admin"}
	op, err := e.svc.mfaChallengeCache.SetLoginChallenge(context.Background(), payload, authenticationV1.ClientType_admin)
	require.NoError(t, err)
	// A wrong portal neither verifies nor consumes the ticket.
	request := &authenticationV1.VerifyMFAChallengeRequest{OperationId: op, Response: &authenticationV1.VerifyMFAChallengeRequest_TotpCode{TotpCode: code}}
	_, err = svc.VerifyMFAChallenge(appjwt.WithAudience(context.Background(), appjwt.AudienceUser), request)
	require.Error(t, err)
	// R-AUTH-02: a wrong code names its own reason and keeps the ticket for a retry. / 错码有专门原因且可重试。
	wrong := "000000"
	if wrong == code {
		wrong = "000001"
	}
	_, err = svc.VerifyMFAChallenge(context.Background(), &authenticationV1.VerifyMFAChallengeRequest{OperationId: op, Response: &authenticationV1.VerifyMFAChallengeRequest_TotpCode{TotpCode: wrong}})
	require.True(t, authenticationV1.IsMfaCodeInvalid(err), err)
	result, err := svc.VerifyMFAChallenge(context.Background(), request)
	require.NoError(t, err)
	verified, err := e.svc.authenticator.Authenticate(context.Background(), &authenticationV1.ValidateTokenRequest{Token: result.GetAccessToken(), TokenCategory: authenticationV1.TokenCategory_ACCESS, ClientType: authenticationV1.ClientType_admin})
	require.NoError(t, err)
	require.False(t, verified.Payload.GetIsPlatformAdmin())
	require.Equal(t, []string{"test-only-security-role"}, verified.Payload.Roles)
	op, err = e.svc.mfaChallengeCache.SetLoginChallenge(context.Background(), payload, authenticationV1.ClientType_admin)
	require.NoError(t, err)
	require.NoError(t, e.svc.userCredentialRepo.ResetCredential(e.ctx, &authenticationV1.ResetCredentialRequest{IdentityType: authenticationV1.UserCredential_USERNAME, Identifier: payload.GetUsername(), NewCredential: encryptLoginPassword(t, "Test-only-new-password8!"), NeedDecrypt: true}))
	request.OperationId = op
	_, err = svc.VerifyMFAChallenge(context.Background(), request)
	require.Error(t, err)
	_, err = e.svc.mfaChallengeCache.PeekLoginChallenge(context.Background(), op)
	require.Error(t, err)
}

func TestM201CaptchaPortalAndSingleUse_R_AUTH_01(t *testing.T) {
	e := newAuthenticationServiceForTest(t)
	ctx := appjwt.WithAudience(context.Background(), appjwt.AudienceUser)
	response, err := e.svc.GenerateCaptcha(ctx, nil)
	require.NoError(t, err)
	var key string
	for _, candidate := range e.mr.Keys() {
		if strings.HasSuffix(candidate, ":"+response.CaptchaId) {
			key = candidate
			break
		}
	}
	require.NotEmpty(t, key)
	answer, err := e.mr.Get(key)
	require.NoError(t, err)
	headers := http.Header{headerCaptchaID: {response.CaptchaId}, headerCaptchaValue: {answer}}
	require.False(t, e.svc.verifyLoginCaptcha(headerCtx(context.Background(), headers)))
	require.True(t, e.svc.verifyLoginCaptcha(headerCtx(ctx, headers)))
	require.False(t, e.svc.verifyLoginCaptcha(headerCtx(ctx, headers)))
}
