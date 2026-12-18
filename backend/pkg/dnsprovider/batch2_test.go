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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// M7-12 second batch. The fakes below are small stateful vendor simulators whose
// request/response shapes follow each vendor's public documentation (adapted
// samples, fake IDs and fake keys). They prove the adapters' own contract;
// they are not evidence of a live vendor round trip.

const m712Zone = "9007199254740993"
const m712First = int64(9007199254740995)

type m712Row struct {
	ID     int64
	Host   string
	Type   string
	Value  string
	View   string
	TTL    int64
	Weight int64
	Off    bool
}

type m712Store struct {
	mu     sync.Mutex
	rows   []m712Row
	next   int64
	writes int
}

func newM712Store() *m712Store { return &m712Store{next: m712First} }
func (s *m712Store) find(id int64) int {
	for i, r := range s.rows {
		if r.ID == id {
			return i
		}
	}
	return -1
}
func (s *m712Store) add(r m712Row) m712Row {
	r.ID = s.next
	s.next++
	s.rows = append(s.rows, r)
	s.writes++
	return r
}

type m712Seen struct {
	Method, Host, Path string
	Query              url.Values
	Header             http.Header
	Body               []byte
}

type m712Net struct {
	t      *testing.T
	store  *m712Store
	handle func(m712Seen) (int, any)
	seen   []m712Seen
}

func (n *m712Net) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	if req.URL.Scheme != "https" || req.URL.User != nil {
		n.t.Error("non-TLS request")
	}
	if strings.Contains(req.URL.String(), "FAKE_M712") {
		n.t.Error("credential escaped into the URL")
	}
	s := m712Seen{Method: req.Method, Host: req.URL.Host, Path: req.URL.Path, Query: req.URL.Query(), Header: req.Header.Clone(), Body: body}
	n.store.mu.Lock()
	n.seen = append(n.seen, s)
	status, payload := n.handle(s)
	n.store.mu.Unlock()
	raw, _ := json.Marshal(payload)
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw)), Request: req}, nil
}

func newM712(t *testing.T, cfg Config, handle func(*m712Store, m712Seen) (int, any)) (Provider, *m712Net) {
	t.Helper()
	store := newM712Store()
	n := &m712Net{t: t, store: store}
	n.handle = func(s m712Seen) (int, any) { return handle(store, s) }
	cfg.HTTPClient = &http.Client{Transport: n}
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p, n
}

func m712JSON(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	out := map[string]any{}
	if len(raw) == 0 {
		return out
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}
func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	}
	return fmt.Sprint(v)
}
func num(v any) int64 { n, _ := strconv.ParseInt(str(v), 10, 64); return n }

// ---- DNSLA -----------------------------------------------------------------

var dnslaTypeCode = map[string]int64{"A": 1, "CNAME": 5, "TXT": 16, "AAAA": 28}
var dnslaTypeName = map[int64]string{1: "A", 5: "CNAME", 16: "TXT", 28: "AAAA"}

func dnslaCfg() Config {
	return Config{Provider: "dnsla", Credentials: map[string]string{"api_id": "FAKE_M712_ID", "api_secret": "FAKE_M712_SECRET"}}
}

