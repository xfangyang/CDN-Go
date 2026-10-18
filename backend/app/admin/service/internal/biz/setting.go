package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/mailer"
	"net/mail"
	"strings"
)

func ValidateMailSetting(d *pb.MailSetting) error {
	if d == nil || strings.TrimSpace(d.GetHost()) == "" || d.GetPort() == 0 || d.GetPort() > 65535 || !mailer.IsSupportedTlsMode(d.GetTlsMode()) {
		return CustomerError("INVALID_MAIL_SETTING")
	}
	for _, v := range []string{d.GetHost(), d.GetUsername(), d.GetFrom()} {
		if strings.ContainsAny(v, "\r\n") {
			return CustomerError("INVALID_MAIL_SETTING")
		}
	}
	address, err := mail.ParseAddress(d.GetFrom())
	if err != nil || address.Address != d.GetFrom() {
		return CustomerError("INVALID_MAIL_SETTING")
	}
	return nil
}
