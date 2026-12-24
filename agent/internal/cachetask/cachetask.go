// Package cachetask runs purge and preload node tasks. / R-CACHE-03
package cachetask

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Task types match the master's node task types.
const (
	PurgeURL   = "PURGE_URL"
	PurgeDir   = "PURGE_DIR"
	PreloadURL = "PRELOAD_URL"
)

// Payload is the master's CacheTaskPayload.
type Payload struct {
	CacheTaskID uint64   `json:"cache_task_id"`
	URLs        []string `json:"urls"`
}

// ErrInvalid marks a payload the agent will not act on.
var ErrInvalid = errors.New("CACHE_TASK_INVALID")

// Decode parses and checks a payload: every entry must be an absolute http(s) URL.
func Decode(raw []byte) (Payload, error) {
	var p Payload
	if err := json.Unmarshal(raw, &p); err != nil || len(p.URLs) == 0 {
		return Payload{}, ErrInvalid
	}
	for _, s := range p.URLs {
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return Payload{}, ErrInvalid
		}
	}
	return p, nil
}

var sliceSuffix = regexp.MustCompile(`^bytes=[0-9]+-[0-9]+$`)

// cacheKey is the decoded proxy_cache_key written by cdn.cache.key: site id,
// rule index, scheme, host, port and request URI, each framed as "len:value".
type cacheKey struct {
	Host, URI string
}

func parseKey(s string) (cacheKey, bool) {
	var values []string
	for len(s) > 0 {
		// A sliced object's key ends with its byte range; every slice of a URL goes together.
		if len(values) == 6 && sliceSuffix.MatchString(s) {
			break
		}
		colon := strings.IndexByte(s, ':')
		if colon <= 0 {
			return cacheKey{}, false
		}
		n, err := strconv.Atoi(s[:colon])
		if err != nil || n < 0 || colon+1+n > len(s) {
			return cacheKey{}, false
		}
		values = append(values, s[colon+1:colon+1+n])
		s = s[colon+1+n:]
	}
	if len(values) != 6 {
		return cacheKey{}, false
	}
	return cacheKey{Host: strings.ToLower(values[3]), URI: values[5]}, true
}

// readKey extracts the "KEY: " line nginx writes after the binary header.
func readKey(path string) (key string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	head := make([]byte, 8192)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}
	head = head[:n]
	at := bytes.Index(head, []byte("\nKEY: "))
	if at < 0 {
		return "", nil
	}
	line, _, _ := bufio.NewReader(bytes.NewReader(head[at+6:])).ReadLine()
	return string(line), nil
}

type target struct {
	host, uri, path string
}

func targets(urls []string) []target {
	out := make([]target, 0, len(urls))
	for _, s := range urls {
		u, err := url.Parse(s)
		if err != nil {
			continue
		}
		out = append(out, target{host: strings.ToLower(u.Hostname()), uri: u.RequestURI(), path: u.EscapedPath()})
	}
	return out
}

// matches decides whether a cached object belongs to a purge target. A URL
// target also removes the query-less object a rule that ignores the query
// would have stored; scheme and listener port are not part of the match, so
// HTTP and HTTPS copies go together.
func matches(kind string, k cacheKey, ts []target) bool {
	for _, t := range ts {
		if k.Host != t.host {
			continue
		}
		switch kind {
		case PurgeDir:
			if strings.HasPrefix(k.URI, t.path) {
				return true
			}
		case PurgeURL:
			if k.URI == t.uri || k.URI == t.path {
				return true
			}
		}
	}
	return false
}

// Purge removes every cached object under dir that matches. nginx treats a
// missing file as a miss and fetches again. It returns how many were removed.
func Purge(ctx context.Context, dir, kind string, urls []string) (int, error) {
	if dir == "" || (kind != PurgeURL && kind != PurgeDir) {
		return 0, ErrInvalid
	}
	ts := targets(urls)
	removed := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if !d.Type().IsRegular() {
			return nil
		}
		raw, err := readKey(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		k, ok := parseKey(raw)
		if !ok || !matches(kind, k, ts) {
			return nil
		}
		if err = os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		removed++
		return nil
	})
	return removed, err
}

// Preloader requests each URL once from this node's own listeners so the
// response is fetched from the origin and cached.
type Preloader struct {
	// Address is the local address nginx listens on; empty means 127.0.0.1.
	Address string
	Timeout time.Duration
}

func (p Preloader) client(host string) *http.Client {
	local := p.Address
	if local == "" {
		local = "127.0.0.1"
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				_, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(local, port))
			},
			// The connection goes to this node's own listener, never the network,
			// and a site may still be waiting for its certificate.
			TLSClientConfig: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}, //nolint:gosec // loopback to this node's own listener
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Preload fetches every URL and fails on the first transport error or
// response status of 400 and above.
func (p Preloader) Preload(ctx context.Context, urls []string) error {
	for _, s := range urls {
		u, err := url.Parse(s)
		if err != nil {
			return ErrInvalid
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s, nil)
		if err != nil {
			return ErrInvalid
		}
		req.Header.Set("User-Agent", "cdn-go-preload")
		resp, err := p.client(u.Hostname()).Do(req)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(io.Discard, resp.Body)
		closeErr := resp.Body.Close()
		if resp.StatusCode >= 400 {
			return errors.New("CACHE_PRELOAD_STATUS_" + strconv.Itoa(resp.StatusCode))
		}
		if err = errors.Join(copyErr, closeErr); err != nil {
			return err
		}
	}
	return nil
}
