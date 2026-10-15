package biz

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"math"
	"strings"
	"testing"
	"time"
)

// M1-05/U-016: all store prices are strictly positive, exact USDT values; zero never grants a license.
// 商店独立的正价规则不改变通用非负金额类型。
func TestM105U016PositivePriceAndValidation(t *testing.T) {
	for _, raw := range []string{"0", "0.000000", "-0", "-1", "1.0000001", "NaN", "1e2", "100000000000000"} {
		_, err := StoreAmount(raw)
		require.Error(t, err, raw)
	}
	for _, raw := range []string{"0.000001", "10.123456", "99999999999999.999999"} {
		a, err := StoreAmount(raw)
		require.NoError(t, err)
		require.NotEmpty(t, a.String())
	}
	valid := &pb.StorePackage{Name: "test-only", TemplateId: 1, Price: "1", Currency: "USDT"}
	require.NoError(t, ValidateStorePackage(valid))
	for _, mutate := range []func(*pb.StorePackage){func(p *pb.StorePackage) { p.Name = " " }, func(p *pb.StorePackage) { p.TemplateId = 0 }, func(p *pb.StorePackage) { p.Price = "0" }, func(p *pb.StorePackage) { p.Currency = "USD" }, func(p *pb.StorePackage) { p.NodeLimit = 1 }, func(p *pb.StorePackage) { p.Features = []string{"forged"} }} {
		p := proto.Clone(valid).(*pb.StorePackage)
		mutate(p)
		require.Error(t, ValidateStorePackage(p))
	}
	for _, email := range []string{"fake@example.invalid\r\nBcc: other@example.invalid", "display <fake@example.invalid>", "invalid", ""} {
		_, err := NormalizeEmail(email)
		require.Error(t, err)
	}
	email, err := NormalizeEmail(" TEST-ONLY@Example.Invalid ")
	require.NoError(t, err)
	require.Equal(t, "test-only@example.invalid", email)
	_, err = NormalizeTransactionHash(strings.Repeat("z", 64))
	require.Error(t, err)
	_, err = NormalizeTransactionHash(strings.Repeat("a", 63))
	require.Error(t, err)
	hash, err := NormalizeTransactionHash(" " + strings.Repeat("A", 64) + " ")
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("a", 64), hash)
	for _, s := range []*pb.StoreSetting{nil, {}, {Title: "test-only", SmtpHost: "localhost", SmtpPort: 25, SmtpFrom: "test-only@example.invalid", SmtpTlsMode: "bad"}, {Title: "test-only", SmtpPort: 25}} {
		require.Error(t, ValidateStoreSetting(s))
	}
	require.NoError(t, ValidateStoreSetting(&pb.StoreSetting{Title: "test-only"}))
	require.NoError(t, ValidateStoreSetting(&pb.StoreSetting{Title: "test-only", SmtpHost: "localhost", SmtpPort: 25, SmtpFrom: "test-only@example.invalid", SmtpTlsMode: "NONE"}))
	require.Error(t, ValidatePaymentWallet(&pb.PaymentWallet{Name: "test-only", Currency: "USDT", Network: "TRC20", Address: "test-only-invalid"}))
}

// R-LIC-09/U-013 and R-FIN-03: duration formulas, paused state, proof and minimum received amount.
func TestM105RenewalAndReviewRules(t *testing.T) {
	now := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	for _, status := range []pb.LicenseStatus{pb.LicenseStatus_LICENSE_STATUS_ACTIVE, pb.LicenseStatus_LICENSE_STATUS_SUSPENDED} {
		l := &pb.License{Status: status, DurationDays: 30, NodeLimit: 5, Features: []string{"b", "a"}, GraceDays: 7, OfflineLeaseHours: 72}
		require.True(t, MatchingEntitlements(l, 5, []string{"a", "b"}))
		require.False(t, MatchingEntitlements(l, 6, l.Features))
		require.NoError(t, ApplyRenewal(l, 30, now))
		require.Equal(t, int32(60), l.DurationDays)
		require.Nil(t, l.ExpiresAt)
		require.Equal(t, status, l.Status)
		for _, delta := range []int{-5, 5} {
			l.ExpiresAt = timestamppb.New(now.AddDate(0, 0, delta))
			require.NoError(t, ApplyRenewal(l, 30, now))
			want := 30
			if delta > 0 {
				want += delta
			}
			require.True(t, l.ExpiresAt.AsTime().Equal(now.AddDate(0, 0, want)))
			require.Equal(t, status, l.Status)
			require.Equal(t, int32(7), l.GraceDays)
			require.Equal(t, int32(72), l.OfflineLeaseHours)
		}
	}
	for _, l := range []*pb.License{nil, {Status: pb.LicenseStatus_LICENSE_STATUS_REVOKED}, {Status: pb.LicenseStatus_LICENSE_STATUS_ACTIVE, DurationDays: math.MaxInt32}} {
		require.Error(t, ApplyRenewal(l, 1, now))
	}
	o := &pb.Order{Status: "PENDING_REVIEW", AmountDue: "1.000001", TransactionHash: strings.Repeat("a", 64)}
	for _, r := range []*pb.ReviewOrderRequest{{Approve: true, AmountReceived: "1", TransactionHash: o.TransactionHash}, {Approve: true, AmountReceived: "2", TransactionHash: strings.Repeat("b", 64)}, {Approve: false, Reason: " "}} {
		_, err := ReviewAmount(r, o)
		require.Error(t, err)
	}
	_, err := ReviewAmount(&pb.ReviewOrderRequest{Approve: true, AmountReceived: "1.000001", TransactionHash: o.TransactionHash}, o)
	require.NoError(t, err)
	_, err = ReviewAmount(&pb.ReviewOrderRequest{Reason: "test-only reject"}, o)
	require.NoError(t, err)
	o.AmountDue = "0"
	_, err = ReviewAmount(&pb.ReviewOrderRequest{Approve: true, AmountReceived: "1", TransactionHash: o.TransactionHash}, o)
	require.Error(t, err)
	for i, d := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, 30 * time.Minute} {
		require.Equal(t, d, MailRetryDelay(int32(i+1)))
	}
}
