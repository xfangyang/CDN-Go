package service

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	"cdn-go/pkg/netutil"
	"context"
	ktransport "github.com/go-kratos/kratos/v2/transport"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/tx7do/go-utils/captcha"
	"github.com/tx7do/go-utils/trans"
)

func portalCookieNames(ctx context.Context) (string, string, string) {
	if appjwt.PortalAudience(ctx) == appjwt.AudienceUser {
		return "cdn_user_refresh", "cdn_user_refresh_exp", "/api/user/v1/refresh-token"
	}
	return refreshTokenCookieName, refreshExpCookieName, refreshCookiePath
}
func noStore(ctx context.Context) {
	if tr, ok := ktransport.FromServerContext(ctx); ok {
		if http, ok := tr.(*khttp.Transport); ok {
			http.ReplyHeader().Set("Cache-Control", "no-store")
		}
	}
}
func auditLoginStage(ctx context.Context, stage string) {
	if tr, ok := ktransport.FromServerContext(ctx); ok {
		if htr, ok := tr.(*khttp.Transport); ok {
			htr.ReplyHeader().Set("X-Audit-Login-Stage", stage)
		}
	}
}
func (s *AuthenticationService) SetAccountSecurity(security *biz.AccountSecurityUsecase) {
	s.security = security
}

func (s *AuthenticationService) SetUserCaptcha(client *captcha.Captcha) { s.userCaptchaClient = client }
func (s *AuthenticationService) portalCaptcha(ctx context.Context) *captcha.Captcha {
	if appjwt.PortalAudience(ctx) == appjwt.AudienceUser {
		return s.userCaptchaClient
	}
	return s.captchaClient
}

// completeLogin is the only interactive token-issuance path after password/MFA. / 统一登录出口。
func (s *AuthenticationService) completeLogin(ctx context.Context, clientType authenticationV1.ClientType, payload *authenticationV1.UserTokenPayload) (*authenticationV1.LoginResponse, error) {
	auth.RecordAuditIdentity(ctx, payload)
	noStore(ctx)
	if s.security == nil {
		return nil, authenticationV1.ErrorServiceUnavailable("account security unavailable")
	}
	ticket, version, err := s.security.InitialTicket(ctx, payload.GetUserId())
	if err != nil {
		return nil, err
	}
	if version != payload.GetSecurityVersion() {
		return nil, authenticationV1.ErrorForbidden("password proof is stale")
	}
	if ticket != "" {
		auditLoginStage(ctx, "INITIAL_PASSWORD_REQUIRED")
		clearRefreshCookies(ctx)
		return &authenticationV1.LoginResponse{InitialPasswordTicket: trans.Ptr(ticket), MustChangePassword: true}, nil
	}
	payload.SecurityVersion = version
	access, refresh, err := s.authenticator.CreateUserToken(ctx, clientType, payload)
	if err != nil {
		return nil, err
	}
	recordSessionMeta(ctx, s.log, s.authenticator, clientType, payload)
	recordUserLastLogin(ctx, s.log, s.userRepo, payload.GetUserId(), netutil.ClientIPFromContext(ctx))
	if s.rateLimiter != nil {
		s.rateLimiter.Reset(ctx, netutil.ClientIPFromContext(ctx), payload.GetUsername())
	}
	setRefreshCookies(ctx, refresh, int64(s.authenticator.GetRefreshTokenExpires(clientType).Seconds()))
	return &authenticationV1.LoginResponse{TokenType: authenticationV1.TokenType_bearer, AccessToken: access, ExpiresIn: int64(s.authenticator.GetAccessTokenExpires(clientType).Seconds())}, nil
}
