package dnsprovider

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

// 51DNS (帝恩思), https://www.51dns.com/document/api/ . Credentials: api_key, api_secret.
// Lines are the fixed base lines of the vendor's "基础线路" table; the API has
// no per-domain line query, so a line outside the domain's plan is rejected by
// the vendor at write time (code 3025) and surfaces as Unsupported.

type dns51 struct{ m *md5Wire }

type dns51Domain struct {
	ID    flexID `json:"domainsID"`
	Name  string `json:"domains"`
	State int64  `json:"state"`
}
type dns51Record struct {
	DomainID flexID `json:"domainID"`
	ID       flexID `json:"recordID"`
	Host     string `json:"record"`
	View     flexID `json:"viewID"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	TTL      int64  `json:"TTL"`
	MX       int64  `json:"mx"`
	State    int64  `json:"state"`
	Remark   string `json:"remark"`
}

// dns51Lines are the documented base-line IDs this adapter can name with an
// internal code. Continents, search engines, 铁通 and 鹏博士 have no internal code.
var dns51Lines = []Line{
	{ProviderID: "0", Name: "默认"},
	{ProviderID: "285344768", Name: "电信"},
	{ProviderID: "285345792", Name: "联通"},
	{ProviderID: "285346816", Name: "移动"},
	{ProviderID: "285347840", Name: "教育网"},
	{ProviderID: "285343744", Name: "国内"},
}

func newDNS51(w *wire, key, secret string) *dns51 {
	return &dns51{m: &md5Wire{w: w, base: "https://www.51dns.com/api/", keyField: "apiKey", signField: "hash", key: key, secret: secret, classify: classify51}}
}

func classify51(code int64) (ErrorKind, string) {
	switch code {
	case 1, 1002, 1007, 5:
		return Unauthorized, "AUTHORIZATION"
	case 4:
		return Invalid, "TIMESTAMP"
	case 5001:
		return RateLimited, "RATE_LIMIT"
	case 2005, 2040, 3010:
		return NotFound, "NOT_FOUND"
	case 2001, 3008, 3015, 3020, 3021, 3024:
		return Conflict, "CONFLICT"
	case 3007, 3025:
		return Unsupported, "LINE"
	case 3014:
		return Invalid, "TTL"
	case 3001, 3002, 3003, 3004, 3012, 3013, 3028, 3030, 3022, 3029, 2023, 2024:
		return Invalid, "PARAMETER"
	}
	return Remote, "PROVIDER_REJECTED"
}

func (d *dns51) capabilities() Capabilities {
	return Capabilities{Provider: "dns51", Lines: true, Weights: true, Pagination: true}
}

type dns51Page struct {
	Count    flexID `json:"recordCount"`
	PageSize int    `json:"pageSize"`
	Page     int    `json:"page"`
	Pages    int    `json:"pageCount"`
}

func (d *dns51) domains(ctx context.Context, op string, params map[string]string, each func(dns51Domain) bool) error {
	for page := 1; page <= maxPages; page++ {
		p := map[string]string{"page": strconv.Itoa(page), "pageSize": "100"}
		for k, v := range params {
			p[k] = v
		}
		raw, err := d.m.call(ctx, op, "domain/list/", p, false)
		if err != nil {
			return err
		}
		var out struct {
			dns51Page
			Data []dns51Domain `json:"data"`
		}
		if err = decode("dns51", op, raw, &out, false); err != nil {
			return err
		}
		if out.Pages < 1 || out.Page != page {
			return failure("dns51", op, Protocol, "PAGINATION")
		}
		for _, row := range out.Data {
			if !each(row) {
				return nil
			}
		}
		if page >= out.Pages {
			return nil
		}
		if len(out.Data) == 0 {
			return failure("dns51", op, Protocol, "PAGINATION")
		}
	}
	return failure("dns51", op, Protocol, "PAGINATION_LIMIT")
}

func (d *dns51) verify(ctx context.Context) error {
	raw, err := d.m.call(ctx, "VerifyCredentials", "domain/list/", map[string]string{"page": "1", "pageSize": "1"}, false)
	if err != nil {
		return err
	}
	var out struct {
		dns51Page
		Data []dns51Domain `json:"data"`
	}
	return decode("dns51", "VerifyCredentials", raw, &out, false)
}

func (d *dns51) findZone(ctx context.Context, name string) (Zone, error) {
	var found *Zone
	err := d.domains(ctx, "FindZone", map[string]string{"domain": name}, func(row dns51Domain) bool {
		if strings.TrimSuffix(strings.ToLower(row.Name), ".") != name {
			return true
		}
		if found != nil {
			found = &Zone{ID: "ambiguous"}
			return false
		}
		found = &Zone{Provider: "dns51", ID: row.ID.String(), Name: name}
		return true
	})
	switch {
	case err != nil:
		return Zone{}, err
	case found == nil:
		return Zone{}, failure("dns51", "FindZone", NotFound, "ZONE")
	case found.ID == "ambiguous":
		return Zone{}, failure("dns51", "FindZone", Conflict, "AMBIGUOUS_ZONE")
	}
	return *found, nil
}

func (d *dns51) lines(context.Context, Zone) ([]Line, error) {
	return normalizeLines("dns51", append([]Line(nil), dns51Lines...))
}

func (r dns51Record) record(z Zone) Record {
	out := Record{ID: r.ID.String(), ZoneID: z.ID, Name: fqdn(r.Host, z), Type: strings.ToUpper(r.Type), Values: []string{r.Value}, TTL: r.TTL,
		NativeLineID: r.View.String(), Enabled: r.State == 0, State: strconv.FormatInt(r.State, 10), Description: r.Remark}
	out.Line = mappedLine("dns51", out.NativeLineID, "")
	if weighted(out.Type) && r.MX > 0 {
		out.Weight = ptrWeight(r.MX)
	}
	return out
}

func (d *dns51) list(ctx context.Context, z Zone) ([]Record, error) {
	out := []Record{}
	for page := 1; page <= maxPages; page++ {
		raw, err := d.m.call(ctx, "ListRecords", "record/list/", map[string]string{"domainID": z.ID, "page": strconv.Itoa(page), "pageSize": "100"}, false)
		if err != nil {
			return nil, err
		}
		var res struct {
			dns51Page
			Data []dns51Record `json:"data"`
		}
		if err = decode("dns51", "ListRecords", raw, &res, false); err != nil {
			return nil, err
		}
		if res.Pages < 1 || res.Page != page {
			return nil, failure("dns51", "ListRecords", Protocol, "PAGINATION")
		}
		for _, row := range res.Data {
			if row.DomainID != "" && row.DomainID.String() != z.ID {
				return nil, failure("dns51", "ListRecords", Protocol, "RECORD_IDENTITY")
			}
			out = append(out, row.record(z))
		}
		if page >= res.Pages {
			return out, nil
		}
		if len(res.Data) == 0 {
			return nil, failure("dns51", "ListRecords", Protocol, "PAGINATION")
		}
	}
	return nil, failure("dns51", "ListRecords", Protocol, "PAGINATION_LIMIT")
}

func (d *dns51) get(ctx context.Context, z Zone, id string) (Record, error) {
	raw, err := d.m.call(ctx, "GetRecord", "record/getsingle/", map[string]string{"domainID": z.ID, "recordID": id}, false)
	if err != nil {
		return Record{}, err
	}
	var row dns51Record
	if err = objectOrFirst(raw, &row); err != nil {
		return Record{}, failure("dns51", "GetRecord", Protocol, "RECORD_SHAPE")
	}
	if row.DomainID != "" && row.DomainID.String() != z.ID {
		return Record{}, failure("dns51", "GetRecord", Protocol, "RECORD_IDENTITY")
	}
	return row.record(z), nil
}

func (d *dns51) write(ctx context.Context, z Zone, r Record, create bool) (Record, error) {
	if !nativeWeightOK(r.Weight, 1, 55) || r.Weight != nil && !weighted(r.Type) {
		return Record{}, failure("dns51", "UpsertRecord", Unsupported, "WEIGHT")
	}
	host, value := relative(r.Name, z), r.Values[0]
	if create {
		p := map[string]string{"domainID": z.ID, "type": r.Type, "viewID": r.NativeLineID, "host": host, "value": value, "TTL": strconv.FormatInt(r.TTL, 10)}
		if r.Weight != nil {
			p["mx"] = strconv.FormatInt(*r.Weight, 10)
		}
		raw, err := d.m.call(ctx, "UpsertRecord", "record/create/", p, true)
		if err != nil {
			return Record{}, err
		}
		var row dns51Record
		if err = objectOrFirst(raw, &row); err != nil {
			e := failure("dns51", "UpsertRecord", Protocol, "RECORD_SHAPE")
			e.Uncertain = true
			return Record{}, e
		}
		return row.record(z), nil
	}
	p := map[string]string{"domainID": z.ID, "recordID": r.ID, "newhost": host, "newtype": r.Type, "newvalue": value, "newttl": strconv.FormatInt(r.TTL, 10), "newviewID": r.NativeLineID}
	if r.Weight != nil {
		p["newmx"] = strconv.FormatInt(*r.Weight, 10)
	}
	if _, err := d.m.call(ctx, "UpsertRecord", "record/modify/", p, true); err != nil {
		return Record{}, err
	}
	// The modify acknowledgement carries only IDs: read the object back.
	row, err := d.get(ctx, z, r.ID)
	if err != nil {
		e := failure("dns51", "UpsertRecord", Protocol, "READBACK")
		e.Uncertain, e.PartialRecordID = true, r.ID
		return Record{}, e
	}
	return row, nil
}

func (d *dns51) remove(ctx context.Context, z Zone, id string) error {
	raw, err := d.m.call(ctx, "DeleteRecord", "record/remove/", map[string]string{"domainID": z.ID, "recordID": id}, true)
	if err != nil {
		return err
	}
	var out struct {
		ID flexID `json:"recordID"`
	}
	if err = json.Unmarshal(raw, &out); err == nil && out.ID != "" && out.ID.String() != id {
		e := failure("dns51", "DeleteRecord", Protocol, "RECORD_ID")
		e.Uncertain = true
		return e
	}
	return nil
}
