package biz

import (
	appjwt "cdn-go/pkg/jwt"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
)

type securityFake struct {
	state                     AccountSecurity
	ticket                    InitialPasswordTicket
	err                       error
	completed, saved, deleted int
}

func (f *securityFake) Security(context.Context, uint32) (AccountSecurity, error) {
	return f.state, f.err
}
func (f *securityFake) CompleteInitialPassword(context.Context, InitialPasswordTicket, string) error {
	f.completed++
	return f.err
}
func (f *securityFake) SaveInitialPassword(_ context.Context, t InitialPasswordTicket) (string, error) {
	f.saved++
	f.ticket = t
	return "test-only-ticket", f.err
}
func (f *securityFake) InitialPassword(context.Context, string) (InitialPasswordTicket, error) {
	return f.ticket, f.err
}
func (f *securityFake) DeleteInitialPassword(context.Context, string) error {
	f.deleted++
	return f.err
}

func TestM201InitialPasswordTicket_R_AUTH_05(t *testing.T) {
	ctx := appjwt.WithAudience(context.Background(), appjwt.AudienceUser)
	f := &securityFake{state: AccountSecurity{UserID: 42, Version: 7}}
	u := &AccountSecurityUsecase{Repository: f, Tickets: f}
	ticket, version, err := u.InitialTicket(ctx, 42)
	require.NoError(t, err)
	require.Empty(t, ticket)
	require.Equal(t, uint64(7), version)
	require.Zero(t, f.saved)
	f.state.MustChangePassword = true
	ticket, _, err = u.InitialTicket(ctx, 42)
	require.NoError(t, err)
	require.NotEmpty(t, ticket)
	require.Equal(t, InitialPasswordTicket{UserID: 42, Version: 7, Audience: appjwt.AudienceUser}, f.ticket)
	require.Error(t, u.Complete(context.Background(), ticket, "test-only-encrypted-password"))
	require.Zero(t, f.completed)
	require.Error(t, u.Complete(ctx, "", "test-only-encrypted-password"))
	require.Error(t, u.Complete(ctx, ticket, ""))
	require.Zero(t, f.completed)
	require.NoError(t, u.Complete(ctx, ticket, "test-only-encrypted-password"))
	require.Equal(t, 1, f.completed)
	require.Equal(t, 1, f.deleted)
	f.err = errors.New("injected storage failure")
	_, _, err = u.InitialTicket(ctx, 42)
	require.Error(t, err)
	require.Error(t, u.Complete(ctx, ticket, "test-only-encrypted-password"))
	require.Equal(t, 1, f.completed)
	var missing *AccountSecurityUsecase
	_, _, err = missing.InitialTicket(ctx, 42)
	require.Error(t, err)
	require.Error(t, missing.Complete(ctx, ticket, "test"))
	_, _, err = (&AccountSecurityUsecase{}).InitialTicket(ctx, 42)
	require.Error(t, err)
	require.Error(t, (&AccountSecurityUsecase{}).Complete(ctx, ticket, "test"))
}
