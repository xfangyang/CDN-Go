package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"github.com/tx7do/go-utils/stringcase"
	"slices"
	"strings"
)

func ValidateCustomerInput(d *pb.Customer, create bool) error {
	if d == nil {
		return CustomerError("INVALID_REQUEST")
	}
	if create || d.Username != nil {
		v := strings.TrimSpace(d.GetUsername())
		if v == "" || len(v) > 64 || strings.ContainsAny(v, "@\r\n") {
			return CustomerError("INVALID_USERNAME")
		}
		d.Username = &v
	}
	if create || d.Email != nil {
		v, err := NormalizeMasterEmail(d.GetEmail())
		if err != nil {
			return err
		}
		d.Email = &v
	}
	if len(d.GetNickname()) > 100 || len(d.GetRemark()) > 2000 || d.GetEmailVerified() || d.GetUserId() != 0 {
		return CustomerError("INVALID_REQUEST")
	}
	if d.Status != nil && d.GetStatus() != pb.CustomerStatus_CUSTOMER_STATUS_ACTIVE && d.GetStatus() != pb.CustomerStatus_CUSTOMER_STATUS_DISABLED {
		return CustomerError("INVALID_STATUS")
	}
	return nil
}
func CustomerUpdateFields(paths []string, allowed ...string) (map[string]bool, error) {
	if len(paths) == 0 {
		return nil, CustomerError("INVALID_MASK")
	}
	fields := map[string]bool{}
	for _, p := range paths {
		p = stringcase.ToSnakeCase(p)
		if !slices.Contains(allowed, p) || fields[p] {
			return nil, CustomerError("INVALID_MASK")
		}
		fields[p] = true
	}
	return fields, nil
}
func ValidateUserGroup(d *pb.UserGroup) error {
	if d == nil || strings.TrimSpace(d.GetName()) == "" || len(d.GetName()) > 100 || len(d.GetRemark()) > 2000 || d.GetIsDefault() {
		return CustomerError("INVALID_REQUEST")
	}
	return nil
}
