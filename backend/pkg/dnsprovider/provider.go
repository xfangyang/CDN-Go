package dnsprovider

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// Config is local construction data. Never serialize or log Credentials.
// Native endpoints are fixed; untrusted account input cannot choose a destination.
type Config struct {
	Provider     string
	Credentials  map[string]string `json:"-"`
	ContactEmail string            // Required for DNSPod token APIs' documented User-Agent.
	HTTPClient   *http.Client      `json:"-"`
}

func (c Config) String() string   { return "dnsprovider.Config{credentials:redacted}" }
func (c Config) GoString() string { return c.String() }

type native interface {
	capabilities() Capabilities
	verify(context.Context) error
	findZone(context.Context, string) (Zone, error)
	lines(context.Context, Zone) ([]Line, error)
	list(context.Context, Zone) ([]Record, error)
	get(context.Context, Zone, string) (Record, error)
	write(context.Context, Zone, Record, bool) (Record, error)
	remove(context.Context, Zone, string) error
}

type provider struct{ native }

func New(c Config) (Provider, error) {
	// Clone construction data: callers cannot change credentials between requests.
	credentials := make(map[string]string, len(c.Credentials))
	for k, v := range c.Credentials {
		credentials[k] = v
	}
	c.Credentials = credentials
	h := http.Client{Timeout: 20 * time.Second}
	if c.HTTPClient != nil {
		h = *c.HTTPClient
		if h.Timeout <= 0 {
			h.Timeout = 20 * time.Second
		}
	}
	// Credentials must not follow redirects, even within a provider's domain.
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	effectiveTransport := h.Transport
	if effectiveTransport == nil {
		effectiveTransport = http.DefaultTransport
	}
	if transport, ok := effectiveTransport.(*http.Transport); ok && transport.TLSClientConfig != nil && transport.TLSClientConfig.InsecureSkipVerify {
		return nil, failure("", "New", Invalid, "TLS_VERIFICATION_REQUIRED")
	}
	w := &wire{provider: c.Provider, client: &h, now: time.Now}
	var d native
	switch c.Provider {
	case "aliyun":
		if !has(c, "access_key_id", "access_key_secret") {
			return nil, failure(c.Provider, "New", Invalid, "CREDENTIALS")
		}
		d = &aliyun{w: w, key: credentials["access_key_id"], secret: credentials["access_key_secret"], token: credentials["security_token"]}
	case "dnspod":
		if has(c, "secret_id", "secret_key") && credentials["login_token"] == "" {
			d = &tencent{w: w, key: credentials["secret_id"], secret: credentials["secret_key"], token: credentials["session_token"]}
		} else if credentials["login_token"] != "" && credentials["secret_id"] == "" && credentials["secret_key"] == "" {
			d = &dnspodToken{w: w, token: credentials["login_token"], host: "dnsapi.cn", domestic: true}
		} else {
			return nil, failure(c.Provider, "New", Invalid, "CREDENTIALS")
		}
	case "dnspod_intl":
		if !has(c, "login_token") {
			return nil, failure(c.Provider, "New", Invalid, "CREDENTIALS")
		}
		d = &dnspodToken{w: w, token: credentials["login_token"], host: "api.dnspod.com"}
	case "huaweicloud":
		if !has(c, "access_key", "secret_key") {
			return nil, failure(c.Provider, "New", Invalid, "CREDENTIALS")
		}
		d = &huawei{w: w, key: credentials["access_key"], secret: credentials["secret_key"], token: credentials["security_token"]}
	case "cloudflare":
		if !has(c, "api_token") {
			return nil, failure(c.Provider, "New", Invalid, "CREDENTIALS")
		}
		d = &cloudflare{w: w, token: credentials["api_token"]}
	case "dnsla":
		if !has(c, "api_id", "api_secret") {
			return nil, failure(c.Provider, "New", Invalid, "CREDENTIALS")
		}
		d = &dnsla{w: w, id: credentials["api_id"], secret: credentials["api_secret"]}
	case "dns51":
		if !has(c, "api_key", "api_secret") {
			return nil, failure(c.Provider, "New", Invalid, "CREDENTIALS")
		}
		d = newDNS51(w, credentials["api_key"], credentials["api_secret"])
	case "dnscom":
		if !has(c, "api_key", "api_secret") {
			return nil, failure(c.Provider, "New", Invalid, "CREDENTIALS")
		}
		d = newDNSCom(w, credentials["api_key"], credentials["api_secret"])
	case "jdcloud":
		if !has(c, "access_key_id", "access_key_secret") {
			return nil, failure(c.Provider, "New", Invalid, "CREDENTIALS")
		}
		d = &jdcloud{w: w, key: credentials["access_key_id"], secret: credentials["access_key_secret"]}
	default:
		return nil, failure("", "New", Unsupported, "PROVIDER")
	}
	if token, ok := d.(*dnspodToken); ok {
		a, err := mail.ParseAddress(c.ContactEmail)
		if err != nil || a.Address != c.ContactEmail || strings.ContainsAny(c.ContactEmail, "\r\n") {
			return nil, failure(c.Provider, "New", Invalid, "CONTACT_EMAIL")
		}
		token.userAgent = "CDN-Go/1.0 (" + a.Address + ")"
	}
	return &provider{d}, nil
}

