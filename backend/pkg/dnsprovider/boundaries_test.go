package dnsprovider

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func pageNumber(q request) int {
	if v := q.Query.Get("page"); v != "" {
		n, _ := strconv.Atoi(v)
		return n - 1
	}
	if v := q.Form.Get("PageNumber"); v != "" {
		n, _ := strconv.Atoi(v)
		return n - 1
	}
	if v := q.Query.Get("offset"); v != "" {
		n, _ := strconv.Atoi(v)
		return n / 100
	}
	if v := q.Form.Get("offset"); v != "" {
		n, _ := strconv.Atoi(v)
		return n / 100
	}
	if v, ok := q.JSON["Offset"].(json.Number); ok {
		n, _ := strconv.Atoi(string(v))
		return n / 100
	}
	return 0
}

func paged(t *testing.T, profile string, raw []byte, page int, duplicate bool) []byte {
	t.Helper()
	doc := jsonObject(t, raw)
	var parent map[string]any
	var key, idKey, valueKey string
	switch profile {
	case "aliyun":
		parent = doc["DomainRecords"].(map[string]any)
		key, idKey, valueKey = "Record", "RecordId", "Value"
		doc["TotalCount"] = 101
	case "dnspod_tc":
		parent = doc["Response"].(map[string]any)
		key, idKey, valueKey = "RecordList", "RecordId", "Value"
		parent["RecordCountInfo"].(map[string]any)["TotalCount"] = 101
	case "dnspod_token", "dnspod_intl":
		parent = doc
		key, idKey, valueKey = "records", "id", "value"
		doc["info"].(map[string]any)["record_total"] = "101"
	case "huaweicloud":
		parent = doc
		key, idKey, valueKey = "recordsets", "id", "records"
		doc["metadata"].(map[string]any)["total_count"] = 101
	case "cloudflare":
		parent = doc
		key, idKey, valueKey = "result", "id", "content"
		info := doc["result_info"].(map[string]any)
		info["total_pages"], info["total_count"], info["page"] = 2, 101, page+1
	}
	base := parent[key].([]any)[0]
	count := 100
	if page == 1 {
		count = 1
	}
	rows := make([]any, 0, count)
	for i := range count {
		row := jsonObject(t, encodeObject(t, base))
		index := page*100 + i
		if duplicate && page == 1 {
			index = 0
		}
		id := strconv.FormatInt(9007199254740995+int64(index), 10)
		if profile == "dnspod_tc" {
			row[idKey] = json.Number(id)
		} else {
			row[idKey] = id
		}
		value := fmt.Sprintf("192.0.2.%d", index+1)
		if profile == "huaweicloud" {
			row[valueKey] = []string{value}
		} else {
			row[valueKey] = value
		}
		rows = append(rows, row)
	}
	parent[key] = rows
	return encodeObject(t, doc)
}

// M4-01: native pagination must be complete, with no duplicate IDs or partial success.
func TestM401Pagination(t *testing.T) {
	for _, profile := range profiles {
		for _, scenario := range []string{"complete", "duplicate", "second_page_error"} {
			t.Run(profile+"/"+scenario, func(t *testing.T) {
				p, r, z := newReplay(t, profile)
				pages := 0
				r.override = func(q request, phase string, raw json.RawMessage) (int, []byte) {
					if phase != "page" {
						return 200, raw
					}
					pages++
					page := pageNumber(q)
					if page > 1 {
						t.Fatal("paginator continued past last page")
					}
					if scenario == "second_page_error" && page == 1 {
						return 503, []byte(`{"message":"FAKE_M401_UNAVAILABLE"}`)
					}
					return 200, paged(t, profile, raw, page, scenario == "duplicate")
				}
				rows, err := p.ListRecords(context.Background(), z, RecordFilter{})
				if scenario == "complete" {
					if err != nil || len(rows) != 101 || rows[100].ID != "9007199254741095" {
						t.Fatalf("pagination %d %v", len(rows), err)
					}
				} else {
					if err == nil || rows != nil {
						t.Fatal("partial/duplicate result reported success")
					}
				}
				if pages != 2 || len(r.mutations()) != 0 {
					t.Fatal("pagination or side effects")
				}
			})
		}
	}
}

