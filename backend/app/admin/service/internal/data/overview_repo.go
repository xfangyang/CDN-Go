package data

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/esx"

	"github.com/go-kratos/kratos/v2/log"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// M8-06 / §9.1: the overview reads traffic from the PostgreSQL usage minutes (already one
// row per node, resource and minute) and rankings from the access logs.

// OverviewLogs is the part of the log store the overview reads.
type OverviewLogs interface {
	Ranking(context.Context, esx.RankingQuery) ([]esx.RankingRow, error)
	Health(context.Context) (string, error)
}

const (
	overviewTopLimit  = 10
	overviewTopWindow = 30 * time.Minute

	// $1 from, $2 to, $3 from in epoch seconds, $4 step seconds, $5 user (0: everyone).
	overviewTrafficSQL = `
SELECT floor((extract(epoch FROM minute) - $3::bigint) / $4::bigint)::bigint AS bucket,
       COALESCE(max(bytes), 0)::bigint, COALESCE(sum(requests), 0)::bigint, COALESCE(sum(bytes), 0)::bigint, max(minute)
FROM (
  SELECT minute, sum(bytes_out)::bigint AS bytes,
         COALESCE(sum(requests) FILTER (WHERE resource_type = 'site'), 0)::bigint AS requests
  FROM cdn_usage_minute u
  WHERE minute >= $1 AND minute < $2 AND ($5::bigint = 0 OR user_id = $5::bigint)
    -- A second layer only answers entry nodes, which already counted the request.
    AND (resource_type <> 'site' OR NOT EXISTS (SELECT 1 FROM cdn_node n WHERE n.id = u.node_id AND n.type = 'L2'))
  GROUP BY minute
) AS minutes
GROUP BY bucket ORDER BY bucket`
	overviewBanBucketSQL = `
SELECT floor((extract(epoch FROM banned_at) - $3::bigint) / $4::bigint)::bigint AS bucket, count(DISTINCT ip)
FROM cdn_active_ban
WHERE banned_at >= $1 AND banned_at < $2 AND ($5::bigint = 0 OR user_id = $5::bigint)
GROUP BY bucket`
	overviewBanTotalSQL = `
SELECT count(DISTINCT ip) FROM cdn_active_ban
WHERE banned_at >= $1 AND banned_at < $2 AND ($3::bigint = 0 OR user_id = $3::bigint)`
	overviewLoginSQL = `
SELECT created_at, COALESCE(ip_address, ''), geo_location FROM sys_login_audit_logs
WHERE user_id = $1 AND action_type = 'LOGIN' AND status = 'SUCCESS' AND created_at IS NOT NULL
ORDER BY created_at DESC LIMIT 1`
	overviewDomainCountSQL = `
SELECT count(*) FROM cdn_site_domain d JOIN cdn_site s ON s.id = d.site_id
WHERE d.deleted_at IS NULL AND s.deleted_at IS NULL AND ($1::bigint = 0 OR s.user_id = $1::bigint)`
	overviewStreamCountSQL      = `SELECT count(*) FROM cdn_stream WHERE deleted_at IS NULL AND ($1::bigint = 0 OR user_id = $1::bigint)`
	overviewCertificateCountSQL = `SELECT count(*) FROM cdn_certificate WHERE ($1::bigint = 0 OR user_id = $1::bigint)`
	overviewPackageCountSQL     = `SELECT count(*) FROM cdn_user_package WHERE deleted_at IS NULL AND ($1::bigint = 0 OR user_id = $1::bigint)`

	// $1 from, $2 to, $3 time zone name.
	overviewRegistrationSQL = `
SELECT to_char(created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day, count(*)::text FROM sys_users
WHERE user_type = 'CUSTOMER' AND COALESCE(tenant_id, 0) = 0 AND created_at >= $1 AND created_at < $2 GROUP BY day`
	overviewNewPackageSQL = `
SELECT to_char(created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day, count(*)::text FROM cdn_user_package
WHERE created_at >= $1 AND created_at < $2 GROUP BY day`
	overviewRechargeSQL = `
SELECT to_char(created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day, sum(amount)::text FROM cdn_balance_txn
WHERE type IN ('RECHARGE', 'ADMIN_CREDIT') AND created_at >= $1 AND created_at < $2 GROUP BY day`
)

