package service

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"context"
	"time"
)

func (s *MfaService) SetAuthenticationService(value *AuthenticationService) { s.authentication = value }

// verifyMfaRemoval protects both disable and device-removal paths. / 两个移除入口同一安全闸门。
func (s *MfaService) verifyMfaRemoval(ctx context.Context, user *authenticationV1.UserTokenPayload, password, code string) error {
	if s.authentication == nil || password == "" || code == "" {
		return authenticationV1.ErrorBadRequest("current password and TOTP code are required")
	}
	id, err := s.authentication.userCredentialRepo.FindUserCredential(ctx, 0, authenticationV1.UserCredential_USERNAME, user.GetUsername(), password, true)
	if err != nil || id != user.GetUserId() {
		return authenticationV1.ErrorForbidden("MFA removal verification failed")
	}
	_, secret, err := s.mfaFactorRepo.FindEnabledTotpForUser(ctx, user.GetTenantId(), user.GetUserId())
	if err != nil {
		return authenticationV1.ErrorForbidden("MFA removal verification failed")
	}
	if !biz.VerifyMasterTOTP(code, secret, time.Now()) {
		return authenticationV1.ErrorForbidden("MFA removal verification failed")
	}
	return nil
}
