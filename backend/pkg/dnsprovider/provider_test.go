package dnsprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

const testDomain = "example.co.uk"
const testRecordID = "9007199254740995"
const testDomainID = "9007199254740993"

var profiles = []string{"aliyun", "dnspod_tc", "dnspod_token", "dnspod_intl", "huaweicloud", "cloudflare"}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type request struct {
	Method, Host, Path, Action string
	Query, Form                url.Values
	JSON                       map[string]any
	Header                     http.Header
}
type replay struct {
	t        *testing.T
	profile  string
	fixture  map[string]json.RawMessage
	mu       sync.Mutex
	requests []request
	override func(request, string, json.RawMessage) (int, []byte)
}

func config(profile string) Config {
	c := Config{Provider: profile, ContactEmail: "m401@example.invalid"}
	switch profile {
	case "aliyun":
		c.Credentials = map[string]string{"access_key_id": "FAKE_M401_ACCESS_ID", "access_key_secret": "FAKE_M401_SECRET"}
	case "dnspod_tc":
		c.Provider = "dnspod"
		c.Credentials = map[string]string{"secret_id": "FAKE_M401_SECRET_ID", "secret_key": "FAKE_M401_SECRET"}
	case "dnspod_token":
		c.Provider = "dnspod"
		c.Credentials = map[string]string{"login_token": "0,FAKE_M401_LOGIN_TOKEN"}
	case "dnspod_intl":
		c.Credentials = map[string]string{"login_token": "0,FAKE_M401_LOGIN_TOKEN"}
	case "huaweicloud":
		c.Credentials = map[string]string{"access_key": "FAKE_M401_ACCESS_ID", "secret_key": "FAKE_M401_SECRET"}
	case "cloudflare":
		c.Credentials = map[string]string{"api_token": "FAKE_M401_CLOUDFLARE_TOKEN"}
	}
	return c
}
func newReplay(t *testing.T, profile string) (Provider, *replay, Zone) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "official", profile+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Provenance string                     `json:"provenance"`
		Responses  map[string]json.RawMessage `json:"responses"`
	}
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Provenance != "official_documentation_response_sample_adapted" {
		t.Fatal("fixture provenance missing")
	}
	r := &replay{t: t, profile: profile, fixture: doc.Responses}
	c := config(profile)
	c.HTTPClient = &http.Client{Transport: roundTripFunc(r.roundTrip)}
	p, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	id := "zone-1"
	if strings.HasPrefix(profile, "dnspod") {
		id = testDomainID
	}
	return p, r, Zone{Provider: c.Provider, ID: id, Name: testDomain}
}
func (r *replay) roundTrip(req *http.Request) (*http.Response, error) {
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	q := request{Method: req.Method, Host: req.URL.Host, Path: req.URL.Path, Query: req.URL.Query(), Header: req.Header.Clone()}
	if req.URL.Scheme != "https" || req.URL.User != nil {
		r.t.Error("non-TLS or URL credentials")
	}
	if strings.Contains(req.URL.String(), "FAKE_M401") {
		r.t.Error("credential escaped into URL")
	}
	if strings.Contains(req.Header.Get("Content-Type"), "form-urlencoded") {
		q.Form, err = url.ParseQuery(string(body))
		if err != nil {
			r.t.Error(err)
		}
	}
	if strings.Contains(req.Header.Get("Content-Type"), "application/json") && len(body) != 0 {
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if err = decoder.Decode(&q.JSON); err != nil {
			r.t.Error(err)
		}
	}
	q.Action = req.Header.Get("X-TC-Action")
	if q.Action == "" {
		q.Action = q.Form.Get("Action")
	}
	if q.Action == "" {
		q.Action = strings.TrimPrefix(q.Path, "/")
	}
	phase := r.phase(q)
	r.mu.Lock()
	r.requests = append(r.requests, q)
	r.mu.Unlock()
	response, ok := r.fixture[phase]
	if !ok {
		r.t.Errorf("unexpected request %s %s %s", q.Method, q.Path, q.Action)
		return nil, fmt.Errorf("unexpected test request")
	}
	status := 200
	if r.override != nil {
		status, response = r.override(q, phase, bytes.Clone(response))
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(response)), Request: req}, nil
}
func (r *replay) phase(q request) string {
	if r.profile == "aliyun" {
		return map[string]string{"DescribeDomainInfo": "zone", "DescribeDomains": "verify", "DescribeDomainRecords": "page", "DescribeDomainRecordInfo": "get", "AddDomainRecord": "write", "UpdateDomainRecord": "write", "DeleteDomainRecord": "delete", "DescribeDNSSLBSubDomains": "weight_on", "SetDNSSLBStatus": "weight_enable", "UpdateDNSSLBWeight": "weight"}[q.Action]
	}
	if r.profile == "dnspod_tc" {
		return map[string]string{"DescribeDomain": "zone", "DescribeDomainList": "verify", "DescribeRecordLineList": "lines", "DescribeRecordList": "page", "DescribeRecord": "get", "CreateRecord": "write", "ModifyRecord": "write", "DeleteRecord": "delete"}[q.Action]
	}
	if strings.HasPrefix(r.profile, "dnspod") {
		return map[string]string{"Domain.Info": "zone", "User.Detail": "verify", "Record.Line": "lines", "Record.List": "page", "Record.Info": "get", "Record.Create": "write", "Record.Modify": "write", "Record.Remove": "delete"}[q.Action]
	}
	if q.Method == "POST" || q.Method == "PUT" || q.Method == "PATCH" {
		return "write"
	}
	if q.Method == "DELETE" {
		return "delete"
	}
	if r.profile == "cloudflare" {
		if q.Path == "/client/v4/zones" {
			if q.Query.Get("name") == "" {
				return "verify"
			}
			return "zone"
		}
		if strings.HasSuffix(q.Path, "/dns_records") {
			return "page"
		}
		return "get"
	}
	if q.Path == "/v2/zones" {
		if q.Query.Get("name") == "" {
			return "verify"
		}
		return "zone"
	}
	if q.Path == "/v2.1/system-lines" {
		return "lines"
	}
	if strings.HasSuffix(q.Path, "/lines") {
		return "zone_lines"
	}
	if strings.HasSuffix(q.Path, "/recordsets") {
		return "page"
	}
	return "get"
}
func (r *replay) mutations() []request {
	r.mu.Lock()
	defer r.mu.Unlock()
	rows := []request{}
	for _, q := range r.requests {
		phase := r.phase(q)
		if phase == "write" || phase == "delete" || phase == "weight" || phase == "weight_enable" {
			rows = append(rows, q)
		}
	}
	return rows
}
func jsonObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}
func encodeObject(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func recordObject(profile string, doc map[string]any) map[string]any {
	switch profile {
	case "cloudflare":
		return doc["result"].(map[string]any)
	case "dnspod_tc":
		return doc["Response"].(map[string]any)["RecordInfo"].(map[string]any)
	case "dnspod_token", "dnspod_intl":
		return doc["record"].(map[string]any)
	default:
		return doc
	}
}
func requireKind(t *testing.T, err error, kind ErrorKind) *Error {
	t.Helper()
	var out *Error
	if !errors.As(err, &out) || out.Kind != kind {
		t.Fatalf("want %s, got %v", kind, err)
	}
	return out
}

// M4-01 / R-DNS-05 / U-054: the same contract preserves each native ID and set.
func TestM401NativeContract(t *testing.T) {
	for _, profile := range profiles {
		t.Run(profile, func(t *testing.T) {
			p, router, z := newReplay(t, profile)
			if err := p.VerifyCredentials(context.Background()); err != nil {
				t.Fatal(err)
			}
			actual, err := p.FindZone(context.Background(), "EXAMPLE.CO.UK.")
			if err != nil || actual != z {
				t.Fatalf("zone %v %v", actual, err)
			}
			lines, err := p.Lines(context.Background(), z)
			if err != nil || len(lines) == 0 || !slices.ContainsFunc(lines, func(l Line) bool { return l.Code == "DEFAULT" }) {
				t.Fatalf("lines %v %v", lines, err)
			}
			rows, err := p.ListRecords(context.Background(), z, RecordFilter{Name: "M401.EXAMPLE.CO.UK.", Type: "A", ID: testRecordID})
			if err != nil || len(rows) != 1 || rows[0].ID != testRecordID {
				t.Fatalf("records %v %v", rows, err)
			}
			if p.Capabilities().RecordSets && len(rows[0].Values) != 2 {
				t.Fatal("native set flattened")
			}
			r := Record{Name: "m401." + testDomain, Type: "A", Values: []string{"192.0.2.20"}, TTL: 600, Line: "DEFAULT"}
			if profile == "huaweicloud" {
				r.Values = []string{"192.0.2.20", "192.0.2.11"}
			}
			created, err := p.UpsertRecord(context.Background(), z, r)
			if err != nil || created.ID != testRecordID || !slices.Equal(created.Values, r.Values) {
				t.Fatalf("create %v %v", created, err)
			}
			before := len(router.mutations())
			r.ID = created.ID
			updated, err := p.UpsertRecord(context.Background(), z, r)
			if err != nil || updated.ID != r.ID {
				t.Fatalf("update %v %v", updated, err)
			}
			if len(router.mutations()) != before+1 {
				t.Fatal("update performed additional mutation")
			}
			if err = p.DeleteRecord(context.Background(), z, r.ID); err != nil {
				t.Fatal(err)
			}
			mutations := router.mutations()
			if len(mutations) != 3 {
				t.Fatalf("unexpected mutations: %d", len(mutations))
			}
			q := mutations[1]
			switch profile {
			case "aliyun":
				if q.Form.Get("RR") != "m401" || q.Form.Get("RecordId") != r.ID {
					t.Fatal("wrong explicit record")
				}
			case "dnspod_tc":
				if q.JSON["DomainId"] != json.Number(z.ID) || q.JSON["RecordId"] != json.Number(r.ID) || q.JSON["RecordLine"] != "默认" {
					t.Fatal("numeric ID/line encoding")
				}
			case "dnspod_token", "dnspod_intl":
				if q.Form.Get("domain_id") != z.ID || q.Form.Get("record_id") != r.ID {
					t.Fatal("wrong explicit record")
				}
			case "huaweicloud":
				if !strings.Contains(q.Path, "/"+z.ID+"/") || !slices.Equal(q.JSON["records"].([]any), []any{"192.0.2.20", "192.0.2.11"}) {
					t.Fatal("multi-value sibling lost")
				}
				if q.JSON["description"] != "FAKE_M401_COMMENT" {
					t.Fatal("metadata overwritten")
				}
			case "cloudflare":
				if q.Method != "PATCH" || strings.Contains(q.Path, "co.uk") {
					t.Fatal("native zone ID not used")
				}
			}
		})
	}
}

// U-054 / R-DNS-05: no mutation can change another zone or native object.
func TestM401RejectWrongIdentity(t *testing.T) {
	for _, profile := range profiles {
		for _, field := range []string{"id", "name", "type", "line"} {
			if profile == "cloudflare" && field == "line" {
				continue
			}
			t.Run(profile+"/"+field, func(t *testing.T) {
				p, router, z := newReplay(t, profile)
				router.override = func(_ request, phase string, raw json.RawMessage) (int, []byte) {
					if phase != "get" {
						return 200, raw
					}
					doc := jsonObject(t, raw)
					row := recordObject(profile, doc)
					switch profile {
					case "aliyun":
						row[map[string]string{"id": "RecordId", "name": "RR", "type": "Type", "line": "Line"}[field]] = map[string]any{"id": "9999", "name": "other", "type": "AAAA", "line": "telecom"}[field]
					case "dnspod_tc":
						row[map[string]string{"id": "Id", "name": "SubDomain", "type": "RecordType", "line": "RecordLineId"}[field]] = map[string]any{"id": json.Number("9999"), "name": "other", "type": "AAAA", "line": "10=0"}[field]
					case "dnspod_token", "dnspod_intl":
						row[map[string]string{"id": "id", "name": "sub_domain", "type": "record_type", "line": "record_line_id"}[field]] = map[string]any{"id": "9999", "name": "other", "type": "AAAA", "line": "other-line"}[field]
					case "huaweicloud":
						row[field] = map[string]any{"id": "9999", "name": "other." + testDomain + ".", "type": "AAAA", "line": "Dianxin"}[field]
					case "cloudflare":
						if field == "line" {
							return 200, raw
						}
						row[field] = map[string]any{"id": "9999", "name": "other." + testDomain, "type": "AAAA"}[field]
					}
					return 200, encodeObject(t, doc)
				}
				if profile == "cloudflare" && field == "line" {
					return
				}
				r := Record{ID: testRecordID, Name: "m401." + testDomain, Type: "A", Values: []string{"192.0.2.20"}, TTL: 600}
				_, err := p.UpsertRecord(context.Background(), z, r)
				requireKind(t, err, Conflict)
				if len(router.mutations()) != 0 {
					t.Fatal("identity mismatch wrote data")
				}
			})
		}
	}
}

func TestM401InvalidAndUnsupportedAreReadOnly(t *testing.T) {
	for _, profile := range profiles {
		t.Run(profile, func(t *testing.T) {
			p, router, z := newReplay(t, profile)
			good := Record{Name: "m401." + testDomain, Type: "A", Values: []string{"192.0.2.20"}, TTL: 600}
			for _, change := range []func(*Record){
				func(r *Record) { r.ZoneID = "wrong" }, func(r *Record) { r.Name = "m401.attacker.invalid" }, func(r *Record) { r.Name = "m401" },
				func(r *Record) { r.ID = "../other" }, func(r *Record) { r.Values = []string{"bad"} }, func(r *Record) { r.TTL = 0 },
			} {
				r := good
				change(&r)
				_, err := p.UpsertRecord(context.Background(), z, r)
				requireKind(t, err, Invalid)
			}
			r := good
			r.Line = "CN_UNSUPPORTED"
			_, err := p.UpsertRecord(context.Background(), z, r)
			requireKind(t, err, Unsupported)
			if !p.Capabilities().RecordSets {
				r = good
				r.Values = []string{"192.0.2.20", "192.0.2.21"}
				_, err = p.UpsertRecord(context.Background(), z, r)
				requireKind(t, err, Unsupported)
			}
			weight := int64(25)
			if !p.Capabilities().Weights {
				r = good
				r.Weight = &weight
				_, err = p.UpsertRecord(context.Background(), z, r)
				requireKind(t, err, Unsupported)
			}
			bad := z
			bad.ID = "wrong"
			_, err = p.ListRecords(context.Background(), bad, RecordFilter{})
			requireKind(t, err, Conflict)
			err = p.DeleteRecord(context.Background(), z, "../bad")
			requireKind(t, err, Invalid)
			if len(router.mutations()) != 0 {
				t.Fatal("rejected input caused mutation")
			}
		})
	}
}

func TestM401NoImplicitAdoptionOrGroupSwitch(t *testing.T) {
	for _, profile := range profiles {
		t.Run(profile, func(t *testing.T) {
			p, router, z := newReplay(t, profile)
			router.override = func(_ request, phase string, raw json.RawMessage) (int, []byte) {
				if phase == "write" {
					return 409, []byte(`{"message":"FAKE_M401_CONFLICT"}`)
				}
				return 200, raw
			}
			_, err := p.UpsertRecord(context.Background(), z, Record{Name: "m401." + testDomain, Type: "A", Values: []string{"192.0.2.20"}, TTL: 600})
			requireKind(t, err, Conflict)
			if len(router.mutations()) != 1 {
				t.Fatal("create conflict retried/overwrote")
			}
			for _, q := range router.requests {
				if router.phase(q) == "get" || router.phase(q) == "page" {
					t.Fatal("empty ID attempted to adopt existing record")
				}
			}
		})
	}
	p, router, z := newReplay(t, "aliyun")
	weight := int64(25)
	router.override = func(_ request, phase string, raw json.RawMessage) (int, []byte) {
		if phase == "weight_on" {
			doc := jsonObject(t, raw)
			doc["SlbSubDomains"].(map[string]any)["SlbSubDomain"].([]any)[0].(map[string]any)["Open"] = false
			return 200, encodeObject(t, doc)
		}
		return 200, raw
	}
	_, err := p.UpsertRecord(context.Background(), z, Record{Name: "m401." + testDomain, Type: "A", Values: []string{"192.0.2.20"}, TTL: 600, Weight: &weight})
	e := requireKind(t, err, Precondition)
	// S8 owner decision: a new record is written, the switch is opened once, and a
	// switch that still reads back off is reported as a partial effect to read back.
	phases := []string{}
	for _, q := range router.mutations() {
		phases = append(phases, router.phase(q))
	}
	if !e.Uncertain || e.PartialRecordID != testRecordID || strings.Join(phases, ",") != "write,weight_enable" {
		t.Fatalf("weight prerequisite not reported as partial effect: %v %v", phases, e)
	}
}

// S8 (U-054 amended): a disabled weight group is opened automatically after the new record exists.
func TestS8AliyunOpensWeightGroupBeforeWeightedWrite(t *testing.T) {
	p, router, z := newReplay(t, "aliyun")
	weight := int64(1)
	opened := false
	router.override = func(q request, phase string, raw json.RawMessage) (int, []byte) {
		switch phase {
		case "weight_enable":
			opened = true
			if q.Form.Get("Open") != "true" || q.Form.Get("Type") != "A" || q.Form.Get("DomainName") == "" || q.Form.Get("SubDomain") == "" {
				t.Errorf("bad SetDNSSLBStatus request %v", q.Form)
			}
		case "weight_on":
			if !opened {
				doc := jsonObject(t, raw)
				doc["SlbSubDomains"].(map[string]any)["SlbSubDomain"].([]any)[0].(map[string]any)["Open"] = false
				return 200, encodeObject(t, doc)
			}
		}
		return 200, raw
	}
	if _, err := p.UpsertRecord(context.Background(), z, Record{Name: "m401." + testDomain, Type: "A", Values: []string{"192.0.2.20"}, TTL: 600, Weight: &weight}); err != nil {
		t.Fatal(err)
	}
	phases := []string{}
	for _, q := range router.mutations() {
		phases = append(phases, router.phase(q))
	}
	if strings.Join(phases, ",") != "write,weight_enable,weight" {
		t.Fatalf("unexpected mutation order %v", phases)
	}
}

func TestM401PartialWeightedMutationRequiresReadback(t *testing.T) {
	p, router, z := newReplay(t, "aliyun")
	weight := int64(25)
	router.override = func(_ request, phase string, raw json.RawMessage) (int, []byte) {
		if phase == "weight" {
			return 500, []byte(`{"Message":"FAKE_M401_SECRET"}`)
		}
		return 200, raw
	}
	r, err := p.UpsertRecord(context.Background(), z, Record{Name: "m401." + testDomain, Type: "A", Values: []string{"192.0.2.20"}, TTL: 600, Weight: &weight})
	var e *Error
	if !errors.As(err, &e) || !e.Uncertain || e.PartialRecordID != testRecordID || r.ID != testRecordID {
		t.Fatalf("lost partial effect: %v %v", r, err)
	}
	if len(router.mutations()) != 2 {
		t.Fatal("unexpected rollback/retry")
	}
	if strings.Contains(err.Error(), "FAKE_M401_SECRET") {
		t.Fatal("raw error leaked")
	}
}

// These are actual read-only failed-auth recordings made with FAKE_M401 inputs.
// Success fixtures above are separately labelled adapted documentation samples.
func TestM401RecordedAuthenticationFailures(t *testing.T) {
	for _, profile := range profiles {
		t.Run(profile, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "recordings", profile+"_auth.json"))
			if err != nil {
				t.Fatal(err)
			}
			var fixture struct {
				Source string `json:"source"`
				Status int    `json:"status"`
				Body   string `json:"body"`
			}
			if err = json.Unmarshal(raw, &fixture); err != nil {
				t.Fatal(err)
			}
			if fixture.Source != "live_readonly_auth_failure" {
				t.Fatal("recording provenance")
			}
			c := config(profile)
			c.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: fixture.Status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(fixture.Body)), Request: r}, nil
			})}
			p, err := New(c)
			if err != nil {
				t.Fatal(err)
			}
			err = p.VerifyCredentials(context.Background())
			requireKind(t, err, Unauthorized)
			if strings.Contains(err.Error(), "FAKE_M401") {
				t.Fatal("credential/error echo")
			}
		})
	}
}

