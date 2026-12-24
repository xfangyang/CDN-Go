// Package esx owns the master's TLS-only telemetry projections; node/Filebeat keys
// never receive these privileges. / M3-06, §11。
package esx

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// NodeURL is the address handed to nodes; empty means they use URL. It lets the master
// reach Elasticsearch locally while nodes use the public address. / 节点访问地址。
type Config struct{ URL, NodeURL, CAFile, Username, Password string }
type Client struct {
	HTTP   *http.Client
	config Config
	mu     sync.Mutex
	ready  bool
}

func FromEnvironment() (*Client, error) {
	c := Config{URL: os.Getenv("CDN_MASTER_ES_URL"), CAFile: os.Getenv("CDN_MASTER_ES_CA_FILE"), Username: os.Getenv("CDN_MASTER_ES_USERNAME"), Password: os.Getenv("CDN_MASTER_ES_PASSWORD"), NodeURL: os.Getenv("CDN_MASTER_ES_NODE_URL")}
	if c.URL == "" {
		if c.CAFile != "" || c.Username != "" || c.Password != "" || c.NodeURL != "" {
			return nil, fmt.Errorf("ES_CONFIGURATION_INCOMPLETE")
		}
		return nil, nil
	}
	return New(c)
}

// validOrigin accepts an https origin without credentials, path or query.
func validOrigin(value string) bool {
	u, e := url.Parse(value)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}

func New(c Config) (*Client, error) {
	if !validOrigin(c.URL) || c.NodeURL != "" && !validOrigin(c.NodeURL) || c.Username == "" || c.Password == "" || strings.ContainsAny(c.Username, ":\r\n") {
		return nil, fmt.Errorf("ES_CONFIGURATION_INVALID")
	}
	raw, e := os.ReadFile(c.CAFile)
	if e != nil {
		return nil, fmt.Errorf("ES_CA_UNAVAILABLE: %w", e)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(raw) {
		return nil, fmt.Errorf("ES_CA_INVALID")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	c.URL = strings.TrimSuffix(c.URL, "/")
	return &Client{config: c, HTTP: &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) Close() {
	if c != nil && c.HTTP != nil {
		c.HTTP.CloseIdleConnections()
	}
}

type Failure struct{ Status int }

func (e *Failure) Error() string { return fmt.Sprintf("ES_REQUEST_FAILED_%d", e.Status) }
func (c *Client) request(ctx context.Context, method, path string, body any, out any) (err error) {
	var raw []byte
	contentType := "application/json"
	if data, ok := body.(ndjson); ok {
		raw = []byte(data)
		contentType = "application/x-ndjson"
	} else if body != nil {
		raw, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.config.URL+path, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("ES_REQUEST_INVALID")
	}
	req.SetBasicAuth(c.config.Username, c.config.Password)
	req.Header.Set("Content-Type", contentType)
	response, err := c.HTTP.Do(req)
	if err != nil {
		return &transportFailure{Cause: err}
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	data, err := io.ReadAll(io.LimitReader(response.Body, 4<<20+1))
	if err != nil {
		return fmt.Errorf("ES_RESPONSE_UNAVAILABLE")
	}
	if len(data) > 4<<20 {
		return fmt.Errorf("ES_RESPONSE_TOO_LARGE")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return &Failure{Status: response.StatusCode}
	}
	if out != nil && json.Unmarshal(data, out) != nil {
		return fmt.Errorf("ES_RESPONSE_INVALID")
	}
	return nil
}

type transportFailure struct{ Cause error }

func (*transportFailure) Error() string   { return "ES_TRANSPORT_FAILED" }
func (e *transportFailure) Unwrap() error { return e.Cause }

func status(err error, code int) bool { var f *Failure; return errors.As(err, &f) && f.Status == code }
func validStream(stream string) bool {
	return stream == "cdn-stat-minute" || stream == "cdn-node-metric"
}
func validIndex(stream, index string) bool {
	return validStream(stream) && strings.HasPrefix(index, ".ds-"+stream+"-") && len(index) < 256 && !strings.ContainsAny(index, "/?#%\\\r\n")
}

// WriteIndex uses ES metadata, never derives a backing name from a date/generation.
func (c *Client) WriteIndex(ctx context.Context, stream string) (string, error) {
	if !validStream(stream) {
		return "", fmt.Errorf("ES_STREAM_INVALID")
	}
	var result struct {
		DataStreams []struct {
			Name    string `json:"name"`
			Indices []struct {
				Name string `json:"index_name"`
			} `json:"indices"`
		} `json:"data_streams"`
	}
	if e := c.request(ctx, "GET", "/_data_stream/"+stream, nil, &result); e != nil {
		return "", e
	}
	if len(result.DataStreams) != 1 || result.DataStreams[0].Name != stream || len(result.DataStreams[0].Indices) == 0 {
		return "", fmt.Errorf("ES_DATA_STREAM_INVALID")
	}
	index := result.DataStreams[0].Indices[len(result.DataStreams[0].Indices)-1].Name
	if !validIndex(stream, index) {
		return "", fmt.Errorf("ES_BACKING_INDEX_INVALID")
	}
	return index, nil
}

// Write appends an immutable PG revision. TSDS dimensions (document_id,revision)
// plus timestamp make exact retries unique even across rollover. Consumers MUST
// use LatestPage rather than summing physical historical revisions. / R-USE-01。
type ndjson []byte

func (c *Client) Write(ctx context.Context, stream, id string, revision int64, raw []byte) error {
	if !validStream(stream) || len(id) != 64 || strings.Trim(id, "0123456789abcdef") != "" || revision < 1 || !json.Valid(raw) {
		return fmt.Errorf("ES_DOCUMENT_INVALID")
	}
	var doc map[string]json.RawMessage
	if e := json.Unmarshal(raw, &doc); e != nil {
		return fmt.Errorf("ES_DOCUMENT_INVALID")
	}
	if len(doc["@timestamp"]) == 0 {
		return fmt.Errorf("ES_TIMESTAMP_REQUIRED")
	}
	rev, _ := json.Marshal(revision)
	doc["revision"] = rev
	key, _ := json.Marshal(id)
	doc["document_id"] = key
	header, _ := json.Marshal(map[string]any{"create": map[string]any{"_index": stream}})
	document, e := json.Marshal(doc)
	if e != nil {
		return e
	}
	body := append(append(append(header, '\n'), document...), '\n')
	var result struct {
		Items []map[string]struct {
			Status int    `json:"status"`
			Index  string `json:"_index"`
			ID     string `json:"_id"`
			Error  struct {
				Type string `json:"type"`
			} `json:"error"`
		} `json:"items"`
	}
	if e = c.request(ctx, "POST", "/_bulk?refresh=wait_for&timeout=5s", ndjson(body), &result); e != nil {
		return e
	}
	if len(result.Items) != 1 {
		return fmt.Errorf("ES_BULK_RESPONSE_INVALID")
	}
	item, ok := result.Items[0]["create"]
	if !ok {
		return fmt.Errorf("ES_BULK_RESPONSE_INVALID")
	}
	if item.Status == 409 && item.Error.Type != "version_conflict_engine_exception" {
		return &Failure{Status: 409}
	}
	if item.Status != 201 && item.Status != 409 {
		return &Failure{Status: item.Status}
	}
	if !validIndex(stream, item.Index) || item.ID == "" {
		return fmt.Errorf("ES_BULK_IDENTITY_INVALID")
	}
	return nil
}
