package data

import (
	"math"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type packageMonitorNode struct {
	node     *ent.Node
	activity *ent.NodePackageActivity
}

// U-082: merge only equal completed minutes; lack of evidence never means zero.
// 单节点明细显示本节点最新的有效分钟，汇总只使用所有节点共同完成的分钟。
func aggregatePackageMonitor(now time.Time, summary *pb.PackageMonitor, placed []packageMonitorNode) (*pb.AdminPackageMonitor, error) {
	type minuteTotal struct {
		bytes uint64
		nodes int
	}
	totals := make(map[int64]minuteTotal)
	nodes := make([]*pb.PackageNodeMonitor, 0, len(placed))
	var connections uint64
	haveConnections := len(placed) > 0
	overflow := func() error {
		return kerrors.InternalServer("PACKAGE_MONITOR_OVERFLOW", "套餐监控采样总值超出范围")
	}
	for _, placedNode := range placed {
		row := placedNode.node
		view := &pb.PackageNodeMonitor{Id: row.ID, Name: row.Name, Ip: row.MainIP}
		nodes = append(nodes, view)
		sample := placedNode.activity
		if sample == nil {
			haveConnections = false
			continue
		}
		count, exists := sample.Connections[summary.Id]
		if exists && sample.SampledAt != nil && validPackageActivityTime(*sample.SampledAt, now) {
			if math.MaxUint64-connections < count {
				return nil, overflow()
			}
			connections += count
			view.Connections = trans.Ptr(count)
			view.SampledAt = timestamppb.New(*sample.SampledAt)
		} else {
			haveConnections = false
		}

		var latest int64
		for stamp, bytes := range sample.TrafficMinutes[summary.Id] {
			if !validPackageTrafficMinute(time.Unix(stamp, 0), now) {
				continue
			}
			total := totals[stamp]
			if math.MaxUint64-total.bytes < bytes {
				return nil, overflow()
			}
			total.bytes += bytes
			total.nodes++
			totals[stamp] = total
			if stamp > latest {
				latest = stamp
				view.BandwidthBps = trans.Ptr(packageUsageBytesBps(bytes))
				view.BandwidthMinute = timestamppb.New(time.Unix(stamp, 0))
			}
		}
	}
	if haveConnections {
		summary.Connections = trans.Ptr(connections)
	}
	var latestShared int64
	for stamp, total := range totals {
		if total.nodes == len(placed) && stamp > latestShared {
			latestShared = stamp
			summary.BandwidthBps = trans.Ptr(packageUsageBytesBps(total.bytes))
			summary.BandwidthMinute = timestamppb.New(time.Unix(stamp, 0))
		}
	}
	return &pb.AdminPackageMonitor{Summary: summary, Nodes: nodes}, nil
}