func dnslaHandler(t *testing.T) func(*m712Store, m712Seen) (int, any) {
	ok := func(data any) (int, any) { return 200, map[string]any{"code": 200, "msg": "", "data": data} }
	return func(s *m712Store, r m712Seen) (int, any) {
		if r.Header.Get("Authorization") != "Basic RkFLRV9NNzEyX0lEOkZBS0VfTTcxMl9TRUNSRVQ=" {
			return 401, map[string]any{"code": 401, "msg": "echo FAKE_M712_SECRET"}
		}
		switch r.Method + " " + r.Path {
		case "GET /api/domainList":
			return ok(map[string]any{"total": 1, "results": []any{}})
		case "GET /api/domainExist":
			if r.Query.Get("domain") != testDomain {
				return ok(map[string]any{"existType": 0})
			}
			return ok(map[string]any{"existType": 3})
		case "GET /api/domain":
			return ok(map[string]any{"id": m712Zone, "domain": "example.co.uk.", "quoteDomainId": ""})
		case "GET /api/availableLine":
			return ok([]any{
				map[string]any{"id": "L1", "value": "电信", "name": "tele", "pid": "", "level": 1},
				map[string]any{"id": "L2", "value": "国内", "name": "cn", "pid": "", "level": 1},
				map[string]any{"id": "L3", "value": "搜索引擎", "name": "se", "pid": "", "level": 1},
				map[string]any{"id": "R1", "value": "华南", "name": "hn", "pid": "L2", "level": 2},
				map[string]any{"id": "P1", "value": "广东", "name": "gd", "pid": "R1", "level": 3},
				map[string]any{"id": "R2", "value": "华南电信", "name": "hntele", "pid": "L1", "level": 2},
				map[string]any{"id": "P2", "value": "广东", "name": "gdtele", "pid": "R2", "level": 3},
			})
		case "GET /api/recordList":
			rows := []any{}
			for _, row := range s.rows {
				line := row.View
				if line == "default" {
					line = ""
				}
				rows = append(rows, map[string]any{"id": strconv.FormatInt(row.ID, 10), "domainId": m712Zone, "host": row.Host, "type": dnslaTypeCode[row.Type], "lineId": line,
					"data": row.Value, "ttl": row.TTL, "weight": row.Weight, "disable": row.Off, "system": false})
			}
			return ok(map[string]any{"total": len(rows), "results": rows})
		case "POST /api/record", "PUT /api/record":
			b := m712JSON(t, r.Body)
			line := str(b["lineId"])
			if line == "" {
				line = "default"
			}
			row := m712Row{Host: str(b["host"]), Type: dnslaTypeName[num(b["type"])], Value: str(b["data"]), View: line, TTL: num(b["ttl"]), Weight: num(b["weight"])}
			if r.Method == "POST" {
				return ok(map[string]any{"id": strconv.FormatInt(s.add(row).ID, 10)})
			}
			i := s.find(num(b["id"]))
			if i < 0 {
				return 200, map[string]any{"code": 600, "msg": "record FAKE_M712_SECRET"}
			}
			row.ID, row.Off = s.rows[i].ID, s.rows[i].Off
			if b["weight"] == nil {
				row.Weight = s.rows[i].Weight
			}
			s.rows[i] = row
			s.writes++
			return ok(nil)
		case "DELETE /api/record":
			i := s.find(num(r.Query.Get("id")))
			if i < 0 {
				return 200, map[string]any{"code": 600, "msg": "gone"}
			}
			s.rows = slices.Delete(s.rows, i, i+1)
			s.writes++
			return ok(nil)
		}
		t.Errorf("unexpected DNSLA request %s %s", r.Method, r.Path)
		return 404, nil
	}
}

// ---- 51DNS and DNS.COM (MD5-signed POST JSON) -------------------------------

func m712Signed(t *testing.T, r m712Seen, keyField, signField string) (map[string]any, bool) {
	t.Helper()
	body := m712JSON(t, r.Body)
	got := str(body[signField])
	params := map[string]string{}
	for k, v := range body {
		if k != signField {
			params[k] = str(v)
		}
	}
	m := &md5Wire{secret: "FAKE_M712_SECRET"}
	return body, got != "" && got == m.sign(params) && str(body[keyField]) == "FAKE_M712_KEY" && params["timestamp"] != ""
}

func dns51Cfg() Config {
	return Config{Provider: "dns51", Credentials: map[string]string{"api_key": "FAKE_M712_KEY", "api_secret": "FAKE_M712_SECRET"}}
}

