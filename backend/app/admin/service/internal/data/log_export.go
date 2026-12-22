package data

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/csv"
	"errors"
	"io/fs"
	"os"
	"strings"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/logdownload"
	"cdn-go/pkg/esx"

	appViewer "cdn-go/pkg/entgo/viewer"
)

// M8-04 / §11.3: the task process builds the files of log downloads and removes them on expiry.

const (
	// A worker holds a row this long; its own run is cut off earlier.
	logExportLease = 15 * time.Minute
	logExportBatch = 3
)

// Work removes expired files and then builds waiting ones. / R-STAT-08
func (r *LogRepo) Work(ctx context.Context) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	if err := r.expire(ctx); err != nil {
		return err
	}
	for range logExportBatch {
		row, err := r.claim(ctx)
		if err != nil || row == nil {
			return err
		}
		if err = r.build(ctx, row); err != nil {
			return err
		}
	}
	return nil
}

func (r *LogRepo) expire(ctx context.Context) error {
	rows, err := r.client.LogDownload.Query().Where(logdownload.ExpiresAtLTE(r.Now()),
		logdownload.StatusNotIn(logdownload.StatusEXPIRED, logdownload.StatusRUNNING)).Limit(100).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.FileName != "" {
			if err = r.remove(row.FileName); err != nil {
				return err
			}
		}
		if err = r.client.LogDownload.UpdateOneID(row.ID).SetStatus(logdownload.StatusEXPIRED).SetFileName("").Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (r *LogRepo) remove(name string) error {
	root, err := os.OpenRoot(r.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err = root.Remove(name); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// claim takes the oldest waiting request, or one whose worker disappeared.
func (r *LogRepo) claim(ctx context.Context) (*ent.LogDownload, error) {
	now := r.Now()
	row, err := r.client.LogDownload.Query().Where(logdownload.ExpiresAtGT(now), logdownload.Or(
		logdownload.StatusEQ(logdownload.StatusPENDING),
		logdownload.And(logdownload.StatusEQ(logdownload.StatusRUNNING), logdownload.LeaseUntilLT(now)),
	)).Order(ent.Asc(logdownload.FieldID)).First(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// The attempt count guards against two workers taking the same row.
	update := r.client.LogDownload.Update().Where(logdownload.IDEQ(row.ID), logdownload.AttemptsEQ(row.Attempts))
	if row.Attempts >= biz.LogDownloadAttempts {
		_, err = update.SetStatus(logdownload.StatusFAILED).SetErrorCode("GIVEN_UP").SetFinishedAt(now).Save(ctx)
		return nil, err
	}
	taken, err := update.SetStatus(logdownload.StatusRUNNING).AddAttempts(1).SetLeaseUntil(now.Add(logExportLease)).Save(ctx)
	if err != nil || taken == 0 {
		return nil, err
	}
	row.Attempts++
	return row, nil
}

func (r *LogRepo) build(ctx context.Context, row *ent.LogDownload) error {
	name, lines, size, truncated, err := r.write(ctx, row)
	// The result is recorded even when the run was cancelled.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	update := r.client.LogDownload.UpdateOneID(row.ID)
	if err == nil {
		return update.SetStatus(logdownload.StatusDONE).SetFileName(name).SetLineCount(lines).SetFileSize(size).
			SetTruncated(truncated).SetErrorCode("").SetFinishedAt(r.Now()).Exec(finish)
	}
	unavailable(ctx, err)
	if row.Attempts >= biz.LogDownloadAttempts {
		return update.SetStatus(logdownload.StatusFAILED).SetErrorCode("EXPORT_FAILED").SetFinishedAt(r.Now()).Exec(finish)
	}
	return update.SetStatus(logdownload.StatusPENDING).SetErrorCode("EXPORT_FAILED").Exec(finish)
}

// write builds the gzip CSV under a temporary name and renames it when it is complete.
func (r *LogRepo) write(ctx context.Context, row *ent.LogDownload) (name string, lines, size uint64, truncated bool, err error) {
	if r.Store == nil {
		return "", 0, 0, false, errors.New("no log store is configured")
	}
	window := biz.StatWindow{From: row.FromTime, To: row.ToTime}
	viewer := biz.OverviewViewer{Scope: biz.PlatformScope()}
	if row.Portal == logdownload.PortalUSER {
		if viewer.Scope, err = biz.UserScope(row.UserID); err != nil {
			return "", 0, 0, false, err
		}
	}
	query, err := logQuery(viewer, row.Kind.String(), window, biz.LogConditions(row.Conditions), row.UserID)
	if err != nil {
		return "", 0, 0, false, err
	}
	if err = os.MkdirAll(r.Dir, 0o700); err != nil {
		return "", 0, 0, false, err
	}
	root, err := os.OpenRoot(r.Dir)
	if err != nil {
		return "", 0, 0, false, err
	}
	defer func() { _ = root.Close() }()
	name = strings.ToLower(rand.Text()) + ".csv.gz"
	// One temporary name per request, so an interrupted attempt is replaced by the next.
	temporary := "part-" + downloadFileName(row)
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", 0, 0, false, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, r.remove(temporary))
		}
	}()
	defer func() { _ = file.Close() }()
	compressed := gzip.NewWriter(file)
	// The byte order mark makes spreadsheet programs read UTF-8.
	if _, err = compressed.Write([]byte("\ufeff")); err != nil {
		return "", 0, 0, false, err
	}
	table := csv.NewWriter(compressed)
	columns := logColumns(row.Kind.String(), row.Portal == logdownload.PortalADMIN)
	record := make([]string, len(columns))
	for i, column := range columns {
		record[i] = column.title
	}
	if err = table.Write(record); err != nil {
		return "", 0, 0, false, err
	}
	limit := r.MaxLines
	if limit <= 0 {
		limit = biz.LogDownloadMaxLines
	}
	truncated, err = r.Store.EachLog(ctx, query, limit, func(line esx.Line) error {
		for i, column := range columns {
			record[i] = csvCell(line.Text(column.field))
		}
		lines++
		return table.Write(record)
	})
	if err != nil {
		return "", 0, 0, false, err
	}
	table.Flush()
	if err = errors.Join(table.Error(), compressed.Close(), file.Sync()); err != nil {
		return "", 0, 0, false, err
	}
	info, err := file.Stat()
	if err != nil {
		return "", 0, 0, false, err
	}
	if err = root.Rename(temporary, name); err != nil {
		return "", 0, 0, false, err
	}
	return name, lines, uint64(info.Size()), truncated, nil
}

// csvCell keeps a spreadsheet program from running what a visitor sent as a formula.
func csvCell(value string) string {
	if len(value) > 1 && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
		return "'" + value
	}
	return value
}

type logColumn struct{ field, title string }

// logColumns are the columns of a file; platform files also say whose and which node.
func logColumns(kind string, platform bool) []logColumn {
	visitor := []logColumn{{"client_ip", "客户端 IP"}, {"country", "国家"}, {"province", "省份"}, {"city", "城市"}, {"isp", "运营商"}}
	columns := []logColumn{{"@timestamp", "时间"}}
	switch kind {
	case biz.LogKindStream:
		columns = append(columns, visitor...)
		columns = append(columns, []logColumn{{"stream_id", "转发 ID"}, {"protocol", "协议"}, {"server_port", "端口"},
			{"bytes_sent", "发送字节"}, {"bytes_received", "接收字节"}, {"session_time", "会话秒数"}, {"upstream_addr", "源站地址"}}...)
	case biz.LogKindWAF:
		columns = append(columns, logColumn{"request_id", "请求 ID"})
		columns = append(columns, visitor[:2]...)
		columns = append(columns, []logColumn{{"site_id", "网站 ID"}, {"host", "域名"}, {"uri", "请求 URI"}, {"action", "动作"},
			{"module", "模块"}, {"library_id", "规则库"}, {"rule_id", "规则"}, {"attack_type", "攻击类型"}, {"location", "命中位置"}, {"snippet", "命中内容"}}...)
	default:
		columns = append(columns, logColumn{"request_id", "请求 ID"})
		columns = append(columns, visitor...)
		columns = append(columns, []logColumn{{"site_id", "网站 ID"}, {"method", "方法"}, {"scheme", "协议"}, {"host", "域名"}, {"server_port", "端口"},
			{"uri", "请求 URI"}, {"http_version", "HTTP 版本"}, {"status", "状态码"}, {"bytes_sent", "发送字节"}, {"request_length", "请求字节"},
			{"request_time", "耗时秒"}, {"cache_status", "缓存状态"}, {"referer", "Referer"}, {"user_agent", "User-Agent"},
			{"upstream_addr", "源站地址"}, {"upstream_status", "源站状态码"}, {"upstream_response_time", "源站耗时秒"},
			{"tls_protocol", "TLS 版本"}, {"tls_cipher", "加密套件"}, {"tls_fingerprint", "TLS 指纹"}, {"http_fingerprint", "HTTP 指纹"},
			{"blocked_by", "拦截来源"}, {"req_headers", "请求头"}, {"resp_headers", "响应头"}, {"req_body", "请求体"}}...)
	}
	if platform {
		columns = append(columns, []logColumn{{"user_id", "用户 ID"}, {"node_id", "节点 ID"}}...)
	}
	return columns
}
