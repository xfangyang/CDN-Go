package biz

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	"context"
	"fmt"
)

type AccountSecurity struct {
	UserID             uint32
	MustChangePassword bool
	Version            uint64
}
type InitialPasswordTicket struct {
	UserID   uint32
	Audience string
	Version  uint64
}
type AccountSecurityRepository interface {
	Security(context.Context, uint32) (AccountSecurity, error)
	CompleteInitialPassword(context.Context, InitialPasswordTicket, string) error
}
type InitialPasswordTickets interface {
	SaveInitialPassword(context.Context, InitialPasswordTicket) (string, error)
	InitialPassword(context.Context, string) (InitialPasswordTicket, error)
	DeleteInitialPassword(context.Context, string) error
}

// AccountSecurityUsecase cannot turn an initial-password ticket into a session. / 初始票据仅能改密。
type AccountSecurityUsecase struct {
	Repository AccountSecurityRepository
	Tickets    InitialPasswordTickets
}

func (u *AccountSecurityUsecase) InitialTicket(ctx context.Context, userID uint32) (string, uint64, error) {
	if u == nil || u.Repository == nil || u.Tickets == nil {
		return "", 0, fmt.Errorf("account security unavailable")
	}
	state, err := u.Repository.Security(ctx, userID)
	if err != nil {
		return "", 0, err
	}
	if !state.MustChangePassword {
		return "", state.Version, nil
	}
	ticket, err := u.Tickets.SaveInitialPassword(ctx, InitialPasswordTicket{UserID: userID, Audience: appjwt.PortalAudience(ctx), Version: state.Version})
	return ticket, state.Version, err
}
func (u *AccountSecurityUsecase) Complete(ctx context.Context, ticket, password string) error {
	if u == nil || u.Repository == nil || u.Tickets == nil {
		return fmt.Errorf("account security unavailable")
	}
	if ticket == "" || password == "" {
		return authenticationV1.ErrorBadRequest("ticket and new password are required")
	}
	state, err := u.Tickets.InitialPassword(ctx, ticket)
	if err != nil {
		return authenticationV1.ErrorUnauthorized("invalid or expired initial-password ticket")
	}
	if state.Audience != appjwt.PortalAudience(ctx) {
		return authenticationV1.ErrorForbidden("ticket belongs to another portal")
	}
	auth.RecordAuditIdentity(ctx, &authenticationV1.UserTokenPayload{UserId: state.UserID})
	if err := u.Repository.CompleteInitialPassword(ctx, state, password); err != nil {
		return err
	}
	return u.Tickets.DeleteInitialPassword(ctx, ticket)
}
