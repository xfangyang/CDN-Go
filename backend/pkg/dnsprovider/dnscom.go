package dnsprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// DNS.COM, https://www.dns.com/zh/docs/ (openapi.dns.com). Credentials:
// api_key, api_secret. The vendor documents only code 0 (success) and 1
// (failure), so every rejection is the generic provider error.

type dnscom struct{ m *md5Wire }

type dnscomDomain struct {
	ID     flexID `json:"domain_id"`
	Name   string `json:"domain"`
	Status int64  `json:"status"`
}
type dnscomRecord struct {
	DomainID flexID `json:"domain_id"`
	ID       flexID `json:"record_id"`
	Host     string `json:"record"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	View     flexID `json:"view_id"`
	Status   int64  `json:"status"`
	TTL      int64  `json:"ttl"`
	MX       int64  `json:"mx"`
	Remark   string `json:"remark"`
}
type dnscomView struct {
	ID     flexID `json:"id"`
	Name   string `json:"view_name"`
	NameEN string `json:"view_name_en"`
	Enable flexID `json:"enable"`
}

func newDNSCom(w *wire, key, secret string) *dnscom {
	return &dnscom{m: &md5Wire{w: w, base: "https://openapi.dns.com/api/", keyField: "api_key", signField: "sign", key: key, secret: secret,
		classify: func(int64) (ErrorKind, string) { return Remote, "PROVIDER_REJECTED" }}}
}

func (d *dnscom) capabilities() Capabilities {
	return Capabilities{Provider: "dnscom", Lines: true, Weights: true, Pagination: true}
}

// rows decodes {"total":n,"data":[...]}. A bare array has no total, so an
// incomplete page cannot be told apart from the full set and is refused.
func dnscomRows(raw json.RawMessage, op string, dst any) (int64, error) {
	var page struct {
		Total flexID          `json:"total"`
		Data  json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &page); err != nil || page.Total == "" {
		return 0, failure("dnscom", op, Protocol, "PAGINATION")
	}
	if err := json.Unmarshal(page.Data, dst); err != nil {
		return 0, failure("dnscom", op, Protocol, "JSON_RESPONSE")
	}
	return page.Total.int(), nil
}

func (d *dnscom) domainPage(ctx context.Context, op string, params map[string]string, each func(dnscomDomain) bool) error {
	var seen int64
	for page := 1; page <= maxPages; page++ {
		p := map[string]string{"page": strconv.Itoa(page), "paginate": "100"}
		for k, v := range params {
			p[k] = v
		}
		raw, err := d.m.call(ctx, op, "domain/lists/", p, false)
		if err != nil {
			return err
		}
		var rows []dnscomDomain
		total, err := dnscomRows(raw, op, &rows)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if !each(row) {
				return nil
			}
		}
		seen += int64(len(rows))
		if seen >= total {
			return nil
		}
		if len(rows) == 0 {
			return failure("dnscom", op, Protocol, "PAGINATION")
		}
	}
	return failure("dnscom", op, Protocol, "PAGINATION_LIMIT")
}

func (d *dnscom) verify(ctx context.Context) error {
	raw, err := d.m.call(ctx, "VerifyCredentials", "domain/lists/", map[string]string{"page": "1", "paginate": "1"}, false)
	if err != nil {
		return err
	}
	var rows []dnscomDomain
	_, err = dnscomRows(raw, "VerifyCredentials", &rows)
	return err
}

func (d *dnscom) findZone(ctx context.Context, name string) (Zone, error) {
	var found []Zone
	err := d.domainPage(ctx, "FindZone", map[string]string{"domain": name}, func(row dnscomDomain) bool {
		if strings.TrimSuffix(strings.ToLower(row.Name), ".") == name {
			found = append(found, Zone{Provider: "dnscom", ID: row.ID.String(), Name: name})
		}
		return true
	})
	switch {
	case err != nil:
		return Zone{}, err
	case len(found) == 0:
		return Zone{}, failure("dnscom", "FindZone", NotFound, "ZONE")
	case len(found) > 1:
		return Zone{}, failure("dnscom", "FindZone", Conflict, "AMBIGUOUS_ZONE")
	}
	return found[0], nil
}

func (d *dnscom) lines(ctx context.Context, z Zone) ([]Line, error) {
	raw, err := d.m.call(ctx, "Lines", "domain/getView/", map[string]string{"domain": z.ID}, false)
	if err != nil {
		return nil, err
	}
	var views []dnscomView
	if err = json.Unmarshal(bytes.TrimSpace(raw), &views); err != nil {
		var wrapped struct {
			Data []dnscomView `json:"data"`
		}
		if json.Unmarshal(raw, &wrapped) != nil || wrapped.Data == nil {
			return nil, failure("dnscom", "Lines", Protocol, "JSON_RESPONSE")
		}
		views = wrapped.Data
	}
	rows := make([]Line, 0, len(views))
	for _, v := range views {
		if v.Enable == "0" || v.ID == "" {
			continue
		}
		name := v.Name
		if chineseLine(name) == "" {
			name = v.NameEN
		}
		rows = append(rows, Line{ProviderID: v.ID.String(), Name: name})
	}
	return normalizeLines("dnscom", rows)
}

func (r dnscomRecord) record(z Zone) Record {
	out := Record{ID: r.ID.String(), ZoneID: z.ID, Name: fqdn(r.Host, z), Type: strings.ToUpper(r.Type), Values: []string{r.Value}, TTL: r.TTL,
		NativeLineID: r.View.String(), Enabled: r.Status == 1, State: strconv.FormatInt(r.Status, 10), Description: r.Remark}
	if weighted(out.Type) && r.MX > 0 {
		out.Weight = ptrWeight(r.MX)
	}
	return out
}

// withLines fills the internal line code from the zone's own view list.
func (d *dnscom) withLines(ctx context.Context, z Zone, rows []Record) ([]Record, error) {
	lines, err := d.lines(ctx, z)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]string, len(lines))
	for _, l := range lines {
		byID[l.ProviderID] = l.Code
	}
	for i := range rows {
		rows[i].Line = byID[rows[i].NativeLineID]
	}
	return rows, nil
}

func (d *dnscom) list(ctx context.Context, z Zone) ([]Record, error) {
	out := []Record{}
	var seen int64
	for page := 1; page <= maxPages; page++ {
		raw, err := d.m.call(ctx, "ListRecords", "record/lists/", map[string]string{"domain": z.ID, "page": strconv.Itoa(page), "paginate": "100"}, false)
		if err != nil {
			return nil, err
		}
		var rows []dnscomRecord
		total, err := dnscomRows(raw, "ListRecords", &rows)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.DomainID != "" && row.DomainID.String() != z.ID {
				return nil, failure("dnscom", "ListRecords", Protocol, "RECORD_IDENTITY")
			}
			out = append(out, row.record(z))
		}
		seen += int64(len(rows))
		if seen >= total {
			return d.withLines(ctx, z, out)
		}
		if len(rows) == 0 {
			return nil, failure("dnscom", "ListRecords", Protocol, "PAGINATION")
		}
	}
	return nil, failure("dnscom", "ListRecords", Protocol, "PAGINATION_LIMIT")
}

func (d *dnscom) one(ctx context.Context, z Zone, op string, raw json.RawMessage, uncertain bool) (Record, error) {
	var row dnscomRecord
	if err := objectOrFirst(raw, &row); err != nil {
		e := failure("dnscom", op, Protocol, "RECORD_SHAPE")
		e.Uncertain = uncertain
		return Record{}, e
	}
	if row.DomainID != "" && row.DomainID.String() != z.ID {
		e := failure("dnscom", op, Protocol, "RECORD_IDENTITY")
		e.Uncertain = uncertain
		return Record{}, e
	}
	rows, err := d.withLines(ctx, z, []Record{row.record(z)})
	if err != nil {
		return Record{}, err
	}
	return rows[0], nil
}

func (d *dnscom) get(ctx context.Context, z Zone, id string) (Record, error) {
	raw, err := d.m.call(ctx, "GetRecord", "record/getOne/", map[string]string{"domain": z.ID, "record_id": id}, false)
	if err != nil {
		// The vendor has one generic failure code: tell "no such record" apart by listing.
		var e *Error
		if errors.As(err, &e) && e.Kind == Remote {
			if rows, lerr := d.list(ctx, z); lerr == nil && !slices.ContainsFunc(rows, func(r Record) bool { return r.ID == id }) {
				return Record{}, failure("dnscom", "GetRecord", NotFound, "RECORD")
			}
		}
		return Record{}, err
	}
	return d.one(ctx, z, "GetRecord", raw, false)
}

func (d *dnscom) write(ctx context.Context, z Zone, r Record, create bool) (Record, error) {
	if !nativeWeightOK(r.Weight, 1, 55) || r.Weight != nil && !weighted(r.Type) {
		return Record{}, failure("dnscom", "UpsertRecord", Unsupported, "WEIGHT")
	}
	p := map[string]string{"domain": z.ID, "record": relative(r.Name, z), "type": r.Type, "value": r.Values[0], "view_id": r.NativeLineID, "ttl": strconv.FormatInt(r.TTL, 10)}
	if r.Weight != nil {
		p["mx"] = strconv.FormatInt(*r.Weight, 10)
	}
	path := "record/create/"
	if !create {
		path, p["record_id"] = "record/update/", r.ID
	}
	raw, err := d.m.call(ctx, "UpsertRecord", path, p, true)
	if err != nil {
		return Record{}, err
	}
	return d.one(ctx, z, "UpsertRecord", raw, true)
}

func (d *dnscom) remove(ctx context.Context, z Zone, id string) error {
	_, err := d.m.call(ctx, "DeleteRecord", "record/operate/", map[string]string{"domain": z.ID, "record_id": id, "status": "delete"}, true)
	return err
}
