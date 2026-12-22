package data

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	cdnConf "cdn-go/api/gen/go/cdn/conf/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/activeban"
	"cdn-go/app/admin/service/internal/data/ent/logdownload"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/pkg/esx"
	"cdn-go/pkg/oss"
	"cdn-go/pkg/resourcelimit"

	appViewer "cdn-go/pkg/entgo/viewer"

	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// M8-04/05 / §9.17: logs are read from the log store; downloads are kept in PostgreSQL and their
// files in Dir, which the API and the task process share.

// LogStore is the part of the log store the log pages read.
type LogStore interface {
	Logs(context.Context, esx.LogQuery, int, int) ([]esx.Line, uint64, error)
	EachLog(context.Context, esx.LogQuery, int, func(esx.Line) error) (bool, error)
	WAFSummary(context.Context, esx.LogQuery, time.Duration) (esx.WAFSummary, error)
}

// LogRepo answers the log pages. Store is nil when no log store is configured.
type LogRepo struct {
	*CustomerRepo
	Store LogStore
	Dir   string
	// MaxLines bounds one file; zero means biz.LogDownloadMaxLines.
	MaxLines int
}

// LogDownloadDir is beside the upload directory: /opt/cdn-go/data/downloads by default. / §11.3
func LogDownloadDir(ctx *bootstrap.Context) string {
	root := oss.DefaultRootDir
	if value, ok := ctx.GetCustomConfig("storage"); ok {
		if cfg, valid := value.(*cdnConf.StorageConfig); valid && cfg.GetStorage().GetRootDir() != "" {
			root = cfg.GetStorage().GetRootDir()
		}
	}
	return filepath.Join(filepath.Dir(filepath.Clean(root)), "downloads")
}

func NewLogRepo(customers *CustomerRepo, dir string) *LogRepo {
	return &LogRepo{CustomerRepo: customers, Dir: dir}
}

// logQuery is the search a viewer may run: a customer stays on its own account and never sees or
// narrows by nodes. / R-ES-01, §9.1
func logQuery(v biz.OverviewViewer, kind string, w biz.StatWindow, c biz.LogConditions, userID uint64) (esx.LogQuery, error) {
	scope, all, err := v.Narrow(userID).Filter()
	if err != nil {
		return esx.LogQuery{}, err
	}
	number := func(name string) uint64 {
		n, _ := strconv.ParseUint(c[name], 10, 64)
		return n
	}
	q := esx.LogQuery{Kind: kind, UserID: scope, AllUsers: all, From: w.From, To: w.To,
		Host: c["host"], URI: c["uri"], ClientIP: c["client_ip"], Status: uint32(number("status")), Cache: c["cache_status"],
		Port: uint32(number("port")), AttackType: c["attack_type"], Action: c["action"], RequestID: c["request_id"],
		Dimension: c["dimension"], Value: c["value"]}
	if v.Platform() {
		q.NodeID = number("node_id")
	}
	return q, nil
}

type logConditionFields interface {
	GetHost() string
	GetUri() string
	GetClientIp() string
	GetStatus() uint32
	GetCacheStatus() string
	GetNodeId() uint64
	GetPort() uint32
	GetAttackType() string
	GetAction() string
}

func requestConditions(req logConditionFields, extra map[string]string) map[string]string {
	given := map[string]string{"host": req.GetHost(), "uri": req.GetUri(), "client_ip": req.GetClientIp(),
		"status": strconv.FormatUint(uint64(req.GetStatus()), 10), "cache_status": req.GetCacheStatus(),
		"node_id": strconv.FormatUint(req.GetNodeId(), 10), "port": strconv.FormatUint(uint64(req.GetPort()), 10),
		"attack_type": req.GetAttackType(), "action": req.GetAction()}
	for k, v := range extra {
		given[k] = v
	}
	return given
}

func lineTime(l esx.Line) *timestamppb.Timestamp {
	at, err := time.Parse(time.RFC3339, l.Text("@timestamp"))
	if err != nil {
		return nil
	}
	return timestamppb.New(at)
}

