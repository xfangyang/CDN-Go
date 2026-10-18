package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"strings"
	"testing"
	"time"
)

func TestM202EmailRules_R_AUTH_03_04(t *testing.T) {
	now := time.Date(2026, 10, 18, 1, 0, 0, 0, time.UTC)
	require.True(t, EmailCodeAvailable(now, now.Add(time.Nanosecond), 4, false))
	for _, c := range []struct {
		at       time.Time
		attempts int32
		used     bool
	}{{now, 5, false}, {now, -1, false}, {now, 0, true}, {now.Add(time.Nanosecond), 0, false}} {
		require.False(t, EmailCodeAvailable(c.at, now.Add(time.Nanosecond), c.attempts, c.used))
	}
	require.True(t, EmailCooldownActive(now.Add(time.Minute-time.Nanosecond), now))
	require.False(t, EmailCooldownActive(now.Add(time.Minute), now))
	for _, code := range []string{"000000", "999999", "123456"} {
		require.True(t, ValidEmailCodeFormat(code))
	}
	for _, code := range []string{"", "12345", "1234567", "12345a", "１２３４５６"} {
		require.False(t, ValidEmailCodeFormat(code))
	}
	email, err := NormalizeMasterEmail("  TEST-ONLY@EXAMPLE.INVALID ")
	require.NoError(t, err)
	require.Equal(t, "test-only@example.invalid", email)
	for _, email := range []string{"invalid", "Name <test-only@example.invalid>", "bad\r\n@example.invalid", strings.Repeat("a", 255) + "@example.invalid"} {
		_, err := NormalizeMasterEmail(email)
		require.Error(t, err)
	}
	for range 10 {
		code, err := NewEmailCode()
		require.NoError(t, err)
		require.True(t, ValidEmailCodeFormat(code))
	}
	i := 0
	fresh, err := FreshEmailCode(func() (string, error) {
		i++
		if i == 1 {
			return "123456", nil
		}
		return "654321", nil
	}, func(code string) bool { return code == "123456" })
	require.NoError(t, err)
	require.True(t, fresh == "654321")
	_, err = FreshEmailCode(func() (string, error) { return "123456", nil }, func(string) bool { return true })
	require.Error(t, err)
	_, err = FreshEmailCode(func() (string, error) { return "", errors.New("test-only-random-source-failure") }, func(string) bool { return false })
	require.Error(t, err)
	for _, reason := range []string{"NOT_FOUND", "CONFLICT", "CONFLICT_REVISION", "GROUP_IN_USE", "EMAIL_COOLDOWN", "MAIL_UNAVAILABLE", "FORBIDDEN", "INVALID_REQUEST"} {
		require.Error(t, CustomerError(reason))
	}
}
func TestM202CustomerAndSettingsRules_U026(t *testing.T) {
	good := func() *pb.Customer {
		return &pb.Customer{Username: trans.Ptr("test-only-user"), Email: trans.Ptr("TEST-ONLY@EXAMPLE.INVALID"), Nickname: trans.Ptr("test-only")}
	}
	require.NoError(t, ValidateCustomerInput(good(), true))
	require.NoError(t, ValidateCustomerInput(&pb.Customer{}, false))
	require.Error(t, ValidateCustomerInput(nil, true))
	for _, mutate := range []func(*pb.Customer){func(d *pb.Customer) { d.Username = trans.Ptr("") }, func(d *pb.Customer) { d.Username = trans.Ptr("test@example.invalid") }, func(d *pb.Customer) { d.Email = trans.Ptr("bad") }, func(d *pb.Customer) { d.Nickname = trans.Ptr(strings.Repeat("x", 101)) }, func(d *pb.Customer) { d.Remark = trans.Ptr(strings.Repeat("x", 2001)) }, func(d *pb.Customer) { d.EmailVerified = true }, func(d *pb.Customer) { d.UserId = 42 }, func(d *pb.Customer) { d.Status = pb.CustomerStatus_CUSTOMER_STATUS_UNSPECIFIED.Enum() }} {
		d := good()
		mutate(d)
		require.Error(t, ValidateCustomerInput(d, true))
	}
	for _, status := range []pb.CustomerStatus{pb.CustomerStatus_CUSTOMER_STATUS_ACTIVE, pb.CustomerStatus_CUSTOMER_STATUS_DISABLED} {
		d := good()
		d.Status = &status
		require.NoError(t, ValidateCustomerInput(d, true))
	}
	fields, err := CustomerUpdateFields([]string{"userGroupId", "remark"}, "user_group_id", "remark")
	require.NoError(t, err)
	require.True(t, fields["user_group_id"])
	for _, mask := range [][]string{nil, {"role_ids"}, {"remark", "remark"}} {
		_, err := CustomerUpdateFields(mask, "remark")
		require.Error(t, err)
	}
	for _, group := range []*pb.UserGroup{nil, {}, {Name: trans.Ptr("test-only"), IsDefault: true}, {Name: trans.Ptr(strings.Repeat("x", 101))}, {Name: trans.Ptr("test-only"), Remark: trans.Ptr(strings.Repeat("x", 2001))}} {
		require.Error(t, ValidateUserGroup(group))
	}
	require.NoError(t, ValidateUserGroup(&pb.UserGroup{Name: trans.Ptr("test-only")}))
	mail := func() *pb.MailSetting {
		return &pb.MailSetting{Host: trans.Ptr("127.0.0.1"), Port: trans.Ptr(uint32(2525)), From: trans.Ptr("test-only@example.invalid"), TlsMode: trans.Ptr("NONE")}
	}
	require.NoError(t, ValidateMailSetting(mail()))
	require.Error(t, ValidateMailSetting(nil))
	for _, mutate := range []func(*pb.MailSetting){func(d *pb.MailSetting) { d.Host = nil }, func(d *pb.MailSetting) { d.Port = trans.Ptr(uint32(65536)) }, func(d *pb.MailSetting) { d.TlsMode = trans.Ptr("INVALID") }, func(d *pb.MailSetting) { d.Username = trans.Ptr("x\r\n") }, func(d *pb.MailSetting) { d.From = trans.Ptr("bad") }} {
		d := mail()
		mutate(d)
		require.Error(t, ValidateMailSetting(d))
	}
	for attempt, delay := range map[int32]time.Duration{1: time.Minute, 2: 5 * time.Minute, 3: 15 * time.Minute, 4: 30 * time.Minute, 99: 30 * time.Minute} {
		require.Equal(t, delay, MailRetryDelay(attempt))
	}
	cause := errors.New("test-only-sensitive-reply")
	wrapped := &MailDeliveryError{Cause: cause}
	require.ErrorIs(t, wrapped, cause)
	require.NotContains(t, wrapped.Error(), cause.Error())
}
