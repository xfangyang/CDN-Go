package biz

import (
	"context"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"github.com/go-kratos/kratos/v2/errors"
)

// M8-04/05 / §9.17: the access, port forwarding and WAF logs of both portals, and their downloads.

const (
	adminLogPermission         = "cdn:access-log:view"
	adminLogDownloadPermission = "cdn:access-log:download"
	userLogPermission          = "cdn:my-access-log:view"
	userLogDownloadPermission  = "cdn:my-access-log:download"

	LogKindAccess = "ACCESS"
	LogKindStream = "STREAM"
	LogKindWAF    = "WAF"

	LogDownloadPending = "PENDING"
	LogDownloadRunning = "RUNNING"
	LogDownloadDone    = "DONE"
	LogDownloadFailed  = "FAILED"
	LogDownloadExpired = "EXPIRED"

	// LogDownloadMaxLines bounds one file; a longer result keeps the newest lines and says so.
	LogDownloadMaxLines = 1_000_000
	// LogDownloadPieceSize is how much of a file one request returns.
	LogDownloadPieceSize = 2 << 20
	// LogDownloadAttempts is how often building a file is tried before it is given up.
	LogDownloadAttempts = 3
	logRangeLimit       = 31 * 24 * time.Hour
	logPageWindow       = 10000
)

// LogError carries the reason codes of the log pages.
func LogError(reason string, args ...any) error {
	switch reason {
	case "NOT_FOUND":
		return errors.NotFound("LOG_DOWNLOAD_"+reason, "下载记录不存在")
	case "QUOTA_EXCEEDED":
		return errors.Forbidden("LOG_DOWNLOAD_"+reason, fmt.Sprintf("今天的下载次数已用完（每天 %d 次）", args...))
	case "NOT_READY":
		return errors.Conflict("LOG_DOWNLOAD_"+reason, "文件还没有生成好或已过期")
	case "UNAVAILABLE":
		return errors.ServiceUnavailable("LOG_"+reason, "日志存储暂时无法读取")
	case "TOO_DEEP":
		return errors.BadRequest("LOG_"+reason, "只能翻看前 10000 条，请缩小时间范围或申请下载")
	default:
		return errors.BadRequest("LOG_"+reason, "日志查询参数无效")
	}
}

// ResolveLogWindow turns a range into times; quick ranges end now and are computed anew on every
// query. / R-STAT-07
func ResolveLogWindow(name string, from, to *time.Time, now time.Time) (StatWindow, error) {
	lengths := map[string]time.Duration{"M30": 30 * time.Minute, "": time.Hour, "H1": time.Hour,
		"H6": 6 * time.Hour, "H24": 24 * time.Hour, "D7": 7 * 24 * time.Hour}
	if length, ok := lengths[name]; ok {
		end := now.Truncate(time.Second).Add(time.Second)
		return StatWindow{From: end.Add(-length), To: end}, nil
	}
	if name != "CUSTOM" || from == nil || to == nil || !from.Before(*to) || to.Sub(*from) > logRangeLimit {
		return StatWindow{}, LogError("INVALID_ARGUMENT")
	}
	return StatWindow{From: from.UTC().Truncate(time.Second), To: to.UTC().Truncate(time.Second).Add(time.Second)}, nil
}

// LogTrendStep is the bar width of the security overview for a window.
func LogTrendStep(w StatWindow) time.Duration {
	switch length := w.To.Sub(w.From); {
	case length <= 2*time.Hour:
		return time.Minute
	case length <= 26*time.Hour:
		return 30 * time.Minute
	case length <= 8*24*time.Hour:
		return 3 * time.Hour
	default:
		return 24 * time.Hour
	}
}

// LogPage checks a page request and returns the offset and size.
func LogPage(page, size uint32) (int, int, error) {
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = 20
	}
	if size > 100 {
		return 0, 0, LogError("INVALID_ARGUMENT")
	}
	if uint64(page)*uint64(size) > logPageWindow {
		return 0, 0, LogError("TOO_DEEP")
	}
	return int(page-1) * int(size), int(size), nil
}