func dns51Handler(t *testing.T) func(*m712Store, m712Seen) (int, any) {
	ok := func(data any) (int, any) { return 200, map[string]any{"code": 0, "message": "", "data": data} }
	rec := func(row m712Row) map[string]any {
		mx := any(row.Weight)
		if row.Type == "TXT" {
			mx = 0
		}
		return map[string]any{"domainID": m712Zone, "recordID": strconv.FormatInt(row.ID, 10), "record": row.Host, "viewID": row.View, "type": row.Type, "value": row.Value, "TTL": row.TTL, "mx": mx, "state": b2i(row.Off) * 2, "remark": ""}
	}
	return func(s *m712Store, r m712Seen) (int, any) {
		b, valid := m712Signed(t, r, "apiKey", "hash")
		if !valid {
			return 200, map[string]any{"code": 1, "message": "bad key FAKE_M712_SECRET"}
		}
		switch strings.TrimPrefix(r.Path, "/api/") {
		case "domain/list/":
			return ok(map[string]any{"recordCount": "1", "pageSize": 100, "page": 1, "pageCount": 1, "data": []any{map[string]any{"domainsID": m712Zone, "domains": "example.co.uk", "state": 0}}})
		case "record/list/":
			rows := []any{}
			for _, row := range s.rows {
				rows = append(rows, rec(row))
			}
			return ok(map[string]any{"recordCount": len(rows), "page": 1, "pageSize": 100, "pageCount": 1, "data": rows})
		case "record/getsingle/":
			if i := s.find(num(b["recordID"])); i >= 0 {
				return ok(rec(s.rows[i]))
			}
			return 200, map[string]any{"code": 3010, "message": "解析记录不存在"}
		case "record/create/":
			row := s.add(m712Row{Host: str(b["host"]), Type: str(b["type"]), Value: str(b["value"]), View: str(b["viewID"]), TTL: num(b["TTL"]), Weight: num(b["mx"])})
			return ok(rec(row))
		case "record/modify/":
			i := s.find(num(b["recordID"]))
			if i < 0 {
				return 200, map[string]any{"code": 3010, "message": "no"}
			}
			w := s.rows[i].Weight
			if b["newmx"] != nil {
				w = num(b["newmx"])
			}
			s.rows[i] = m712Row{ID: s.rows[i].ID, Host: str(b["newhost"]), Type: str(b["newtype"]), Value: str(b["newvalue"]), View: str(b["newviewID"]), TTL: num(b["newttl"]), Weight: w, Off: s.rows[i].Off}
			s.writes++
			return ok(map[string]any{"recordID": strconv.FormatInt(s.rows[i].ID, 10), "areaViewID": 0, "ISPViewID": 0})
		case "record/remove/":
			i := s.find(num(b["recordID"]))
			if i < 0 {
				return 200, map[string]any{"code": 3010, "message": "no"}
			}
			s.rows = slices.Delete(s.rows, i, i+1)
			s.writes++
			return ok(map[string]any{"recordID": str(b["recordID"])})
		}
		t.Errorf("unexpected 51DNS request %s", r.Path)
		return 404, nil
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func dnscomCfg() Config {
	return Config{Provider: "dnscom", Credentials: map[string]string{"api_key": "FAKE_M712_KEY", "api_secret": "FAKE_M712_SECRET"}}
}

func dnscomHandler(t *testing.T) func(*m712Store, m712Seen) (int, any) {
	ok := func(data any) (int, any) { return 200, map[string]any{"code": 0, "message": "", "data": data} }
	views := []any{
		map[string]any{"id": 1, "parent_id": 0, "view_name": "默认", "view_name_en": "Default", "enable": 1},
		map[string]any{"id": 2, "parent_id": 0, "view_name": "电信", "view_name_en": "Telecom", "enable": "1"},
		map[string]any{"id": 3, "parent_id": 0, "view_name": "联通", "view_name_en": "Unicom", "enable": 0},
		map[string]any{"id": 4, "parent_id": 2, "view_name": "北京", "view_name_en": "Beijing", "enable": 1},
	}
	rec := func(row m712Row) map[string]any {
		return map[string]any{"domain_id": num(m712Zone), "record_id": strconv.FormatInt(row.ID, 10), "record": row.Host, "type": row.Type, "value": row.Value, "view_id": row.View, "status": 1 + b2i(row.Off), "ttl": row.TTL, "mx": row.Weight, "remark": ""}
	}
	return func(s *m712Store, r m712Seen) (int, any) {
		b, valid := m712Signed(t, r, "api_key", "sign")
		if !valid {
			return 200, map[string]any{"code": 1, "message": "bad key FAKE_M712_SECRET"}
		}
		switch strings.TrimPrefix(r.Path, "/api/") {
		case "domain/lists/":
			return ok(map[string]any{"total": 1, "data": []any{map[string]any{"domain_id": num(m712Zone), "domain": "example.co.uk", "status": 1}}})
		case "domain/getView/":
			return ok(views)
		case "record/lists/":
			rows := []any{}
			for _, row := range s.rows {
				rows = append(rows, rec(row))
			}
			return ok(map[string]any{"total": len(rows), "data": rows})
		case "record/getOne/":
			if i := s.find(num(b["record_id"])); i >= 0 {
				return ok(map[string]any{"data": rec(s.rows[i])}) // documented table nests the object under data
			}
			return 200, map[string]any{"code": 1, "message": "missing"}
		case "record/create/":
			return ok(rec(s.add(m712Row{Host: str(b["record"]), Type: str(b["type"]), Value: str(b["value"]), View: str(b["view_id"]), TTL: num(b["ttl"]), Weight: num(b["mx"])})))
		case "record/update/":
			i := s.find(num(b["record_id"]))
			if i < 0 {
				return 200, map[string]any{"code": 1, "message": "missing"}
			}
			w := s.rows[i].Weight
			if b["mx"] != nil {
				w = num(b["mx"])
			}
			s.rows[i] = m712Row{ID: s.rows[i].ID, Host: str(b["record"]), Type: str(b["type"]), Value: str(b["value"]), View: str(b["view_id"]), TTL: num(b["ttl"]), Weight: w, Off: s.rows[i].Off}
			s.writes++
			return ok(rec(s.rows[i]))
		case "record/operate/":
			i := s.find(num(b["record_id"]))
			if i < 0 || str(b["status"]) != "delete" {
				return 200, map[string]any{"code": 1, "message": "missing"}
			}
			s.rows = slices.Delete(s.rows, i, i+1)
			s.writes++
			return ok(nil)
		}
		t.Errorf("unexpected DNS.COM request %s", r.Path)
		return 404, nil
	}
}

// ---- JD Cloud --------------------------------------------------------------

func jdcloudCfg() Config {
	return Config{Provider: "jdcloud", Credentials: map[string]string{"access_key_id": "FAKE_M712_ACCESS_ID", "access_key_secret": "FAKE_M712_SECRET"}}
}

var jdBase = regexp.MustCompile(`^/v2/regions/cn-north-1/domain(?:/(\d+)/(viewTree|ResourceRecord)(?:/(\d+))?)?$`)

func jdcloudHandler(t *testing.T) func(*m712Store, m712Seen) (int, any) {
	ok := func(result any) (int, any) { return 200, map[string]any{"requestId": "fake", "result": result} }
	rec := func(row m712Row) map[string]any {
		view, _ := strconv.ParseInt(row.View, 10, 64)
		status := "2"
		if row.Off {
			status = "4"
		}
		return map[string]any{"id": row.ID, "hostRecord": row.Host, "hostValue": row.Value, "ttl": row.TTL, "type": row.Type, "weight": row.Weight, "viewValue": []int64{view}, "resolvingStatus": status}
	}
	return func(s *m712Store, r m712Seen) (int, any) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "JDCLOUD2-HMAC-SHA256 Credential=FAKE_M712_ACCESS_ID/") ||
			r.Header.Get("X-Jdcloud-Nonce") == "" || r.Header.Get("X-Jdcloud-Date") == "" {
			return 401, map[string]any{"error": map[string]any{"status": 401, "code": 401, "message": "FAKE_M712_SECRET"}}
		}
		m := jdBase.FindStringSubmatch(r.Path)
		if m == nil {
			t.Errorf("unexpected JD Cloud request %s %s", r.Method, r.Path)
			return 404, nil
		}
		switch {
		case m[1] == "":
			rows := []any{}
			if q := r.Query.Get("domainId"); q == "" || q == m712Zone {
				rows = append(rows, map[string]any{"id": num(m712Zone), "domainName": "example.co.uk", "packId": 1}, map[string]any{"id": 17, "domainName": "other-example.co.uk", "packId": 0})
			}
			return ok(map[string]any{"dataList": rows, "totalCount": len(rows), "totalPage": 1, "currentCount": len(rows)})
		case m[2] == "viewTree":
			if r.Query.Get("packId") != "1" || r.Query.Get("viewId") != "-1" {
				t.Errorf("view query %v", r.Query)
			}
			return ok(map[string]any{"data": []any{
				map[string]any{"label": "默认", "value": 0, "viewName": "default", "children": []any{}},
				map[string]any{"label": "电信", "value": 1, "children": []any{map[string]any{"label": "北京", "value": 11}}},
				map[string]any{"label": "移动", "value": 3, "disabled": true},
				map[string]any{"label": "境外", "value": 7},
			}})
		case r.Method == "GET":
			rows := []any{}
			for _, row := range s.rows {
				rows = append(rows, rec(row))
			}
			return ok(map[string]any{"dataList": rows, "totalCount": len(rows), "totalPage": 1, "currentCount": len(rows)})
		}
		var b struct {
			Req map[string]any `json:"req"`
		}
		_ = json.Unmarshal(r.Body, &b)
		row := m712Row{Host: str(b.Req["hostRecord"]), Type: str(b.Req["type"]), Value: str(b.Req["hostValue"]), View: str(b.Req["viewValue"]), TTL: num(b.Req["ttl"]), Weight: num(b.Req["weight"])}
		switch r.Method {
		case "POST":
			return ok(map[string]any{"dataList": map[string]any{"id": s.add(row).ID}})
		case "PUT":
			i := s.find(num(m[3]))
			if i < 0 || str(b.Req["domainName"]) != "example.co.uk" {
				return 404, map[string]any{"error": map[string]any{"status": 404, "code": 404, "message": "FAKE_M712_SECRET"}}
			}
			row.ID, row.Off = s.rows[i].ID, s.rows[i].Off
			if b.Req["weight"] == nil {
				row.Weight = s.rows[i].Weight
			}
			s.rows[i] = row
			s.writes++
			return ok(map[string]any{})
		case "DELETE":
			i := s.find(num(m[3]))
			if i < 0 {
				return 404, map[string]any{"error": map[string]any{"status": 404, "code": 404, "message": "gone"}}
			}
			s.rows = slices.Delete(s.rows, i, i+1)
			s.writes++
			return ok(nil)
		}
		t.Errorf("unexpected JD Cloud request %s %s", r.Method, r.Path)
		return 404, nil
	}
}