// M6-06 / §13 DNS-01: TXT records carry the ACME value through each native
// API, and only safe unquoted values are accepted.
func TestM606TXTRecords(t *testing.T) {
	const value = "TEST_ONLY_acme_value_0123456789abcdefghijklmnop"
	for _, profile := range profiles {
		t.Run(profile, func(t *testing.T) {
			p, router, z := newReplay(t, profile)
			r := Record{Name: "_acme-challenge.m401." + testDomain, Type: "TXT", Values: []string{value}, TTL: 600}
			for _, bad := range []string{"", `quoted"value`, "with space", strings.Repeat("x", 256), `back\slash`} {
				invalid := r
				invalid.Values = []string{bad}
				_, err := p.UpsertRecord(context.Background(), z, invalid)
				requireKind(t, err, Invalid)
			}
			if len(router.mutations()) != 0 {
				t.Fatal("rejected input caused mutation")
			}
			// The replayed acknowledgement is an A record; only the request matters here.
			_, _ = p.UpsertRecord(context.Background(), z, r)
			mutations := router.mutations()
			if len(mutations) != 1 {
				t.Fatalf("mutations: %d", len(mutations))
			}
			q := mutations[0]
			switch profile {
			case "aliyun":
				if q.Form.Get("Type") != "TXT" || q.Form.Get("Value") != value || q.Form.Get("RR") != "_acme-challenge.m401" {
					t.Fatalf("aliyun TXT %v", q.Form)
				}
			case "dnspod_tc":
				if q.JSON["RecordType"] != "TXT" || q.JSON["Value"] != value {
					t.Fatalf("dnspod TXT %v", q.JSON)
				}
			case "dnspod_token", "dnspod_intl":
				if q.Form.Get("record_type") != "TXT" || q.Form.Get("value") != value {
					t.Fatalf("dnspod token TXT %v", q.Form)
				}
			case "huaweicloud":
				if q.JSON["type"] != "TXT" || !slices.Equal(q.JSON["records"].([]any), []any{`"` + value + `"`}) {
					t.Fatalf("huawei TXT %v", q.JSON)
				}
			case "cloudflare":
				if q.JSON["type"] != "TXT" || q.JSON["content"] != value {
					t.Fatalf("cloudflare TXT %v", q.JSON)
				}
			}
		})
	}
	if got := normalizeRecord(Record{Type: "TXT", Values: []string{`"` + value + `"`}}); got.Values[0] != value {
		t.Fatalf("quoted TXT readback %v", got.Values)
	}
}

