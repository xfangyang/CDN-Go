package logging

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// M0-03：签名图片审计不得记录凭据 / Signed image auditing must not log credentials.
func TestAuditURLCredentials(t *testing.T) {
	for _, raw := range []string{
		"/api/admin/v1/file/image?path=b/k&sig=fake-signature&expires=123",
		"https://example.invalid/api/admin/v1/file/image?sig=fake-signature",
		"/events?%74oken=fake-signature&stream=42",
		"/events?token=fake-signature&token=fake-signature",
		"/api/user/v1/reset-password?code=fake-signature",
		"/api/user/v1/me/email?verificationCode=fake-signature",
	} {
		result := redactURLCredentials(raw)
		require.NotContains(t, result, "fake-signature")
		require.Contains(t, result, "[redacted]")
	}
	require.Equal(t, "/users?page=1", redactURLCredentials("/users?page=1"))
	require.NotContains(t, redactURLCredentials("/events?token=fake-signature;%broken"), "fake-signature")
}

// M2-02 U-026: codes, passwords and SMTP secrets never enter audit/transport bodies.
func TestM202SecurityOperationsHideRequestBodies_U026(t *testing.T) {
	for _, operation := range []string{
		"/cdn.user.service.v1.RegistrationService/Register",
		"/cdn.user.service.v1.RegistrationService/ResetPassword",
		"/cdn.user.service.v1.RegistrationService/BindEmail",
		"/cdn.admin.service.v1.SettingService/UpdateMail",
		"/cdn.admin.service.v1.CustomerService/Create",
		"/cdn.admin.service.v1.CustomerService/Update",
	} {
		require.True(t, securityOperation(operation), operation)
	}
	require.False(t, securityOperation("/cdn.admin.service.v1.CustomerService/List"))
}
func TestM204SystemSettingsSecretsOmitBodies(t *testing.T) {
	require.True(t, securityOperation("/cdn.admin.service.v1.SettingService/UpdateSection"))
}
