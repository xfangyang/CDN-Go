package dnsprovider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// DNSLA (api.dns.la), https://www.dns.la/docs/ApiDoc . Credentials: api_id,
// api_secret (HTTP Basic). Lines come from the per-domain availableLine call.

type dnsla struct {
	w          *wire
	id, secret string
}

type dnslaRecord struct {
	ID     flexID `json:"id"`
	Domain flexID `json:"domainId"`
	Host   string `json:"host"`
	Type   int64  `json:"type"`
	LineID flexID `json:"lineId"`
	Data   string `json:"data"`
	TTL    int64  `json:"ttl"`
	Weight int64  `json:"weight"`
	System bool   `json:"system"`
	Off    bool   `json:"disable"`
}
type dnslaLine struct {
	ID    flexID `json:"id"`
	Value string `json:"value"`
	Name  string `json:"name"`
	PID   flexID `json:"pid"`
	Level int    `json:"level"`
}

var dnslaTypes = map[int64]string{1: "A", 2: "NS", 5: "CNAME", 15: "MX", 16: "TXT", 28: "AAAA", 33: "SRV", 256: "URL", 257: "CAA"}
var dnslaCodes = map[string]int64{"A": 1, "CNAME": 5, "TXT": 16, "AAAA": 28}

func (d *dnsla) capabilities() Capabilities {
	return Capabilities{Provider: "dnsla", Lines: true, Weights: true, Pagination: true}
}

