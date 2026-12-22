package biz

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
)

// M8-06 / §9.1: the service overview of both portals.

// StatScope says whose traffic a statistic covers. The zero value covers nothing, so a
// query cannot reach another account's data by forgetting to set it. / R-ES-01
type StatScope struct {
	userID uint64
	all    bool
}

// PlatformScope covers every account; only the admin portal uses it.
func PlatformScope() StatScope { return StatScope{all: true} }

// UserScope covers one customer. / R-ES-01
func UserScope(userID uint64) (StatScope, error) {
	if userID == 0 {
		return StatScope{}, CustomerError("FORBIDDEN")
	}
	return StatScope{userID: userID}, nil
}

// Filter returns the user to restrict a query to; all is true only for the platform scope.
func (s StatScope) Filter() (userID uint64, all bool, err error) {
	if !s.all && s.userID == 0 {
		return 0, false, CustomerError("FORBIDDEN")
	}
	return s.userID, s.all, nil
}

// OverviewWindow is a resolved time range: [From, To), its comparison window and the trend step.
type OverviewWindow struct {
	From, To                 time.Time
	PreviousFrom, PreviousTo time.Time
	Step                     time.Duration
}

// overviewCustomLimit bounds a custom range.
const overviewCustomLimit = 92 * 24 * time.Hour

// ResolveOverviewWindow turns a range name into times. Quick ranges are computed from now on
// every query; day ranges follow the site's time zone. / R-OV-03, R-STAT-07
func ResolveOverviewWindow(name string, from, to *time.Time, now time.Time, zone *time.Location) (OverviewWindow, error) {
	if zone == nil {
		zone = time.UTC
	}
	local := now.In(zone)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	end := now.Truncate(time.Minute)
	recent := func(length time.Duration) OverviewWindow {
		return OverviewWindow{From: end.Add(-length), To: end, PreviousFrom: end.Add(-2 * length), PreviousTo: end.Add(-length), Step: time.Minute}
	}
	days := func(count int, step time.Duration) OverviewWindow {
		start := midnight.AddDate(0, 0, 1-count)
		return OverviewWindow{From: start, To: end, PreviousFrom: start.AddDate(0, 0, -count), PreviousTo: end.AddDate(0, 0, -count), Step: step}
	}
	var window OverviewWindow
	switch name {
	case "M5":
		window = recent(5 * time.Minute)
	case "M30":
		window = recent(30 * time.Minute)
	case "H1":
		window = recent(time.Hour)
	case "", "TODAY":
		window = days(1, 5*time.Minute)
	case "YESTERDAY":
		start := midnight.AddDate(0, 0, -1)
		window = OverviewWindow{From: start, To: midnight, PreviousFrom: start.AddDate(0, 0, -1), PreviousTo: start, Step: 5 * time.Minute}
	case "D7":
		window = days(7, time.Hour)
	case "D30":
		window = days(30, 24*time.Hour)
	case "CUSTOM":
		if from == nil || to == nil || !from.Before(*to) || to.Sub(*from) > overviewCustomLimit {
			return OverviewWindow{}, CustomerError("INVALID_ARGUMENT")
		}
		start, stop := from.Truncate(time.Minute), to.Truncate(time.Minute)
		length := stop.Sub(start)
		window = OverviewWindow{From: start, To: stop, PreviousFrom: start.Add(-length), PreviousTo: start, Step: overviewStep(length)}
	default:
		return OverviewWindow{}, CustomerError("INVALID_ARGUMENT")
	}
	return window, nil
}

func overviewStep(length time.Duration) time.Duration {
	switch {
	case length <= 6*time.Hour:
		return time.Minute
	case length <= 48*time.Hour:
		return 5 * time.Minute
	case length <= 14*24*time.Hour:
		return time.Hour
	default:
		return 24 * time.Hour
	}
}

// OverviewBandwidth is the bandwidth of one minute's bytes. / R-STAT-09
func OverviewBandwidth(minuteBytes uint64) uint64 { return minuteBytes * 8 / 60 }

