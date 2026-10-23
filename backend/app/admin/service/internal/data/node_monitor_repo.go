package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent/configstate"
	"cdn-go/pkg/esx"
	"cdn-go/pkg/listquery"
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"time"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type MonitorReader interface {
	LatestPage(context.Context, string, string, time.Time, time.Time, string) (esx.Page, error)
}
type NodeMonitorRepo struct {
	Nodes  *NodeRepo
	Reader MonitorReader
}

// Read all deduplicated logical rows before ranking, never rank a database page. / U-051。
func (r *NodeMonitorRepo) documents(ctx context.Context, stream string, id uint64, start, end time.Time) ([]json.RawMessage, error) {
	if r.Reader == nil {
		return nil, biz.MonitorError("ES_UNCONFIGURED")
	}
	if start.Equal(end) {
		return nil, nil
	}
	var rows []json.RawMessage
	after := ""
	seen := map[string]bool{}
	for {
		page, e := r.Reader.LatestPage(ctx, stream, strconv.FormatUint(id, 10), start, end, after)
		if e != nil {
			return nil, biz.MonitorError("ES_UNAVAILABLE").WithCause(e)
		}
		rows = append(rows, page.Documents...)
		if len(rows) > 100000 {
			return nil, biz.MonitorError("ES_UNAVAILABLE")
		}
		if page.After == "" {
			return rows, nil
		}
		if seen[page.After] {
			return nil, biz.MonitorError("ES_UNAVAILABLE")
		}
		seen[page.After] = true
		after = page.After
	}
}

func (r *NodeMonitorRepo) row(ctx context.Context, n *pb.Node, start, end time.Time) (*pb.NodeMonitorMetricsResponse, error) {
	out := &pb.NodeMonitorMetricsResponse{Start: timestamppb.New(start), End: timestamppb.New(end), Node: &pb.NodeMonitorRow{NodeId: n.Id, Name: n.GetName(), MainIp: n.MainIp, AreaId: n.GetAreaId(), Status: n.Status, Online: n.Online, LastHeartbeatAt: n.LastHeartbeatAt}}
	states, e := r.Nodes.client.ConfigState.Query().Where(configstate.NodeIDEQ(n.Id)).All(ctx)
	if e != nil {
		return nil, e
	}
	for _, s := range states {
		if s.DesiredVersion != s.AppliedVersion || s.RequestedGeneration > s.BuiltGeneration {
			out.Node.PendingSync = true
		}
	}
	host, e := r.documents(ctx, "cdn-node-metric", n.Id, start, end)
	if e != nil {
		return nil, e
	}
	out.Samples, out.Node.NetworkSentPeakBps, e = biz.AggregateNodeResources(host, strconv.FormatUint(n.Id, 10), start, end)
	if e != nil {
		return nil, e
	}
	if len(out.Samples) > 0 {
		out.Node.Latest = out.Samples[len(out.Samples)-1]
	}
	traffic, e := r.documents(ctx, "cdn-stat-minute", n.Id, start, end)
	if e != nil {
		return nil, e
	}
	out.Minutes, out.Node.BusinessBytesOut, out.Node.BusinessPeakBps, e = biz.AggregateNodeTraffic(traffic, strconv.FormatUint(n.Id, 10), start, end)
	if e != nil {
		return nil, e
	}
	if len(out.Minutes) > 0 {
		out.Node.BusinessSampledAt = out.Minutes[len(out.Minutes)-1].Minute
	}
	return out, nil
}

func (r *NodeMonitorRepo) Metrics(ctx context.Context, req *pb.NodeMonitorMetricsRequest) (*pb.NodeMonitorMetricsResponse, error) {
	if req == nil {
		return nil, biz.MonitorError("REQUEST_INVALID")
	}
	start, end, e := biz.MonitorWindow(r.Nodes.Now(), req.RangeMinutes, req.Start, req.End)
	if e != nil {
		return nil, e
	}
	n, e := r.Nodes.Get(ctx, req.NodeId)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return r.row(ctx, n, start, end)
}

