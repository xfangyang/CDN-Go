package configbundle

import (
	"encoding/json"
	"strings"
	"testing"
)

// U-043: explicit empty resets a page, absent inherits; unsafe size/keys/encoding cannot enter a bundle.
func TestM305PageContract(t *testing.T) {
	pages, err := MergeErrorPages(map[string]string{"403": "global", "400": "global"}, map[string]string{"403": ""})
	if err != nil || pages["403"] != "" || pages["400"] != "global" {
		t.Fatal(pages, err)
	}
	for _, v := range []map[string]string{{"unknown": "x"}, {"403": strings.Repeat("x", 262145)}, {"403": string([]byte{255})}} {
		if ValidateErrorPages(v) == nil {
			t.Fatal("invalid page accepted")
		}
	}
	if ValidateErrorPages(map[string]string{"403": strings.Repeat("x", 262144)}) != nil {
		t.Fatal("maximum page rejected")
	}
	b := testBundle()
	b.ErrorPages = pages
	wire, err := Encode(b)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(wire)
	if err != nil || decoded.ErrorPages["400"] != "global" {
		t.Fatal(err)
	}
}

// U-043/R-SITE-05: the future domain integration consumes strict, port-aware base contracts.
func TestM305RoutingAndLogContracts(t *testing.T) {
	site := `{"id":"9007199254740993","user_id":"1","user_package_id":"2","hosts":["a.test.invalid","*.test.invalid"],"http_ports":[80],"https_ports":[443],"disable_reasons":[]}`
	v, err := ParseSite([]byte(site))
	if err != nil || v.LogOptions.RequestBodyLimitKiB != 4 || v.LogOptions.RequestBody {
		t.Fatal(v, err)
	}
	for _, options := range []string{`{"request_body":true,"request_body_limit_kib":64}`, `{"request_headers":false,"response_headers":true}`} {
		if _, err = ParseSite([]byte(strings.TrimSuffix(site, "}") + `,"log_options":` + options + `}`)); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{`null`, `{"request_body":null}`, `{"request_body":1}`, `{"request_body_limit_kib":0}`, `{"request_body_limit_kib":65}`, `{"request_body_limit_kib":1.5}`, `{"request_body_limit_kib":1e1}`, `{"unknown":true}`} {
		if _, err = ParseSite([]byte(strings.TrimSuffix(site, "}") + `,"log_options":` + bad + `}`)); err == nil {
			t.Fatal("invalid log contract", bad)
		}
	}
	for _, pair := range [][2]string{{`"a.test.invalid"`, `"bad;nginx"`}, {`[443]`, `[80]`}, {`"9007199254740993"`, `"01"`}, {`"disable_reasons":[]`, `"disable_reasons":["BAD"]`}, {`[80]`, `[]`}} {
		raw := strings.Replace(site, pair[0], pair[1], 1)
		// [] HTTP ports are legal because HTTPS still exists.
		if pair[0] == "[80]" {
			raw = strings.Replace(raw, "[443]", "[]", 1)
		}
		if _, err = ParseSite([]byte(raw)); err == nil {
			t.Fatal("bad route accepted", raw)
		}
	}
	stream := `{"id":"1","user_id":"1","user_package_id":"2","listens":[{"port":8000,"protocol":"TCP"},{"port":8000,"protocol":"UDP"}],"disabled":false}`
	if _, err = ParseStream([]byte(stream)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.ReplaceAll(stream, "UDP", "TCP"), strings.ReplaceAll(stream, "8000", "0"), strings.ReplaceAll(stream, "TCP", "HTTP"), strings.ReplaceAll(stream, `"disabled":false`, `"disabled":false,"unknown":1`)} {
		if _, err = ParseStream([]byte(bad)); err == nil {
			t.Fatal("bad stream contract accepted")
		}
	}
	var options LogOptions
	if err = json.Unmarshal([]byte(`{"request_body_limit_kib":false}`), &options); err == nil {
		t.Fatal("boolean limit accepted")
	}
}

// U-043: all dictionary field orders are legal input and produce identical signed wire bytes.
func TestM305DictionaryOrderCanonicalization(t *testing.T) {
	a, b := testBundle(), testBundle()
	a.Nginx["lua_shared_dicts"] = json.RawMessage(`{"cdn_policy":16777216,"cdn_metering":33554432,"cdn_conn":4194304}`)
	b.Nginx["lua_shared_dicts"] = json.RawMessage(`{"cdn_conn":4194304,"cdn_metering":33554432,"cdn_policy":16777216}`)
	aw, err := Encode(a)
	if err != nil {
		t.Fatal(err)
	}
	bw, err := Encode(b)
	if err != nil {
		t.Fatal(err)
	}
	if string(aw) != string(bw) {
		t.Fatal("field order changed configuration digest")
	}
	if _, err = Decode(aw); err != nil {
		t.Fatal(err)
	}
	// Encoding must not mutate the caller's RawMessage map.
	if string(a.Nginx["lua_shared_dicts"]) == string(b.Nginx["lua_shared_dicts"]) {
		t.Fatal("encoder mutated caller")
	}
}

func TestM305MalformedNestedSettingsError(t *testing.T) {
	b := testBundle()
	b.Nginx["lua_shared_dicts"] = json.RawMessage(`{"broken"`)
	if _, err := canonicalNginx(b); err == nil {
		t.Fatal("malformed dictionary lost its error")
	}
}