// S8 (R-DNS-05): Aliyun returns the line tree only when asked for detail attributes.
func TestS8AliyunLinesRequestDetailAttributes(t *testing.T) {
	p, router, z := newReplay(t, "aliyun")
	if _, err := p.Lines(context.Background(), z); err != nil {
		t.Fatal(err)
	}
	router.mu.Lock()
	defer router.mu.Unlock()
	found := false
	for _, q := range router.requests {
		if q.Action == "DescribeDomainInfo" && q.Form.Get("NeedDetailAttributes") == "true" {
			found = true
		}
	}
	if !found {
		t.Fatal("Lines must request NeedDetailAttributes=true")
	}
}

// M4-01 / R-DNS-05 / U-110: Aliyun returns a record's weight only in the list, so
// an unchanged weighted record must not be written again, and a weight-only
// change must not resend the identical record, even while the switch reads off.
func TestM401AliyunUnchangedWeightedRecordIsNotRewritten(t *testing.T) {
	weighted := func(t *testing.T, switchOff bool) (Provider, *replay, Zone) {
		p, router, z := newReplay(t, "aliyun")
		router.override = func(_ request, phase string, raw json.RawMessage) (int, []byte) {
			switch {
			case phase == "page":
				doc := jsonObject(t, raw)
				doc["DomainRecords"].(map[string]any)["Record"].([]any)[0].(map[string]any)["Weight"] = 1
				return 200, encodeObject(t, doc)
			case phase == "weight_on" && switchOff:
				doc := jsonObject(t, raw)
				doc["SlbSubDomains"].(map[string]any)["SlbSubDomain"].([]any)[0].(map[string]any)["Open"] = false
				return 200, encodeObject(t, doc)
			}
			return 200, raw
		}
		return p, router, z
	}
	same := func(weight int64) Record {
		return Record{ID: testRecordID, Name: "m401." + testDomain, Type: "A", Values: []string{"192.0.2.10"}, TTL: 600, Line: "DEFAULT", Weight: &weight}
	}
	phases := func(router *replay) string {
		out := []string{}
		for _, q := range router.mutations() {
			out = append(out, router.phase(q))
		}
		return strings.Join(out, ",")
	}

	p, router, z := weighted(t, true)
	got, err := p.UpsertRecord(context.Background(), z, same(1))
	if err != nil || got.ID != testRecordID || phases(router) != "" {
		t.Fatalf("unchanged record was written: %v %q %v", got, phases(router), err)
	}

	p, router, z = weighted(t, false)
	if _, err = p.UpsertRecord(context.Background(), z, same(3)); err != nil || phases(router) != "weight" {
		t.Fatalf("weight-only change: %q %v", phases(router), err)
	}
}
