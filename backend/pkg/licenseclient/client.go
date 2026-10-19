// Package licenseclient implements the master's outbound license protocol. / 主控授权客户端。
package licenseclient

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/licenseproto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Failure never includes response bodies, URLs, credentials or TLS secrets. / 错误只携带稳定原因。
type Failure struct {
	Reason  string
	Offline bool
	Cause   error
}

func (e *Failure) Error() string { return e.Reason }
func (e *Failure) Unwrap() error { return e.Cause }
func IsOffline(err error) bool   { var e *Failure; return errors.As(err, &e) && e.Offline }

type Client struct {
	address string
	http    *http.Client
	Key     ed25519.PublicKey
	Now     func() time.Time
}

func New(address string, timeout time.Duration, key ed25519.PublicKey, transport http.RoundTripper, insecureDevelopment bool) (*Client, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, &Failure{Reason: "LICENSE_URL_INVALID", Cause: err}
	}
	schemeAllowed := u.Scheme == "https" || allowHTTP && insecureDevelopment && u.Scheme == "http"
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" || !schemeAllowed {
		return nil, &Failure{Reason: "LICENSE_URL_INVALID"}
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{address: u.Scheme + "://" + u.Host, Key: bytes.Clone(key), Now: time.Now, http: &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) Activate(ctx context.Context, request *pb.ActivateRequest) (licenseproto.SignedGrant, error) {
	return c.send(ctx, "/license/client/v1/activate", request, "", nil)
}
func (c *Client) Check(ctx context.Context, deployment string, credential []byte, request *pb.CheckRequest) (licenseproto.SignedGrant, error) {
	return c.send(ctx, "/license/client/v1/check", request, deployment, credential)
}
func (c *Client) send(ctx context.Context, path string, message proto.Message, deployment string, credential []byte) (signed licenseproto.SignedGrant, err error) {
	if len(c.Key) != ed25519.PublicKeySize {
		return signed, &Failure{Reason: "LICENSE_KEY_NOT_CONFIGURED"}
	}
	raw, err := protojson.Marshal(message)
	if err != nil {
		return signed, err
	}
	defer clear(raw)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.address+path, bytes.NewReader(raw))
	if err != nil {
		return signed, &Failure{Reason: "LICENSE_REQUEST_INVALID"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	if deployment != "" {
		nonce, e := licenseproto.NewNonce()
		if e != nil {
			return signed, e
		}
		r := licenseproto.RequestSignature{Method: "POST", Path: path, Body: raw, Deployment: deployment, Timestamp: fmtTimestamp(c.Now()), Nonce: nonce}
		r.Signature, e = licenseproto.SignRequest(r, credential)
		if e != nil {
			return signed, e
		}
		req.Header.Set(licenseproto.HeaderDeployment, deployment)
		req.Header.Set(licenseproto.HeaderTimestamp, r.Timestamp)
		req.Header.Set(licenseproto.HeaderNonce, nonce)
		req.Header.Set(licenseproto.HeaderSignature, r.Signature)
	}
	response, e := c.http.Do(req)
	if e != nil {
		return signed, &Failure{Reason: "LICENSE_NETWORK_UNAVAILABLE", Offline: true, Cause: e}
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil && err == nil {
			err = &Failure{Reason: "LICENSE_RESPONSE_UNAVAILABLE", Offline: true, Cause: closeErr}
		}
	}()
	body, e := io.ReadAll(io.LimitReader(response.Body, licenseproto.MaxDocumentBytes+1))
	if e != nil {
		return signed, &Failure{Reason: "LICENSE_RESPONSE_UNAVAILABLE", Offline: true, Cause: e}
	}
	defer clear(body)
	if response.StatusCode >= 500 {
		return signed, &Failure{Reason: "LICENSE_SERVICE_UNAVAILABLE", Offline: true}
	}
	if response.StatusCode != http.StatusOK {
		var result struct {
			Reason string `json:"reason"`
		}
		if json.Unmarshal(body, &result) != nil {
			return signed, &Failure{Reason: "LICENSE_RESPONSE_INVALID"}
		}
		switch result.Reason {
		case "SUSPENDED", "REVOKED", "IP_MISMATCH", "MACHINE_MISMATCH", "EXPIRED", "BINDING_GENERATION_MISMATCH", "BINDING_NOT_FOUND", "LICENSE_SIGNATURE_INVALID", "INVALID_ACTIVATION_CODE", "DEPLOYMENT_ALREADY_BOUND", "ACTIVATION_CODE_INVALID", "ACTIVATION_CODE_EXPIRED":
			return signed, &Failure{Reason: result.Reason}
		}
		return signed, &Failure{Reason: "LICENSE_REQUEST_REJECTED"}
	}
	if len(body) > licenseproto.MaxDocumentBytes {
		return signed, &Failure{Reason: "LICENSE_RESPONSE_INVALID"}
	}
	signed, e = licenseproto.DecodeSignedGrant(body)
	if e != nil {
		return signed, &Failure{Reason: "LICENSE_RESPONSE_INVALID"}
	}
	if _, e = licenseproto.VerifyGrant(signed, c.Key); e != nil {
		return signed, &Failure{Reason: "LICENSE_SIGNATURE_INVALID"}
	}
	return signed, nil
}
func (c *Client) Close() { c.http.CloseIdleConnections() }
