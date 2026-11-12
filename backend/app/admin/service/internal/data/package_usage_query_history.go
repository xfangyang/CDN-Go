package data

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/esx"

	"google.golang.org/protobuf/types/known/timestamppb"
)

const packageUsageHistoryMinutes = 100

// PackageUsageHistoryReader only accepts a concrete occurrence owner and package.
// R-ES-01 / U-077：调用方不能传入原始 ES 查询或省略发生时归属过滤。
type PackageUsageHistoryReader interface {
	LatestPackageUsagePage(context.Context, uint64, uint64, time.Time, time.Time, *esx.PackageUsageCursor) (esx.PackageUsagePage, error)
}

func (r *PackageUsageQueryRepo) AdminHistory(ctx context.Context, req *pb.GetPackageUsageHistoryRequest) (*pb.PackageUsageHistory, error) {
	return r.history(ctx, req, 0)
}

func (r *PackageUsageQueryRepo) UserHistory(ctx context.Context, req *pb.GetPackageUsageHistoryRequest, owner uint32) (*pb.PackageUsageHistory, error) {
	if owner == 0 {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	return r.history(ctx, req, owner)
}

func (r *PackageUsageQueryRepo) history(ctx context.Context, req *pb.GetPackageUsageHistoryRequest, owner uint32) (*pb.PackageUsageHistory, error) {
	start, end, err := packageUsageHistoryWindow(req)
	if err != nil {
		return nil, err
	}
	pkg, err := readUserPackage(ctx, r.configs.Store.client, req.GetId(), owner)
	if err != nil {
		return nil, err
	}
	return readPackageUsageHistory(ctx, r.reader, pkg.UserID, pkg.ID, start, end)
}

func packageUsageHistoryWindow(req *pb.GetPackageUsageHistoryRequest) (start, end time.Time, err error) {
	if req == nil || req.StartAt == nil || req.EndAt == nil || req.StartAt.CheckValid() != nil || req.EndAt.CheckValid() != nil {
		return start, end, biz.UserPackageError("INVALID_REQUEST")
	}
	start, end = req.StartAt.AsTime(), req.EndAt.AsTime()
	if before := req.Before; before != nil {
		stamp := before.AsTime()
		if before.CheckValid() != nil || stamp.After(end) || !stamp.Equal(stamp.Truncate(time.Minute)) {
			return start, end, biz.UserPackageError("INVALID_REQUEST")
		}
		end = stamp
	}
	if !start.Before(end) {
		return start, end, biz.UserPackageError("INVALID_REQUEST")
	}
	return start, end, nil
}

type packageUsageHistoryDocument struct {
	ID        string    `json:"document_id"`
	Revision  uint64    `json:"revision"`
	At        time.Time `json:"@timestamp"`
	UserID    string    `json:"user_id"`
	PackageID string    `json:"user_package_id"`
	BytesOut  *uint64   `json:"bytes_out"`
	BodyBytes *uint64   `json:"body_bytes_out"`
}

func (d packageUsageHistoryDocument) cursor() esx.PackageUsageCursor {
	return esx.PackageUsageCursor{MinuteMillis: d.At.UnixMilli(), DocumentID: d.ID}
}

// packageUsageCursorLater follows the ES composite ordering, newest minute first.
func packageUsageCursorLater(current, previous esx.PackageUsageCursor) bool {
	return current.MinuteMillis < previous.MinuteMillis ||
		(current.MinuteMillis == previous.MinuteMillis && current.DocumentID > previous.DocumentID)
}

func packageUsageBytesBps(bytes uint64) float64 {
	return float64(bytes) * 8 / 60
}

func readPackageUsageHistory(ctx context.Context, reader PackageUsageHistoryReader, owner, packageID uint64, start, end time.Time) (*pb.PackageUsageHistory, error) {
	if reader == nil {
		return nil, biz.MonitorError("ES_UNCONFIGURED")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ownerID, pkgID := strconv.FormatUint(owner, 10), strconv.FormatUint(packageID, 10)
	out := &pb.PackageUsageHistory{BucketSeconds: uint32(time.Minute / time.Second)}
	var after *esx.PackageUsageCursor
	var last esx.PackageUsageCursor
	var point *pb.PackageUsagePoint
	for {
		page, err := reader.LatestPackageUsagePage(ctx, owner, packageID, start, end, after)
		if err != nil {
			return nil, biz.MonitorError("ES_UNAVAILABLE").WithCause(err)
		}
		for _, raw := range page.Documents {
			var d packageUsageHistoryDocument
			if err = json.Unmarshal(raw, &d); err != nil {
				return nil, biz.MonitorError("ES_UNAVAILABLE").WithCause(err)
			}
			if d.UserID != ownerID || d.PackageID != pkgID || len(d.ID) != 64 || strings.Trim(d.ID, "0123456789abcdef") != "" ||
				d.Revision == 0 || d.At.Before(start) || !d.At.Before(end) || !d.At.Equal(d.At.Truncate(time.Minute)) ||
				d.BytesOut == nil || d.BodyBytes == nil || *d.BodyBytes > *d.BytesOut {
				return nil, biz.MonitorError("ES_UNAVAILABLE").WithCause(fmt.Errorf("ES_PACKAGE_USAGE_ROW_INVALID"))
			}
			cursor := d.cursor()
			if (last.DocumentID != "" && !packageUsageCursorLater(cursor, last)) ||
				(after != nil && !packageUsageCursorLater(cursor, *after)) {
				return nil, biz.MonitorError("ES_UNAVAILABLE").WithCause(fmt.Errorf("ES_PACKAGE_USAGE_ORDER_INVALID"))
			}
			last = cursor
			if point == nil || !point.StartAt.AsTime().Equal(d.At) {
				if len(out.Points) == packageUsageHistoryMinutes {
					out.NextBefore = point.StartAt
					return out, nil
				}
				point = &pb.PackageUsagePoint{StartAt: timestamppb.New(d.At)}
				out.Points = append(out.Points, point)
			}
			if math.MaxUint64-point.BytesOut < *d.BytesOut || math.MaxUint64-point.BodyBytesOut < *d.BodyBytes {
				return nil, biz.MonitorError("ES_UNAVAILABLE").WithCause(fmt.Errorf("ES_PACKAGE_USAGE_OVERFLOW"))
			}
			point.BytesOut += *d.BytesOut
			point.BodyBytesOut += *d.BodyBytes
			point.BandwidthBps = packageUsageBytesBps(point.BytesOut)
		}
		if page.After == nil {
			return out, nil
		}
		if len(page.Documents) == 0 || (after != nil && !packageUsageCursorLater(*page.After, *after)) || packageUsageCursorLater(last, *page.After) {
			return nil, biz.MonitorError("ES_UNAVAILABLE").WithCause(fmt.Errorf("ES_PACKAGE_USAGE_CURSOR_INVALID"))
		}
		after = page.After
	}
}