func logEntry(kind string, l esx.Line, platform bool) *pb.LogEntry {
	e := &pb.LogEntry{Time: lineTime(l), RequestId: l.Text("request_id"), ClientIp: l.Text("client_ip"),
		Country: l.Text("country"), Province: l.Text("province"), City: l.Text("city"), Isp: l.Text("isp"),
		Host: l.Text("host"), Uri: l.Text("uri"), SiteId: l.Uint("site_id"), ServerPort: uint32(l.Uint("server_port"))}
	if platform {
		e.UserId, e.NodeId = l.Uint("user_id"), l.Uint("node_id")
	}
	switch kind {
	case biz.LogKindAccess:
		e.Scheme, e.Method, e.HttpVersion = l.Text("scheme"), l.Text("method"), l.Text("http_version")
		e.Status, e.BytesSent, e.RequestLength = uint32(l.Uint("status")), l.Uint("bytes_sent"), l.Uint("request_length")
		e.RequestTime, e.CacheStatus = l.Number("request_time"), l.Text("cache_status")
		e.UserAgent, e.Referer = l.Text("user_agent"), l.Text("referer")
		e.UpstreamAddr, e.UpstreamStatus, e.UpstreamResponseTime = l.Text("upstream_addr"), l.Text("upstream_status"), l.Text("upstream_response_time")
		e.TlsProtocol, e.TlsCipher = l.Text("tls_protocol"), l.Text("tls_cipher")
		e.TlsFingerprint, e.HttpFingerprint, e.BlockedBy = l.Text("tls_fingerprint"), l.Text("http_fingerprint"), l.Text("blocked_by")
		e.ReqHeaders, e.RespHeaders, e.ReqBody = l.Text("req_headers"), l.Text("resp_headers"), l.Text("req_body")
	case biz.LogKindStream:
		e.StreamId, e.Protocol = l.Uint("stream_id"), l.Text("protocol")
		e.BytesSent, e.BytesReceived, e.SessionTime = l.Uint("bytes_sent"), l.Uint("bytes_received"), l.Number("session_time")
		e.UpstreamAddr = l.Text("upstream_addr")
	case biz.LogKindWAF:
		e.Action, e.Module, e.LibraryId = l.Text("action"), l.Text("module"), l.Text("library_id")
		e.RuleId, e.AttackType = l.Text("rule_id"), l.Text("attack_type")
		e.Location, e.Snippet = l.Text("location"), l.Text("snippet")
	}
	return e
}