// U-055 / R-LINE-04: per-domain grades are fetched, never supplied by a caller or
// carried through a mutable "last zone" on a shared Provider.
func TestM401ZoneScopedLinesConcurrent(t *testing.T) {
	for _, profile := range []string{"aliyun", "dnspod_tc", "dnspod_token", "dnspod_intl"} {
		t.Run(profile, func(t *testing.T) {
			p, r, first := newReplay(t, profile)
			second := first
			second.Name = "second.example.net"
			second.ID = "9007199254740997"
			if profile == "aliyun" {
				second.ID = "zone-2"
			}
			r.override = func(q request, phase string, raw json.RawMessage) (int, []byte) {
				doc := jsonObject(t, raw)
				if phase == "zone" {
					switch profile {
					case "aliyun":
						name := q.Form.Get("DomainName")
						if name == second.Name {
							doc["DomainName"], doc["DomainId"], doc["RecordLineTreeJson"] = second.Name, second.ID, `{"default":{},"telecom":{}}`
						} else {
							doc["RecordLineTreeJson"] = `{"default":{}}`
						}
					case "dnspod_tc":
						row := doc["Response"].(map[string]any)["DomainInfo"].(map[string]any)
						if q.JSON["Domain"] == second.Name {
							row["Domain"], row["DomainId"], row["Grade"] = second.Name, json.Number(second.ID), "DP_PLUS"
						}
					default:
						row := doc["domain"].(map[string]any)
						if q.Form.Get("domain") == second.Name {
							row["name"], row["id"], row["grade"] = second.Name, second.ID, "DP_Plus"
						}
					}
				}
				if phase == "lines" {
					if profile == "dnspod_tc" {
						secondQuery := q.JSON["Domain"] == second.Name
						grade, id := "DP_FREE", first.ID
						if secondQuery {
							grade, id = "DP_PLUS", second.ID
						}
						if q.JSON["DomainGrade"] != grade || q.JSON["DomainId"] != json.Number(id) {
							t.Error("zone/grade crossed")
						}
						if !secondQuery {
							doc["Response"].(map[string]any)["LineList"] = []any{map[string]any{"LineId": "0", "Name": "默认"}}
						}
					} else {
						secondQuery := q.Form.Get("domain_id") == second.ID
						grade := "DP_Free"
						if secondQuery {
							grade = "DP_Plus"
						}
						if q.Form.Get("domain_grade") != grade {
							t.Error("zone/grade crossed")
						}
						if profile == "dnspod_token" && !secondQuery {
							doc["lines"] = []string{"默认"}
							doc["line_ids"] = map[string]string{"默认": "0"}
						}
						if profile == "dnspod_intl" && secondQuery {
							doc["lines"].(map[string]any)["telecom"] = map[string]any{"name": "China Telecom", "sub_area": map[string]any{}}
						}
					}
				}
				return 200, encodeObject(t, doc)
			}
			var wg sync.WaitGroup
			for i := range 24 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					z, want := first, 1
					if i%2 == 1 {
						z, want = second, 2
					}
					lines, err := p.Lines(context.Background(), z)
					if err != nil || len(lines) != want {
						t.Errorf("zone %s lines %v %v", z.ID, lines, err)
					}
				}()
			}
			wg.Wait()
			if len(r.mutations()) != 0 {
				t.Fatal("Lines wrote data")
			}
		})
	}
}

func TestM401UnknownLinesAndMalformedSuccessRefused(t *testing.T) {
	for _, profile := range profiles {
		t.Run(profile, func(t *testing.T) {
			p, r, z := newReplay(t, profile)
			r.override = func(_ request, phase string, raw json.RawMessage) (int, []byte) {
				if phase == "page" {
					return 200, []byte(`{}`)
				}
				return 200, raw
			}
			rows, err := p.ListRecords(context.Background(), z, RecordFilter{})
			if err == nil || rows != nil {
				t.Fatal("malformed success became empty result")
			}
			if len(r.mutations()) != 0 {
				t.Fatal("readonly wrote data")
			}
		})
	}
	for _, profile := range []string{"aliyun", "dnspod_tc", "dnspod_token", "dnspod_intl", "huaweicloud"} {
		t.Run("unknown_lines/"+profile, func(t *testing.T) {
			p, r, z := newReplay(t, profile)
			r.override = func(_ request, phase string, raw json.RawMessage) (int, []byte) {
				if phase == "lines" || profile == "aliyun" && phase == "zone" {
					doc := jsonObject(t, raw)
					switch profile {
					case "aliyun":
						doc["RecordLineTreeJson"] = `{"unknown":{}}`
					case "dnspod_tc":
						doc["Response"].(map[string]any)["LineList"] = []any{}
					case "dnspod_token":
						doc["lines"], doc["line_ids"] = []string{}, map[string]string{}
					case "dnspod_intl":
						doc["lines"] = map[string]any{}
					case "huaweicloud":
						doc["lines"], doc["metadata"] = []any{}, map[string]any{"total_count": 0}
					}
					return 200, encodeObject(t, doc)
				}
				if phase == "zone_lines" && profile == "huaweicloud" {
					return 200, []byte(`{"lines":[],"metadata":{"total_count":0}}`)
				}
				return 200, raw
			}
			_, err := p.Lines(context.Background(), z)
			if err == nil {
				t.Fatal("unknown capability accepted")
			}
		})
	}
}

