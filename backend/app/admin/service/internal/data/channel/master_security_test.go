package channel

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type m208RoundTripper func(*http.Request) (*http.Response, error)

func (f m208RoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestM208_R_SEC_01_NotificationErrorsDoNotExposeURLsTemplatesOrPeerBodies(t *testing.T) {
	e := newWebhookSenderEnv(t, true)
	const secret = "TEST-ONLY-signing-credential-2087"
	const token = "TEST-ONLY-query-credential-2088"
	srv := e.receiver(t, http.StatusInternalServerError, secret+token)
	address := srv.URL + "/?key=" + token
	id := e.createWebhook(t, address, secret, true)
	_, err := e.sender.Send(e.ctx, webhookReq(address, id))
	require.ErrorContains(t, err, "peer answered 500")
	for _, value := range []string{address, token, secret} {
		require.NotContains(t, err.Error(), value)
	}
	// url.Error includes signed URL queries on transport failure; its printable wrapper must not.
	want := fmt.Errorf("TEST ONLY network cause reflects %s", token)
	e.sender.client = &http.Client{Transport: m208RoundTripper(func(*http.Request) (*http.Response, error) { return nil, want })}
	_, err = e.sender.Send(e.ctx, webhookReq(address, id))
	require.ErrorIs(t, err, want)
	require.NotContains(t, err.Error(), token)
	require.NotContains(t, err.Error(), address)
	broken := e.createWebhookStyle(t, address, secret, "CUSTOM", "TEST ONLY rendered credential {{content}}", true)
	req := webhookReq(address, broken)
	req.Content = secret
	_, err = e.sender.Send(e.ctx, req)
	require.ErrorIs(t, err, ErrChannelNotConfigured)
	require.NotContains(t, err.Error(), secret)
	require.NotContains(t, e.sender.Precheck(e.ctx, broken).Error(), "TEST ONLY rendered credential")
	// SMTP replies can reflect authentication bytes too. Classification survives redaction.
	mailCause := errors.New("535 TEST ONLY reflected " + secret)
	mailErr := safeEmailError(id, mailCause)
	require.ErrorIs(t, mailErr, mailCause)
	require.Contains(t, mailErr.Error(), "SMTP_DELIVERY_FAILED")
	require.NotContains(t, mailErr.Error(), secret)
}
