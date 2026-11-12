package metering

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"cdn-go/agent/internal/spool"
	"cdn-go/pkg/usageproto"
)

const MaxSnapshotBytes = 64 << 20

type Source interface {
	Minutes(context.Context, string) ([]int64, error)
	Snapshot(context.Context, string, int64) ([]usageproto.Row, uint64, error)
	Release(context.Context, string, int64, uint64) error
}
type LocalSource struct{ Directory string }
type rpcResult struct {
	Error           string          `json:"error"`
	Minutes         json.RawMessage `json:"minutes"`
	Rows            json.RawMessage `json:"rows"`
	Revision        uint64          `json:"revision"`
	Released        bool            `json:"released"`
	Summary         spool.Summary   `json:"summary"`
	PackageActivity *packageReceipt `json:"package_activity"`
}

func (s *LocalSource) rpc(ctx context.Context, kind, operation string, minute int64, revision uint64) (result rpcResult, err error) {
	name := "mh.sock"
	if kind == "stream" {
		name = "ms.sock"
	} else if kind != "site" {
		return result, fmt.Errorf("USAGE_SOURCE_KIND_INVALID")
	}
	info, e := os.Lstat(s.Directory)
	if e != nil {
		return result, fmt.Errorf("USAGE_SOURCE_UNAVAILABLE")
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || info.Mode()&os.ModeSymlink != 0 {
		return result, fmt.Errorf("USAGE_SOCKET_DIRECTORY_UNSAFE")
	}
	path := filepath.Join(s.Directory, name)
	info, e = os.Lstat(path)
	if e != nil || info.Mode()&os.ModeSocket == 0 {
		return result, fmt.Errorf("USAGE_SOURCE_UNAVAILABLE")
	}
	raw, e := json.Marshal(map[string]any{"operation": operation, "minute": minute, "revision": revision})
	if e != nil {
		return result, e
	}
	conn, e := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if e != nil {
		return result, fmt.Errorf("USAGE_SOURCE_UNAVAILABLE")
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	deadline := time.Now().Add(5 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if e = conn.SetDeadline(deadline); e != nil {
		return result, e
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	var reader io.Reader = conn
	if kind == "site" {
		req, e := http.NewRequestWithContext(ctx, "POST", "http://unix/metering", bytes.NewReader(raw))
		if e != nil {
			return result, e
		}
		req.Close = true
		req.Header.Set("Content-Type", "application/json")
		if e = req.Write(conn); e != nil {
			return result, fmt.Errorf("USAGE_SOURCE_WRITE_FAILED")
		}
		response, e := http.ReadResponse(bufio.NewReader(conn), req)
		if e != nil {
			return result, fmt.Errorf("USAGE_SOURCE_READ_FAILED")
		}
		defer func() { err = errors.Join(err, response.Body.Close()) }()
		if response.StatusCode != 200 {
			return result, fmt.Errorf("USAGE_SOURCE_HTTP_%d", response.StatusCode)
		}
		reader = response.Body
	} else {
		if _, e = conn.Write(append(raw, '\n')); e != nil {
			return result, fmt.Errorf("USAGE_SOURCE_WRITE_FAILED")
		}
	}
	data, e := io.ReadAll(io.LimitReader(reader, MaxSnapshotBytes+1))
	if e != nil {
		return result, fmt.Errorf("USAGE_SOURCE_READ_FAILED")
	}
	if len(data) > MaxSnapshotBytes {
		return result, fmt.Errorf("USAGE_SNAPSHOT_TOO_LARGE")
	}
	if e = json.Unmarshal(data, &result); e != nil {
		return result, fmt.Errorf("USAGE_SOURCE_RESPONSE_INVALID")
	}
	if result.Error != "" {
		return result, fmt.Errorf("USAGE_SOURCE_REJECTED")
	} // Never log a remote body.
	return result, nil
}
func (s *LocalSource) Minutes(ctx context.Context, kind string) ([]int64, error) {
	r, e := s.rpc(ctx, kind, "minutes", 0, 0)
	if e != nil {
		return nil, e
	}
	var minutes []int64
	if bytes.Equal(r.Minutes, []byte("{}")) {
		return minutes, nil
	}
	if json.Unmarshal(r.Minutes, &minutes) != nil {
		return nil, fmt.Errorf("USAGE_SOURCE_MINUTES_INVALID")
	}
	return minutes, nil
}
func (s *LocalSource) Snapshot(ctx context.Context, kind string, minute int64) ([]usageproto.Row, uint64, error) {
	r, e := s.rpc(ctx, kind, "snapshot", minute, 0)
	if e != nil {
		return nil, 0, e
	}
	var rows []usageproto.Row
	if !bytes.Equal(r.Rows, []byte("{}")) && json.Unmarshal(r.Rows, &rows) != nil {
		return nil, 0, fmt.Errorf("USAGE_SOURCE_ROWS_INVALID")
	}
	if r.Revision > usageproto.MaxCounter {
		return nil, 0, fmt.Errorf("USAGE_REVISION_INVALID")
	}
	return rows, r.Revision, nil
}
func (s *LocalSource) Release(ctx context.Context, kind string, minute int64, revision uint64) error {
	r, e := s.rpc(ctx, kind, "release", minute, revision)
	if e != nil {
		return e
	}
	if !r.Released {
		return fmt.Errorf("USAGE_RELEASE_NOT_CONFIRMED")
	}
	return nil
}
func (s *LocalSource) ExpirySummary(ctx context.Context, kind string, minute int64) (spool.Summary, uint64, error) {
	r, e := s.rpc(ctx, kind, "expiry_summary", minute, 0)
	return r.Summary, r.Revision, e
}
