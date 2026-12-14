package acmeclient

import (
	"context"
	"errors"
	"testing"

	"github.com/go-acme/lego/v5/acme"
	"github.com/stretchr/testify/require"
)

type noopProvider struct{}

func (noopProvider) Present(context.Context, string, string, string) error { return nil }
func (noopProvider) CleanUp(context.Context, string, string, string) error { return nil }

// §13: requests are checked before any network call.
func TestM606ObtainRejectsInvalidRequest(t *testing.T) {
	for _, req := range []Request{
		{Domains: []string{"example.test"}, HTTP01: noopProvider{}},
		{DirectoryURL: LetsEncrypt, HTTP01: noopProvider{}},
		{DirectoryURL: LetsEncrypt, Domains: []string{"example.test"}},
		{DirectoryURL: LetsEncrypt, Domains: []string{"example.test"}, HTTP01: noopProvider{}, DNS01: noopProvider{}},
		{DirectoryURL: LetsEncrypt, Domains: []string{"example.test"}, HTTP01: noopProvider{}, Account: Account{KeyPEM: "not pem"}},
	} {
		_, err := Obtain(context.Background(), req)
		require.True(t, errors.Is(err, ErrInvalid), "%+v", req)
	}
}

// The account key and registration survive a round trip, so a CA account
// is registered once.
func TestM606AccountRoundTrip(t *testing.T) {
	u, err := accountUser(Account{Email: "ops@example.test"})
	require.NoError(t, err)
	u.setRegistration(&acme.ExtendedAccount{Location: "https://ca.example.test/acct/1"})
	a, err := u.account()
	require.NoError(t, err)
	require.Contains(t, a.KeyPEM, "EC PRIVATE KEY")
	back, err := accountUser(a)
	require.NoError(t, err)
	require.Equal(t, "https://ca.example.test/acct/1", back.GetRegistration().Location)
	require.Equal(t, u.key, back.key)
	_, err = accountUser(Account{KeyPEM: a.KeyPEM, Registration: `{"uri":""}`})
	require.ErrorIs(t, err, ErrInvalid)
}
