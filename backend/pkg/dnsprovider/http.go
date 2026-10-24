package dnsprovider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxResponseBytes = 8 << 20
const maxPages = 10000 // A broken/repeating paginator fails instead of looping forever.

type wire struct {
	provider string
	client   *http.Client
	now      func() time.Time
}

func (w *wire) request(ctx context.Context, op, method, endpoint, contentType string, body []byte, headers http.Header, mutation bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, failure(w.provider, op, Invalid, "REQUEST")
	}
	if req.URL.Scheme != "https" || req.URL.User != nil {
		return nil, failure(w.provider, op, Invalid, "HTTPS_REQUIRED")
	}
	req.Header = headers.Clone()
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "CDN-Go/dnsprovider")
	}
	resp, err := w.client.Do(req)
	if err != nil {
		e := failure(w.provider, op, Transport, "REQUEST_FAILED")
		e.Retryable, e.Uncertain, e.cause = true, mutation, err
		return nil, e
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(raw) > maxResponseBytes {
		e := failure(w.provider, op, Protocol, "RESPONSE_READ")
		e.Uncertain = mutation
		return nil, e
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		kind := Remote
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			kind = Unauthorized
		case http.StatusNotFound:
			kind = NotFound
		case http.StatusConflict:
			kind = Conflict
		case http.StatusTooManyRequests:
			kind = RateLimited
		}
		e := failure(w.provider, op, kind, "HTTP_"+strconv.Itoa(resp.StatusCode))
		// Native APIs sometimes return an invalid key as HTTP 404 or 400.
		// Retain the safe classification without returning their echoed message.
		var native struct {
			Code   string `json:"Code"`
			Errors []struct {
				Code int `json:"code"`
			} `json:"errors"`
		}
		if json.Unmarshal(raw, &native) == nil {
			if native.Code != "" {
				e = apiError(w.provider, op, native.Code)
			}
			if w.provider == "cloudflare" {
				for _, item := range native.Errors {
					if item.Code == 6003 || item.Code == 10000 || item.Code == 9109 {
						e = failure(w.provider, op, Unauthorized, "AUTHORIZATION")
					}
				}
			}
		}
		e.HTTPStatus = resp.StatusCode
		e.Retryable = e.Retryable || resp.StatusCode == 429 || resp.StatusCode >= 500
		e.Uncertain = mutation && (resp.StatusCode >= 500 || resp.StatusCode >= 300 && resp.StatusCode < 400)
		return nil, e
	}
	return raw, nil
}

func decode(provider, op string, raw []byte, dst any, mutation bool) error {
	if err := json.Unmarshal(raw, dst); err != nil {
		e := failure(provider, op, Protocol, "JSON_RESPONSE")
		e.Uncertain = mutation
		return e
	}
	return nil
}

func sha256Hex(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
func hmac256(key []byte, s string) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(s))
	return h.Sum(nil)
}
func percent(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// number accepts native JSON numbers and strings without float64 rounding.
type number string

func (n *number) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		*n = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if _, err := strconv.ParseInt(s, 10, 64); err != nil {
			if _, err = strconv.ParseUint(s, 10, 64); err != nil {
				return failure("", "Decode", Protocol, "INTEGER")
			}
		}
		*n = number(s)
		return nil
	}
	var v json.Number
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if _, err := strconv.ParseInt(v.String(), 10, 64); err != nil {
		if _, err = strconv.ParseUint(v.String(), 10, 64); err != nil {
			return failure("", "Decode", Protocol, "INTEGER")
		}
	}
	*n = number(v.String())
	return nil
}