// ---- shared contract run ---------------------------------------------------

type m712Case struct {
	name      string
	cfg       func() Config
	handler   func(*testing.T) func(*m712Store, m712Seen) (int, any)
	wantLines []string
	maxWeight int64 // The vendor's own weight ceiling (below the shared 100).
	noLine    string
}

var m712Cases = []m712Case{
	{"dnsla", dnslaCfg, dnslaHandler, []string{"CN", "CN_GUANGDONG", "CN_TELECOM", "DEFAULT"}, 10, "CN_BEIJING"},
	{"dns51", dns51Cfg, dns51Handler, []string{"CN", "CN_EDU", "CN_MOBILE", "CN_TELECOM", "CN_UNICOM", "DEFAULT"}, 55, "CN_BEIJING"},
	{"dnscom", dnscomCfg, dnscomHandler, []string{"CN_TELECOM", "DEFAULT"}, 55, "CN_BEIJING"},
	{"jdcloud", jdcloudCfg, jdcloudHandler, []string{"CN_TELECOM", "DEFAULT", "OVERSEAS"}, 100, "CN_BEIJING"},
}

func lineCodes(rows []Line) []string {
	out := make([]string, 0, len(rows))
	for _, l := range rows {
		out = append(out, l.Code)
	}
	return out
}