func TestM401CredentialAndErrorRedaction(t *testing.T) {
	c := config("cloudflare")
	c.HTTPClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if strings.Contains(fmt.Sprintf("%+v %#v", c, c), "FAKE_M401") {
		t.Fatal("Config formatting leaked credentials")
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "FAKE_M401") {
		t.Fatal("Config JSON leaked credentials")
	}
	for _, status := range []int{200, 401, 429, 500, 302} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			p, r, z := newReplay(t, "cloudflare")
			r.override = func(_ request, phase string, raw json.RawMessage) (int, []byte) {
				if phase == "write" {
					return status, []byte(`{"success":false,"errors":[{"code":9999,"message":"FAKE_M401_CLOUDFLARE_TOKEN"}],"result":null}`)
				}
				return 200, raw
			}
			_, err := p.UpsertRecord(context.Background(), z, Record{Name: "m401." + testDomain, Type: "A", Values: []string{"192.0.2.20"}, TTL: 600})
			var e *Error
			if !errors.As(err, &e) || strings.Contains(err.Error(), "FAKE_M401") {
				t.Fatalf("unsafe error %v", err)
			}
			if status == 500 && !e.Uncertain {
				t.Fatal("lost ambiguous external effect")
			}
			if status == 429 && !e.Retryable {
				t.Fatal("rate limit not retryable")
			}
		})
	}
	c = config("aliyun")
	c.HTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, fmt.Errorf("FAKE_M401_SECRET") })}
	p, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	err = p.VerifyCredentials(context.Background())
	if err == nil || strings.Contains(err.Error(), "FAKE_M401_SECRET") {
		t.Fatal("network error leaked")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p, _, z := newReplay(t, "cloudflare")
	_, err = p.ListRecords(ctx, z, RecordFilter{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("context cancellation lost: %v", err)
	}
}

func TestM401TLSAndRedirectBoundaries(t *testing.T) {
	c := config("cloudflare")
	c.HTTPClient = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	_, err := New(c)
	requireKind(t, err, Invalid)
	var mu sync.Mutex
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		if r.URL.Path == "/trap" {
			t.Error("followed redirect with credentials")
		}
		http.Redirect(w, r, "/trap", http.StatusFound)
	}))
	defer server.Close()
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	root := x509.NewCertPool()
	root.AddCert(server.Certificate())
	c = config("cloudflare")
	c.HTTPClient = &http.Client{Transport: &http.Transport{DialContext: dial, TLSClientConfig: &tls.Config{RootCAs: root, ServerName: "example.com"}}}
	p, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.VerifyCredentials(context.Background()); err == nil {
		t.Fatal("redirect treated as success")
	}
	mu.Lock()
	count := requests
	mu.Unlock()
	if count != 1 {
		t.Fatal("redirect followed")
	}
	bad := config("cloudflare")
	bad.HTTPClient = &http.Client{Transport: &http.Transport{DialContext: dial}}
	p, err = New(bad)
	if err != nil {
		t.Fatal(err)
	}
	err = p.VerifyCredentials(context.Background())
	requireKind(t, err, Transport)
	mu.Lock()
	count = requests
	mu.Unlock()
	if count != 1 {
		t.Fatal("untrusted CA reached HTTP")
	}
	// Client deadlines are retained when supplied explicitly.
	client := &http.Client{Timeout: time.Millisecond, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })}
	c = config("cloudflare")
	c.HTTPClient = client
	p, err = New(c)
	if err != nil {
		t.Fatal(err)
	}
	err = p.VerifyCredentials(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline lost: %v", err)
	}
}