// OverviewOperationsDates lists the calendar days of an operations range, oldest first.
func OverviewOperationsDates(name string, now time.Time, zone *time.Location) (from, to time.Time, dates []string, err error) {
	if zone == nil {
		zone = time.UTC
	}
	local := now.In(zone)
	tomorrow := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, zone)
	switch name {
	case "", "D7":
		from, to = tomorrow.AddDate(0, 0, -7), tomorrow
	case "D30":
		from, to = tomorrow.AddDate(0, 0, -30), tomorrow
	case "LAST_MONTH":
		to = time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, zone)
		from = to.AddDate(0, -1, 0)
	default:
		return from, to, nil, CustomerError("INVALID_ARGUMENT")
	}
	for day := from; day.Before(to); day = day.AddDate(0, 0, 1) {
		dates = append(dates, day.Format(time.DateOnly))
	}
	return from, to, dates, nil
}

// SortOverviewTop orders a ranking: requests, then traffic, then the object's name, and keeps
// the first limit rows. / R-STAT-04
func SortOverviewTop(items []*pb.OverviewTopItem, limit int) []*pb.OverviewTopItem {
	slices.SortStableFunc(items, func(a, b *pb.OverviewTopItem) int {
		switch {
		case a.Requests != b.Requests:
			if a.Requests > b.Requests {
				return -1
			}
			return 1
		case a.Bytes != b.Bytes:
			if a.Bytes > b.Bytes {
				return -1
			}
			return 1
		case a.Key != b.Key:
			return strings.Compare(a.Key, b.Key)
		default:
			return int(a.Port) - int(b.Port)
		}
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

// MaskRankedIP hides the last part of an IPv4 address in rankings. / R-STAT-05
func MaskRankedIP(value string) string {
	address, err := netip.ParseAddr(value)
	if err != nil || !address.Is4() {
		return value
	}
	return value[:strings.LastIndexByte(value, '.')] + ".*"
}

// OverviewViewer is who is asking and what they may see.
type OverviewViewer struct {
	Access PortalAccess
	Scope  StatScope
}

// OverviewRepository reads the overview's figures.
type OverviewRepository interface {
	Network(context.Context, OverviewViewer, *pb.OverviewRangeRequest) (*pb.OverviewNetwork, error)
	Top(context.Context, OverviewViewer, string) (*pb.OverviewTop, error)
	Summary(context.Context, OverviewViewer) (*pb.OverviewSummary, error)
	Operations(context.Context, OverviewViewer, string) (*pb.OverviewOperations, error)
}

// OverviewUsecase applies the portal checks before reading.
type OverviewUsecase struct{ Repository OverviewRepository }

// AdminViewer is an administrator who may open the overview; it sees the whole platform.
func (OverviewUsecase) AdminViewer(a PortalAccess) (OverviewViewer, error) {
	if err := checkPortalAccess(a, "ADMIN", "cdn:overview:view"); err != nil {
		return OverviewViewer{}, err
	}
	return OverviewViewer{Access: a, Scope: PlatformScope()}, nil
}

// UserViewer is a customer; it sees only its own account. / R-ES-01
func (OverviewUsecase) UserViewer(a PortalAccess) (OverviewViewer, error) {
	if err := checkPortalAccess(a, "CUSTOMER", "cdn:portal:view"); err != nil {
		return OverviewViewer{}, err
	}
	scope, err := UserScope(uint64(a.Account.GetId()))
	if err != nil {
		return OverviewViewer{}, err
	}
	return OverviewViewer{Access: a, Scope: scope}, nil
}

// May says whether the viewer may see a resource: administrators by permission point,
// customers always for their own resources.
func (v OverviewViewer) May(permission string) bool {
	if _, all, err := v.Scope.Filter(); err != nil {
		return false
	} else if !all {
		return true
	}
	return v.Access.Allows(permission)
}

// RecentFailureSince is where "recently failed" background tasks start: the overview
// only asks for attention to failures of the last 24 hours (owner, 2026-12-22).
// 首页只提醒最近 24 小时内失败的后台任务；历史记录仍在后台任务页。
func RecentFailureSince(now time.Time) time.Time { return now.Add(-24 * time.Hour) }
