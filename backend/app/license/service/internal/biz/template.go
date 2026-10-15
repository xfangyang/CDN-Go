package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"strings"
)

func ValidateTemplate(d *pb.Template) error {
	if d == nil || strings.TrimSpace(d.Name) == "" || len(d.Name) > 200 || d.DurationDays <= 0 || d.NodeLimit <= 0 || d.GraceDays < 0 || d.OfflineLeaseHours <= 0 || len(d.Features) > 100 {
		return AdminError("INVALID_REQUEST")
	}
	seen := map[string]bool{}
	for _, v := range d.Features {
		if v == "" || len(v) > 100 || strings.TrimSpace(v) != v || seen[v] {
			return AdminError("INVALID_REQUEST")
		}
		seen[v] = true
	}
	return nil
}
