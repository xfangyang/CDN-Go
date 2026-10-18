package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"testing"
)

// R-MSG-01 / U-028: six fixed types preserve consent independently of delivery eligibility.
func TestM204SubscriptionConsentAndEligibility_U028(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, bound := range []bool{false, true} {
			for _, verified := range []bool{false, true} {
				for _, channel := range []bool{false, true} {
					target := ""
					if bound {
						target = "test-only@example.invalid"
					}
					reason := DeliveryEligibility(enabled, target, verified, channel)
					require.Equal(t, enabled && bound && verified && channel, reason == "")
				}
			}
		}
	}
	for _, kind := range NotificationTypes {
		enum := NotificationTypeEnum(kind)
		parsed, err := NotificationType(enum)
		require.NoError(t, err)
		require.Equal(t, kind, parsed)
	}
	_, err := NotificationType(pb.MessageType_MESSAGE_TYPE_UNSPECIFIED)
	require.Error(t, err)
	_, err = NotificationType(pb.MessageType(99))
	require.Error(t, err)
	snapshot := NotificationSnapshot{Target: "test-only@example.invalid", ContactProof: "proof-1", ConsentGeneration: 1}
	require.Empty(t, NotificationCancellation(snapshot, true, snapshot.Target, "proof-1", 1))
	require.Equal(t, "SUBSCRIPTION_REVOKED", NotificationCancellation(snapshot, false, snapshot.Target, "proof-1", 1))
	require.Equal(t, "SUBSCRIPTION_REVOKED", NotificationCancellation(snapshot, true, snapshot.Target, "proof-1", 3), "off/on cannot resurrect queued intent")
	require.Equal(t, "CONTACT_CHANGED", NotificationCancellation(snapshot, true, "test-only-new@example.invalid", "proof-2", 1))
	require.Equal(t, "CONTACT_CHANGED", NotificationCancellation(snapshot, true, snapshot.Target, "proof-2", 1), "rebind back to same address has a new proof")
	require.Equal(t, "CONTACT_UNVERIFIED", NotificationCancellation(snapshot, true, snapshot.Target, "", 1))
	require.Equal(t, "CONTACT_UNVERIFIED", NotificationCancellation(snapshot, true, "", "", 1))
	require.Equal(t, "t***@example.invalid", MaskNotificationTarget(snapshot.Target))
	require.Equal(t, "***1234", MaskNotificationTarget("test-only-phone-1234"))
	require.Equal(t, "***", MaskNotificationTarget("123"))
	good := NotificationSnapshot{UserID: 1, EventKey: "test-only-event", MessageType: "PACKAGE_EXPIRY", Channel: "EMAIL", Title: "test-only-title", Content: "test-only-body"}
	require.NoError(t, ValidateNotification(good))
	for _, mutate := range []func(*NotificationSnapshot){
		func(s *NotificationSnapshot) { s.UserID = 0 }, func(s *NotificationSnapshot) { s.EventKey = "" }, func(s *NotificationSnapshot) { s.MessageType = "UNKNOWN" }, func(s *NotificationSnapshot) { s.Channel = "WEBHOOK" }, func(s *NotificationSnapshot) { s.Title = "bad\r\nheader" },
	} {
		copy := good
		mutate(&copy)
		require.Error(t, ValidateNotification(copy))
	}
}
func TestM204SystemSettingValidationAndAnnouncementLinks(t *testing.T) {
	cases := []struct {
		section string
		values  map[string]any
		valid   bool
	}{
		{"site", map[string]any{"name": "Test-only", "logo": "/assets/logo.svg", "adminDomain": "admin.test", "userDomain": "user.test", "timeZone": "Asia/Shanghai"}, true},
		{"site", map[string]any{"timeZone": "Test-only/Unknown"}, false},
		{"site", map[string]any{"adminDomain": "127.0.0.1"}, false},
		{"site", map[string]any{"adminDomain": "https://admin.test"}, false},
		{"site", map[string]any{"logo": "javascript:alert(1)"}, false},
		{"site", map[string]any{"unknown": "x"}, false},
		{"site", map[string]any{"name": ""}, false},
		{"site", map[string]any{"name": false}, false},
		{"retention", map[string]any{}, true},
		{"retention", map[string]any{"accessLogDays": float64(1)}, true},
		{"retention", map[string]any{"accessLogDays": float64(0)}, false},
		{"retention", map[string]any{"accessLogDays": float64(1.5)}, false},
		{"retention", map[string]any{"accessLogDays": "30"}, false},
		{"misc", map[string]any{"arrearsStopEnabled": false, "attackQpsThreshold": float64(1)}, true},
		{"misc", map[string]any{"arrearsStopEnabled": "false"}, false},
		{"sms", map[string]any{"provider": "test-only-unavailable", "sender": "test-only"}, true},
		{"sms", map[string]any{"credential": "test-only-secret"}, false},
		{"notification", map[string]any{"templates": map[string]any{"PACKAGE_EXPIRY": map[string]any{"subject": "test-only", "content": "test-only", "smsTemplateId": "test-only"}}}, true},
		{"notification", map[string]any{"templates": map[string]any{"UNKNOWN": map[string]any{}}}, false},
		{"notification", map[string]any{"templates": map[string]any{"PACKAGE_EXPIRY": map[string]any{"password": "test-only"}}}, false},
		{"unknown", map[string]any{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.section, func(t *testing.T) {
			err := ValidateSystemSetting(tc.section, tc.values)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
	for _, link := range []string{"/announcements/1", "https://example.invalid/path"} {
		require.True(t, SafeDisplayURL(link))
	}
	for _, link := range []string{"javascript:alert(1)", "data:text/html,bad", "//evil.invalid", "/\\evil.invalid", "https://user:password@example.invalid", "https://example.invalid\r\n"} {
		require.False(t, SafeDisplayURL(link))
	}
	d := &pb.CdnAnnouncement{Title: trans.Ptr("test-only"), Content: trans.Ptr("<p>test-only</p>"), Style: trans.Ptr("INFO")}
	require.NoError(t, ValidateAnnouncement(d))
	d.Style = trans.Ptr("UNREVIEWED")
	require.Error(t, ValidateAnnouncement(d))
	d.Style = trans.Ptr("INFO")
	d.Link = trans.Ptr("javascript:alert(1)")
	require.Error(t, ValidateAnnouncement(d))
}
