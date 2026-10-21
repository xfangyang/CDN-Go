package heartbeat

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"context"
	"fmt"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
)

// Collect reports measured host counters in bytes, never fabricated zero fallbacks. / 采集失败不发送假指标。
func Collect(ctx context.Context, path string) (*pb.Metrics, error) {
	cpus, err := cpu.PercentWithContext(ctx, 100*time.Millisecond, false)
	if err != nil {
		return nil, err
	}
	if len(cpus) != 1 {
		return nil, fmt.Errorf("AGENT_CPU_SAMPLE_INVALID")
	}
	average, err := load.AvgWithContext(ctx)
	if err != nil {
		return nil, err
	}
	memory, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return nil, err
	}
	storage, err := disk.UsageWithContext(ctx, path)
	if err != nil {
		return nil, err
	}
	counters, err := gnet.IOCountersWithContext(ctx, false)
	if err != nil {
		return nil, err
	}
	if len(counters) != 1 {
		return nil, fmt.Errorf("AGENT_NETWORK_SAMPLE_INVALID")
	}
	connections, err := gnet.ConnectionsWithContext(ctx, "tcp")
	if err != nil {
		return nil, err
	}
	return &pb.Metrics{CpuPercent: cpus[0], LoadOne: average.Load1, MemoryTotalBytes: memory.Total, MemoryUsedBytes: memory.Used, DiskTotalBytes: storage.Total, DiskUsedBytes: storage.Used, Connections: uint64(len(connections)), NetworkReceivedBytes: counters[0].BytesRecv, NetworkSentBytes: counters[0].BytesSent}, nil
}
