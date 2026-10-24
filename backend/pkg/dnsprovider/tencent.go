package dnsprovider

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

type tencent struct {
	w                  *wire
	key, secret, token string
}
type tcDomain struct {
	ID    number `json:"DomainId"`
	Name  string `json:"Domain"`
	Grade string `json:"Grade"`
}
type tcRecord struct {
	ID           number `json:"RecordId"`
	DetailID     number `json:"Id"`
	Name         string `json:"Name"`
	SubDomain    string `json:"SubDomain"`
	Type         string `json:"Type"`
	RecordType   string `json:"RecordType"`
	Line         string `json:"Line"`
	RecordLine   string `json:"RecordLine"`
	LineID       string `json:"LineId"`
	RecordLineID string `json:"RecordLineId"`
	Value        string `json:"Value"`
	TTL          int64  `json:"TTL"`
	Weight       *int64 `json:"Weight"`
	Status       string `json:"Status"`
	Enabled      *int   `json:"Enabled"`
	DomainID     number `json:"DomainId"`
	Remark       string `json:"Remark"`
}

func (d *tencent) capabilities() Capabilities {
	return Capabilities{Provider: "dnspod", Lines: true, Weights: true, Pagination: true}
}
func (d *tencent) call(ctx context.Context, action string, payload any, out any, mutation bool) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return failure("dnspod", action, Invalid, "REQUEST_BODY")
	}
	now := d.w.now().UTC()
	timestamp, date := strconv.FormatInt(now.Unix(), 10), now.Format("2006-01-02")
	contentType, host := "application/json; charset=utf-8", "dnspod.tencentcloudapi.com"
	canonical := "POST\n/\n\ncontent-type:" + contentType + "\nhost:" + host + "\n\ncontent-type;host\n" + sha256Hex(body)
	scope := date + "/dnspod/tc3_request"
	toSign := "TC3-HMAC-SHA256\n" + timestamp + "\n" + scope + "\n" + sha256Hex([]byte(canonical))
	keyDate := hmac256([]byte("TC3"+d.secret), date)
	keyService := hmac256(keyDate, "dnspod")
	keySigning := hmac256(keyService, "tc3_request")
	signature := hex.EncodeToString(hmac256(keySigning, toSign))
	headers := http.Header{"Authorization": {"TC3-HMAC-SHA256 Credential=" + d.key + "/" + scope + ", SignedHeaders=content-type;host, Signature=" + signature}}
	headers.Set("X-TC-Action", action)
	headers.Set("X-TC-Version", "2021-03-23")
	headers.Set("X-TC-Timestamp", timestamp)
	if d.token != "" {
		headers.Set("X-TC-Token", d.token)
	}
	raw, err := d.w.request(ctx, action, "POST", "https://"+host+"/", contentType, body, headers, mutation)
	if err != nil {
		return err
	}
	var envelope struct {
		Response json.RawMessage `json:"Response"`
	}
	if err = decode("dnspod", action, raw, &envelope, mutation); err != nil {
		return err
	}
	var status struct {
		Error *struct {
			Code string `json:"Code"`
		} `json:"Error"`
		RequestID string `json:"RequestId"`
	}
	if err = decode("dnspod", action, envelope.Response, &status, mutation); err != nil {
		return err
	}
	if status.Error != nil {
		if status.Error.Code == "ResourceNotFound.NoData" {
			return failure("dnspod", action, NotFound, "NO_DATA")
		}
		e := apiError("dnspod", action, status.Error.Code)
		e.Uncertain = mutation && e.Retryable && e.Kind != RateLimited
		return e
	}
	if status.RequestID == "" {
		e := failure("dnspod", action, Protocol, "REQUEST_ID_MISSING")
		e.Uncertain = mutation
		return e
	}
	return decode("dnspod", action, envelope.Response, out, mutation)
}
func (d *tencent) verify(ctx context.Context) error {
	var out map[string]json.RawMessage
	return d.call(ctx, "DescribeDomainList", map[string]any{"Offset": 0, "Limit": 1}, &out, false)
}
func (d *tencent) info(ctx context.Context, name string) (tcDomain, error) {
	var out struct {
		Domain *tcDomain `json:"DomainInfo"`
	}
	if err := d.call(ctx, "DescribeDomain", map[string]any{"Domain": name}, &out, false); err != nil {
		return tcDomain{}, err
	}
	if out.Domain == nil {
		return tcDomain{}, failure("dnspod", "FindZone", Protocol, "DOMAIN_INFO")
	}
	return *out.Domain, nil
}
func (d *tencent) findZone(ctx context.Context, name string) (Zone, error) {
	out, err := d.info(ctx, name)
	return Zone{Provider: "dnspod", ID: string(out.ID), Name: strings.TrimSuffix(strings.ToLower(out.Name), ".")}, err
}
func (d *tencent) lines(ctx context.Context, z Zone) ([]Line, error) {
	domain, err := d.info(ctx, z.Name)
	if err != nil {
		return nil, err
	}
	if string(domain.ID) != z.ID || domain.Grade == "" {
		return nil, failure("dnspod", "Lines", Precondition, "ZONE_GRADE")
	}
	var out struct {
		Rows *[]struct {
			ID   string `json:"LineId"`
			Name string `json:"Name"`
		} `json:"LineList"`
	}
	if err = d.call(ctx, "DescribeRecordLineList", map[string]any{"Domain": z.Name, "DomainId": json.Number(z.ID), "DomainGrade": domain.Grade}, &out, false); err != nil {
		return nil, err
	}
	if out.Rows == nil {
		return nil, failure("dnspod", "Lines", Precondition, "LINES_UNVERIFIED")
	}
	rows := make([]Line, 0, len(*out.Rows))
	for _, row := range *out.Rows {
		rows = append(rows, Line{ProviderID: row.ID, Name: row.Name})
	}
	return normalizeLines("dnspod", rows)
}
func (d *tencent) list(ctx context.Context, z Zone) ([]Record, error) {
	rows := []Record{}
	for page := 0; page < maxPages; page++ {
		var out struct {
			Count *struct {
				Total int `json:"TotalCount"`
			} `json:"RecordCountInfo"`
			Records []tcRecord `json:"RecordList"`
		}
		err := d.call(ctx, "DescribeRecordList", map[string]any{"Domain": z.Name, "DomainId": json.Number(z.ID), "Offset": page * 100, "Limit": 100}, &out, false)
		if err != nil {
			var e *Error
			if page == 0 && errors.As(err, &e) && e.Code == "NO_DATA" {
				return rows, nil
			}
			return nil, err
		}
		if out.Count == nil {
			return nil, failure("dnspod", "ListRecords", Protocol, "PAGINATION")
		}
		for _, row := range out.Records {
			rows = append(rows, row.record(z))
		}
		if len(rows) >= out.Count.Total {
			return rows, nil
		}
		if len(out.Records) == 0 {
			return nil, failure("dnspod", "ListRecords", Protocol, "PAGINATION")
		}
	}
	return nil, failure("dnspod", "ListRecords", Protocol, "PAGINATION_LIMIT")
}
func (d *tencent) get(ctx context.Context, z Zone, id string) (Record, error) {
	var out struct {
		Record *tcRecord `json:"RecordInfo"`
	}
	if err := d.call(ctx, "DescribeRecord", map[string]any{"Domain": z.Name, "DomainId": json.Number(z.ID), "RecordId": json.Number(id)}, &out, false); err != nil {
		return Record{}, err
	}
	if out.Record == nil {
		return Record{}, failure("dnspod", "GetRecord", Protocol, "RECORD_INFO")
	}
	r := out.Record.record(z)
	if string(out.Record.DomainID) != z.ID {
		r.ZoneID = ""
	}
	return r, nil
}
func (d *tencent) write(ctx context.Context, z Zone, r Record, create bool) (Record, error) {
	action := "ModifyRecord"
	payload := map[string]any{"Domain": z.Name, "DomainId": json.Number(z.ID), "SubDomain": relative(r.Name, z), "RecordType": r.Type, "RecordLine": r.NativeLineName, "RecordLineId": r.NativeLineID, "Value": r.Values[0], "TTL": r.TTL}
	if create {
		action = "CreateRecord"
	} else {
		payload["RecordId"] = json.Number(r.ID)
	}
	if r.Enabled {
		payload["Status"] = "ENABLE"
	} else {
		payload["Status"] = "DISABLE"
	}
	if r.Weight != nil {
		payload["Weight"] = *r.Weight
	}
	var out struct {
		ID number `json:"RecordId"`
	}
	if err := d.call(ctx, action, payload, &out, true); err != nil {
		return Record{}, err
	}
	if create {
		if !opaqueID(string(out.ID)) {
			e := failure("dnspod", action, Protocol, "RECORD_ID")
			e.Uncertain = true
			return Record{}, e
		}
		r.ID = string(out.ID)
	}
	return r, nil
}
func (d *tencent) remove(ctx context.Context, z Zone, id string) error {
	var out map[string]json.RawMessage
	return d.call(ctx, "DeleteRecord", map[string]any{"Domain": z.Name, "DomainId": json.Number(z.ID), "RecordId": json.Number(id)}, &out, true)
}
func (row tcRecord) record(z Zone) Record {
	if row.ID == "" {
		row.ID = row.DetailID
	}
	if row.Name == "" {
		row.Name = row.SubDomain
	}
	if row.Type == "" {
		row.Type = row.RecordType
	}
	if row.LineID == "" {
		row.LineID = row.RecordLineID
	}
	if row.Line == "" {
		row.Line = row.RecordLine
	}
	enabled := row.Status == "ENABLE"
	if row.Enabled != nil {
		enabled = *row.Enabled == 1
	}
	return Record{ID: string(row.ID), ZoneID: z.ID, Name: fqdn(row.Name, z), Type: row.Type, Values: []string{row.Value}, TTL: row.TTL, Line: mappedLine("dnspod", row.LineID, row.Line), NativeLineID: row.LineID, Weight: row.Weight, Enabled: enabled, State: row.Status, Description: row.Remark}
}
