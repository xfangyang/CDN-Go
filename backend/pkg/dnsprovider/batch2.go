package dnsprovider

// M7-12 second batch (DNSLA, 51DNS, JD Cloud, DNS.COM): shared helpers.

import (
	"bytes"
	"context"
	"crypto/md5" // #nosec G501 -- 51DNS and DNS.COM define MD5 as their request signature.
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// flexID reads a native identifier or count that a vendor sends either as a
// JSON string or as a JSON number, without float64 rounding.
type flexID string

func (n *flexID) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case bytes.Equal(b, []byte("null")):
		*n = ""
	case len(b) > 0 && b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*n = flexID(s)
	default:
		var v json.Number
		if err := json.Unmarshal(b, &v); err != nil {
			return failure("", "Decode", Protocol, "IDENTIFIER")
		}
		*n = flexID(v.String())
	}
	return nil
}
func (n flexID) String() string { return string(n) }
func (n flexID) int() int64 {
	v, _ := strconv.ParseInt(string(n), 10, 64)
	return v
}

// chineseLine maps the vendors' top-level Chinese line labels. Province
// labels are deliberately not here: under an operator the same label means an
// operator-specific line, not the geographic province (R-LINE-04).
func chineseLine(name string) string {
	switch strings.TrimSpace(name) {
	case "默认", "默认线路", "Default", "default":
		return "DEFAULT"
	case "电信", "中国电信":
		return "CN_TELECOM"
	case "联通", "中国联通":
		return "CN_UNICOM"
	case "移动", "中国移动":
		return "CN_MOBILE"
	case "教育网":
		return "CN_EDU"
	case "国内", "境内", "中国大陆":
		return "CN"
	case "海外", "境外", "国外":
		return "OVERSEAS"
	}
	return ""
}

// md5Wire is the request shape shared by 51DNS and DNS.COM: every call is a
// POST with a JSON object holding the business parameters, the API key, a Unix
// timestamp and an MD5 signature of the sorted "k=v&..." string plus the secret.
type md5Wire struct {
	w         *wire
	base      string
	keyField  string
	signField string
	key       string
	secret    string
	// classify maps a vendor code to a safe error kind and fixed code word.
	classify func(code int64) (ErrorKind, string)
}

func (m *md5Wire) sign(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k + "=" + params[k])
	}
	b.WriteString(m.secret)
	sum := md5.Sum([]byte(b.String())) // #nosec G401
	return hex.EncodeToString(sum[:])
}

func (m *md5Wire) call(ctx context.Context, op, path string, params map[string]string, mutation bool) (json.RawMessage, error) {
	body := make(map[string]string, len(params)+3)
	for k, v := range params {
		body[k] = v
	}
	body[m.keyField] = m.key
	body["timestamp"] = strconv.FormatInt(m.w.now().UTC().Unix(), 10)
	body[m.signField] = m.sign(body)
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, failure(m.w.provider, op, Invalid, "REQUEST_BODY")
	}
	headers := http.Header{"Accept": {"application/json"}}
	out, err := m.w.request(ctx, op, http.MethodPost, m.base+path, "application/json", raw, headers, mutation)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Code    *flexID         `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err = decode(m.w.provider, op, out, &envelope, mutation); err != nil {
		return nil, err
	}
	if envelope.Code == nil {
		e := failure(m.w.provider, op, Protocol, "CODE_MISSING")
		e.Uncertain = mutation
		return nil, e
	}
	if code := envelope.Code.int(); code != 0 || envelope.Code.String() != "0" {
		kind, word := m.classify(code)
		e := failure(m.w.provider, op, kind, word)
		e.Retryable = kind == RateLimited
		return nil, e
	}
	return envelope.Data, nil
}

// objectOrFirst decodes the one record of a response that vendors document as
// either an object, a one-element array or an object wrapping either in "data".
func objectOrFirst(raw json.RawMessage, dst any) error {
	raw = bytes.TrimSpace(raw)
	for depth := 0; depth < 3; depth++ {
		switch {
		case len(raw) == 0 || bytes.Equal(raw, []byte("null")):
			return failure("", "Decode", Protocol, "RECORD_MISSING")
		case raw[0] == '[':
			var rows []json.RawMessage
			if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != 1 {
				return failure("", "Decode", Protocol, "RECORD_COUNT")
			}
			raw = bytes.TrimSpace(rows[0])
		default:
			var probe map[string]json.RawMessage
			if err := json.Unmarshal(raw, &probe); err != nil {
				return failure("", "Decode", Protocol, "RECORD_SHAPE")
			}
			if inner, ok := probe["data"]; ok {
				raw = bytes.TrimSpace(inner)
				continue
			}
			return json.Unmarshal(raw, dst)
		}
	}
	return failure("", "Decode", Protocol, "RECORD_SHAPE")
}

func ptrWeight(v int64) *int64 { return &v }

func nativeWeightOK(w *int64, lo, hi int64) bool { return w == nil || *w >= lo && *w <= hi }

func weighted(typ string) bool { return typ == "A" || typ == "AAAA" || typ == "CNAME" }