// Control fields are EQ-only AND conditions and are removed before inventory filtering.
func monitorQuery(req *paging.PagingRequest, now time.Time) (*paging.PagingRequest, time.Time, time.Time, string, error) {
	bad := func() (*paging.PagingRequest, time.Time, time.Time, string, error) {
		return nil, time.Time{}, time.Time{}, "", biz.MonitorError("QUERY_INVALID")
	}
	if req == nil || req.GetNoPaging() || req.Offset != nil || req.Limit != nil || req.Token != nil {
		return bad()
	}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: []string{"id", "name", "area_id", "ip", "range_minutes", "start", "end", "rank_by"}, UnsignedFields: map[string]int{"id": 64, "area_id": 64, "range_minutes": 32}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, time.Time{}, time.Time{}, "", e
	}
	options := map[string]string{}
	var strip func(*paging.FilterExpr, bool) error
	strip = func(expr *paging.FilterExpr, inOr bool) error {
		if expr == nil {
			return nil
		}
		inOr = inOr || expr.Type == paging.ExprType_OR
		keep := expr.Conditions[:0]
		for _, c := range expr.Conditions {
			if c.Field != "range_minutes" && c.Field != "start" && c.Field != "end" && c.Field != "rank_by" {
				keep = append(keep, c)
				continue
			}
			if inOr || c.Op != paging.Operator_EQ || len(c.Values) > 0 {
				return biz.MonitorError("QUERY_INVALID")
			}
			if _, ok := options[c.Field]; ok {
				return biz.MonitorError("QUERY_INVALID")
			}
			options[c.Field] = c.GetValue()
		}
		expr.Conditions = keep
		for _, child := range expr.Groups {
			if e := strip(child, inOr); e != nil {
				return e
			}
		}
		return nil
	}
	if strip(checked.GetFilterExpr(), false) != nil {
		return bad()
	}
	minutes := uint64(0)
	if raw, ok := options["range_minutes"]; ok {
		minutes, e = strconv.ParseUint(raw, 10, 32)
		if e != nil {
			return bad()
		}
	}
	stamps := map[string]*timestamppb.Timestamp{}
	for _, name := range []string{"start", "end"} {
		if raw, ok := options[name]; ok {
			stamp, e := time.Parse(time.RFC3339Nano, raw)
			if e != nil {
				return bad()
			}
			stamps[name] = timestamppb.New(stamp)
		}
	}
	start, end, e := biz.MonitorWindow(now, uint32(minutes), stamps["start"], stamps["end"])
	if e != nil {
		return nil, time.Time{}, time.Time{}, "", e
	}
	rank := options["rank_by"]
	if rank == "" {
		rank = "bandwidth"
	}
	if rank != "bandwidth" && rank != "cpu" && rank != "load" && rank != "connections" {
		return bad()
	}
	return checked, start, end, rank, nil
}

func monitorRankValue(row *pb.NodeMonitorRow, rank string) (float64, bool) {
	var value *float64
	switch rank {
	case "bandwidth":
		value = row.NetworkSentPeakBps
	case "cpu":
		if row.Latest != nil {
			value = row.Latest.CpuPercent
		}
	case "load":
		if row.Latest != nil {
			value = row.Latest.LoadOne
		}
	case "connections":
		if row.Latest != nil && row.Latest.Connections != nil {
			return float64(*row.Latest.Connections), true
		}
	}
	if value == nil {
		return 0, false
	}
	return *value, true
}
func (r *NodeMonitorRepo) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListNodeMonitorResponse, error) {
	checked, start, end, rank, e := monitorQuery(req, r.Nodes.Now())
	if e != nil {
		return nil, e
	}
	inventory := proto.Clone(checked).(*paging.PagingRequest)
	inventory.NoPaging = trans.Ptr(true)
	inventory.Page = nil
	inventory.PageSize = nil
	nodes, e := r.Nodes.List(ctx, inventory)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	rows := make([]*pb.NodeMonitorRow, 0, len(nodes.Items))
	for _, n := range nodes.Items {
		result, e := r.row(ctx, n, start, end)
		if e != nil {
			return nil, e
		}
		rows = append(rows, result.Node)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rank == "connections" {
			a, b := rows[i].GetLatest(), rows[j].GetLatest()
			hasA, hasB := a != nil && a.Connections != nil, b != nil && b.Connections != nil
			if hasA != hasB {
				return hasA
			}
			if hasA && a.GetConnections() != b.GetConnections() {
				return a.GetConnections() > b.GetConnections()
			}
			return rows[i].NodeId < rows[j].NodeId
		}
		a, hasA := monitorRankValue(rows[i], rank)
		b, hasB := monitorRankValue(rows[j], rank)
		if hasA != hasB {
			return hasA
		}
		if a != b {
			return a > b
		}
		return rows[i].NodeId < rows[j].NodeId
	})
	total := len(rows)
	offset := uint64(checked.GetPage()-1) * uint64(checked.GetPageSize())
	limit := offset + uint64(checked.GetPageSize())
	if offset > uint64(total) {
		offset = uint64(total)
	}
	if limit > uint64(total) {
		limit = uint64(total)
	}
	return &pb.ListNodeMonitorResponse{Items: rows[offset:limit], Total: uint64(total), Start: timestamppb.New(start), End: timestamppb.New(end)}, nil
}
