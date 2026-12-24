package biz

import (
	"encoding/base64"
	"golang.org/x/net/idna"
	"math"
	"net"
	"net/http"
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
		limit := 2000
		if key == "logo" && strings.HasPrefix(text, "data:") {
			limit = maxLogoDataURL
		}
		if !ok || len(text) > limit || strings.ContainsAny(text, "\r\n") {
			return CustomerError("INVALID_SETTING_VALUE")
		}
		switch key {
		case "name":
			if strings.TrimSpace(text) == "" || len(text) > 200 {
				return CustomerError("INVALID_SETTING_VALUE")
			}
		case "logo":
			if text != "" && !validLogo(text) {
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

// maxLogoDataURL bounds an uploaded logo (about 150 KB of image) stored with the setting.
const maxLogoDataURL = 200_000

// validLogo accepts a safe link or an inline raster image; SVG is refused because it can carry script.
func validLogo(value string) bool {
	if !strings.HasPrefix(value, "data:") {
		return SafeDisplayURL(value)
	}
	header, payload, ok := strings.Cut(value, ",")
	if !ok || !slices.Contains([]string{"data:image/png;base64", "data:image/jpeg;base64", "data:image/webp;base64"}, header) {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(raw) == 0 {
		return false
	}
	return "data:"+http.DetectContentType(raw)+";base64" == header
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
