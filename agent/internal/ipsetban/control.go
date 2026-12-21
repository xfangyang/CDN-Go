package ipsetban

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
)

const maxResponseBytes = 1 << 20

// Event is one ban the node queued.
type Event struct {
	Network string `json:"network"`
	Seconds int    `json:"seconds"`
	Site    string `json:"site"`
	Rule    string `json:"rule"`
	At      int64  `json:"at"`
	// IP is the address the client used; Kernel asks for the ban to be installed in the kernel set too. / M7-07
	IP     string `json:"ip"`
	Kernel bool   `json:"kernel"`
}

// Control is the Agent's side of the node's local firewall control (`mh.sock`, `/firewall`).
type Control struct{ Directory string }

type result struct {
	Error    string                    `json:"error"`
	Bans     jsonList[Event]           `json:"bans"`
	Unbanned bool                      `json:"unbanned"`
	Crawlers jsonList[CrawlerQuestion] `json:"crawlers"`
}

// jsonList reads a JSON array, and also the `{}` that an empty Lua table becomes in cjson: an older
// edge bundle answers an idle poll that way, and the Agent must not call that an invalid response.
type jsonList[T any] []T

func (l *jsonList[T]) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("{}")) || bytes.Equal(trimmed, []byte("null")) {
		*l = nil
		return nil
	}
	var items []T
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return err
	}
	*l = items
	return nil
}

func (c *Control) call(ctx context.Context, request map[string]any) (res result, err error) {
	info, e := os.Lstat(c.Directory)
	if e != nil {
		return res, fmt.Errorf("FIREWALL_CONTROL_UNAVAILABLE")
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 || info.Mode()&os.ModeSymlink != 0 {
		return res, fmt.Errorf("FIREWALL_SOCKET_DIRECTORY_UNSAFE")
	}
	path := filepath.Join(c.Directory, "mh.sock")
	if info, e = os.Lstat(path); e != nil || info.Mode()&os.ModeSocket == 0 {
		return res, fmt.Errorf("FIREWALL_CONTROL_UNAVAILABLE")
	}
	raw, e := json.Marshal(request)
	if e != nil {
		return res, e
	}
	conn, e := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if e != nil {
		return res, fmt.Errorf("FIREWALL_CONTROL_UNAVAILABLE")
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	deadline := time.Now().Add(5 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if e = conn.SetDeadline(deadline); e != nil {
		return res, e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", "http://unix/firewall", bytes.NewReader(raw))
	if e != nil {
		return res, e
	}
	req.Close = true
	req.Header.Set("Content-Type", "application/json")
	if e = req.Write(conn); e != nil {
		return res, fmt.Errorf("FIREWALL_CONTROL_WRITE_FAILED")
	}
	response, e := http.ReadResponse(bufio.NewReader(conn), req)
	if e != nil {
		return res, fmt.Errorf("FIREWALL_CONTROL_READ_FAILED")
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	if response.StatusCode != http.StatusOK {
		return res, fmt.Errorf("FIREWALL_CONTROL_HTTP_%d", response.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if e != nil || len(data) > maxResponseBytes || json.Unmarshal(data, &res) != nil {
		return result{}, fmt.Errorf("FIREWALL_CONTROL_RESPONSE_INVALID")
	}
	if res.Error != "" {
		return result{}, fmt.Errorf("FIREWALL_CONTROL_REJECTED")
	}
	return res, nil
}

// DrainBans takes the queued bans off the node.
func (c *Control) DrainBans(ctx context.Context, limit int) ([]Event, error) {
	res, err := c.call(ctx, map[string]any{"operation": "drain_bans", "limit": limit})
	return []Event(res.Bans), err
}

// Unban lifts a ban on the node's own table.
func (c *Control) Unban(ctx context.Context, site, ip string) error {
	_, err := c.call(ctx, map[string]any{"operation": "unban", "site": site, "ip": ip})
	return err
}

// CrawlerQuestion is an address the node saw claiming to be a search engine crawler.
type CrawlerQuestion struct {
	Engine string `json:"engine"`
	IP     string `json:"ip"`
}

// DrainCrawlers takes the waiting crawler questions off the node. / R-CC-08
func (c *Control) DrainCrawlers(ctx context.Context, limit int) ([]CrawlerQuestion, error) {
	res, err := c.call(ctx, map[string]any{"operation": "drain_crawlers", "limit": limit})
	return []CrawlerQuestion(res.Crawlers), err
}

// CrawlerResult hands the node the answer for one address; the node keeps it for 24 hours.
func (c *Control) CrawlerResult(ctx context.Context, engine, ip string, verified bool) error {
	_, err := c.call(ctx, map[string]any{"operation": "crawler_result", "engine": engine, "ip": ip, "verified": verified})
	return err
}