func (r *PortalRepo) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *PortalRepo) zone(ctx context.Context) (*time.Location, string, error) {
	name, err := r.System.SiteDisplayTimeZone(ctx)
	if err != nil {
		return nil, "", err
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC, "UTC", nil
	}
	return location, name, nil
}

// each runs a query and hands every row's Scan to read.
func (r *PortalRepo) each(ctx context.Context, read func(scan func(...any) error) error, query string, args ...any) (err error) {
	rows, err := r.System.client.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		if err = read(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// traffic reads one window as totals plus one point per step, empty steps included.
func (r *PortalRepo) traffic(ctx context.Context, userID uint64, from, to time.Time, step time.Duration) (*pb.OverviewTotals, []*pb.OverviewPoint, time.Time, error) {
	seconds := int64(step / time.Second)
	count := int((to.Sub(from) + step - 1) / step)
	points := make([]*pb.OverviewPoint, max(count, 0))
	for i := range points {
		points[i] = &pb.OverviewPoint{Time: timestamppb.New(from.Add(time.Duration(i) * step))}
	}
	totals, newest := &pb.OverviewTotals{}, time.Time{}
	err := r.each(ctx, func(scan func(...any) error) error {
		var bucket, peak, requests, bytes int64
		var latest time.Time
		if err := scan(&bucket, &peak, &requests, &bytes, &latest); err != nil {
			return err
		}
		bandwidth := biz.OverviewBandwidth(uint64(peak))
		totals.PeakBandwidthBps = max(totals.PeakBandwidthBps, bandwidth)
		totals.Requests += uint64(requests)
		totals.Bytes += uint64(bytes)
		if latest.After(newest) {
			newest = latest
		}
		if bucket >= 0 && bucket < int64(len(points)) {
			points[bucket].BandwidthBps, points[bucket].Requests, points[bucket].Bytes = bandwidth, uint64(requests), uint64(bytes)
		}
		return nil
	}, overviewTrafficSQL, from, to, from.Unix(), seconds, int64(userID))
	if err != nil {
		return nil, nil, newest, err
	}
	err = r.each(ctx, func(scan func(...any) error) error {
		var bucket, banned int64
		if err := scan(&bucket, &banned); err != nil {
			return err
		}
		if bucket >= 0 && bucket < int64(len(points)) {
			points[bucket].BannedIps = uint64(banned)
		}
		return nil
	}, overviewBanBucketSQL, from, to, from.Unix(), seconds, int64(userID))
	if err != nil {
		return nil, nil, newest, err
	}
	// The window's own distinct count: an address banned in two steps counts once.
	err = r.each(ctx, func(scan func(...any) error) error {
		var banned int64
		if err := scan(&banned); err != nil {
			return err
		}
		totals.BannedIps = uint64(banned)
		return nil
	}, overviewBanTotalSQL, from, to, int64(userID))
	return totals, points, newest, err
}

// Network is the network overview and the trend of one range. / R-OV-03
func (r *PortalRepo) Network(ctx context.Context, v biz.OverviewViewer, req *pb.OverviewRangeRequest) (*pb.OverviewNetwork, error) {
	userID, all, err := v.Scope.Filter()
	if err != nil {
		return nil, err
	}
	if all {
		ctx = appViewer.NewSystemViewerContext(ctx)
	}
	location, _, err := r.zone(ctx)
	if err != nil {
		return nil, err
	}
	var from, to *time.Time
	if req.GetFrom() != nil {
		value := req.GetFrom().AsTime()
		from = &value
	}
	if req.GetTo() != nil {
		value := req.GetTo().AsTime()
		to = &value
	}
	window, err := biz.ResolveOverviewWindow(req.GetRange(), from, to, r.now(), location)
	if err != nil {
		return nil, err
	}
	current, points, newest, err := r.traffic(ctx, userID, window.From, window.To, window.Step)
	if err != nil {
		return nil, err
	}
	previous, _, _, err := r.traffic(ctx, userID, window.PreviousFrom, window.PreviousTo, window.Step)
	if err != nil {
		return nil, err
	}
	result := &pb.OverviewNetwork{
		Current: current, Previous: previous, Points: points, StepSeconds: uint32(window.Step / time.Second),
		From: timestamppb.New(window.From), To: timestamppb.New(window.To),
	}
	if !newest.IsZero() {
		result.DataTime = timestamppb.New(newest)
	}
	return result, nil
}

// Top ranks the last half hour of access logs. A log store that cannot be read makes the
// ranking unavailable; it does not fail the page and nothing is filled in. / R-STAT-01
func (r *PortalRepo) Top(ctx context.Context, v biz.OverviewViewer, dimension string) (*pb.OverviewTop, error) {
	userID, all, err := v.Scope.Filter()
	if err != nil {
		return nil, err
	}
	switch dimension {
	case esx.RankDomain, esx.RankURL, esx.RankIP, esx.RankCountry:
	default:
		return nil, biz.CustomerError("INVALID_ARGUMENT")
	}
	if !v.May("cdn:site:view") {
		return nil, biz.CustomerError("FORBIDDEN")
	}
	result := &pb.OverviewTop{Items: []*pb.OverviewTopItem{}}
	if r.Logs == nil {
		return result, nil
	}
	now := r.now()
	rows, err := r.Logs.Ranking(ctx, esx.RankingQuery{UserID: userID, AllUsers: all, From: now.Add(-overviewTopWindow), To: now, Dimension: dimension, Size: 3 * overviewTopLimit})
	if err != nil {
		log.Context(ctx).Warnf("overview ranking unavailable: %v", err)
		return result, nil
	}
	for _, row := range rows {
		item := &pb.OverviewTopItem{Key: row.Key, Port: row.Port, Requests: row.Requests, Bytes: row.Bytes}
		if all {
			item.UserId = row.UserID
		}
		if dimension == esx.RankIP {
			item.Key = biz.MaskRankedIP(item.Key)
		}
		result.Items = append(result.Items, item)
	}
	result.Available, result.Items = true, biz.SortOverviewTop(result.Items, overviewTopLimit)
	return result, nil
}

func (r *PortalRepo) count(ctx context.Context, query string, userID uint64) (*uint64, error) {
	var value uint64
	err := r.each(ctx, func(scan func(...any) error) error {
		var n int64
		if err := scan(&n); err != nil {
			return err
		}
		value = uint64(n)
		return nil
	}, query, int64(userID))
	if err != nil {
		return nil, err
	}
	return &value, nil
}

// lastLogin reads the account's newest successful sign-in.
func (r *PortalRepo) lastLogin(ctx context.Context, userID uint64) (*pb.OverviewLogin, error) {
	var result *pb.OverviewLogin
	err := r.each(ctx, func(scan func(...any) error) error {
		var at time.Time
		var ip string
		var geo []byte
		if err := scan(&at, &ip, &geo); err != nil {
			return err
		}
		var place struct {
			Country  string `json:"country_code"`
			Province string `json:"province"`
			City     string `json:"city"`
		}
		if len(geo) > 0 {
			// An unreadable location is left out; the time and address still stand.
			_ = json.Unmarshal(geo, &place)
		}
		parts := []string{}
		for _, part := range []string{place.Country, place.Province, place.City} {
			if part != "" && (len(parts) == 0 || parts[len(parts)-1] != part) {
				parts = append(parts, part)
			}
		}
		result = &pb.OverviewLogin{Time: timestamppb.New(at), Ip: ip, Location: strings.Join(parts, " ")}
		return nil
	}, overviewLoginSQL, int64(userID))
	return result, err
}

// Summary is the account card, the usage counts and, for administrators, the system state.
func (r *PortalRepo) Summary(ctx context.Context, v biz.OverviewViewer) (*pb.OverviewSummary, error) {
	userID, all, err := v.Scope.Filter()
	if err != nil {
		return nil, err
	}
	if all {
		ctx = appViewer.NewSystemViewerContext(ctx)
	}
	_, zone, err := r.zone(ctx)
	if err != nil {
		return nil, err
	}
	result := &pb.OverviewSummary{Usage: &pb.OverviewUsage{}, TimeZone: zone}
	if result.LastLogin, err = r.lastLogin(ctx, uint64(v.Access.Account.GetId())); err != nil {
		return nil, err
	}
	for _, item := range []struct {
		permission, query string
		target            **uint64
	}{
		{"cdn:site:view", overviewDomainCountSQL, &result.Usage.Domains},
		{"cdn:stream:view", overviewStreamCountSQL, &result.Usage.Streams},
		{"cdn:certificate:view", overviewCertificateCountSQL, &result.Usage.Certificates},
		{"cdn:user-package:view", overviewPackageCountSQL, &result.Usage.Packages},
	} {
		if !v.May(item.permission) {
			continue
		}
		if *item.target, err = r.count(ctx, item.query, userID); err != nil {
			return nil, err
		}
	}
	if all {
		result.System = &pb.OverviewSystem{Database: "AVAILABLE", Logs: r.logState(ctx), CheckedAt: timestamppb.New(r.now())}
	}
	return result, nil
}

func (r *PortalRepo) logState(ctx context.Context) string {
	if r.Logs == nil {
		return "NOT_CONFIGURED"
	}
	health, err := r.Logs.Health(ctx)
	switch {
	case err != nil:
		return "UNAVAILABLE"
	case health == "green" || health == "yellow":
		return "AVAILABLE"
	default:
		return "DEGRADED"
	}
}

// Operations is the daily registrations, new packages and top-ups. Each series appears only
// when the account may view that resource.
func (r *PortalRepo) Operations(ctx context.Context, v biz.OverviewViewer, name string) (*pb.OverviewOperations, error) {
	if _, all, err := v.Scope.Filter(); err != nil || !all {
		return nil, biz.CustomerError("FORBIDDEN")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	location, zone, err := r.zone(ctx)
	if err != nil {
		return nil, err
	}
	from, to, dates, err := biz.OverviewOperationsDates(name, r.now(), location)
	if err != nil {
		return nil, err
	}
	result := &pb.OverviewOperations{}
	days := map[string]*pb.OverviewDay{}
	for _, date := range dates {
		day := &pb.OverviewDay{Date: date}
		days[date] = day
		result.Days = append(result.Days, day)
	}
	for _, series := range []struct {
		permission, query string
		set               func(day *pb.OverviewDay, value string)
	}{
		{"cdn:customer:view", overviewRegistrationSQL, func(day *pb.OverviewDay, value string) { n := overviewNumber(value); day.Registrations = &n }},
		{"cdn:user-package:view", overviewNewPackageSQL, func(day *pb.OverviewDay, value string) { n := overviewNumber(value); day.Packages = &n }},
		{"cdn:finance:view", overviewRechargeSQL, func(day *pb.OverviewDay, value string) { day.Recharge = &value }},
	} {
		if !v.May(series.permission) {
			continue
		}
		for _, day := range result.Days {
			series.set(day, "0")
		}
		err = r.each(ctx, func(scan func(...any) error) error {
			var date, value string
			if err := scan(&date, &value); err != nil {
				return err
			}
			if day := days[date]; day != nil {
				series.set(day, value)
			}
			return nil
		}, series.query, from, to, zone)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func overviewNumber(value string) uint64 {
	var n uint64
	for _, c := range value {
		if c < '0' || c > '9' {
			return n
		}
		n = n*10 + uint64(c-'0')
	}
	return n
}