func (r *LogRepo) List(ctx context.Context, v biz.OverviewViewer, req *pb.ListLogsRequest) (*pb.LogList, error) {
	window, err := biz.ResolveLogWindow(req.GetRange(), requestTime(req.GetFrom()), requestTime(req.GetTo()), r.Now())
	if err != nil {
		return nil, err
	}
	conditions, err := biz.NewLogConditions(req.GetKind(), requestConditions(req, map[string]string{
		"request_id": req.GetRequestId(), "dimension": req.GetDimension(), "value": req.GetValue()}))
	if err != nil {
		return nil, err
	}
	offset, size, err := biz.LogPage(req.GetPage(), req.GetPageSize())
	if err != nil {
		return nil, err
	}
	query, err := logQuery(v, req.GetKind(), window, conditions, req.GetUserId())
	if err != nil {
		return nil, err
	}
	result := &pb.LogList{Items: []*pb.LogEntry{}, From: timestamppb.New(window.From), To: timestamppb.New(window.To)}
	if r.Store == nil {
		return result, nil
	}
	lines, total, err := r.Store.Logs(ctx, query, offset, size)
	if err != nil {
		unavailable(ctx, err)
		return result, nil
	}
	result.Available, result.Total = true, total
	for _, line := range lines {
		result.Items = append(result.Items, logEntry(req.GetKind(), line, v.Platform()))
	}
	if v.Platform() {
		if err = r.nameNodes(ctx, result.Items); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (r *LogRepo) nameNodes(ctx context.Context, items []*pb.LogEntry) error {
	ids := []uint64{}
	for _, item := range items {
		ids = append(ids, item.NodeId)
	}
	rows, err := r.client.Node.Query().Where(node.IDIn(ids...)).All(appViewer.NewSystemViewerContext(ctx))
	if err != nil {
		return err
	}
	names := map[uint64]string{}
	for _, row := range rows {
		names[row.ID] = row.Name
	}
	for _, item := range items {
		item.NodeName = names[item.NodeId]
	}
	return nil
}

func (r *LogRepo) WafSummary(ctx context.Context, v biz.OverviewViewer, req *pb.WafSummaryRequest) (*pb.WafSummary, error) {
	window, err := biz.ResolveLogWindow(req.GetRange(), requestTime(req.GetFrom()), requestTime(req.GetTo()), r.Now())
	if err != nil {
		return nil, err
	}
	window.Step = biz.LogTrendStep(window)
	conditions, err := biz.NewLogConditions(biz.LogKindWAF, map[string]string{"host": req.GetHost()})
	if err != nil {
		return nil, err
	}
	query, err := logQuery(v, biz.LogKindWAF, window, conditions, req.GetUserId())
	if err != nil {
		return nil, err
	}
	result := &pb.WafSummary{StepSeconds: uint32(window.Step / time.Second), From: timestamppb.New(window.From), To: timestamppb.New(window.To)}
	bans := r.client.ActiveBan.Query().Where(activeban.ReasonEQ(activeban.ReasonWAF), activeban.BannedAtGTE(window.From), activeban.BannedAtLT(window.To))
	if !query.AllUsers {
		bans.Where(activeban.UserIDEQ(query.UserID))
	}
	banned, err := bans.Count(appViewer.NewSystemViewerContext(ctx))
	if err != nil {
		return nil, err
	}
	result.AutoBans = uint64(banned)
	if r.Store == nil {
		return result, nil
	}
	summary, err := r.Store.WAFSummary(ctx, query, window.Step)
	if err != nil {
		unavailable(ctx, err)
		return result, nil
	}
	result.Available = true
	result.Total, result.Blocked, result.Observed, result.ClientIps = summary.Total, summary.Blocked, summary.Observed, summary.ClientIPs
	found := map[int64]esx.WAFStep{}
	for _, step := range summary.Trend {
		found[step.Time.Unix()] = step
	}
	for at := window.From.UTC().Truncate(window.Step); at.Before(window.To); at = at.Add(window.Step) {
		result.Trend = append(result.Trend, &pb.WafTrendPoint{Time: timestamppb.New(at), Blocked: found[at.Unix()].Blocked, Observed: found[at.Unix()].Observed})
	}
	for _, t := range summary.Types {
		result.Types = append(result.Types, &pb.WafAttackType{Type: t.Type, Count: t.Count})
	}
	return result, nil
}

// downloadLimits reads the global resource configuration: downloads a user may ask for each day and
// how long a file is kept. / R-STAT-08
func downloadLimits(ctx context.Context, c *ent.Client) (daily int64, hours int64, err error) {
	layers, _, _, err := scopedLayers(ctx, c, "RESOURCE", "GLOBAL", 0)
	if err != nil {
		return 0, 0, err
	}
	values, _, err := resourcelimit.Fields.Resolve(layers...)
	if err != nil {
		return 0, 0, err
	}
	flat, err := resourcelimit.Fields.Flatten(values)
	if err != nil {
		return 0, 0, err
	}
	for path, target := range map[string]*int64{"site.daily_log_downloads": &daily, "site.log_retention_hours": &hours} {
		if raw, ok := flat[path]; ok {
			if err = json.Unmarshal(raw, target); err != nil {
				return 0, 0, err
			}
		}
	}
	return daily, hours, nil
}

// downloadedToday counts the requests a user made since the UTC day began.
func downloadedToday(ctx context.Context, q *ent.LogDownloadClient, requester uint64, now time.Time) (int, error) {
	return q.Query().Where(logdownload.PortalEQ(logdownload.PortalUSER), logdownload.RequesterIDEQ(requester),
		logdownload.CreatedAtGTE(now.UTC().Truncate(24*time.Hour))).Count(ctx)
}

func downloadRow(row *ent.LogDownload, platform bool, now time.Time) *pb.LogDownload {
	status := row.Status.String()
	if !now.Before(row.ExpiresAt) {
		status = biz.LogDownloadExpired
	}
	out := &pb.LogDownload{Id: row.ID, Kind: row.Kind.String(), From: timestamppb.New(row.FromTime), To: timestamppb.New(row.ToTime),
		Conditions: row.Conditions, Status: status, Lines: row.LineCount, Size: row.FileSize, Truncated: row.Truncated,
		ErrorCode: row.ErrorCode, CreatedAt: timestamppb.New(row.CreatedAt), ExpiresAt: timestamppb.New(row.ExpiresAt),
		FileName: downloadFileName(row)}
	if row.FinishedAt != nil {
		out.FinishedAt = timestamppb.New(*row.FinishedAt)
	}
	if platform {
		out.UserId, out.RequesterId, out.RequesterPortal = row.UserID, row.RequesterID, row.Portal.String()
	}
	return out
}

func downloadFileName(row *ent.LogDownload) string {
	return strings.ToLower(row.Kind.String()) + "-log-" + strconv.FormatUint(row.ID, 10) + ".csv.gz"
}

// ownDownloads is what a viewer may see and fetch: everything for an administrator, only what the
// customer asked for itself otherwise. / R-STAT-08
func (r *LogRepo) ownDownloads(v biz.OverviewViewer) *ent.LogDownloadQuery {
	q := r.client.LogDownload.Query()
	if !v.Platform() {
		requester := uint64(v.Access.Account.GetId())
		q.Where(logdownload.PortalEQ(logdownload.PortalUSER), logdownload.RequesterIDEQ(requester), logdownload.UserIDEQ(requester))
	}
	return q
}

func (r *LogRepo) ListDownloads(ctx context.Context, v biz.OverviewViewer, req *pb.ListLogDownloadsRequest) (*pb.LogDownloadList, error) {
	offset, size, err := biz.LogPage(req.GetPage(), req.GetPageSize())
	if err != nil {
		return nil, err
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	q := r.ownDownloads(v)
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.Order(ent.Desc(logdownload.FieldID)).Offset(offset).Limit(size).All(ctx)
	if err != nil {
		return nil, err
	}
	now := r.Now()
	result := &pb.LogDownloadList{Items: []*pb.LogDownload{}, Total: uint64(total)}
	for _, row := range rows {
		result.Items = append(result.Items, downloadRow(row, v.Platform(), now))
	}
	if !v.Platform() {
		daily, _, err := downloadLimits(ctx, r.client)
		if err != nil {
			return nil, err
		}
		used, err := downloadedToday(ctx, r.client.LogDownload, uint64(v.Access.Account.GetId()), now)
		if err != nil {
			return nil, err
		}
		result.DailyLimit, result.UsedToday = uint64(daily), uint64(used)
	}
	return result, nil
}

func (r *LogRepo) CreateDownload(ctx context.Context, v biz.OverviewViewer, req *pb.CreateLogDownloadRequest) (*pb.LogDownload, error) {
	window, err := biz.ResolveLogWindow(req.GetRange(), requestTime(req.GetFrom()), requestTime(req.GetTo()), r.Now())
	if err != nil {
		return nil, err
	}
	conditions, err := biz.NewLogConditions(req.GetKind(), requestConditions(req, map[string]string{"dimension": req.GetDimension(), "value": req.GetValue()}))
	if err != nil {
		return nil, err
	}
	query, err := logQuery(v, req.GetKind(), window, conditions, req.GetUserId())
	if err != nil {
		return nil, err
	}
	if !v.Platform() {
		delete(conditions, "node_id")
	}
	if r.Store == nil {
		return nil, biz.LogError("UNAVAILABLE")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	portal, requester := logdownload.PortalUSER, uint64(v.Access.Account.GetId())
	if v.Platform() {
		portal = logdownload.PortalADMIN
	}
	daily, hours, err := downloadLimits(ctx, r.client)
	if err != nil {
		return nil, err
	}
	var row *ent.LogDownload
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		ctx = appViewer.NewSystemViewerContext(ctx)
		now := r.Now()
		if !v.Platform() {
			// The account row serialises concurrent requests so the daily limit holds. / R-STAT-08
			account := tx.User.Query().Where(user.IDEQ(uint32(requester)))
			if r.driver == "postgres" {
				account.ForUpdate()
			}
			if _, err := account.Only(ctx); err != nil {
				return err
			}
			used, err := downloadedToday(ctx, tx.LogDownload, requester, now)
			if err != nil {
				return err
			}
			if int64(used) >= daily {
				return biz.LogError("QUOTA_EXCEEDED", daily)
			}
		}
		expires, err := resourcelimit.RetentionDeadline(now, int(hours))
		if err != nil {
			return err
		}
		row, err = tx.LogDownload.Create().SetPortal(portal).SetRequesterID(requester).SetUserID(query.UserID).
			SetKind(logdownload.Kind(req.GetKind())).SetFromTime(window.From).SetToTime(window.To).
			SetConditions(conditions).SetCreatedAt(now).SetExpiresAt(expires).Save(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return downloadRow(row, v.Platform(), r.Now()), nil
}

func (r *LogRepo) ReadDownload(ctx context.Context, v biz.OverviewViewer, req *pb.ReadLogDownloadRequest) (*pb.LogDownloadPiece, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	row, err := r.ownDownloads(v).Where(logdownload.IDEQ(req.GetId())).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.LogError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	if row.Status != logdownload.StatusDONE || row.FileName == "" || !r.Now().Before(row.ExpiresAt) {
		return nil, biz.LogError("NOT_READY")
	}
	root, err := os.OpenRoot(r.Dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	file, err := root.Open(row.FileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, biz.LogError("NOT_READY")
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if req.GetOffset() > row.FileSize {
		return nil, biz.LogError("INVALID_ARGUMENT")
	}
	piece := make([]byte, min(row.FileSize-req.GetOffset(), biz.LogDownloadPieceSize))
	if _, err = file.ReadAt(piece, int64(req.GetOffset())); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return &pb.LogDownloadPiece{Content: piece, Size: row.FileSize, FileName: downloadFileName(row)}, nil
}
