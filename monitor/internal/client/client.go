package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/monitor/internal/config"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/monitorproto"
	"google.golang.org/protobuf/proto"
)

type Failure struct{ Status int }

func (f *Failure) Error() string { return fmt.Sprintf("MONITOR_HTTP_%d", f.Status) }

type Client struct {
	HTTP       *http.Client
	BaseURL    string
	PointID    uint64
	Credential []byte
	Now        func() time.Time
	runtime    atomic.Pointer[pb.RuntimeParameters]
}

func NewHTTP(c config.Config) (*http.Client, error) {
	if e := c.Validate(); e != nil {
		return nil, e
	}
	raw, e := crypto.ReadPrivateFile(c.CAFile, 1<<20)
	if e != nil {
		return nil, e
	}
	defer clear(raw)
	b, rest := pem.Decode(raw)
	if b == nil || b.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("MONITOR_CA_INVALID")
	}
	cert, e := x509.ParseCertificate(b.Bytes)
	if e != nil || !cert.IsCA || !cert.BasicConstraintsValid || cert.KeyUsage&x509.KeyUsageCertSign == 0 {
		return nil, errors.New("MONITOR_CA_INVALID")
	}
	h := sha256.Sum256(cert.Raw)
	if hex.EncodeToString(h[:]) != c.CASHA256 {
		return nil, errors.New("MONITOR_CA_FINGERPRINT_MISMATCH")
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	transport := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, MaxResponseHeaderBytes: 64 << 10}
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("MONITOR_REDIRECT_REJECTED") }}, nil
}
func (c *Client) SetRuntime(r *pb.RuntimeParameters) error {
	if e := monitorproto.ValidateRuntime(r); e != nil {
		return e
	}
	c.runtime.Store(proto.Clone(r).(*pb.RuntimeParameters))
	return nil
}
func (c *Client) Runtime() *pb.RuntimeParameters {
	r := c.runtime.Load()
	if r == nil {
		return nil
	}
	return proto.Clone(r).(*pb.RuntimeParameters)
}
func (c *Client) JSON(ctx context.Context, method, path string, input, output proto.Message, token string) (err error) {
	runtime := c.runtime.Load()
	if runtime == nil {
		return monitorproto.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(runtime.RequestTimeoutMs)*time.Millisecond)
	defer cancel()
	if !strings.HasPrefix(path, "/monitor/v1/") || strings.ContainsAny(path, "?#\r\n") {
		return monitorproto.ErrInvalid
	}
	u, e := url.Parse(strings.TrimSuffix(c.BaseURL, "/") + path)
	if e != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.EscapedPath() != path {
		return monitorproto.ErrInvalid
	}
	var raw []byte
	if input != nil {
		raw, e = monitorproto.Encode(input)
		if e != nil {
			return e
		}
		defer clear(raw)
	}
	req, e := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(raw))
	if e != nil {
		return e
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		if !monitorproto.ValidToken(token) {
			return monitorproto.ErrInvalid
		}
		if path != "/monitor/v1/register" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	} else {
		nonce, e := monitorproto.NewNonce()
		if e != nil {
			return e
		}
		stamp := strconv.FormatInt(c.Now().Unix(), 10)
		sig, e := monitorproto.Sign(monitorproto.Request{Method: method, Path: path, PointID: c.PointID, Timestamp: stamp, Nonce: nonce, Body: raw}, c.Credential)
		if e != nil {
			return e
		}
		req.Header.Set(monitorproto.HeaderPointID, strconv.FormatUint(c.PointID, 10))
		req.Header.Set(monitorproto.HeaderTimestamp, stamp)
		req.Header.Set(monitorproto.HeaderNonce, nonce)
		req.Header.Set(monitorproto.HeaderSignature, sig)
	}
	reply, e := c.HTTP.Do(req)
	if e != nil {
		return errors.New("MONITOR_TRANSPORT_FAILED")
	}
	defer func() { err = errors.Join(err, reply.Body.Close()) }()
	response, e := io.ReadAll(io.LimitReader(reply.Body, monitorproto.MaxBodyBytes+1))
	if e != nil {
		return errors.New("MONITOR_RESPONSE_READ_FAILED")
	}
	defer clear(response)
	if reply.StatusCode != http.StatusOK {
		return &Failure{Status: reply.StatusCode}
	}
	if len(response) > monitorproto.MaxBodyBytes {
		return errors.New("MONITOR_RESPONSE_TOO_LARGE")
	}
	if output == nil {
		return nil
	}
	return monitorproto.Decode(response, output)
}
func (c *Client) Register(ctx context.Context, q *pb.RegisterRequest) (*pb.RegisterResponse, error) {
	r := new(pb.RegisterResponse)
	e := c.JSON(ctx, "POST", "/monitor/v1/register", q, r, q.InstallToken)
	return r, e
}
func (c *Client) Heartbeat(ctx context.Context, q *pb.HeartbeatRequest) (*pb.HeartbeatResponse, error) {
	r := new(pb.HeartbeatResponse)
	e := c.JSON(ctx, "POST", "/monitor/v1/heartbeat", q, r, "")
	return r, e
}
func (c *Client) Targets(ctx context.Context) (*pb.TargetsResponse, error) {
	r := new(pb.TargetsResponse)
	e := c.JSON(ctx, "GET", "/monitor/v1/targets", nil, r, "")
	return r, e
}
func (c *Client) Results(ctx context.Context, q *pb.ResultsRequest) (*pb.ResultsResponse, error) {
	r := new(pb.ResultsResponse)
	e := c.JSON(ctx, "POST", "/monitor/v1/results", q, r, "")
	return r, e
}
