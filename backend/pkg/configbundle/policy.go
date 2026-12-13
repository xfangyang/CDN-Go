package configbundle

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// U-043: these are the typed Lua routing contracts. Domain CRUD/origins remain M6.
// Bundle v1 continues to require real empty production sites/streams until that integration.
type LogOptions struct {
	RequestHeaders      bool `json:"request_headers"`
	ResponseHeaders     bool `json:"response_headers"`
	RequestBody         bool `json:"request_body"`
	RequestBodyLimitKiB int  `json:"request_body_limit_kib"`
}

func (v *LogOptions) UnmarshalJSON(raw []byte) error {
	type options LogOptions
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return ErrInvalid
	}
	for k, value := range fields {
		if bytes.Equal(value, []byte("null")) {
			return ErrInvalid
		}
		if k == "request_body_limit_kib" && (len(value) == 0 || value[0] < '1' || value[0] > '9') {
			return ErrInvalid
		}
	}
	value := options{RequestBodyLimitKiB: 4}
	if strict(raw, &value) != nil || value.RequestBodyLimitKiB < 1 || value.RequestBodyLimitKiB > 64 {
		return ErrInvalid
	}
	*v = LogOptions(value)
	return nil
}
func (v LogOptions) Validate() error {
	if v.RequestBodyLimitKiB < 1 || v.RequestBodyLimitKiB > 64 {
		return ErrInvalid
	}
	return nil
}

type SitePolicy struct {
	ID             string     `json:"id"`
	UserID         string     `json:"user_id"`
	UserPackageID  string     `json:"user_package_id"`
	Hosts          []string   `json:"hosts"`
	HTTPPorts      []int      `json:"http_ports"`
	HTTPSPorts     []int      `json:"https_ports"`
	DisableReasons []string   `json:"disable_reasons"`
	LogOptions     LogOptions `json:"log_options"`
}
type StreamListen struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}
type StreamPolicy struct {
	ID            string         `json:"id"`
	UserID        string         `json:"user_id"`
	UserPackageID string         `json:"user_package_id"`
	Listens       []StreamListen `json:"listens"`
	Disabled      bool           `json:"disabled"`
}

var hostname = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func validHost(s string) bool {
	s = strings.TrimPrefix(s, "*.")
	if len(s) > 253 || net.ParseIP(s) != nil || !strings.Contains(s, ".") {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if !hostname.MatchString(part) {
			return false
		}
	}
	return true
}

// Reject duplicate keys and explicit null before decoding scalar Go zero values.
func tokens(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil || token == nil {
		return ErrInvalid
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	for d.More() {
		if delim == '{' {
			key, e := d.Token()
			if e != nil {
				return ErrInvalid
			}
			name, valid := key.(string)
			if !valid || seen[name] {
				return ErrInvalid
			}
			seen[name] = true
		}
		if tokens(d) != nil {
			return ErrInvalid
		}
	}
	_, err = d.Token()
	return err
}
func strict(raw []byte, into any) error {
	scan := json.NewDecoder(bytes.NewReader(raw))
	if !utf8.Valid(raw) || tokens(scan) != nil {
		return ErrInvalid
	}

	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(into) != nil {
		return ErrInvalid
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return ErrInvalid
	}
	return nil
}
func ParseSite(raw []byte) (SitePolicy, error) {
	v := SitePolicy{LogOptions: LogOptions{RequestBodyLimitKiB: 4}}
	if strict(raw, &v) != nil || !validID(v.ID) || !validID(v.UserID) || !validID(v.UserPackageID) || len(v.Hosts) == 0 || v.DisableReasons == nil || v.LogOptions.Validate() != nil {
		return SitePolicy{}, ErrInvalid
	}
	seen := map[string]bool{}
	for _, host := range v.Hosts {
		if !validHost(host) || seen[host] {
			return SitePolicy{}, ErrInvalid
		}
		seen[host] = true
	}
	ports := map[int]bool{}
	for _, list := range [][]int{v.HTTPPorts, v.HTTPSPorts} {
		if list == nil {
			return SitePolicy{}, ErrInvalid
		}
		for _, p := range list {
			if p < 1 || p > 65535 || ports[p] {
				return SitePolicy{}, ErrInvalid
			}
			ports[p] = true
		}
	}
	if len(ports) == 0 {
		return SitePolicy{}, ErrInvalid
	}
	reasons := map[string]bool{}
	for _, r := range v.DisableReasons {
		if reasons[r] {
			return SitePolicy{}, ErrInvalid
		}
		switch r {
		case "ADMIN_LOCK", "PACKAGE_EXPIRED", "TRAFFIC_EXHAUSTED", "ARREARS", "USER":
		default:
			return SitePolicy{}, ErrInvalid
		}
		reasons[r] = true
	}
	return v, nil
}
func ParseStream(raw []byte) (StreamPolicy, error) {
	var v StreamPolicy
	if strict(raw, &v) != nil {
		return StreamPolicy{}, ErrInvalid
	}
	return v.validate()
}

func (v StreamPolicy) validate() (StreamPolicy, error) {
	if !validID(v.ID) || !validID(v.UserID) || !validID(v.UserPackageID) || len(v.Listens) == 0 {
		return StreamPolicy{}, ErrInvalid
	}
	seen := map[string]bool{}
	for _, l := range v.Listens {
		k := l.Protocol + strconv.Itoa(l.Port)
		if l.Port < 1 || l.Port > 65535 || (l.Protocol != "TCP" && l.Protocol != "UDP") || seen[k] {
			return StreamPolicy{}, ErrInvalid
		}
		seen[k] = true
	}
	return v, nil
}

// Empty strings explicitly select the embedded page rather than inheriting. / U-043.
var PageNames = []string{"ban", "400", "403", "waf", "502", "504", "traffic_exhausted", "package_expired", "site_locked", "domain_not_configured", "node_ip", "connection_limit"}

func ValidateErrorPages(pages map[string]string) error {
	for name, html := range pages {
		found := false
		for _, key := range PageNames {
			if name == key {
				found = true
				break
			}
		}
		if !found || len(html) > 262144 || !utf8.ValidString(html) {
			return ErrInvalid
		}
	}
	return nil
}
func MergeErrorPages(layers ...map[string]string) (map[string]string, error) {
	result := map[string]string{}
	for _, layer := range layers {
		if ValidateErrorPages(layer) != nil {
			return nil, ErrInvalid
		}
		for k, v := range layer {
			result[k] = v
		}
	}
	return result, nil
}
