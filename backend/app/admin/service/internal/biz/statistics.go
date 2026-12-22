package biz

import (
	"context"
	"slices"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// M8-02..04 / §9.17: website and port forwarding statistics of both portals.

const (
	adminStatisticsPermission = "cdn:statistics:view"
	userStatisticsPermission  = "cdn:my-statistics:view"
	// statisticsCustomLimit bounds a custom range.
	statisticsCustomLimit = 31 * 24 * time.Hour
	statisticsKeywordMax  = 200
	// StatisticsRankingLimit is how many rows a ranking returns.
	StatisticsRankingLimit = 100
)

// StatWindow is a resolved time range [From, To) and the step of a series over it.
type StatWindow struct {
	From, To time.Time
	Step     time.Duration
}

func customStatWindow(from, to *time.Time) (StatWindow, error) {
	if from == nil || to == nil || !from.Before(*to) || to.Sub(*from) > statisticsCustomLimit {
		return StatWindow{}, CustomerError("INVALID_ARGUMENT")
	}
	return StatWindow{From: *from, To: *to}, nil
}

// ResolveSeriesWindow turns a chart range into times; quick ranges end at the last full minute
// and are computed anew on every query. / R-STAT-07
func ResolveSeriesWindow(name string, from, to *time.Time, now time.Time) (StatWindow, error) {
	end := now.Truncate(time.Minute)
	var window StatWindow
	switch name {
	case "", "H1":
		window = StatWindow{From: end.Add(-time.Hour), To: end}
	case "H6":
		window = StatWindow{From: end.Add(-6 * time.Hour), To: end}
	case "H12":
		window = StatWindow{From: end.Add(-12 * time.Hour), To: end}
	case "CUSTOM":
		custom, err := customStatWindow(from, to)
		if err != nil {
			return custom, err
		}
		window = StatWindow{From: custom.From.Truncate(time.Minute), To: custom.To.Truncate(time.Minute)}
		if !window.From.Before(window.To) {
			return StatWindow{}, CustomerError("INVALID_ARGUMENT")
		}
	default:
		return StatWindow{}, CustomerError("INVALID_ARGUMENT")
	}
	switch length := window.To.Sub(window.From); {
	case length <= 12*time.Hour:
		window.Step = time.Minute
	case length <= 48*time.Hour:
		window.Step = 5 * time.Minute
	case length <= 7*24*time.Hour:
		window.Step = 30 * time.Minute
	default:
		window.Step = 2 * time.Hour
	}
	return window, nil
}

// ResolveRankingWindow turns a ranking range into times up to now. / §9.17, R-STAT-07
func ResolveRankingWindow(name string, from, to *time.Time, now time.Time) (StatWindow, error) {
	lengths := map[string]time.Duration{"": 5 * time.Minute, "M5": 5 * time.Minute, "M10": 10 * time.Minute,
		"M30": 30 * time.Minute, "H1": time.Hour}
	if length, ok := lengths[name]; ok {
		end := now.Truncate(time.Second)
		return StatWindow{From: end.Add(-length), To: end}, nil
	}
	if name != "CUSTOM" {
		return StatWindow{}, CustomerError("INVALID_ARGUMENT")
	}
	return customStatWindow(from, to)
}

// StatisticsFilters checks the free filters a request carries and returns them trimmed.
func StatisticsFilters(keyword, host string, port uint32) (string, string, error) {
	keyword, host = strings.TrimSpace(keyword), strings.ToLower(strings.TrimSpace(host))
	if len(keyword) > statisticsKeywordMax || len(host) > 253 || port > 65535 {
		return "", "", CustomerError("INVALID_ARGUMENT")
	}
	return keyword, host, nil
}

// steps lists the step starts that cover a window, aligned as the store aligns its buckets.
func (w StatWindow) steps() []time.Time {
	out := []time.Time{}
	for at := w.From.UTC().Truncate(w.Step); at.Before(w.To); at = at.Add(w.Step) {
		out = append(out, at)
	}
	return out
}

// FillTrafficPoints gives every step of the window a point, empty steps as zeroes, and sums the
// range; the total's bandwidths are the peaks. / R-STAT-03
func FillTrafficPoints(w StatWindow, found []*pb.TrafficPoint) ([]*pb.TrafficPoint, *pb.TrafficPoint) {
	byTime := map[int64]*pb.TrafficPoint{}
	for _, p := range found {
		byTime[p.GetTime().AsTime().Unix()] = p
	}
	points, total := []*pb.TrafficPoint{}, &pb.TrafficPoint{}
	for _, at := range w.steps() {
		p := byTime[at.Unix()]
		if p == nil {
			p = &pb.TrafficPoint{Time: timestamppb.New(at)}
		}
		points = append(points, p)
		total.BandwidthBps = max(total.BandwidthBps, p.BandwidthBps)
		total.OriginBandwidthBps = max(total.OriginBandwidthBps, p.OriginBandwidthBps)
		total.Requests += p.Requests
		total.Bytes += p.Bytes
		total.Hits += p.Hits
		total.HitBytes += p.HitBytes
		total.Status_2Xx += p.Status_2Xx
		total.Status_3Xx += p.Status_3Xx
		total.ResponseSeconds += p.ResponseSeconds
		total.OriginStatus_4Xx += p.OriginStatus_4Xx
		total.OriginStatus_5Xx += p.OriginStatus_5Xx
		total.Status_4Xx += p.Status_4Xx
		total.Status_5Xx += p.Status_5Xx
		total.OriginBytes += p.OriginBytes
		total.OriginRequests += p.OriginRequests
		total.OriginSeconds += p.OriginSeconds
	}
	return points, total
}

// FillPortPoints does for the port series what FillTrafficPoints does for websites.
func FillPortPoints(w StatWindow, found []*pb.PortPoint) ([]*pb.PortPoint, *pb.PortPoint) {
	byTime := map[int64]*pb.PortPoint{}
	for _, p := range found {
		byTime[p.GetTime().AsTime().Unix()] = p
	}
	points, total := []*pb.PortPoint{}, &pb.PortPoint{}
	for _, at := range w.steps() {
		p := byTime[at.Unix()]
		if p == nil {
			p = &pb.PortPoint{Time: timestamppb.New(at)}
		}
		points = append(points, p)
		total.BandwidthBps = max(total.BandwidthBps, p.BandwidthBps)
		total.Connections += p.Connections
		total.BytesOut += p.BytesOut
		total.BytesIn += p.BytesIn
	}
	return points, total
}

func descending(a, b uint64) int {
	switch {
	case a > b:
		return -1
	case a < b:
		return 1
	default:
		return 0
	}
}

// SortSiteRanking orders by requests, then traffic, then name. / R-STAT-04
func SortSiteRanking(items []*pb.SiteRankingItem) {
	slices.SortStableFunc(items, func(a, b *pb.SiteRankingItem) int {
		if c := descending(a.Requests, b.Requests); c != 0 {
			return c
		}
		if c := descending(a.Bytes, b.Bytes); c != 0 {
			return c
		}
		if c := strings.Compare(a.Key, b.Key); c != 0 {
			return c
		}
		return int(a.Port) - int(b.Port)
	})
}

// SortPortRanking orders by connections, then traffic both ways, then the object. / R-STAT-04
func SortPortRanking(items []*pb.PortRankingItem) {
	slices.SortStableFunc(items, func(a, b *pb.PortRankingItem) int {
		if c := descending(a.Connections, b.Connections); c != 0 {
			return c
		}
		if c := descending(a.BytesOut+a.BytesIn, b.BytesOut+b.BytesIn); c != 0 {
			return c
		}
		if c := strings.Compare(a.Key, b.Key); c != 0 {
			return c
		}
		if c := int(a.Port) - int(b.Port); c != 0 {
			return c
		}
		return strings.Compare(a.Protocol, b.Protocol)
	})
}

// Narrow restricts a platform view to one account; a customer stays on its own account
// whatever it asks for. / R-ES-01
func (v OverviewViewer) Narrow(userID uint64) StatScope {
	if userID != 0 && v.Scope.all {
		return StatScope{userID: userID}
	}
	return v.Scope
}

// Platform reports whether the viewer is an administrator, who may see who owns a row.
func (v OverviewViewer) Platform() bool { return v.Scope.all }

// StatisticsRepository reads the statistics from the log store.
type StatisticsRepository interface {
	Traffic(context.Context, OverviewViewer, *pb.TrafficSeriesRequest) (*pb.TrafficSeries, error)
	SiteRanking(context.Context, OverviewViewer, *pb.SiteRankingRequest) (*pb.SiteRanking, error)
	Ports(context.Context, OverviewViewer, *pb.PortSeriesRequest) (*pb.PortSeries, error)
	PortRanking(context.Context, OverviewViewer, *pb.PortRankingRequest) (*pb.PortRanking, error)
}

// StatisticsUsecase applies the portal checks before reading.
type StatisticsUsecase struct{ Repository StatisticsRepository }

// AdminViewer is an administrator with the statistics permission; it sees the whole platform.
func (StatisticsUsecase) AdminViewer(a PortalAccess) (OverviewViewer, error) {
	if err := checkPortalAccess(a, "ADMIN", adminStatisticsPermission); err != nil {
		return OverviewViewer{}, err
	}
	return OverviewViewer{Access: a, Scope: PlatformScope()}, nil
}

// UserViewer is a customer; it sees only its own account. / R-ES-01
func (StatisticsUsecase) UserViewer(a PortalAccess) (OverviewViewer, error) {
	if err := checkPortalAccess(a, "CUSTOMER", userStatisticsPermission); err != nil {
		return OverviewViewer{}, err
	}
	scope, err := UserScope(uint64(a.Account.GetId()))
	if err != nil {
		return OverviewViewer{}, err
	}
	return OverviewViewer{Access: a, Scope: scope}, nil
}