// U-054/U-055: native IDs, explicit zone, exact identity, per-zone lines.
func TestM712NativeContract(t *testing.T) {
	for _, tc := range m712Cases {
		t.Run(tc.name, func(t *testing.T) {
			p, net := newM712(t, tc.cfg(), tc.handler(t))
			ctx := context.Background()
			caps := p.Capabilities()
			if caps.Provider != tc.name || !caps.Lines || !caps.Weights || caps.RecordSets {
				t.Fatalf("capabilities %+v", caps)
			}
			if err := p.VerifyCredentials(ctx); err != nil {
				t.Fatal(err)
			}
			z, err := p.FindZone(ctx, "Example.CO.uk")
			if err != nil || z.ID != m712Zone || z.Name != testDomain || z.Provider != tc.name {
				t.Fatalf("zone %+v %v", z, err)
			}
			if _, err = p.FindZone(ctx, "missing.example.org"); err == nil {
				t.Fatal("unknown zone found")
			} else {
				requireKind(t, err, NotFound)
			}
			lines, err := p.Lines(ctx, z)
			if err != nil || !slices.Equal(lineCodes(lines), tc.wantLines) {
				t.Fatalf("lines %v %v", lineCodes(lines), err)
			}
			// R-LINE-04: a line the vendor did not offer is refused, never replaced by DEFAULT.
			_, err = p.UpsertRecord(ctx, z, Record{Name: "www." + testDomain, Type: "A", Values: []string{"203.0.113.10"}, TTL: 600, Line: tc.noLine})
			requireKind(t, err, Unsupported)
			if net.store.writes != 0 {
				t.Fatal("unsupported line caused a mutation")
			}

			w := int64(5)
			created, err := p.UpsertRecord(ctx, z, Record{Name: "WWW." + testDomain + ".", Type: "A", Values: []string{"203.0.113.10"}, TTL: 600, Weight: &w})
			if err != nil || created.ID == "" || created.Line != "DEFAULT" || created.TTL != 600 || created.Name != "www."+testDomain {
				t.Fatalf("create %+v %v", created, err)
			}
			if created.Weight == nil || *created.Weight != 5 || !created.Enabled {
				t.Fatalf("create weight/state %+v", created)
			}
			if created.ID != strconv.FormatInt(m712First, 10) {
				t.Fatalf("native ID rounded: %s", created.ID)
			}
			// Empty ID only creates: the same name and line is a second native object, never an adoption.
			twin, err := p.UpsertRecord(ctx, z, Record{Name: "www." + testDomain, Type: "A", Values: []string{"203.0.113.11"}, TTL: 600})
			if err != nil || twin.ID == created.ID {
				t.Fatalf("twin %+v %v", twin, err)
			}
			writes := net.store.writes
			// An unchanged update is read-only.
			same, err := p.UpsertRecord(ctx, z, Record{ID: created.ID, Name: "www." + testDomain, Type: "A", Values: []string{"203.0.113.10"}, TTL: 600})
			if err != nil || same.ID != created.ID || net.store.writes != writes {
				t.Fatalf("noop %+v %v writes %d/%d", same, err, net.store.writes, writes)
			}
			updated, err := p.UpsertRecord(ctx, z, Record{ID: created.ID, Name: "www." + testDomain, Type: "A", Values: []string{"203.0.113.12"}, TTL: 300})
			if err != nil || updated.ID != created.ID || updated.TTL != 300 || !slices.Equal(updated.Values, []string{"203.0.113.12"}) || updated.Weight == nil || *updated.Weight != 5 {
				t.Fatalf("update %+v %v (an omitted weight keeps the current one)", updated, err)
			}
			// Update identity: a different name or type is a conflict and changes nothing.
			writes = net.store.writes
			_, err = p.UpsertRecord(ctx, z, Record{ID: created.ID, Name: "api." + testDomain, Type: "A", Values: []string{"203.0.113.12"}, TTL: 300})
			requireKind(t, err, Conflict)
			if net.store.writes != writes {
				t.Fatal("identity mismatch mutated")
			}

			rows, err := p.ListRecords(ctx, z, RecordFilter{Name: "www." + testDomain, Type: "A", Line: "DEFAULT"})
			if err != nil || len(rows) != 2 {
				t.Fatalf("list %+v %v", rows, err)
			}
			// Non-default line is its own native object.
			telecom, err := p.UpsertRecord(ctx, z, Record{Name: "www." + testDomain, Type: "A", Values: []string{"203.0.113.20"}, TTL: 600, Line: "CN_TELECOM"})
			if err != nil || telecom.Line != "CN_TELECOM" || telecom.NativeLineID == "" || telecom.NativeLineID == created.NativeLineID {
				t.Fatalf("telecom %+v %v", telecom, err)
			}

			// M6-06: ACME TXT values are written unquoted and read back unquoted.
			txt, err := p.UpsertRecord(ctx, z, Record{Name: "_acme-challenge." + testDomain, Type: "TXT", Values: []string{"TEST_ONLY_acme_value_0123456789"}, TTL: 600})
			if err != nil || txt.Type != "TXT" || !slices.Equal(txt.Values, []string{"TEST_ONLY_acme_value_0123456789"}) || txt.Weight != nil {
				t.Fatalf("txt %+v %v", txt, err)
			}

			// Delete is by native ID after an exact lookup; a second delete is NotFound.
			if err = p.DeleteRecord(ctx, z, created.ID); err != nil {
				t.Fatal(err)
			}
			requireKind(t, p.DeleteRecord(ctx, z, created.ID), NotFound)
			rows, _ = p.ListRecords(ctx, z, RecordFilter{ID: created.ID})
			if len(rows) != 0 {
				t.Fatalf("deleted record remains %+v", rows)
			}
			rows, _ = p.ListRecords(ctx, z, RecordFilter{})
			if len(rows) != 3 {
				t.Fatalf("other records were touched: %d", len(rows))
			}
		})
	}
}

