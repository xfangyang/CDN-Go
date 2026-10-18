package service

import (
	"context"
	"testing"
	"time"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/pkg/constants"
	"cdn-go/pkg/middleware/auth"
)

// R-AUTH-07: 即使 tenant_code 留空，当前用户记录的非零租户仍必须被拒绝。
func TestAuthenticationService_LoginRejectsNonzeroAccount_R_AUTH_07(t *testing.T) {
	e := newAuthenticationServiceForTest(t)
	e.seedCredential(t, nil, 7803, "fake-nonzero-login-user", authenticationV1.UserCredential_ENABLED)
	e.seedStubUser(7803, trans.Ptr(uint32(9)), "fake-nonzero-login-user", identityV1.User_NORMAL, nil)
	ctx, req := e.loginHappyReq(t, context.Background(), "fake-nonzero-login-user", constants.DefaultUserPassword)
	response, err := e.svc.Login(ctx, req)
	require.Equal(t, "NONZERO_TENANT", kerrors.Reason(err))
	require.Nil(t, response)
}

// R-AUTH-07: 刷新依据当前账号检查，旧令牌仍为 tenant 0 也不能绕过。
func TestAuthenticationService_RefreshRejectsNonzeroAccount_R_AUTH_07(t *testing.T) {
	for _, tokenTenant := range []uint32{0, 9} {
		e := newAuthenticationServiceForTest(t)
		e.seedStubUser(7801, trans.Ptr(uint32(9)), "fake-nonzero-refresh-user", identityV1.User_NORMAL, nil)
		_, refresh, err := e.svc.authenticator.CreateUserToken(context.Background(), authenticationV1.ClientType_admin, &authenticationV1.UserTokenPayload{
			UserId: 7801, TenantId: trans.Ptr(tokenTenant), Username: trans.Ptr("fake-nonzero-refresh-user"),
		})
		require.NoError(t, err)
		response, err := e.svc.doGrantTypeRefreshToken(context.Background(), &authenticationV1.LoginRequest{ClientType: authenticationV1.ClientType_admin.Enum()}, refresh)
		require.Equal(t, "NONZERO_TENANT", kerrors.Reason(err))
		require.Nil(t, response)
	}
}

// R-AUTH-07: MFA 完成检查挑战与当前账号，且零租户仍可正常完成。
func TestMfaService_CompleteChecksTenant_R_AUTH_07(t *testing.T) {
	for _, test := range []struct {
		name                         string
		payloadTenant, accountTenant uint32
		allowed                      bool
	}{
		{"zero", 0, 0, true}, {"legacy challenge", 9, 9, false}, {"account changed", 0, 9, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := newAuthenticationServiceForTest(t)
			backend := e.seedBackendAccessPermission(t)
			role := e.seedRole(t, trans.Ptr(uint32(0)), permissionV1.Role_SYSTEM, "test-only-mfa-role", []uint32{backend}, nil, nil)
			e.seedStubUser(7802, trans.Ptr(test.accountTenant), "fake-mfa-user", identityV1.User_NORMAL, []uint32{role})
			payload := &authenticationV1.UserTokenPayload{UserId: 7802, TenantId: trans.Ptr(test.payloadTenant), Username: trans.Ptr("fake-mfa-user"), Audience: "cdn-admin", UserType: "ADMIN", TokenPurpose: "access", SecurityVersion: 1}
			op, err := e.svc.mfaChallengeCache.SetLoginChallenge(context.Background(), payload, authenticationV1.ClientType_admin)
			require.NoError(t, err)
			const fakeTotpSecret = "JBSWY3DPEHPK3PXP"
			if test.allowed {
				_, err = e.svc.mfaFactorRepo.CreateTotpFactor(e.ctx, 0, 7802, fakeTotpSecret, "fake-test-factor")
				require.NoError(t, err)
			}
			code, err := totp.GenerateCode(fakeTotpSecret, time.Now())
			require.NoError(t, err)
			svc := &MfaService{log: e.svc.log, userRepo: e.stub, mfaFactorRepo: e.svc.mfaFactorRepo, mfaChallengeCache: e.svc.mfaChallengeCache, authenticator: e.svc.authenticator, authentication: e.svc, rateLimiter: e.svc.rateLimiter}
			response, err := svc.VerifyMFAChallenge(context.Background(), &authenticationV1.VerifyMFAChallengeRequest{OperationId: op, Response: &authenticationV1.VerifyMFAChallengeRequest_TotpCode{TotpCode: code}})
			if test.allowed {
				require.NoError(t, err)
				require.NotEmpty(t, response.GetAccessToken())
			} else {
				require.Equal(t, "NONZERO_TENANT", kerrors.Reason(err))
				require.Nil(t, response)
			}
			_, err = e.svc.mfaChallengeCache.PeekLoginChallenge(context.Background(), op)
			require.Error(t, err, "已完成或因非零租户拒绝的挑战必须失效")
		})
	}
}

// R-AUTH-07: 管理和个人资料入口均不得写入非零租户账号。
func TestUserServices_RejectNonzeroWrites_R_AUTH_07(t *testing.T) {
	e := newUserServiceForTest(t)
	e.registerOperator(9001)
	ctx := opCtx(e.ctx, 9001, 0, true)
	_, err := e.svc.Create(ctx, &identityV1.CreateUserRequest{Data: &identityV1.User{TenantId: trans.Ptr(uint32(9))}})
	require.Equal(t, "NONZERO_TENANT", kerrors.Reason(err))
	_, err = e.svc.Update(ctx, &identityV1.UpdateUserRequest{Id: 9001, Data: &identityV1.User{TenantId: trans.Ptr(uint32(9))}})
	require.Equal(t, "NONZERO_TENANT", kerrors.Reason(err))
	e.stub.usersByID[9002] = &identityV1.User{Id: trans.Ptr(uint32(9002)), TenantId: trans.Ptr(uint32(9))}
	_, err = e.svc.Update(ctx, &identityV1.UpdateUserRequest{Id: 9002, Data: &identityV1.User{Nickname: trans.Ptr("must-not-update")}})
	require.Equal(t, "NONZERO_TENANT", kerrors.Reason(err))
	require.Empty(t, e.stub.creates)
	require.Empty(t, e.stub.updates)
	profileStub := &userProfileUserRepoStub{getUserResult: &identityV1.User{Id: trans.Ptr(uint32(42))}}
	profile := &UserProfileService{userRepo: profileStub}
	profileCtx := auth.NewContext(context.Background(), &authenticationV1.UserTokenPayload{UserId: 42})
	_, err = profile.UpdateUser(profileCtx, &identityV1.UpdateUserRequest{Data: &identityV1.User{TenantId: trans.Ptr(uint32(9))}})
	require.Equal(t, "NONZERO_TENANT", kerrors.Reason(err))
	profileStub.getUserResult.TenantId = trans.Ptr(uint32(9))
	_, err = profile.UpdateUser(profileCtx, &identityV1.UpdateUserRequest{Data: &identityV1.User{Nickname: trans.Ptr("must-not-update")}})
	require.Equal(t, "NONZERO_TENANT", kerrors.Reason(err))
	require.Empty(t, profileStub.capturedUpdates)
}
