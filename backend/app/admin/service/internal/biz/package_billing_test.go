package biz

import (
	"math"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/stretchr/testify/require"
)

func TestM506PackageCalendarEnd(t *testing.T) {
	// R-PKG-05/U-075: preserve the local clock and clip the target day to the month end.
	const (
		month   = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH
		quarter = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER
		year    = pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_YEAR
	)
	tests := []struct {
		name, zone, start, end string
		period                 pb.PackageBillingPeriod
	}{
		{"month end in the site zone", "", "2026-01-30T16:15:05.123456789Z", "2026-02-27T16:15:05.123456789Z", month},
		{"quarter crosses year", "UTC", "2025-11-30T10:00:00Z", "2026-02-28T10:00:00Z", quarter},
		{"year clips leap day", "UTC", "2024-02-29T11:12:13Z", "2025-02-28T11:12:13Z", year},
		{"gap advances by one hour", "America/New_York", "2026-02-08T07:30:00Z", "2026-03-08T07:30:00Z", month},
		{"gap advances by half an hour", "Australia/Lord_Howe", "2026-09-03T15:45:00Z", "2026-10-03T15:45:00Z", month},
		{"gap advances by one day", "Pacific/Apia", "2011-11-30T22:00:00Z", "2011-12-30T22:00:00Z", month},
		{"overlap keeps earlier offset", "America/New_York", "2026-10-01T05:30:00Z", "2026-11-01T05:30:00Z", month},
		{"overlap keeps later offset", "America/New_York", "2026-11-07T06:30:00Z", "2027-11-07T06:30:00Z", year},
		{"overlap uses earlier instant if offset differs", "Asia/Colombo", "1995-10-25T18:45:00Z", "1996-10-25T17:45:00Z", year},
		{"leap year end uses extrapolated zone rules", "Australia/Sydney", "2400-09-30T03:45:00Z", "2400-12-30T02:45:00Z", quarter},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loc, err := LoadPackageBillingLocation(tt.zone)
			require.NoError(t, err)
			start, err := time.Parse(time.RFC3339Nano, tt.start)
			require.NoError(t, err)
			want, err := time.Parse(time.RFC3339Nano, tt.end)
			require.NoError(t, err)
			end, err := PackageCalendarEnd(start, tt.period, loc)
			require.NoError(t, err)
			require.Equal(t, want, end)
			require.Same(t, time.UTC, end.Location())
		})
	}
}

func TestM506PackageBillingRejectsInvalidZoneAndTime(t *testing.T) {
	// U-075: unset site settings use Asia/Shanghai and historical invalid settings need repair.
	loc, err := LoadPackageBillingLocation("")
	require.NoError(t, err)
	require.Equal(t, "Asia/Shanghai", loc.String())
	for _, name := range []string{"Local", "Etc/TEST-NOT-A-ZONE", " "} {
		_, err = LoadPackageBillingLocation(name)
		require.True(t, pb.IsPackagePurchaseErrorReasonBillingTimeZoneInvalid(err), "%v", err)
	}

	month := pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH
	start := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	for _, invalidLoc := range []*time.Location{nil, time.Local} {
		_, err = PackageCalendarEnd(start, month, invalidLoc)
		require.True(t, pb.IsPackagePurchaseErrorReasonBillingTimeZoneInvalid(err), "%v", err)
	}
	_, err = PackageCalendarEnd(start, pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_UNSPECIFIED, loc)
	require.True(t, pb.IsPackagePurchaseErrorReasonInvalidRequest(err), "%v", err)
	for _, invalidStart := range []time.Time{
		time.Date(0, time.December, 31, 0, 0, 0, 0, time.UTC),
		time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC),
	} {
		_, err = PackageCalendarEnd(invalidStart, month, time.UTC)
		require.True(t, pb.IsPackagePurchaseErrorReasonInvalidRequest(err), "%v", err)
		_, err = PackageManualEnd(invalidStart, 1)
		require.True(t, pb.IsPackagePurchaseErrorReasonInvalidRequest(err), "%v", err)
	}
}

func TestM506PackageManualEndUsesFixedDays(t *testing.T) {
	// R-PKG-05/U-075: a day of manual extension is 24 hours across DST and within Timestamp range.
	loc, err := LoadPackageBillingLocation("America/New_York")
	require.NoError(t, err)
	start := time.Date(2026, time.November, 1, 0, 30, 0, 123, loc)
	end, err := PackageManualEnd(start, 1)
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, time.November, 2, 4, 30, 0, 123, time.UTC), end)
	require.Equal(t, 24*time.Hour, end.Sub(start))
	require.Equal(t, 23, end.In(loc).Hour())

	const days = 200_000
	end, err = PackageManualEnd(start, days)
	require.NoError(t, err)
	require.Equal(t, start.UTC().AddDate(0, 0, days), end)

	end, err = PackageManualEnd(time.Date(9999, time.December, 30, 23, 59, 59, 999999999, time.UTC), 1)
	require.NoError(t, err)
	require.Equal(t, time.Date(9999, time.December, 31, 23, 59, 59, 999999999, time.UTC), end)
	for _, invalidDays := range []uint32{0, math.MaxUint32} {
		_, err = PackageManualEnd(start, invalidDays)
		require.True(t, pb.IsPackagePurchaseErrorReasonInvalidRequest(err), "%v", err)
	}
}