// R-LINE-04 / U-054: weights outside the vendor's own range are refused before any write.
func TestM712VendorWeightRange(t *testing.T) {
	for _, tc := range m712Cases {
		t.Run(tc.name, func(t *testing.T) {
			p, net := newM712(t, tc.cfg(), tc.handler(t))
			z, err := p.FindZone(context.Background(), testDomain)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range []int64{0, tc.maxWeight + 1} {
				w := w
				_, err = p.UpsertRecord(context.Background(), z, Record{Name: "www." + testDomain, Type: "A", Values: []string{"203.0.113.10"}, TTL: 600, Weight: &w})
				requireKind(t, err, Unsupported)
			}
			if tc.maxWeight == 100 {
				return
			}
			top := tc.maxWeight
			if _, err = p.UpsertRecord(context.Background(), z, Record{Name: "www." + testDomain, Type: "A", Values: []string{"203.0.113.10"}, TTL: 600, Weight: &top}); err != nil {
				t.Fatal(err)
			}
			if net.store.writes != 1 {
				t.Fatalf("writes %d", net.store.writes)
			}
		})
	}
}

// Credentials: required keys, no vendor text or secret in errors, redacted Config.
func TestM712CredentialsAndErrorRedaction(t *testing.T) {
	for _, tc := range m712Cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(Config{Provider: tc.name, Credentials: map[string]string{"unrelated": "x"}})
			requireKind(t, err, Invalid)
			bad := tc.cfg()
			for k := range bad.Credentials {
				bad.Credentials[k] = "FAKE_M712_WRONG"
			}
			p, _ := newM712(t, bad, tc.handler(t))
			err = p.VerifyCredentials(context.Background())
			if err == nil {
				t.Fatal("wrong credentials accepted")
			}
			text := err.Error()
			var e *Error
			if !errors.As(err, &e) {
				t.Fatal("not a dnsprovider error")
			}
			if strings.Contains(text, "FAKE_M712") || strings.Contains(fmt.Sprintf("%+v %v", e, bad), "FAKE_M712") {
				t.Fatalf("secret or vendor text leaked: %s", text)
			}
			if tc.name != "dns51" && tc.name != "dnscom" {
				requireKind(t, err, Unauthorized)
			}
		})
	}
}

// M401 contract for the new vendors: a quoted DNSLA domain serves another domain's records.
func TestM712DNSLAZonePreconditions(t *testing.T) {
	handler := dnslaHandler(t)
	quoted := false
	p, _ := newM712(t, dnslaCfg(), func(s *m712Store, r m712Seen) (int, any) {
		if quoted && r.Path == "/api/domain" {
			return 200, map[string]any{"code": 200, "data": map[string]any{"id": m712Zone, "domain": "example.co.uk.", "quoteDomainId": "9007199254740999"}}
		}
		return handler(s, r)
	})
	if _, err := p.FindZone(context.Background(), testDomain); err != nil {
		t.Fatal(err)
	}
	quoted = true
	_, err := p.FindZone(context.Background(), testDomain)
	requireKind(t, err, Precondition)
}

