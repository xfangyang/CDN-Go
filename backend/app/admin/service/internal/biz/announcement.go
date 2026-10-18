package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"net/url"
	"slices"
	"strings"
)

// ValidateAnnouncement enforces safe link protocols; rendered rich text is sanitized. / 公告不提供删除动作。
func ValidateAnnouncement(d *pb.CdnAnnouncement) error {
	if d == nil || strings.TrimSpace(d.GetTitle()) == "" || len(d.GetTitle()) > 200 || strings.TrimSpace(d.GetContent()) == "" || len(d.GetContent()) > 65536 || !slices.Contains([]string{"INFO", "SUCCESS", "WARNING", "ERROR"}, d.GetStyle()) {
		return CustomerError("INVALID_ANNOUNCEMENT")
	}
	if d.GetLink() != "" && !SafeDisplayURL(d.GetLink()) {
		return CustomerError("INVALID_LINK")
	}
	return nil
}
func SafeDisplayURL(value string) bool {
	if strings.ContainsAny(value, "\r\n\\") {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.User != nil {
		return false
	}
	if parsed.IsAbs() {
		return parsed.Scheme == "https" && parsed.Hostname() != ""
	}
	return strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "//")
}