func (d *dnsla) call(ctx context.Context, op, method, path string, query url.Values, payload any, out any, mutation bool) error {
	var body []byte
	if payload != nil {
		var err error
		if body, err = json.Marshal(payload); err != nil {
			return failure("dnsla", op, Invalid, "REQUEST_BODY")
		}
	}
	endpoint := "https://api.dns.la" + path
	if len(query) != 0 {
		endpoint += "?" + query.Encode()
	}
	headers := http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(d.id+":"+d.secret))}, "Accept": {"application/json"}}
	content := ""
	if body != nil {
		content = "application/json; charset=utf-8"
	}
	raw, err := d.w.request(ctx, op, method, endpoint, content, body, headers, mutation)
	if err != nil {
		return err
	}
	var envelope struct {
		Code flexID          `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err = decode("dnsla", op, raw, &envelope, mutation); err != nil {
		return err
	}
	switch code := envelope.Code.String(); {
	case code == "200":
	case code == "401":
		return failure("dnsla", op, Unauthorized, "AUTHORIZATION")
	case code == "400":
		return failure("dnsla", op, Invalid, "PARAMETER")
	case code == "500":
		e := failure("dnsla", op, Remote, "INTERNAL")
		e.Retryable = true
		return e
	default: // 6xx: the vendor's message is not echoed.
		return failure("dnsla", op, Remote, "PROVIDER_REJECTED")
	}
	if out == nil {
		return nil
	}
	if len(bytes.TrimSpace(envelope.Data)) == 0 || string(bytes.TrimSpace(envelope.Data)) == "null" {
		e := failure("dnsla", op, Protocol, "DATA_MISSING")
		e.Uncertain = mutation
		return e
	}
	return decode("dnsla", op, envelope.Data, out, mutation)
}

func (d *dnsla) verify(ctx context.Context) error {
	var out struct {
		Results []json.RawMessage `json:"results"`
	}
	return d.call(ctx, "VerifyCredentials", "GET", "/api/domainList", url.Values{"pageIndex": {"1"}, "pageSize": {"1"}}, nil, &out, false)
}

func (d *dnsla) findZone(ctx context.Context, name string) (Zone, error) {
	var exist struct {
		Type int `json:"existType"`
	}
	if err := d.call(ctx, "FindZone", "GET", "/api/domainExist", url.Values{"domain": {name}}, nil, &exist, false); err != nil {
		return Zone{}, err
	}
	if exist.Type != 3 { // 3: present in this account
		return Zone{}, failure("dnsla", "FindZone", NotFound, "ZONE")
	}
	var row struct {
		ID     flexID `json:"id"`
		Domain string `json:"domain"`
		Quote  flexID `json:"quoteDomainId"`
	}
	if err := d.call(ctx, "FindZone", "GET", "/api/domain", url.Values{"domain": {name}}, nil, &row, false); err != nil {
		return Zone{}, err
	}
	if strings.TrimSuffix(strings.ToLower(row.Domain), ".") != name || row.ID == "" {
		return Zone{}, failure("dnsla", "FindZone", Protocol, "ZONE_IDENTITY")
	}
	if row.Quote != "" { // A quoting domain serves another domain's records.
		return Zone{}, failure("dnsla", "FindZone", Precondition, "QUOTED_DOMAIN")
	}
	return Zone{Provider: "dnsla", ID: row.ID.String(), Name: name}, nil
}

func (d *dnsla) lines(ctx context.Context, z Zone) ([]Line, error) {
	var rows []dnslaLine
	if err := d.call(ctx, "Lines", "GET", "/api/availableLine", url.Values{"domain": {z.Name}}, nil, &rows, false); err != nil {
		return nil, err
	}
	byID := make(map[string]dnslaLine, len(rows))
	for _, r := range rows {
		byID[r.ID.String()] = r
	}
	label := func(r dnslaLine) string { // The vendor's own example swaps value and name.
		if chineseLine(r.Value) != "" || provinces[r.Value] != "" {
			return r.Value
		}
		return r.Name
	}
	out := []Line{{ProviderID: "default", Name: "默认"}}
	for _, r := range rows {
		name := label(r)
		switch {
		case r.Level == 1:
			if c := chineseLine(name); c != "" && c != "DEFAULT" {
				out = append(out, Line{ProviderID: r.ID.String(), Name: name})
			}
		case r.Level == 3 && provinces[name] != "":
			// Geographic province only below the mainland branch, never below an operator.
			if mid, ok := byID[r.PID.String()]; ok {
				if top, ok := byID[mid.PID.String()]; ok && chineseLine(label(top)) == "CN" {
					out = append(out, Line{ProviderID: r.ID.String(), Name: name})
				}
			}
		}
	}
	return normalizeLines("dnsla", out)
}

func (r dnslaRecord) record(z Zone, lines map[string]string) Record {
	typ := dnslaTypes[r.Type]
	if typ == "" {
		typ = "TYPE" + strconv.FormatInt(r.Type, 10)
	}
	native := r.LineID.String()
	if native == "" {
		native = "default"
	}
	out := Record{ID: r.ID.String(), ZoneID: z.ID, Name: fqdn(r.Host, z), Type: typ, Values: []string{r.Data}, TTL: r.TTL, NativeLineID: native,
		Line: lines[native], Enabled: !r.Off}
	if r.Off {
		out.State = "disabled"
	}
	if weighted(typ) && r.Weight > 0 {
		out.Weight = ptrWeight(r.Weight)
	}
	return out
}

func (d *dnsla) lineCodes(ctx context.Context, z Zone) (map[string]string, error) {
	lines, err := d.lines(ctx, z)
	if err != nil {
		return nil, err
	}
	codes := make(map[string]string, len(lines))
	for _, l := range lines {
		codes[l.ProviderID] = l.Code
	}
	return codes, nil
}

func (d *dnsla) list(ctx context.Context, z Zone) ([]Record, error) {
	codes, err := d.lineCodes(ctx, z)
	if err != nil {
		return nil, err
	}
	out := []Record{}
	var seen int64
	for page := 1; page <= maxPages; page++ {
		var res struct {
			Total   flexID        `json:"total"`
			Results []dnslaRecord `json:"results"`
		}
		q := url.Values{"pageIndex": {strconv.Itoa(page)}, "pageSize": {"100"}, "domainId": {z.ID}}
		if err = d.call(ctx, "ListRecords", "GET", "/api/recordList", q, nil, &res, false); err != nil {
			return nil, err
		}
		if res.Total == "" {
			return nil, failure("dnsla", "ListRecords", Protocol, "PAGINATION")
		}
		for _, row := range res.Results {
			if row.Domain != "" && row.Domain.String() != z.ID {
				return nil, failure("dnsla", "ListRecords", Protocol, "RECORD_IDENTITY")
			}
			out = append(out, row.record(z, codes))
		}
		seen += int64(len(res.Results))
		if seen >= res.Total.int() {
			return out, nil
		}
		if len(res.Results) == 0 {
			return nil, failure("dnsla", "ListRecords", Protocol, "PAGINATION")
		}
	}
	return nil, failure("dnsla", "ListRecords", Protocol, "PAGINATION_LIMIT")
}

// get has no single-record call in the vendor API: it reads the zone's list.
func (d *dnsla) get(ctx context.Context, z Zone, id string) (Record, error) {
	rows, err := d.list(ctx, z)
	if err != nil {
		return Record{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			return r, nil
		}
	}
	return Record{}, failure("dnsla", "GetRecord", NotFound, "RECORD")
}

func (d *dnsla) write(ctx context.Context, z Zone, r Record, create bool) (Record, error) {
	if !nativeWeightOK(r.Weight, 1, 10) || r.Weight != nil && !weighted(r.Type) {
		return Record{}, failure("dnsla", "UpsertRecord", Unsupported, "WEIGHT")
	}
	line := r.NativeLineID
	if line == "default" {
		line = ""
	}
	body := map[string]any{"type": dnslaCodes[r.Type], "host": relative(r.Name, z), "data": r.Values[0], "ttl": r.TTL, "groupId": "", "lineId": line}
	if r.Weight != nil {
		body["weight"] = *r.Weight
	}
	if create {
		body["domainId"] = z.ID
		var out struct {
			ID flexID `json:"id"`
		}
		if err := d.call(ctx, "UpsertRecord", "POST", "/api/record", nil, body, &out, true); err != nil {
			return Record{}, err
		}
		return d.get(ctx, z, out.ID.String())
	}
	body["id"] = r.ID
	if err := d.call(ctx, "UpsertRecord", "PUT", "/api/record", nil, body, nil, true); err != nil {
		return Record{}, err
	}
	row, err := d.get(ctx, z, r.ID)
	if err != nil {
		e := failure("dnsla", "UpsertRecord", Protocol, "READBACK")
		e.Uncertain, e.PartialRecordID = true, r.ID
		return Record{}, e
	}
	return row, nil
}

func (d *dnsla) remove(ctx context.Context, z Zone, id string) error {
	return d.call(ctx, "DeleteRecord", "DELETE", "/api/record", url.Values{"id": {id}}, nil, nil, true)
}