// LogConditions are what a search or a download is narrowed to, keyed by the request's field names.
// Only the conditions its kind of log has are kept.
type LogConditions map[string]string

// NewLogConditions checks and trims the conditions of one kind.
func NewLogConditions(kind string, given map[string]string) (LogConditions, error) {
	allowed := map[string][]string{
		LogKindAccess: {"host", "uri", "client_ip", "status", "cache_status", "node_id", "port", "request_id", "dimension", "value"},
		LogKindStream: {"client_ip", "node_id", "port"},
		LogKindWAF:    {"host", "uri", "client_ip", "node_id", "attack_type", "action", "request_id"},
	}
	fields, ok := allowed[kind]
	if !ok {
		return nil, LogError("INVALID_ARGUMENT")
	}
	out := LogConditions{}
	for _, name := range fields {
		value := strings.TrimSpace(given[name])
		if value == "" || value == "0" && name != "value" {
			continue
		}
		if len(value) > statisticsKeywordMax {
			return nil, LogError("INVALID_ARGUMENT")
		}
		switch name {
		case "client_ip":
			if _, err := netip.ParseAddr(value); err != nil {
				if _, err = netip.ParsePrefix(value); err != nil {
					return nil, LogError("INVALID_ARGUMENT")
				}
			}
		case "status":
			if n, err := strconv.Atoi(value); err != nil || n < 100 || n > 999 {
				return nil, LogError("INVALID_ARGUMENT")
			}
		case "port":
			if n, err := strconv.Atoi(value); err != nil || n < 1 || n > 65535 {
				return nil, LogError("INVALID_ARGUMENT")
			}
		case "action":
			if value != "block" && value != "observe" {
				return nil, LogError("INVALID_ARGUMENT")
			}
		}
		out[name] = value
	}
	if (out["dimension"] == "") != (out["value"] == "") {
		return nil, LogError("INVALID_ARGUMENT")
	}
	return out, nil
}

// LogRepository reads the logs and keeps the download requests.
type LogRepository interface {
	List(context.Context, OverviewViewer, *pb.ListLogsRequest) (*pb.LogList, error)
	WafSummary(context.Context, OverviewViewer, *pb.WafSummaryRequest) (*pb.WafSummary, error)
	ListDownloads(context.Context, OverviewViewer, *pb.ListLogDownloadsRequest) (*pb.LogDownloadList, error)
	CreateDownload(context.Context, OverviewViewer, *pb.CreateLogDownloadRequest) (*pb.LogDownload, error)
	ReadDownload(context.Context, OverviewViewer, *pb.ReadLogDownloadRequest) (*pb.LogDownloadPiece, error)
}

// LogUsecase applies the portal checks before reading.
type LogUsecase struct{ Repository LogRepository }

// Viewer is the caller of a log request: an administrator sees the whole platform, a customer only
// its own account. download asks for the permission to take lines away as a file. / R-ES-01, R-STAT-08
func (LogUsecase) Viewer(a PortalAccess, admin, download bool) (OverviewViewer, error) {
	portal, code := "CUSTOMER", userLogPermission
	if download {
		code = userLogDownloadPermission
	}
	if admin {
		portal, code = "ADMIN", adminLogPermission
		if download {
			code = adminLogDownloadPermission
		}
	}
	if err := checkPortalAccess(a, portal, code); err != nil {
		return OverviewViewer{}, err
	}
	if admin {
		return OverviewViewer{Access: a, Scope: PlatformScope()}, nil
	}
	scope, err := UserScope(uint64(a.Account.GetId()))
	if err != nil {
		return OverviewViewer{}, err
	}
	return OverviewViewer{Access: a, Scope: scope}, nil
}
