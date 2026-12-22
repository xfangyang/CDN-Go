package data

import (
	"context"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/esx"

	"github.com/go-kratos/kratos/v2/log"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// M8-02..04 / §9.17: statistics are read from the access and stream logs.

// StatisticsLogs is the part of the log store the statistics read.
type StatisticsLogs interface {
	TrafficSeries(context.Context, esx.SeriesQuery) (esx.Series, error)
	PortSeries(context.Context, esx.SeriesQuery) (esx.Series, error)
	Ranking(context.Context, esx.RankingQuery) ([]esx.RankingRow, error)
	PortRanking(context.Context, esx.PortRankingQuery) ([]esx.PortRankingRow, error)
}

// StatisticsRepo answers the statistics pages. Logs is nil when no log store is configured; a
// store that cannot be read is reported as unavailable, never as zero traffic.
type StatisticsRepo struct {
	Logs StatisticsLogs
	Now  func() time.Time
}

func (r *StatisticsRepo) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func requestTime(value *timestamppb.Timestamp) *time.Time {
	if value == nil {
		return nil
	}
	at := value.AsTime()
	return &at
}

func unavailable(ctx context.Context, err error) {
	log.Context(ctx).Warnf("statistics unavailable: %v", err)
}

func (r *StatisticsRepo) seriesQuery(v biz.OverviewViewer, w biz.StatWindow, host string, port uint32) (esx.SeriesQuery, error) {
	userID, all, err := v.Scope.Filter()
	if err != nil {
		return esx.SeriesQuery{}, err
	}
	return esx.SeriesQuery{UserID: userID, AllUsers: all, From: w.From, To: w.To, Step: w.Step, Host: host, Port: port}, nil
}

// Traffic is the website chart.
func (r *StatisticsRepo) Traffic(ctx context.Context, v biz.OverviewViewer, req *pb.TrafficSeriesRequest) (*pb.TrafficSeries, error) {
	window, err := biz.ResolveSeriesWindow(req.GetRange(), requestTime(req.GetFrom()), requestTime(req.GetTo()), r.now())
	if err != nil {
		return nil, err
	}
	_, host, err := biz.StatisticsFilters("", req.GetHost(), req.GetPort())
	if err != nil {
		return nil, err
	}
	query, err := r.seriesQuery(v, window, host, req.GetPort())
	if err != nil {
		return nil, err
	}
	result := &pb.TrafficSeries{Total: &pb.TrafficPoint{}, StepSeconds: uint32(window.Step / time.Second),
		From: timestamppb.New(window.From), To: timestamppb.New(window.To)}
	if r.Logs == nil {
		return result, nil
	}
	series, err := r.Logs.TrafficSeries(ctx, query)
	if err != nil {
		unavailable(ctx, err)
		return result, nil
	}
	found := make([]*pb.TrafficPoint, 0, len(series.Buckets))
	for _, b := range series.Buckets {
		found = append(found, &pb.TrafficPoint{Time: timestamppb.New(b.Time),
			BandwidthBps: biz.OverviewBandwidth(b.PeakMinuteBytes), Requests: b.Requests, Bytes: b.Bytes,
			Hits: b.Hits, HitBytes: b.HitBytes, Status_4Xx: b.Status4xx, Status_5Xx: b.Status5xx,
			OriginBandwidthBps: biz.OverviewBandwidth(b.PeakMinuteOriginBytes), OriginBytes: b.OriginBytes,
			OriginRequests: b.OriginRequests, OriginSeconds: b.OriginSeconds,
			Status_2Xx: b.Status2xx, Status_3Xx: b.Status3xx, ResponseSeconds: b.ResponseSeconds,
			OriginStatus_4Xx: b.OriginStatus4xx, OriginStatus_5Xx: b.OriginStatus5xx})
	}
	result.Available = true
	result.Points, result.Total = biz.FillTrafficPoints(window, found)
	if !series.Latest.IsZero() {
		result.DataTime = timestamppb.New(series.Latest)
	}
	return result, nil
}

// Ports is the port forwarding chart.
func (r *StatisticsRepo) Ports(ctx context.Context, v biz.OverviewViewer, req *pb.PortSeriesRequest) (*pb.PortSeries, error) {
	window, err := biz.ResolveSeriesWindow(req.GetRange(), requestTime(req.GetFrom()), requestTime(req.GetTo()), r.now())
	if err != nil {
		return nil, err
	}
	if _, _, err = biz.StatisticsFilters("", "", req.GetPort()); err != nil {
		return nil, err
	}
	query, err := r.seriesQuery(v, window, "", req.GetPort())
	if err != nil {
		return nil, err
	}
	result := &pb.PortSeries{Total: &pb.PortPoint{}, StepSeconds: uint32(window.Step / time.Second),
		From: timestamppb.New(window.From), To: timestamppb.New(window.To)}
	if r.Logs == nil {
		return result, nil
	}
	series, err := r.Logs.PortSeries(ctx, query)
	if err != nil {
		unavailable(ctx, err)
		return result, nil
	}
	found := make([]*pb.PortPoint, 0, len(series.Buckets))
	for _, b := range series.Buckets {
		found = append(found, &pb.PortPoint{Time: timestamppb.New(b.Time), BandwidthBps: biz.OverviewBandwidth(b.PeakMinuteBytes),
			Connections: b.Requests, BytesOut: b.Bytes, BytesIn: b.BytesIn})
	}
	result.Available = true
	result.Points, result.Total = biz.FillPortPoints(window, found)
	if !series.Latest.IsZero() {
		result.DataTime = timestamppb.New(series.Latest)
	}
	return result, nil
}

// SiteRanking ranks website requests by one dimension.
func (r *StatisticsRepo) SiteRanking(ctx context.Context, v biz.OverviewViewer, req *pb.SiteRankingRequest) (*pb.SiteRanking, error) {
	window, err := biz.ResolveRankingWindow(req.GetRange(), requestTime(req.GetFrom()), requestTime(req.GetTo()), r.now())
	if err != nil {
		return nil, err
	}
	keyword, _, err := biz.StatisticsFilters(req.GetKeyword(), "", 0)
	if err != nil {
		return nil, err
	}
	switch req.GetDimension() {
	case esx.RankDomain, esx.RankURL, esx.RankIP, esx.RankCountry, esx.RankProvince, esx.RankISP,
		esx.RankTLSFingerprint, esx.RankHTTPFingerprint, esx.RankUserAgent, esx.RankReferer:
	default:
		return nil, biz.CustomerError("INVALID_ARGUMENT")
	}
	userID, all, err := v.Narrow(req.GetUserId()).Filter()
	if err != nil {
		return nil, err
	}
	result := &pb.SiteRanking{Items: []*pb.SiteRankingItem{}, From: timestamppb.New(window.From), To: timestamppb.New(window.To)}
	if r.Logs == nil {
		return result, nil
	}
	rows, err := r.Logs.Ranking(ctx, esx.RankingQuery{UserID: userID, AllUsers: all, From: window.From, To: window.To,
		Dimension: req.GetDimension(), Size: biz.StatisticsRankingLimit, Keyword: keyword})
	if err != nil {
		unavailable(ctx, err)
		return result, nil
	}
	for _, row := range rows {
		item := &pb.SiteRankingItem{Key: row.Key, Port: row.Port, Requests: row.Requests, Bytes: row.Bytes, OriginBytes: row.OriginBytes}
		if v.Platform() {
			item.UserId = row.UserID
		}
		if req.GetDimension() == esx.RankIP {
			item.Key = biz.MaskRankedIP(item.Key)
		}
		result.Items = append(result.Items, item)
	}
	result.Available = true
	biz.SortSiteRanking(result.Items)
	return result, nil
}

// PortRanking ranks port forwarding by one dimension.
func (r *StatisticsRepo) PortRanking(ctx context.Context, v biz.OverviewViewer, req *pb.PortRankingRequest) (*pb.PortRanking, error) {
	window, err := biz.ResolveRankingWindow(req.GetRange(), requestTime(req.GetFrom()), requestTime(req.GetTo()), r.now())
	if err != nil {
		return nil, err
	}
	keyword, _, err := biz.StatisticsFilters(req.GetKeyword(), "", req.GetPort())
	if err != nil {
		return nil, err
	}
	switch req.GetDimension() {
	case esx.RankPort, esx.RankIP, esx.RankCountry, esx.RankProvince, esx.RankCity, esx.RankISP:
	default:
		return nil, biz.CustomerError("INVALID_ARGUMENT")
	}
	userID, all, err := v.Narrow(req.GetUserId()).Filter()
	if err != nil {
		return nil, err
	}
	result := &pb.PortRanking{Items: []*pb.PortRankingItem{}, From: timestamppb.New(window.From), To: timestamppb.New(window.To)}
	if r.Logs == nil {
		return result, nil
	}
	rows, err := r.Logs.PortRanking(ctx, esx.PortRankingQuery{UserID: userID, AllUsers: all, From: window.From, To: window.To,
		Dimension: req.GetDimension(), Size: biz.StatisticsRankingLimit, Keyword: keyword, Port: req.GetPort()})
	if err != nil {
		unavailable(ctx, err)
		return result, nil
	}
	for _, row := range rows {
		item := &pb.PortRankingItem{Key: row.Key, Port: row.Port, Protocol: row.Protocol, Connections: row.Connections,
			BytesOut: row.BytesOut, BytesIn: row.BytesIn}
		if v.Platform() {
			item.UserId = row.UserID
		}
		if req.GetDimension() == esx.RankIP {
			item.Key = biz.MaskRankedIP(item.Key)
		}
		result.Items = append(result.Items, item)
	}
	result.Available = true
	biz.SortPortRanking(result.Items)
	return result, nil
}
