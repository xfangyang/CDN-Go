package biz

import (
	"golang.org/x/net/idna"
	"math"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"
)

var SystemSections = []string{"site", "retention", "user", "mail", "sms", "notification", "misc", "acme"}
var settingKeys = map[string][]string{
	"site":         {"name", "logo", "adminDomain", "userDomain", "timeZone"},
	"retention":    {"accessLogDays", "wafLogDays", "banHistoryDays", "nodeMonitorDays", "minuteStatsDays"},
	"sms":          {"provider", "sender"},
	"notification": {"templates"},
	"misc":         {"arrearsStopEnabled", "attackQpsThreshold"},
	// §13: ACME account contact; the secret is the ZeroSSL EAB HMAC key.
	"acme": {"email", "zerosslEabKid"},
}

// SecretSections may store one write-only secret.
var SecretSections = []string{"sms", "acme"}

var acmeEABKidPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func SystemSettingKeys(section string) []string { return slices.Clone(settingKeys[section]) }
func ValidateSystemSetting(section string, values map[string]any) error {
	keys, ok := settingKeys[section]
	if !ok {
		return CustomerError("INVALID_SETTING_SECTION")
	}
	for key, value := range values {
		if !slices.Contains(keys, key) {
			return CustomerError("INVALID_SETTING_FIELD")
		}
		if section == "retention" || key == "attackQpsThreshold" {
			n, ok := value.(float64)
			if !ok || n < 1 || n > math.MaxInt32 || math.Trunc(n) != n {
				return CustomerError("INVALID_SETTING_VALUE")
			}
			continue
		}
		if key == "arrearsStopEnabled" {
			if _, ok := value.(bool); !ok {
				return CustomerError("INVALID_SETTING_VALUE")
			}
			continue
		}
		if key == "templates" {
			if err := validateNotificationTemplates(value); err != nil {
				return err
			}
			continue
		}
		text, ok := value.(string)
		if !ok || len(text) > 2000 || strings.ContainsAny(text, "\r\n") {
			return CustomerError("INVALID_SETTING_VALUE")
		}
		switch key {
		case "name":
			if strings.TrimSpace(text) == "" || len(text) > 200 {
				return CustomerError("INVALID_SETTING_VALUE")
			}
		case "logo":
			if text != "" && !SafeDisplayURL(text) {
				return CustomerError("INVALID_LINK")
			}
		case "adminDomain", "userDomain":
			if text == "" {
				continue
			}
			ascii, err := idna.Lookup.ToASCII(text)
			if err != nil || ascii != strings.ToLower(ascii) || net.ParseIP(ascii) != nil || strings.ContainsAny(ascii, "/:@?# ") || !regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?$`).MatchString(ascii) || strings.Contains(ascii, "..") {
				return CustomerError("INVALID_DOMAIN")
			}
		case "timeZone":
			if _, err := time.LoadLocation(text); err != nil || text == "" {
				return CustomerError("INVALID_TIME_ZONE")
			}
		case "email":
			if text != "" && !ValidACMEEmail(text) {
				return CustomerError("INVALID_SETTING_VALUE")
			}
		case "zerosslEabKid":
			if text != "" && !acmeEABKidPattern.MatchString(text) {
				return CustomerError("INVALID_SETTING_VALUE")
			}
		}
	}
	return nil
}
func validateNotificationTemplates(value any) error {
	templates, ok := value.(map[string]any)
	if !ok {
		return CustomerError("INVALID_NOTIFICATION_TEMPLATE")
	}
	for name, value := range templates {
		if !slices.Contains(NotificationTypes, name) {
			return CustomerError("INVALID_NOTIFICATION_TEMPLATE")
		}
		fields, ok := value.(map[string]any)
		if !ok {
			return CustomerError("INVALID_NOTIFICATION_TEMPLATE")
		}
		for key, value := range fields {
			text, ok := value.(string)
			if !ok || !slices.Contains([]string{"subject", "content", "smsTemplateId"}, key) || len(text) > 65536 || (key != "content" && strings.ContainsAny(text, "\r\n")) {
				return CustomerError("INVALID_NOTIFICATION_TEMPLATE")
			}
		}
	}
	return nil
}
