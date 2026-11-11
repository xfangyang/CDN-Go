package biz

import (
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// LoadPackageBillingLocation 加载站点计费时区 / Load the site time zone for calendar billing (U-075).
func LoadPackageBillingLocation(name string) (*time.Location, error) {
	const invalidZone = "请在站点设置中配置有效的 IANA 时区"
	if name == "" {
		name = "Asia/Shanghai"
	}
	if name == "Local" {
		return nil, pb.ErrorPackagePurchaseErrorReasonBillingTimeZoneInvalid(invalidZone)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, pb.ErrorPackagePurchaseErrorReasonBillingTimeZoneInvalid(invalidZone).WithCause(err)
	}
	return loc, nil
}

// PackageCalendarEnd 按站点日历延长周期 / Extend a package by calendar months in the site time zone (R-PKG-05, U-075).
func PackageCalendarEnd(start time.Time, period pb.PackageBillingPeriod, loc *time.Location) (time.Time, error) {
	var months time.Month
	switch period {
	case pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_MONTH:
		months = 1
	case pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_QUARTER:
		months = 3
	case pb.PackageBillingPeriod_PACKAGE_BILLING_PERIOD_YEAR:
		months = 12
	default:
		return time.Time{}, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("请选择月、季或年套餐周期")
	}
	if loc == nil || loc == time.Local || loc.String() == "Local" {
		return time.Time{}, pb.ErrorPackagePurchaseErrorReasonBillingTimeZoneInvalid("请在站点设置中配置有效的 IANA 时区")
	}
	if err := timestamppb.New(start).CheckValid(); err != nil {
		return time.Time{}, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("套餐计费起点超出时间范围").WithCause(err)
	}

	localStart := start.In(loc)
	year, month, day := localStart.Date()
	hour, minute, second := localStart.Clock()
	_, startOffset := localStart.Zone()
	targetMonth := time.Date(year, month+months, 1, 0, 0, 0, 0, time.UTC)
	lastDay := targetMonth.AddDate(0, 1, -1).Day()
	wall := time.Date(targetMonth.Year(), targetMonth.Month(), min(day, lastDay), hour, minute, second, localStart.Nanosecond(), time.UTC)
	end, err := resolvePackageBillingTime(wall, loc, startOffset)
	if err != nil {
		return time.Time{}, err
	}
	return checkedPackageBillingEnd(end)
}

// PackageManualEnd 按固定 24 小时一天延长 / Extend a package by fixed 24-hour days (R-PKG-05, U-075).
func PackageManualEnd(start time.Time, days uint32) (time.Time, error) {
	if days == 0 {
		return time.Time{}, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("续期天数必须为正整数")
	}
	if err := timestamppb.New(start).CheckValid(); err != nil {
		return time.Time{}, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("套餐计费起点超出时间范围").WithCause(err)
	}
	// Unix seconds support the full Timestamp range without time.Duration overflow.
	end := time.Unix(start.Unix()+int64(days)*86400, int64(start.Nanosecond()))
	return checkedPackageBillingEnd(end)
}

func checkedPackageBillingEnd(end time.Time) (time.Time, error) {
	if err := timestamppb.New(end).CheckValid(); err != nil {
		return time.Time{}, pb.ErrorPackagePurchaseErrorReasonInvalidRequest("套餐到期时间超出范围").WithCause(err)
	}
	return end.UTC(), nil
}

func resolvePackageBillingTime(wall time.Time, loc *time.Location, startOffset int) (time.Time, error) {
	// wall holds the requested local clock fields in UTC. Every IANA offset
	// puts a possible UTC instant within one day of that value.
	const window = 24 * time.Hour
	limit := wall.Add(window)
	var earliest, shifted time.Time
	for probe := wall.Add(-window).In(loc); !probe.After(limit); {
		_, offset := probe.Zone()
		shift := time.Duration(offset) * time.Second
		candidate := wall.Add(-shift)
		_, candidateOffset := candidate.In(loc).Zone()
		if candidateOffset == offset {
			if offset == startOffset {
				return candidate, nil
			}
			if earliest.IsZero() || candidate.Before(earliest) {
				earliest = candidate
			}
		}

		_, transition := probe.ZoneBounds()
		if transition.IsZero() {
			break
		}
		if !transition.After(probe) {
			// Go's extrapolated zone bounds can end on December 31 in a leap year.
			transition = time.Date(probe.UTC().Year()+1, time.January, 1, 0, 0, 0, 0, time.UTC).In(loc)
		}
		if transition.After(limit) {
			break
		}
		_, nextOffset := transition.Zone()
		before := transition.UTC().Add(shift)
		after := transition.UTC().Add(time.Duration(nextOffset) * time.Second)
		if !wall.Before(before) && wall.Before(after) {
			// The pre-transition offset advances a clock time in the gap by the jump.
			shifted = candidate
		}
		probe = transition
	}
	if !earliest.IsZero() {
		return earliest, nil
	}
	if !shifted.IsZero() {
		return shifted, nil
	}
	return time.Time{}, pb.ErrorPackagePurchaseErrorReasonBillingTimeZoneInvalid("无法按站点时区计算套餐到期时间")
}