// R-LINE-04: province and region mapping stays inside the geographic branch.
func TestM712LineMapping(t *testing.T) {
	for _, row := range []struct{ provider, id, name, want string }{
		{"dns51", "0", "", "DEFAULT"}, {"dns51", "285344768", "", "CN_TELECOM"}, {"dns51", "285343744", "", "CN"}, {"dns51", "553648128", "亚洲", ""},
		{"dnsla", "default", "默认", "DEFAULT"}, {"dnsla", "x", "广东", "CN_GUANGDONG"}, {"dnsla", "x", "搜索引擎", ""},
		{"jdcloud", "0", "默认", "DEFAULT"}, {"jdcloud", "9", "北京", ""}, {"jdcloud", "7", "境外", "OVERSEAS"},
		{"dnscom", "1", "电信", "CN_TELECOM"}, {"dnscom", "4", "北京", ""},
	} {
		if got := mappedLine(row.provider, row.id, row.name); got != row.want {
			t.Errorf("%s %s %s: %q != %q", row.provider, row.id, row.name, got, row.want)
		}
	}
	// A vendor that lists the same internal line twice with different IDs is ambiguous.
	_, err := normalizeLines("jdcloud", []Line{{ProviderID: "0", Name: "默认"}, {ProviderID: "1", Name: "电信"}, {ProviderID: "2", Name: "电信"}})
	requireKind(t, err, Protocol)
	// Without a verified DEFAULT line nothing may be written.
	_, err = normalizeLines("jdcloud", []Line{{ProviderID: "1", Name: "电信"}})
	requireKind(t, err, Precondition)
}

// Signing vectors were calculated with Python's standard library from the
// vendors' published algorithms, using fake keys; they are not live signatures.
func TestM712SigningVectors(t *testing.T) {
	m := &md5Wire{secret: "FAKE_M712_SECRET"}
	if got := m.sign(map[string]string{"apiKey": "FAKE_M712_KEY", "domain": testDomain, "page": "1", "pageSize": "100", "timestamp": "1797575405"}); got != "d3410d7247f31bb9970c7c344a622dce" {
		t.Errorf("51DNS vector %s", got)
	}
	if got := m.sign(map[string]string{"api_key": "FAKE_M712_KEY", "domain": m712Zone, "timestamp": "1797575405"}); got != "d97d3c2e50a6ecc057fce0d8cae27898" {
		t.Errorf("DNS.COM vector %s", got)
	}
	const nonce, stamp = "fixed-nonce-0123456789abcdef", "20261218T063005Z"
	get := jdSign("FAKE_M712_ACCESS_ID", "FAKE_M712_SECRET", "GET", jdHost, "/v2/regions/cn-north-1/domain", "domainName=example.co.uk&pageNumber=1&pageSize=100", nil, "application/json", nonce, stamp)
	if !strings.HasSuffix(get, "Signature=b2b4249920f1836b34765e609fa254bbba9aee3209114d68b827fc41920ebb3a") ||
		!strings.HasPrefix(get, "JDCLOUD2-HMAC-SHA256 Credential=FAKE_M712_ACCESS_ID/20261218/cn-north-1/domainservice/jdcloud2_request, SignedHeaders=content-type;host;x-jdcloud-date;x-jdcloud-nonce,") {
		t.Errorf("JD GET vector %s", get)
	}
	post := jdSign("FAKE_M712_ACCESS_ID", "FAKE_M712_SECRET", "POST", jdHost, "/v2/regions/cn-north-1/domain/9007199254740993/ResourceRecord", "",
		[]byte(`{"req":{"hostRecord":"www","hostValue":"203.0.113.10","ttl":600,"type":"A","viewValue":0}}`), "application/json", nonce, stamp)
	if !strings.HasSuffix(post, "Signature=c3d43bc4aa90cf2e2cfab42e4a78bc385c318669992b3c0e25103b5283da3467") {
		t.Errorf("JD POST vector %s", post)
	}
}

// The adapter must send exactly what the signer signed (query order, nonce, time).
func TestM712JDCloudRequestIsSigned(t *testing.T) {
	p, net := newM712(t, jdcloudCfg(), jdcloudHandler(t))
	d := p.(*provider).native.(*jdcloud)
	d.nonce = func() string { return "fixed-nonce-0123456789abcdef" }
	d.signedTime = func() string { return "20261218T063005Z" }
	if _, err := p.FindZone(context.Background(), testDomain); err != nil {
		t.Fatal(err)
	}
	got := net.seen[0]
	want := "JDCLOUD2-HMAC-SHA256 Credential=FAKE_M712_ACCESS_ID/20261218/cn-north-1/domainservice/jdcloud2_request, SignedHeaders=content-type;host;x-jdcloud-date;x-jdcloud-nonce, Signature=b2b4249920f1836b34765e609fa254bbba9aee3209114d68b827fc41920ebb3a"
	if got.Header.Get("Authorization") != want || got.Host != jdHost {
		t.Fatalf("authorization %q host %q", got.Header.Get("Authorization"), got.Host)
	}
}

func TestM712MD5RequestCarriesTimestamp(t *testing.T) {
	p, net := newM712(t, dns51Cfg(), dns51Handler(t))
	p.(*provider).native.(*dns51).m.w.now = func() time.Time { return time.Unix(1797575405, 0) }
	if _, err := p.FindZone(context.Background(), testDomain); err != nil {
		t.Fatal(err)
	}
	body := m712JSON(t, net.seen[0].Body)
	if str(body["timestamp"]) != "1797575405" || str(body["hash"]) != "d3410d7247f31bb9970c7c344a622dce" || net.seen[0].Host != "www.51dns.com" || net.seen[0].Method != "POST" {
		t.Fatalf("request %v %s", body, net.seen[0].Host)
	}
}