// Compile-time assertions keep the public contract stable for all constructors.
var _ Provider = (*provider)(nil)
var _ fmt.Stringer = Config{}

func has(c Config, keys ...string) bool {
	for _, k := range keys {
		if strings.TrimSpace(c.Credentials[k]) == "" {
			return false
		}
	}
	return true
}

func (p *provider) Capabilities() Capabilities                  { return p.capabilities() }
func (p *provider) VerifyCredentials(ctx context.Context) error { return p.verify(ctx) }

func (p *provider) FindZone(ctx context.Context, domain string) (Zone, error) {
	name, ok := dnsName(domain, false)
	if !ok {
		return Zone{}, p.fail("FindZone", Invalid, "DOMAIN")
	}
	z, err := p.findZone(ctx, name)
	if err != nil {
		return Zone{}, err
	}
	if !opaqueID(z.ID) || z.Name != name || z.Provider != p.capabilities().Provider {
		return Zone{}, p.fail("FindZone", Protocol, "ZONE_IDENTITY")
	}
	return z, nil
}

func (p *provider) zone(ctx context.Context, z Zone) (Zone, error) {
	if z.Provider != p.capabilities().Provider || !opaqueID(z.ID) {
		return Zone{}, p.fail("Zone", Invalid, "ZONE")
	}
	actual, err := p.FindZone(ctx, z.Name)
	if err != nil {
		return Zone{}, err
	}
	if actual.ID != z.ID {
		return Zone{}, p.fail("Zone", Conflict, "ZONE_IDENTITY")
	}
	return actual, nil
}

func (p *provider) Lines(ctx context.Context, z Zone) ([]Line, error) {
	z, err := p.zone(ctx, z)
	if err != nil {
		return nil, err
	}
	return p.lines(ctx, z)
}

