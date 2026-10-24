package dnsprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type cloudflare struct {
	w     *wire
	token string
}

type cloudflarePage struct {
	Page       int `json:"page"`
	TotalPages int `json:"total_pages"`
	TotalCount int `json:"total_count"`
}
type cloudflareZone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type cloudflareRecord struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
	TTL     int64  `json:"ttl"`
	Proxied bool   `json:"proxied"`
	Comment string `json:"comment"`
}

func (d *cloudflare) capabilities() Capabilities {
	return Capabilities{Provider: "cloudflare", Pagination: true}
}
func (d *cloudflare) call(ctx context.Context, method, path string, query url.Values, payload any, out any, mutation bool) (*cloudflarePage, error) {
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return nil, failure("cloudflare", method, Invalid, "REQUEST_BODY")
		}
	}
	headers := http.Header{"Authorization": {"Bearer " + d.token}}
	endpoint := "https://api.cloudflare.com/client/v4" + path
	if len(query) != 0 {
		endpoint += "?" + query.Encode()
	}
	raw, err := d.w.request(ctx, method, method, endpoint, "application/json", body, headers, mutation)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Success *bool `json:"success"`
		Errors  []struct {
			Code int `json:"code"`
		} `json:"errors"`
		Result json.RawMessage `json:"result"`
		Info   *cloudflarePage `json:"result_info"`
	}
	if err = decode("cloudflare", method, raw, &envelope, mutation); err != nil {
		return nil, err
	}
	if envelope.Success == nil {
		e := failure("cloudflare", method, Protocol, "SUCCESS_MISSING")
		e.Uncertain = mutation
		return nil, e
	}
	if !*envelope.Success {
		code := "rejected"
		for _, e := range envelope.Errors {
			if e.Code == 10000 || e.Code == 9109 || e.Code == 9106 {
				code = "auth"
			}
		}
		return nil, apiError("cloudflare", method, code)
	}
	if len(envelope.Result) == 0 || string(envelope.Result) == "null" {
		e := failure("cloudflare", method, Protocol, "RESULT_MISSING")
		e.Uncertain = mutation
		return nil, e
	}
	if err = decode("cloudflare", method, envelope.Result, out, mutation); err != nil {
		return nil, err
	}
	return envelope.Info, nil
}

func (d *cloudflare) verify(ctx context.Context) error {
	var rows []cloudflareZone
	_, err := d.call(ctx, "GET", "/zones", url.Values{"per_page": {"1"}, "page": {"1"}}, nil, &rows, false)
	return err
}
func (d *cloudflare) findZone(ctx context.Context, name string) (Zone, error) {
	var found *Zone
	for page := 1; page <= maxPages; page++ {
		var rows []cloudflareZone
		info, err := d.call(ctx, "GET", "/zones", url.Values{"name": {name}, "per_page": {"50"}, "page": {strconv.Itoa(page)}}, nil, &rows, false)
		if err != nil {
			return Zone{}, err
		}
		if info == nil {
			return Zone{}, failure("cloudflare", "FindZone", Protocol, "PAGINATION")
		}
		for _, row := range rows {
			if strings.TrimSuffix(strings.ToLower(row.Name), ".") != name {
				continue
			}
			if found != nil {
				return Zone{}, failure("cloudflare", "FindZone", Conflict, "AMBIGUOUS_ZONE")
			}
			found = &Zone{Provider: "cloudflare", ID: row.ID, Name: name}
		}
		if page >= info.TotalPages {
			if found != nil {
				return *found, nil
			}
			return Zone{}, failure("cloudflare", "FindZone", NotFound, "ZONE")
		}
		if len(rows) == 0 {
			return Zone{}, failure("cloudflare", "FindZone", Protocol, "PAGINATION")
		}
	}
	return Zone{}, failure("cloudflare", "FindZone", Protocol, "PAGINATION_LIMIT")
}
func (d *cloudflare) lines(context.Context, Zone) ([]Line, error) {
	return []Line{{Code: "DEFAULT", ProviderID: "default", Name: "Default"}}, nil
}
func (d *cloudflare) list(ctx context.Context, z Zone) ([]Record, error) {
	out := []Record{}
	for page := 1; page <= maxPages; page++ {
		var rows []cloudflareRecord
		info, err := d.call(ctx, "GET", "/zones/"+z.ID+"/dns_records", url.Values{"per_page": {"100"}, "page": {strconv.Itoa(page)}}, nil, &rows, false)
		if err != nil {
			return nil, err
		}
		if info == nil {
			return nil, failure("cloudflare", "ListRecords", Protocol, "PAGINATION")
		}
		for _, row := range rows {
			out = append(out, row.record(z))
		}
		if page >= info.TotalPages {
			return out, nil
		}
		if len(rows) == 0 {
			return nil, failure("cloudflare", "ListRecords", Protocol, "PAGINATION")
		}
	}
	return nil, failure("cloudflare", "ListRecords", Protocol, "PAGINATION_LIMIT")
}
func (d *cloudflare) get(ctx context.Context, z Zone, id string) (Record, error) {
	var row cloudflareRecord
	_, err := d.call(ctx, "GET", "/zones/"+z.ID+"/dns_records/"+id, nil, nil, &row, false)
	return row.record(z), err
}
func (d *cloudflare) write(ctx context.Context, z Zone, r Record, create bool) (Record, error) {
	method, path := "PATCH", "/zones/"+z.ID+"/dns_records/"+r.ID
	payload := map[string]any{"content": r.Values[0], "ttl": r.TTL}
	if create {
		method, path = "POST", "/zones/"+z.ID+"/dns_records"
		payload["name"], payload["type"], payload["proxied"] = r.Name, r.Type, false
	}
	var row cloudflareRecord
	_, err := d.call(ctx, method, path, nil, payload, &row, true)
	return row.record(z), err
}
func (d *cloudflare) remove(ctx context.Context, z Zone, id string) error {
	var result struct {
		ID string `json:"id"`
	}
	_, err := d.call(ctx, "DELETE", "/zones/"+z.ID+"/dns_records/"+id, nil, nil, &result, true)
	if err == nil && result.ID != id {
		e := failure("cloudflare", "DeleteRecord", Protocol, "RECORD_ID")
		e.Uncertain = true
		return e
	}
	return err
}
func (r cloudflareRecord) record(z Zone) Record {
	return Record{ID: r.ID, ZoneID: z.ID, Name: strings.TrimSuffix(strings.ToLower(r.Name), "."), Type: r.Type, Values: []string{r.Content}, TTL: r.TTL, Line: "DEFAULT", NativeLineID: "default", Enabled: true, Proxied: r.Proxied, Description: r.Comment}
}
