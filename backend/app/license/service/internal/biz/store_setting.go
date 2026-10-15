package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"net/mail"
	"strings"
)

func NormalizeEmail(value string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(value))
	a, err := mail.ParseAddress(v)
	if err != nil || a.Address != v || len(v) > 254 || strings.ContainsAny(v, "\r\n") {
		return "", AdminError("INVALID_REQUEST")
	}
	return v, nil
}
func ValidateStoreSetting(s *pb.StoreSetting) error {
	if s == nil || strings.TrimSpace(s.Title) == "" || len(s.Title) > 200 || len(s.Description) > 10000 || len(s.InstallationGuide) > 20000 || strings.ContainsAny(s.SmtpHost+s.SmtpUsername, "\r\n") || len(s.SmtpPassword) > 1024 {
		return AdminError("INVALID_REQUEST")
	}
	if s.SmtpHost == "" {
		if s.SmtpPort != 0 || s.SmtpUsername != "" || s.SmtpPassword != "" || s.SmtpFrom != "" {
			return AdminError("INVALID_REQUEST")
		}
		return nil
	}
	if s.SmtpPort == 0 || s.SmtpPort > 65535 {
		return AdminError("INVALID_REQUEST")
	}
	if _, err := NormalizeEmail(s.SmtpFrom); err != nil {
		return err
	}
	switch s.SmtpTlsMode {
	case "SSL", "START_TLS", "NONE":
	default:
		return AdminError("INVALID_REQUEST")
	}
	return nil
}
