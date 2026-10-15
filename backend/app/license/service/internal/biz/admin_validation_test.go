package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

// M1-04：CRUD 白名单、非法参数和乐观版本，不能覆盖授权快照。
func TestM104AdminValidation(t *testing.T) {
	require.NoError(t, ValidateCustomer(&pb.Customer{Name: "test-only", Email: "test-only@example.invalid"}))
	for _, v := range []*pb.Customer{nil, {}, {Name: "test-only", Email: "bad"}, {Name: strings.Repeat("n", 201)}, {Name: "test-only", Notes: strings.Repeat("n", 2001)}, {Name: "test-only", Email: "Name <test-only@example.invalid>"}} {
		require.Error(t, ValidateCustomer(v))
	}
	valid := &pb.Template{Name: "test-only", DurationDays: 30, NodeLimit: 5, GraceDays: 0, OfflineLeaseHours: 72}
	require.NoError(t, ValidateTemplate(valid))
	for _, v := range []*pb.Template{nil, {}, {Name: "test-only", DurationDays: 30, NodeLimit: 5, OfflineLeaseHours: 72, Features: []string{"a", "a"}}, {Name: "test-only", DurationDays: 30, NodeLimit: 5, OfflineLeaseHours: 72, Features: []string{" "}}} {
		require.Error(t, ValidateTemplate(v))
	}
	fields, err := UpdateFields([]string{"durationDays"}, "duration_days")
	require.NoError(t, err)
	require.True(t, fields["duration_days"])
	for _, v := range [][]string{nil, {"id"}, {"name", "name"}} {
		_, err := UpdateFields(v, "name")
		require.Error(t, err)
	}
	c, r, in, _ := activated(t)
	_ = c
	_ = in
	admin := NewLicenseAdmin(&adminFake{l: &pb.License{Id: r.l.ID}}, c.now)
	for _, req := range []*pb.CreateLicenseRequest{nil, {}, {Data: &pb.License{CustomerId: 1, TemplateId: 1, NodeLimit: 5}}, {Data: &pb.License{CustomerId: 1, TemplateId: 1, Status: pb.LicenseStatus_LICENSE_STATUS_ACTIVE}}} {
		_, err := admin.Create(t.Context(), 1, req)
		require.Error(t, err)
	}
	_, err = admin.Create(t.Context(), 1, &pb.CreateLicenseRequest{Data: &pb.License{CustomerId: 1, TemplateId: 1}})
	require.NoError(t, err)
	for _, req := range []*pb.LicenseActionRequest{nil, {}, {Id: 1, Revision: 1, Reason: "test-only", Days: 1}, {Id: 1, Revision: 1, Reason: "test-only", NodeLimit: 1}} {
		_, err := admin.Action(t.Context(), 1, "suspend", req)
		require.Error(t, err)
	}
}