func (p *provider) ListRecords(ctx context.Context, z Zone, filter RecordFilter) ([]Record, error) {
	z, err := p.zone(ctx, z)
	if err != nil {
		return nil, err
	}
	if filter.Name != "" {
		var ok bool
		filter.Name, ok = dnsName(filter.Name, true)
		if !ok || !inZone(filter.Name, z.Name) {
			return nil, p.fail("ListRecords", Invalid, "NAME")
		}
	}
	if filter.Type != "" && filter.Type != strings.ToUpper(filter.Type) {
		return nil, p.fail("ListRecords", Invalid, "TYPE")
	}
	if filter.ID != "" && !opaqueID(filter.ID) {
		return nil, p.fail("ListRecords", Invalid, "RECORD_ID")
	}
	rows, err := p.list(ctx, z)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, r := range rows {
		r = normalizeRecord(r)
		if r.ZoneID != z.ID || !opaqueID(r.ID) || seen[r.ID] || !inZone(r.Name, z.Name) || r.Type == "" || r.TTL <= 0 || len(r.Values) == 0 {
			return nil, p.fail("ListRecords", Protocol, "RECORD_IDENTITY")
		}
		seen[r.ID] = true
		if (filter.ID == "" || r.ID == filter.ID) && (filter.Name == "" || r.Name == filter.Name) &&
			(filter.Type == "" || r.Type == filter.Type) && (filter.Line == "" || r.Line == filter.Line) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (p *provider) UpsertRecord(ctx context.Context, z Zone, r Record) (Record, error) {
	var err error
	z, err = p.zone(ctx, z)
	if err != nil {
		return Record{}, err
	}
	if r.ZoneID != "" && r.ZoneID != z.ID {
		return Record{}, p.fail("UpsertRecord", Invalid, "ZONE")
	}
	r.ZoneID = z.ID
	name, ok := dnsName(r.Name, true)
	if !ok || !inZone(name, z.Name) || r.TTL <= 0 || len(r.Values) == 0 || (r.ID != "" && !opaqueID(r.ID)) {
		return Record{}, p.fail("UpsertRecord", Invalid, "RECORD")
	}
	r.Name = name
	if r.Type != "A" && r.Type != "AAAA" && r.Type != "CNAME" && r.Type != "TXT" {
		return Record{}, p.fail("UpsertRecord", Unsupported, "RECORD_TYPE")
	}
	if !p.capabilities().RecordSets && len(r.Values) != 1 {
		return Record{}, p.fail("UpsertRecord", Unsupported, "MULTIPLE_VALUES")
	}
	r.Values = slices.Clone(r.Values)
	for i, value := range r.Values {
		if r.Type == "TXT" {
			// M6-06: ACME DNS-01 values only; quoting is each native's job.
			if !txtValue(value) {
				return Record{}, p.fail("UpsertRecord", Invalid, "VALUE")
			}
			continue
		}
		if r.Type == "CNAME" {
			n, valid := dnsName(value, false)
			if !valid {
				return Record{}, p.fail("UpsertRecord", Invalid, "VALUE")
			}
			r.Values[i] = n
		} else {
			ip, e := netip.ParseAddr(value)
			if e != nil || ip.Zone() != "" || (r.Type == "A" && !ip.Is4()) || (r.Type == "AAAA" && (!ip.Is6() || ip.Is4In6())) {
				return Record{}, p.fail("UpsertRecord", Invalid, "VALUE")
			}
			r.Values[i] = ip.String()
		}
	}
	if len(r.Values) != len(slices.Compact(slices.Sorted(slices.Values(r.Values)))) {
		return Record{}, p.fail("UpsertRecord", Invalid, "DUPLICATE_VALUE")
	}
	if r.Type == "CNAME" && len(r.Values) != 1 {
		return Record{}, p.fail("UpsertRecord", Invalid, "CNAME_VALUES")
	}
	if r.Line == "" {
		r.Line = "DEFAULT"
	}
	lines, err := p.lines(ctx, z)
	if err != nil {
		return Record{}, err
	}
	found := false
	for _, l := range lines {
		if l.Code != r.Line {
			continue
		}
		if found || (r.NativeLineID != "" && r.NativeLineID != l.ProviderID) {
			return Record{}, p.fail("UpsertRecord", Conflict, "LINE_IDENTITY")
		}
		r.NativeLineID, r.NativeLineName, found = l.ProviderID, l.Name, true
	}
	if !found {
		return Record{}, p.fail("UpsertRecord", Unsupported, "LINE")
	}
	if r.Weight != nil && (!p.capabilities().Weights || *r.Weight < 1 || *r.Weight > 100) {
		return Record{}, p.fail("UpsertRecord", Unsupported, "WEIGHT")
	}
	create := r.ID == ""
	if !create {
		old, e := p.get(ctx, z, r.ID)
		if e != nil {
			return Record{}, e
		}
		old = normalizeRecord(old)
		if old.ID != r.ID || old.ZoneID != z.ID || old.Name != r.Name || old.Type != r.Type || old.NativeLineID != r.NativeLineID {
			return Record{}, p.fail("UpsertRecord", Conflict, "RECORD_IDENTITY")
		}
		r.Enabled, r.State, r.Proxied, r.Description = old.Enabled, old.State, old.Proxied, old.Description
		if r.Weight == nil {
			r.Weight = old.Weight
		}
		if r.TTL == old.TTL && slices.Equal(slices.Sorted(slices.Values(r.Values)), slices.Sorted(slices.Values(old.Values))) && (r.Weight == nil && old.Weight == nil || r.Weight != nil && old.Weight != nil && *r.Weight == *old.Weight) {
			return old, nil
		}
	} else {
		r.Enabled, r.Proxied, r.Description = true, false, ""
	}
	result, err := p.write(ctx, z, r, create)
	if err != nil {
		return result, err
	}
	result = normalizeRecord(result)
	if !opaqueID(result.ID) || !create && result.ID != r.ID || result.ZoneID != z.ID || result.Name != r.Name || result.Type != r.Type || result.NativeLineID != r.NativeLineID || result.TTL != r.TTL || !slices.Equal(slices.Sorted(slices.Values(result.Values)), slices.Sorted(slices.Values(r.Values))) {
		e := failure(p.capabilities().Provider, "UpsertRecord", Protocol, "WRITE_ACKNOWLEDGEMENT")
		e.Uncertain = true
		if opaqueID(result.ID) {
			e.PartialRecordID = result.ID
		}
		return result, e
	}
	return result, nil
}

func (p *provider) DeleteRecord(ctx context.Context, z Zone, id string) error {
	if !opaqueID(id) {
		return p.fail("DeleteRecord", Invalid, "RECORD_ID")
	}
	z, err := p.zone(ctx, z)
	if err != nil {
		return err
	}
	r, err := p.get(ctx, z, id)
	if err != nil {
		return err
	}
	if r.ID != id || r.ZoneID != z.ID || !inZone(r.Name, z.Name) {
		return p.fail("DeleteRecord", Conflict, "RECORD_IDENTITY")
	}
	return p.remove(ctx, z, id)
}

func (p *provider) fail(op string, k ErrorKind, c string) error {
	return failure(p.capabilities().Provider, op, k, c)
}

func opaqueID(s string) bool {
	if s == "" || len(s) > 256 {
		return false
	}
	for _, c := range s {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '=' {
			continue
		}
		return false
	}
	return true
}

func dnsName(s string, record bool) (string, bool) {
	s = strings.ToLower(strings.TrimSuffix(s, "."))
	if len(s) > 253 || !strings.Contains(s, ".") {
		return "", false
	}
	for i, label := range strings.Split(s, ".") {
		if record && i == 0 && label == "*" {
			continue
		}
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}
		for _, c := range label {
			if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || (record && c == '_') {
				continue
			}
			return "", false
		}
	}
	return s, true
}
func inZone(name, zone string) bool { return name == zone || strings.HasSuffix(name, "."+zone) }
func fqdn(rr string, z Zone) string {
	if rr == "@" || rr == "" {
		return z.Name
	}
	return strings.ToLower(strings.TrimSuffix(rr, ".")) + "." + z.Name
}
func relative(name string, z Zone) string {
	if name == z.Name {
		return "@"
	}
	return strings.TrimSuffix(name, "."+z.Name)
}

// txtValue accepts one unquoted printable ASCII string of at most 255 bytes.
func txtValue(s string) bool {
	if s == "" || len(s) > 255 {
		return false
	}
	for _, c := range []byte(s) {
		if c < 0x21 || c > 0x7e || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}

func normalizeRecord(r Record) Record {
	r.Name = strings.ToLower(strings.TrimSuffix(r.Name, "."))
	r.Values = slices.Clone(r.Values)
	for i, value := range r.Values {
		if r.Type == "TXT" && len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			r.Values[i] = value[1 : len(value)-1]
		}
		if r.Type == "CNAME" {
			r.Values[i] = strings.ToLower(strings.TrimSuffix(value, "."))
		}
		if r.Type == "A" || r.Type == "AAAA" {
			if ip, err := netip.ParseAddr(value); err == nil {
				r.Values[i] = ip.String()
			}
		}
	}
	return r
}
