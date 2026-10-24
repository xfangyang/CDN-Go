package dnsprovider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type dnspodToken struct {
	w                      *wire
	token, host, userAgent string
	domestic               bool
}
type podDomain struct {
	ID          number `json:"id"`
	Name        string `json:"name"`
	Domain      string `json:"domain"`
	Grade       string `json:"grade"`
	DomainGrade string `json:"domain_grade"`
}
type podRecord struct {
	ID           number  `json:"id"`
	DomainID     number  `json:"domain_id"`
	Name         string  `json:"name"`
	SubDomain    string  `json:"sub_domain"`
	Type         string  `json:"type"`
	RecordType   string  `json:"record_type"`
	Line         string  `json:"line"`
	RecordLine   string  `json:"record_line"`
	LineID       string  `json:"line_id"`
	RecordLineID string  `json:"record_line_id"`
	Value        string  `json:"value"`
	TTL          number  `json:"ttl"`
	Weight       *number `json:"weight"`
	Enabled      number  `json:"enabled"`
	Status       string  `json:"status"`
	Remark       string  `json:"remark"`
}

func (d *dnspodToken) capabilities() Capabilities {
	return Capabilities{Provider: d.w.provider, Lines: true, Weights: d.domestic, Pagination: true}
}
func (d *dnspodToken) call(ctx context.Context, action string, params url.Values, out any, mutation bool) error {
	v := url.Values{"login_token": {d.token}, "format": {"json"}, "lang": {"en"}}
	for k, values := range params {
		v[k] = values
	}
	raw, err := d.w.request(ctx, action, "POST", "https://"+d.host+"/"+action, "application/x-www-form-urlencoded", []byte(v.Encode()), http.Header{"User-Agent": {d.userAgent}}, mutation)
	if err != nil {
		return err
	}
	var envelope struct {
		Status *struct {
			Code number `json:"code"`
		} `json:"status"`
	}
	if err = decode(d.w.provider, action, raw, &envelope, mutation); err != nil {
		return err
	}
	if envelope.Status == nil || envelope.Status.Code == "" {
		e := failure(d.w.provider, action, Protocol, "STATUS_MISSING")
		e.Uncertain = mutation
		return e
	}
	if envelope.Status.Code != "1" {
		kind, code := Remote, "PROVIDER_REJECTED"
		switch string(envelope.Status.Code) {
		case "-1", "-2", "-4", "-99", "85", "10001", "10002", "10003":
			kind, code = Unauthorized, "AUTHORIZATION"
		case "-8", "-7":
			kind, code = Precondition, "DOMAIN_PLAN"
		case "10":
			if action == "Record.List" {
				kind, code = NotFound, "NO_DATA"
			}
		case "6":
			if action == "Domain.Info" {
				kind, code = NotFound, "ZONE"
			}
		case "8":
			if action == "Record.Info" {
				kind, code = NotFound, "RECORD"
			}
		case "9":
			if action == "Record.List" {
				kind, code = Unauthorized, "AUTHORIZATION"
			}
		case "26":
			kind, code = Unsupported, "LINE"
		case "29":
			kind, code = Invalid, "TTL"
		case "32":
			if action == "Record.Create" {
				kind, code = Invalid, "TTL"
			} else {
				kind, code = Precondition, "RECORD_CAPACITY"
			}
		case "500025", "500026":
			kind, code = Precondition, "RECORD_CAPACITY"
		}
		return failure(d.w.provider, action, kind, code)
	}
	return decode(d.w.provider, action, raw, out, mutation)
}
func (d *dnspodToken) verify(ctx context.Context) error {
	var out map[string]json.RawMessage
	return d.call(ctx, "User.Detail", nil, &out, false)
}
func (d *dnspodToken) info(ctx context.Context, name string) (podDomain, error) {
	var out struct {
		Domain *podDomain `json:"domain"`
	}
	if err := d.call(ctx, "Domain.Info", url.Values{"domain": {name}}, &out, false); err != nil {
		return podDomain{}, err
	}
	if out.Domain == nil {
		return podDomain{}, failure(d.w.provider, "FindZone", Protocol, "DOMAIN_INFO")
	}
	if out.Domain.Name == "" {
		out.Domain.Name = out.Domain.Domain
	}
	if out.Domain.Grade == "" {
		out.Domain.Grade = out.Domain.DomainGrade
	}
	return *out.Domain, nil
}
func (d *dnspodToken) findZone(ctx context.Context, name string) (Zone, error) {
	out, err := d.info(ctx, name)
	return Zone{Provider: d.w.provider, ID: string(out.ID), Name: strings.TrimSuffix(strings.ToLower(out.Name), ".")}, err
}
func (d *dnspodToken) lines(ctx context.Context, z Zone) ([]Line, error) {
	domain, err := d.info(ctx, z.Name)
	if err != nil {
		return nil, err
	}
	if string(domain.ID) != z.ID || domain.Grade == "" {
		return nil, failure(d.w.provider, "Lines", Precondition, "ZONE_GRADE")
	}
	var out struct {
		Lines json.RawMessage   `json:"lines"`
		IDs   map[string]string `json:"line_ids"`
	}
	if err = d.call(ctx, "Record.Line", url.Values{"domain_id": {z.ID}, "domain_grade": {domain.Grade}}, &out, false); err != nil {
		return nil, err
	}
	rows := []Line{}
	if d.domestic {
		var names []string
		if err = json.Unmarshal(out.Lines, &names); err != nil || out.IDs == nil {
			return nil, failure(d.w.provider, "Lines", Protocol, "LINES_UNVERIFIED")
		}
		for _, name := range names {
			if id := out.IDs[name]; id != "" {
				rows = append(rows, Line{ProviderID: id, Name: name})
			}
		}
	} else {
		var lines map[string]struct {
			Name string            `json:"name"`
			Sub  map[string]string `json:"sub_area"`
		}
		if err = json.Unmarshal(out.Lines, &lines); err != nil {
			return nil, failure(d.w.provider, "Lines", Protocol, "LINES_UNVERIFIED")
		}
		for id, line := range lines {
			rows = append(rows, Line{ProviderID: id, Name: line.Name})
			for subID, name := range line.Sub {
				rows = append(rows, Line{ProviderID: subID, Name: name})
			}
		}
	}
	return normalizeLines(d.w.provider, rows)
}
func (d *dnspodToken) list(ctx context.Context, z Zone) ([]Record, error) {
	rows := []Record{}
	for page := 0; page < maxPages; page++ {
		var out struct {
			Records []podRecord `json:"records"`
			Info    *struct {
				Total number `json:"record_total"`
			} `json:"info"`
		}
		err := d.call(ctx, "Record.List", url.Values{"domain_id": {z.ID}, "offset": {strconv.Itoa(page * 100)}, "length": {"100"}}, &out, false)
		if err != nil {
			var e *Error
			if page == 0 && errors.As(err, &e) && e.Code == "NO_DATA" {
				return rows, nil
			}
			return nil, err
		}
		if out.Info == nil {
			return nil, failure(d.w.provider, "ListRecords", Protocol, "PAGINATION")
		}
		total, err := strconv.Atoi(string(out.Info.Total))
		if err != nil {
			return nil, failure(d.w.provider, "ListRecords", Protocol, "PAGINATION")
		}
		for _, row := range out.Records {
			rows = append(rows, d.record(row, z))
		}
		if len(rows) >= total {
			return rows, nil
		}
		if len(out.Records) == 0 {
			return nil, failure(d.w.provider, "ListRecords", Protocol, "PAGINATION")
		}
	}
	return nil, failure(d.w.provider, "ListRecords", Protocol, "PAGINATION_LIMIT")
}
func (d *dnspodToken) get(ctx context.Context, z Zone, id string) (Record, error) {
	var out struct {
		Record *podRecord `json:"record"`
		Domain *podDomain `json:"domain"`
	}
	if err := d.call(ctx, "Record.Info", url.Values{"domain_id": {z.ID}, "record_id": {id}}, &out, false); err != nil {
		return Record{}, err
	}
	if out.Record == nil {
		return Record{}, failure(d.w.provider, "GetRecord", Protocol, "RECORD_INFO")
	}
	r := d.record(*out.Record, z)
	if out.Record.DomainID != "" && string(out.Record.DomainID) != z.ID || out.Domain != nil && out.Domain.ID != "" && string(out.Domain.ID) != z.ID {
		r.ZoneID = ""
	}
	if r.NativeLineID == "" {
		lines, err := d.lines(ctx, z)
		if err != nil {
			return Record{}, err
		}
		name := out.Record.RecordLine
		if name == "" {
			name = out.Record.Line
		}
		for _, line := range lines {
			if line.Name == name {
				r.NativeLineID, r.Line = line.ProviderID, line.Code
				break
			}
		}
	}
	return r, nil
}
func (d *dnspodToken) write(ctx context.Context, z Zone, r Record, create bool) (Record, error) {
	action := "Record.Modify"
	v := url.Values{"domain_id": {z.ID}, "sub_domain": {relative(r.Name, z)}, "record_type": {r.Type}, "value": {r.Values[0]}, "ttl": {strconv.FormatInt(r.TTL, 10)}}
	if d.domestic {
		v.Set("record_line_id", r.NativeLineID)
	} else {
		v.Set("record_line", r.NativeLineID)
	}
	if r.Enabled {
		v.Set("status", "enable")
	} else {
		v.Set("status", "disable")
	}
	if create {
		action = "Record.Create"
	} else {
		v.Set("record_id", r.ID)
	}
	if d.domestic && r.Weight != nil {
		v.Set("weight", strconv.FormatInt(*r.Weight, 10))
	}
	var out struct {
		Record *struct {
			ID number `json:"id"`
		} `json:"record"`
	}
	if err := d.call(ctx, action, v, &out, true); err != nil {
		return Record{}, err
	}
	if out.Record == nil || !opaqueID(string(out.Record.ID)) || !create && string(out.Record.ID) != r.ID {
		e := failure(d.w.provider, action, Protocol, "RECORD_ID")
		e.Uncertain = true
		return Record{}, e
	}
	r.ID = string(out.Record.ID)
	return r, nil
}
func (d *dnspodToken) remove(ctx context.Context, z Zone, id string) error {
	var out map[string]json.RawMessage
	return d.call(ctx, "Record.Remove", url.Values{"domain_id": {z.ID}, "record_id": {id}}, &out, true)
}
func (d *dnspodToken) record(row podRecord, z Zone) Record {
	if row.Name == "" {
		row.Name = row.SubDomain
	}
	if row.Type == "" {
		row.Type = row.RecordType
	}
	if row.Line == "" {
		row.Line = row.RecordLine
	}
	if row.LineID == "" {
		row.LineID = row.RecordLineID
	}
	if row.LineID == "" && (row.Line == "默认" || row.Line == "Default" || row.Line == "default") {
		row.LineID = "default"
		if d.domestic {
			row.LineID = "0"
		}
	}
	ttl, _ := strconv.ParseInt(string(row.TTL), 10, 64)
	var weight *int64
	if row.Weight != nil {
		if v, err := strconv.ParseInt(string(*row.Weight), 10, 64); err == nil {
			weight = &v
		}
	}
	return Record{ID: string(row.ID), ZoneID: z.ID, Name: fqdn(row.Name, z), Type: row.Type, Values: []string{row.Value}, TTL: ttl, Line: mappedLine(d.w.provider, row.LineID, row.Line), NativeLineID: row.LineID, Weight: weight, Enabled: row.Enabled == "1" || row.Status == "enabled", State: row.Status, Description: row.Remark}
}
