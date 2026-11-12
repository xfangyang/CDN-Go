package biz

import (
	"math"
	"slices"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

const (
	PackageDNSJob     = "PACKAGE_DNS"
	PackageCNAMEGrace = 24 * time.Hour
)

func UserPackageError(reason string) *kerrors.Error {
	switch reason {
	case "NOT_FOUND":
		return kerrors.NotFound("USER_PACKAGE_NOT_FOUND", "用户套餐不存在")
	case "CONFLICT_REVISION":
		return kerrors.Conflict("USER_PACKAGE_CONFLICT_REVISION", "记录已更新，请刷新后重试")
	case "NOT_AVAILABLE":
		return kerrors.Conflict("USER_PACKAGE_NOT_AVAILABLE", "套餐方案当前不可开通")
	case "STOP_NOTE_REQUIRED":
		return kerrors.BadRequest("USER_PACKAGE_STOP_NOTE_REQUIRED", "请填写停用说明（最多 512 字节）")
	case "INVALID_SYNC_FIELDS":
		return kerrors.BadRequest("USER_PACKAGE_INVALID_SYNC_FIELDS", "请选择允许同步的额度或功能")
	default:
		return kerrors.BadRequest("USER_PACKAGE_INVALID_REQUEST", "用户套餐参数无效")
	}
}

// PackageSnapshotFields limits explicit snapshot sync to entitlements (R-PKG-03).
func PackageSnapshotFields(paths []string) (map[string]bool, error) {
	fields, err := NodeUpdateFields(paths, "traffic_quota_bytes", "bandwidth_limit_bps",
		"connection_limit", "website_limit", "domain_limit", "root_domain_limit", "nonstd_port_limit",
		"stream_port_limit", "cert_limit", "custom_cc_allowed", "websocket", "http3", "waf", "l2")
	if err != nil {
		return nil, UserPackageError("INVALID_SYNC_FIELDS")
	}
	return fields, nil
}

func PackageMonthStart(at time.Time, location *time.Location) time.Time {
	local := at.In(location)
	return packageMonthBoundary(local.Year(), local.Month(), location)
}

func PackageNextMonthStart(at time.Time, location *time.Location) time.Time {
	local := at.In(location)
	return packageMonthBoundary(local.Year(), local.Month()+1, location)
}

func packageMonthBoundary(year int, month time.Month, location *time.Location) time.Time {
	wall := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	// R-PKG-07: the first occurrence starts a month when midnight repeats.
	boundary, err := resolvePackageBillingTime(wall, location, math.MinInt)
	if err != nil {
		return time.Date(year, month, 1, 0, 0, 0, 0, location).UTC()
	}
	local := boundary.In(location)
	_, offset := local.Zone()
	if !boundary.Add(time.Duration(offset) * time.Second).Equal(wall) {
		// When midnight is skipped, the offset change starts the month.
		if start, _ := local.ZoneBounds(); !start.IsZero() {
			return start.UTC()
		}
	}
	return boundary.UTC()
}

// PackageReasons changes a single source and leaves every independent reason intact (U-068).
func PackageReasons(existing []string, reason string, present bool) []string {
	out := make([]string, 0, len(existing)+1)
	for _, value := range existing {
		if value != reason {
			out = append(out, value)
		}
	}
	if present {
		out = append(out, reason)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func PackageStatus(reasons []string) pb.UserPackageStatus {
	if slices.Contains(reasons, "EXPIRED") {
		return pb.UserPackageStatus_USER_PACKAGE_STATUS_EXPIRED
	}
	if len(reasons) != 0 {
		return pb.UserPackageStatus_USER_PACKAGE_STATUS_DISABLED
	}
	return pb.UserPackageStatus_USER_PACKAGE_STATUS_ACTIVE
}

// PackageResourceReasons projects a package's current contributions onto the resource's
// own reasons. An existing resource lock belongs to the resource and is never removed.
func PackageResourceReasons(own, pkg []string) []string {
	out := append([]string{}, own...)
	for _, reason := range pkg {
		switch reason {
		case "ADMIN":
			out = append(out, "ADMIN_LOCK")
		case "EXPIRED":
			out = append(out, "PACKAGE_EXPIRED")
		case "TRAFFIC_EXHAUSTED", "ARREARS":
			out = append(out, reason)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