// Shapes copied (with fake values) from each vendor's public documentation.
func TestM712DocumentedResponseShapes(t *testing.T) {
	t.Run("dnsla recordList", func(t *testing.T) {
		var res struct {
			Total   flexID        `json:"total"`
			Results []dnslaRecord `json:"results"`
		}
		doc := `{"total":1,"results":[{"id":"85394988049110016","createdAt":1692862151,"updatedAt":1692862151,"domainId":"85371689655342080","groupId":"","groupName":"","host":"www","displayHost":"www","type":1,"lineId":"","lineCode":"","lineName":"","data":"192.0.2.1","displayData":"192.0.2.1","ttl":600,"weight":1,"preference":1,"domaint":false,"system":false,"disable":false}]}`
		if err := json.Unmarshal([]byte(doc), &res); err != nil || res.Total.int() != 1 || res.Results[0].ID != "85394988049110016" || res.Results[0].TTL != 600 {
			t.Fatalf("%v %+v", err, res)
		}
	})
	t.Run("51dns domain list", func(t *testing.T) {
		var out struct {
			dns51Page
			Data []dns51Domain `json:"data"`
		}
		doc := `{"recordCount":"1","pageSize":15,"page":1,"pageCount":1,"data":[{"domainsID":"101","nsGroupID":"10","groupID":"0","domains":"example.com","state":0,"userLock":0,"adminLock":0,"healthState":1,"view_type":"2,3"}]}`
		if err := json.Unmarshal([]byte(doc), &out); err != nil || out.Count.int() != 1 || out.Data[0].ID != "101" {
			t.Fatalf("%v %+v", err, out)
		}
	})
	t.Run("51dns record shapes", func(t *testing.T) {
		for _, doc := range []string{
			`{"domainID":1,"recordID":9007199254740995,"record":"www","viewID":0,"type":"A","value":"192.0.2.1","TTL":600,"mx":1,"state":0,"remark":""}`,
			`[{"domainID":"1","recordID":"9007199254740995","record":"www","viewID":"0","type":"A","value":"192.0.2.1","TTL":600,"mx":1,"state":0,"remark":""}]`,
			`{"data":{"domainID":"1","recordID":"9007199254740995","record":"www","viewID":"0","type":"A","value":"192.0.2.1","TTL":600,"mx":1,"state":0}}`,
		} {
			var row dns51Record
			if err := objectOrFirst(json.RawMessage(doc), &row); err != nil || row.ID != "9007199254740995" || row.TTL != 600 {
				t.Errorf("%s: %v %+v", doc, err, row)
			}
		}
		var row dns51Record
		if objectOrFirst(json.RawMessage(`[]`), &row) == nil || objectOrFirst(json.RawMessage(`null`), &row) == nil {
			t.Error("empty responses must be refused")
		}
	})
	t.Run("jdcloud viewTree", func(t *testing.T) {
		var res struct {
			Data []jdView `json:"data"`
		}
		doc := `{"data":[{"disabled":false,"label":"默认","leaf":true,"value":0,"viewName":"default","children":null}]}`
		if err := json.Unmarshal([]byte(doc), &res); err != nil || len(res.Data) != 1 || res.Data[0].Label != "默认" {
			t.Fatalf("%v %+v", err, res)
		}
	})
}

// A bare array carries no total, so a truncated DNS.COM page could not be detected.
func TestM712DNSCOMRefusesUnpagedResponse(t *testing.T) {
	handler := dnscomHandler(t)
	p, _ := newM712(t, dnscomCfg(), func(s *m712Store, r m712Seen) (int, any) {
		if r.Path == "/api/record/lists/" {
			return 200, map[string]any{"code": 0, "data": []any{}}
		}
		return handler(s, r)
	})
	z, err := p.FindZone(context.Background(), testDomain)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ListRecords(context.Background(), z, RecordFilter{})
	requireKind(t, err, Protocol)
}

// HTTP-level failures keep the shared classification and never echo the body.
func TestM712HTTPFailures(t *testing.T) {
	for _, tc := range m712Cases {
		t.Run(tc.name, func(t *testing.T) {
			p, _ := newM712(t, tc.cfg(), func(*m712Store, m712Seen) (int, any) {
				return 429, map[string]any{"code": 2, "message": "slow down FAKE_M712_SECRET"}
			})
			err := p.VerifyCredentials(context.Background())
			e := requireKind(t, err, RateLimited)
			if !e.Retryable || strings.Contains(err.Error(), "FAKE_M712") {
				t.Fatalf("%+v", e)
			}
		})
	}
}

// U-106: DNSDUN has no readable public API documentation, so it is not constructible.
func TestM712DNSDUNIsNotAvailable(t *testing.T) {
	_, err := New(Config{Provider: "dnsdun", Credentials: map[string]string{"api_key": "FAKE_M712_KEY", "api_secret": "FAKE_M712_SECRET"}})
	requireKind(t, err, Unsupported)
}
