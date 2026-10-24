package dnsprovider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// M4-01: frozen vectors use an independent Python standard-library reference,
// including the complete provider canonical request and only FAKE_M401 keys.
func TestM401SigningVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/signatures.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors map[string]string
	if err = json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"aliyun", "dnspod_tc", "huaweicloud"} {
		t.Run(profile, func(t *testing.T) {
			p, r, _ := newReplay(t, profile)
			fixed := func() time.Time { return time.Unix(1609459200, 0) }
			switch d := p.(*provider).native.(type) {
			case *aliyun:
				d.w.now = fixed
				d.nonce = func() string { return "00000000000000000000000000000001" }
			case *tencent:
				d.w.now = fixed
			case *huawei:
				d.w.now = fixed
			}
			if _, err := p.FindZone(context.Background(), testDomain); err != nil {
				t.Fatal(err)
			}
			q := r.requests[0]
			switch profile {
			case "aliyun":
				if q.Form.Get("Signature") != vectors["aliyun"] {
					t.Fatal("Aliyun canonical signature mismatch")
				}
			case "dnspod_tc":
				if !strings.HasSuffix(q.Header.Get("Authorization"), "Signature="+vectors["tencent"]) {
					t.Fatal("TC3 canonical signature mismatch")
				}
			case "huaweicloud":
				if !strings.HasSuffix(q.Header.Get("Authorization"), "Signature="+vectors["huawei"]) {
					t.Fatal("Huawei canonical signature mismatch")
				}
			}
		})
	}
}

func TestM401FactoryAndCredentialSnapshot(t *testing.T) {
	for _, profile := range profiles {
		t.Run(profile, func(t *testing.T) {
			c := config(profile)
			c.Credentials = nil
			_, err := New(c)
			requireKind(t, err, Invalid)
		})
	}
	_, err := New(Config{Provider: "unsupported"})
	requireKind(t, err, Unsupported)
	c := config("dnspod_token")
	c.ContactEmail = ""
	_, err = New(c)
	requireKind(t, err, Invalid)
	c = config("dnspod_tc")
	c.Credentials["login_token"] = "FAKE_M401_OTHER"
	_, err = New(c)
	requireKind(t, err, Invalid)
	c = config("aliyun")
	original := c.Credentials["access_key_id"]
	c.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("AccessKeyId") != original {
			t.Fatal("caller mutated construction credentials")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"RequestId":"FAKE_M401_REQUEST","TotalCount":0}`)), Request: r}, nil
	})}
	p, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	c.Credentials["access_key_id"] = "FAKE_M401_REPLACED"
	if err = p.VerifyCredentials(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestM401NoopUpdatesAndDNSValueCanonicalization(t *testing.T) {
	for _, profile := range profiles {
		t.Run(profile+"/noop", func(t *testing.T) {
			p, r, z := newReplay(t, profile)
			values := []string{"192.0.2.10"}
			if profile == "huaweicloud" {
				values = append(values, "192.0.2.11")
			}
			_, err := p.UpsertRecord(context.Background(), z, Record{ID: testRecordID, Name: "m401." + testDomain, Type: "A", TTL: 600, Values: values})
			if err != nil || len(r.mutations()) != 0 {
				t.Fatalf("unchanged record wrote DNS: %v", err)
			}
		})
		for _, typ := range []string{"AAAA", "CNAME"} {
			t.Run(profile+"/"+typ, func(t *testing.T) {
				p, r, z := newReplay(t, profile)
				value, native := "2001:db8::1", "2001:0db8:0:0:0:0:0:1"
				if typ == "CNAME" {
					value, native = "Origin.Example.Test.", "origin.example.test."
				}
				r.override = func(_ request, phase string, raw json.RawMessage) (int, []byte) {
					if phase != "write" {
						return 200, raw
					}
					doc := jsonObject(t, raw)
					switch profile {
					case "cloudflare":
						row := doc["result"].(map[string]any)
						row["type"], row["content"] = typ, native
					case "huaweicloud":
						doc["type"], doc["records"] = typ, []string{native}
					}
					return 200, encodeObject(t, doc)
				}
				out, err := p.UpsertRecord(context.Background(), z, Record{Name: "m401." + testDomain, Type: typ, Values: []string{value}, TTL: 600})
				if err != nil {
					t.Fatal(err)
				}
				expected := "2001:db8::1"
				if typ == "CNAME" {
					expected = "origin.example.test"
				}
				if len(out.Values) != 1 || out.Values[0] != expected {
					t.Fatal("canonical DNS value lost")
				}
			})
		}
	}
}

func TestM401MutationAcknowledgementsMustCarryIdentity(t *testing.T) {
	for _, profile := range profiles {
		t.Run(profile, func(t *testing.T) {
			p, r, z := newReplay(t, profile)
			r.override = func(_ request, phase string, raw json.RawMessage) (int, []byte) {
				if phase != "write" {
					return 200, raw
				}
				doc := jsonObject(t, raw)
				switch profile {
				case "aliyun":
					delete(doc, "RecordId")
				case "dnspod_tc":
					delete(doc["Response"].(map[string]any), "RecordId")
				case "dnspod_token", "dnspod_intl":
					delete(doc, "record")
				case "cloudflare":
					delete(doc["result"].(map[string]any), "id")
				case "huaweicloud":
					delete(doc, "id")
				}
				return 200, encodeObject(t, doc)
			}
			_, err := p.UpsertRecord(context.Background(), z, Record{Name: "m401." + testDomain, Type: "A", Values: []string{"192.0.2.20"}, TTL: 600})
			e := requireKind(t, err, Protocol)
			if !e.Uncertain {
				t.Fatal("mutation could have happened without an acknowledgement ID")
			}
			if len(r.mutations()) != 1 {
				t.Fatal("retried ambiguous mutation")
			}
		})
	}
}

func TestM401NativeLineMapping(t *testing.T) {
	for _, row := range []struct{ provider, id, name, want string }{
		{"aliyun", "internal", "", "CN"}, {"aliyun", "cn_region_guangdong", "", "CN_GUANGDONG"}, {"aliyun", "cn_region_shannxi", "", "CN_SHAANXI"},
		{"aliyun", "cn_telecom_guangdong", "", ""}, {"huaweicloud", "Abroad", "", "OVERSEAS"}, {"huaweicloud", "Guangdong", "", "CN_GUANGDONG"}, {"huaweicloud", "Dianxin_Guangdong", "", ""},
		{"dnspod", "15=14", "广东", "CN_GUANGDONG"}, {"dnspod_intl", "other", "unknown", ""},
	} {
		if got := mappedLine(row.provider, row.id, row.name); got != row.want {
			t.Errorf("%s %s: %s != %s", row.provider, row.id, got, row.want)
		}
	}
	_, err := normalizeLines("dnspod", []Line{{ProviderID: "0", Name: "默认"}, {ProviderID: "1", Name: "默认"}})
	requireKind(t, err, Protocol)
}

func TestM401ResponseSizeAndReadFailure(t *testing.T) {
	for _, body := range []io.Reader{strings.NewReader(strings.Repeat("x", maxResponseBytes+1)), brokenReader{}} {
		c := config("cloudflare")
		c.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(body), Request: r}, nil
		})}
		p, err := New(c)
		if err != nil {
			t.Fatal(err)
		}
		err = p.VerifyCredentials(context.Background())
		requireKind(t, err, Protocol)
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("FAKE_M401_READ_FAILURE") }
