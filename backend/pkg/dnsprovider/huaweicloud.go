package dnsprovider

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type huawei struct {
	w                  *wire
	key, secret, token string
}
type hwZone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"zone_type"`
}
type hwRecord struct {
	ID          string   `json:"id"`
	ZoneID      string   `json:"zone_id"`
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	TTL         int64    `json:"ttl"`
	Values      []string `json:"records"`
	Line        string   `json:"line"`
	Weight      *int64   `json:"weight"`
	Status      string   `json:"status"`
	Description string   `json:"description"`
}

func (d *huawei) capabilities() Capabilities {
	return Capabilities{Provider: "huaweicloud", RecordSets: true, Lines: true, Weights: true, Pagination: true}
}
func (d *huawei) call(ctx context.Context, method, path string, query url.Values, payload any, out any, mutation bool) error {
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return failure("huaweicloud", method, Invalid, "REQUEST_BODY")
		}
	}
	host, contentType := "dns.myhuaweicloud.com", "application/json"
	stamp := d.w.now().UTC().Format("20060102T150405Z")
	headers := http.Header{"X-Sdk-Date": {stamp}}
	canonicalHeaders, signed := "content-type:"+contentType+"\nhost:"+host+"\nx-sdk-date:"+stamp+"\n", "content-type;host;x-sdk-date"
	if d.token != "" {
		headers.Set("X-Security-Token", d.token)
		canonicalHeaders += "x-security-token:" + strings.TrimSpace(d.token) + "\n"
		signed += ";x-security-token"
	}
	uri := path
	if !strings.HasSuffix(uri, "/") {
		uri += "/"
	}
	encodedQuery := strings.ReplaceAll(query.Encode(), "+", "%20")
	canonical := method + "\n" + uri + "\n" + encodedQuery + "\n" + canonicalHeaders + "\n" + signed + "\n" + sha256Hex(body)
	toSign := "SDK-HMAC-SHA256\n" + stamp + "\n" + sha256Hex([]byte(canonical))
	signature := hex.EncodeToString(hmac256([]byte(d.secret), toSign))
	headers.Set("Authorization", "SDK-HMAC-SHA256 Access="+d.key+", SignedHeaders="+signed+", Signature="+signature)
	endpoint := "https://" + host + path
	if encodedQuery != "" {
		endpoint += "?" + encodedQuery
	}
	raw, err := d.w.request(ctx, method, method, endpoint, contentType, body, headers, mutation)
	if err != nil {
		return err
	}
	var status struct {
		Code string `json:"code"`
	}
	if err = decode("huaweicloud", method, raw, &status, mutation); err != nil {
		return err
	}
	if status.Code != "" {
		e := apiError("huaweicloud", method, status.Code)
		e.Uncertain = mutation && e.Retryable
		return e
	}
	return decode("huaweicloud", method, raw, out, mutation)
}
func (d *huawei) verify(ctx context.Context) error {
	var out struct {
		Metadata *struct {
			Total int `json:"total_count"`
		} `json:"metadata"`
	}
	err := d.call(ctx, "GET", "/v2/zones", url.Values{"type": {"public"}, "limit": {"1"}}, nil, &out, false)
	if err == nil && out.Metadata == nil {
		return failure("huaweicloud", "VerifyCredentials", Protocol, "ZONE_LIST")
	}
	return err
}
func (d *huawei) findZone(ctx context.Context, name string) (Zone, error) {
	var found *Zone
	count := 0
	for page := 0; page < maxPages; page++ {
		var out struct {
			Zones    []hwZone `json:"zones"`
			Metadata *struct {
				Total int `json:"total_count"`
			} `json:"metadata"`
		}
		err := d.call(ctx, "GET", "/v2/zones", url.Values{"type": {"public"}, "name": {name + "."}, "limit": {"100"}, "offset": {strconv.Itoa(page * 100)}}, nil, &out, false)
		if err != nil {
			return Zone{}, err
		}
		if out.Metadata == nil {
			return Zone{}, failure("huaweicloud", "FindZone", Protocol, "PAGINATION")
		}
		for _, row := range out.Zones {
			if strings.TrimSuffix(strings.ToLower(row.Name), ".") != name || row.Type != "public" {
				continue
			}
			if found != nil {
				return Zone{}, failure("huaweicloud", "FindZone", Conflict, "AMBIGUOUS_ZONE")
			}
			found = &Zone{Provider: "huaweicloud", ID: row.ID, Name: name}
		}
		count += len(out.Zones)
		if count >= out.Metadata.Total {
			if found != nil {
				return *found, nil
			}
			return Zone{}, failure("huaweicloud", "FindZone", NotFound, "ZONE")
		}
		if len(out.Zones) == 0 {
			return Zone{}, failure("huaweicloud", "FindZone", Protocol, "PAGINATION")
		}
	}
	return Zone{}, failure("huaweicloud", "FindZone", Protocol, "PAGINATION_LIMIT")
}
func (d *huawei) lines(ctx context.Context, z Zone) ([]Line, error) {
	// System lines are available for public zones; custom/group lines are scoped
	// to a zone. Do not treat the latter's names as an internal geographic code.
	rows := []Line{}
	for _, path := range []string{"/v2.1/system-lines", "/v2.1/zones/" + z.ID + "/lines"} {
		count := 0
		for page := 0; page < maxPages; page++ {
			var out struct {
				Lines []struct {
					ID       string `json:"id"`
					Name     string `json:"name"`
					Line     string `json:"line"`
					LineName string `json:"line_name"`
				} `json:"lines"`
				Metadata *struct {
					Total int `json:"total_count"`
				} `json:"metadata"`
			}
			query := url.Values{"limit": {"500"}, "offset": {strconv.Itoa(page * 500)}}
			if path == "/v2.1/system-lines" {
				query.Set("locale", "zh-cn")
			}
			err := d.call(ctx, "GET", path, query, nil, &out, false)
			if err != nil {
				return nil, err
			}
			if out.Metadata == nil {
				return nil, failure("huaweicloud", "Lines", Protocol, "PAGINATION")
			}
			for _, row := range out.Lines {
				if row.ID == "" {
					row.ID, row.Name = row.Line, row.LineName
				}
				rows = append(rows, Line{ProviderID: row.ID, Name: row.Name})
			}
			count += len(out.Lines)
			if count >= out.Metadata.Total {
				break
			}
			if len(out.Lines) == 0 || page == maxPages-1 {
				return nil, failure("huaweicloud", "Lines", Protocol, "PAGINATION")
			}
		}
	}
	return normalizeLines("huaweicloud", rows)
}
func (d *huawei) list(ctx context.Context, z Zone) ([]Record, error) {
	rows := []Record{}
	for page := 0; page < maxPages; page++ {
		var out struct {
			Records  []hwRecord `json:"recordsets"`
			Metadata *struct {
				Total int `json:"total_count"`
			} `json:"metadata"`
		}
		err := d.call(ctx, "GET", "/v2.1/zones/"+z.ID+"/recordsets", url.Values{"limit": {"100"}, "offset": {strconv.Itoa(page * 100)}}, nil, &out, false)
		if err != nil {
			return nil, err
		}
		if out.Metadata == nil {
			return nil, failure("huaweicloud", "ListRecords", Protocol, "PAGINATION")
		}
		for _, row := range out.Records {
			rows = append(rows, row.record())
		}
		if len(rows) >= out.Metadata.Total {
			return rows, nil
		}
		if len(out.Records) == 0 {
			return nil, failure("huaweicloud", "ListRecords", Protocol, "PAGINATION")
		}
	}
	return nil, failure("huaweicloud", "ListRecords", Protocol, "PAGINATION_LIMIT")
}
func (d *huawei) get(ctx context.Context, z Zone, id string) (Record, error) {
	var row hwRecord
	err := d.call(ctx, "GET", "/v2.1/zones/"+z.ID+"/recordsets/"+id, nil, nil, &row, false)
	return row.record(), err
}
func (d *huawei) write(ctx context.Context, z Zone, r Record, create bool) (Record, error) {
	method, path := "PUT", "/v2.1/zones/"+z.ID+"/recordsets/"+r.ID
	values := make([]string, len(r.Values))
	copy(values, r.Values)
	if r.Type == "CNAME" {
		values[0] += "."
	}
	if r.Type == "TXT" {
		for i := range values {
			values[i] = `"` + values[i] + `"`
		}
	}
	payload := map[string]any{"name": r.Name + ".", "type": r.Type, "ttl": r.TTL, "records": values}
	if create {
		method, path = "POST", "/v2.1/zones/"+z.ID+"/recordsets"
		payload["line"], payload["status"] = r.NativeLineID, "ENABLE"
	} else {
		payload["description"] = r.Description
	}
	if r.Weight != nil {
		payload["weight"] = *r.Weight
	}
	var row hwRecord
	err := d.call(ctx, method, path, nil, payload, &row, true)
	return row.record(), err
}
func (d *huawei) remove(ctx context.Context, z Zone, id string) error {
	var row hwRecord
	err := d.call(ctx, "DELETE", "/v2.1/zones/"+z.ID+"/recordsets/"+id, nil, nil, &row, true)
	if err == nil && row.ID != id {
		e := failure("huaweicloud", "DeleteRecord", Protocol, "RECORD_ID")
		e.Uncertain = true
		return e
	}
	return err
}
func (row hwRecord) record() Record {
	return Record{ID: row.ID, ZoneID: row.ZoneID, Name: strings.TrimSuffix(strings.ToLower(row.Name), "."), Type: row.Type, Values: row.Values, TTL: row.TTL, Line: mappedLine("huaweicloud", row.Line, ""), NativeLineID: row.Line, Weight: row.Weight, Enabled: row.Status != "DISABLE" && row.Status != "FREEZE", State: row.Status, Description: row.Description}
}
