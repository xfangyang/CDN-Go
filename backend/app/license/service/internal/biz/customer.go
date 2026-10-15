package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"github.com/tx7do/go-utils/stringcase"
	"net/mail"
	"slices"
	"strings"
)

func ValidateCustomer(d *pb.Customer) error {
	if d == nil || strings.TrimSpace(d.Name) == "" || len(d.Name) > 200 || len(d.Notes) > 2000 {
		return AdminError("INVALID_REQUEST")
	}
	if d.Email != "" {
		a, err := mail.ParseAddress(d.Email)
		if err != nil || a.Address != d.Email || len(d.Email) > 254 {
			return AdminError("INVALID_REQUEST")
		}
	}
	return nil
}
func UpdateFields(paths []string, allowed ...string) (map[string]bool, error) {
	if len(paths) == 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	out := map[string]bool{}
	for _, p := range paths {
		p = stringcase.ToSnakeCase(p)
		if !slices.Contains(allowed, p) || out[p] {
			return nil, AdminError("INVALID_REQUEST")
		}
		out[p] = true
	}
	return out, nil
}
