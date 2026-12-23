package dnsprovider

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	klog "github.com/go-kratos/kratos/v2/log"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

type aliyun struct {
	w                  *wire
	key, secret, token string
	nonce              func() string // Internal deterministic protocol-vector hook.
}
type aliLine struct {
	Code string `json:"LineCode"`
	Name string `json:"LineDisplayName"`
}
type aliZone struct {
	ID    string `json:"DomainId"`
	Name  string `json:"DomainName"`
	Tree  string `json:"RecordLineTreeJson"`
	Lines struct {
		Items []aliLine `json:"RecordLine"`
	} `json:"RecordLines"`
}
type aliRecord struct {
	ID     string `json:"RecordId"`
	Domain string `json:"DomainName"`
	RR     string `json:"RR"`
	Type   string `json:"Type"`
	Value  string `json:"Value"`
	TTL    int64  `json:"TTL"`
	Line   string `json:"Line"`
	Weight *int64 `json:"Weight"`
	Status string `json:"Status"`
	Remark string `json:"Remark"`
}

func (d *aliyun) capabilities() Capabilities {
	return Capabilities{Provider: "aliyun", Lines: true, Weights: true, Pagination: true, WeightRequiresGroupEnabled: true}
}
func (d *aliyun) call(ctx context.Context, action string, params url.Values, out any, mutation bool) error {
	v := url.Values{"Format": {"JSON"}, "Version": {"2015-01-09"}, "AccessKeyId": {d.key}, "SignatureMethod": {"HMAC-SHA1"}, "SignatureVersion": {"1.0"}, "Action": {action}, "Timestamp": {d.w.now().UTC().Format("2006-01-02T15:04:05Z")}}
	if d.nonce != nil {
		v.Set("SignatureNonce", d.nonce())
	} else {
		nonce := make([]byte, 16)
		if _, err := rand.Read(nonce); err != nil {
			return failure("aliyun", action, Transport, "NONCE")
		}
		v.Set("SignatureNonce", hex.EncodeToString(nonce))
	}
	if d.token != "" {
		v.Set("SecurityToken", d.token)
	}
	for k, values := range params {
		v[k] = values
	}
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, percent(k)+"="+percent(v.Get(k)))
	}
	h := hmac.New(sha1.New, []byte(d.secret+"&")) // Aliyun RPC's prescribed HMAC-SHA1 protocol.
	_, _ = h.Write([]byte("POST&%2F&" + percent(strings.Join(pairs, "&"))))
	v.Set("Signature", base64.StdEncoding.EncodeToString(h.Sum(nil)))
	raw, err := d.w.request(ctx, action, "POST", "https://alidns.aliyuncs.com/", "application/x-www-form-urlencoded", []byte(v.Encode()), nil, mutation)
	if err != nil {
		return err
	}
	var status struct {
		Code      string `json:"Code"`
		RequestID string `json:"RequestId"`
	}
	if err = decode("aliyun", action, raw, &status, mutation); err != nil {
		return err
	}
	if status.Code != "" {
		e := apiError("aliyun", action, status.Code)
		e.Uncertain = mutation && e.Retryable && e.Kind != RateLimited
		return e
	}
	if status.RequestID == "" {
		e := failure("aliyun", action, Protocol, "REQUEST_ID_MISSING")
		e.Uncertain = mutation
		return e
	}
	return decode("aliyun", action, raw, out, mutation)
}
func (d *aliyun) verify(ctx context.Context) error {
	var out struct {
		Total *int `json:"TotalCount"`
	}
	return d.call(ctx, "DescribeDomains", url.Values{"PageSize": {"1"}, "PageNumber": {"1"}}, &out, false)
}
func (d *aliyun) info(ctx context.Context, name string, detail bool) (aliZone, error) {
	var out aliZone
	params := url.Values{"DomainName": {name}}
	if detail {
		// Without this flag Aliyun omits RecordLines and RecordLineTreeJson.
		params.Set("NeedDetailAttributes", "true")
	}
	err := d.call(ctx, "DescribeDomainInfo", params, &out, false)
	return out, err
}
func (d *aliyun) findZone(ctx context.Context, name string) (Zone, error) {
	out, err := d.info(ctx, name, false)
	return Zone{Provider: "aliyun", ID: out.ID, Name: strings.ToLower(strings.TrimSuffix(out.Name, "."))}, err
}
func (d *aliyun) lines(ctx context.Context, z Zone) ([]Line, error) {
	out, err := d.info(ctx, z.Name, true)
	if err != nil {
		return nil, err
	}
	if out.ID != z.ID {
		return nil, failure("aliyun", "Lines", Conflict, "ZONE_IDENTITY")
	}
	rows := []Line{}
	if out.Tree != "" {
		var tree map[string]json.RawMessage
		if err = json.Unmarshal([]byte(out.Tree), &tree); err != nil {
			return nil, failure("aliyun", "Lines", Protocol, "LINE_TREE")
		}
		var walk func(map[string]json.RawMessage) error
		walk = func(children map[string]json.RawMessage) error {
			for id, raw := range children {
				rows = append(rows, Line{ProviderID: id, Name: id})
				var child map[string]json.RawMessage
				if err := json.Unmarshal(raw, &child); err != nil {
					return failure("aliyun", "Lines", Protocol, "LINE_TREE")
				}
				if err := walk(child); err != nil {
					return err
				}
			}
			return nil
		}
		if err = walk(tree); err != nil {
			return nil, err
		}
	} else {
		for _, row := range out.Lines.Items {
			rows = append(rows, Line{ProviderID: row.Code, Name: row.Name})
		}
	}
	return normalizeLines("aliyun", rows)
}
func (d *aliyun) list(ctx context.Context, z Zone) ([]Record, error) {
	out := []Record{}
	for page := 1; page <= maxPages; page++ {
		var response struct {
			Total   *int `json:"TotalCount"`
			Records struct {
				Items []aliRecord `json:"Record"`
			} `json:"DomainRecords"`
		}
		err := d.call(ctx, "DescribeDomainRecords", url.Values{"DomainName": {z.Name}, "PageNumber": {strconv.Itoa(page)}, "PageSize": {"100"}}, &response, false)
		if err != nil {
			return nil, err
		}
		if response.Total == nil {
			return nil, failure("aliyun", "ListRecords", Protocol, "PAGINATION")
		}
		for _, row := range response.Records.Items {
			if row.Domain == "" {
				row.Domain = z.Name
			} // The zone-scoped list may omit DomainName.
			out = append(out, row.record(z))
		}
		if len(out) >= *response.Total {
			return out, nil
		}
		if len(response.Records.Items) == 0 {
			return nil, failure("aliyun", "ListRecords", Protocol, "PAGINATION")
		}
	}
	return nil, failure("aliyun", "ListRecords", Protocol, "PAGINATION_LIMIT")
}
func (d *aliyun) get(ctx context.Context, z Zone, id string) (Record, error) {
	row, err := d.recordInfo(ctx, id)
	if err != nil {
		return row.record(z), err
	}
	// DescribeDomainRecordInfo has no Weight field; only the record list does.
	// Without it every weighted record looks changed and is written again.
	if row.Type == "A" || row.Type == "AAAA" {
		row.Weight, err = d.recordWeight(ctx, z, row)
	}
	return row.record(z), err
}
func (d *aliyun) recordInfo(ctx context.Context, id string) (aliRecord, error) {
	var row aliRecord
	err := d.call(ctx, "DescribeDomainRecordInfo", url.Values{"RecordId": {id}}, &row, false)
	return row, err
}

// recordWeight reads one record's weight from the list filtered by its host
// record and type. A record the list does not show yet keeps a nil weight.
func (d *aliyun) recordWeight(ctx context.Context, z Zone, want aliRecord) (*int64, error) {
	for page := 1; page <= maxPages; page++ {
		var response struct {
			Total   *int `json:"TotalCount"`
			Records struct {
				Items []aliRecord `json:"Record"`
			} `json:"DomainRecords"`
		}
		err := d.call(ctx, "DescribeDomainRecords", url.Values{"DomainName": {z.Name}, "RRKeyWord": {want.RR}, "TypeKeyWord": {want.Type}, "PageNumber": {strconv.Itoa(page)}, "PageSize": {"100"}}, &response, false)
		if err != nil {
			return nil, err
		}
		if response.Total == nil {
			return nil, failure("aliyun", "GetRecord", Protocol, "PAGINATION")
		}
		for _, row := range response.Records.Items {
			if row.ID == want.ID {
				return row.Weight, nil
			}
		}
		if page*100 >= *response.Total || len(response.Records.Items) == 0 {
			return nil, nil
		}
	}
	return nil, failure("aliyun", "GetRecord", Protocol, "PAGINATION_LIMIT")
}
func (d *aliyun) weightReady(ctx context.Context, z Zone, r Record) error {
	if r.Weight == nil {
		return nil
	}
	if r.Type != "A" && r.Type != "AAAA" {
		return failure("aliyun", "UpsertRecord", Unsupported, "WEIGHT_TYPE")
	}
	for page := 1; page <= maxPages; page++ {
		var out struct {
			Total *int `json:"TotalCount"`
			Rows  struct {
				Items []struct {
					Name       string `json:"SubDomain"`
					Type       string `json:"Type"`
					Count      int    `json:"RecordCount"`
					Open       bool   `json:"Open"`
					Algorithms struct {
						Items []struct {
							Line string `json:"Line"`
							Open bool   `json:"Open"`
						} `json:"LineAlgorithm"`
					} `json:"LineAlgorithms"`
				} `json:"SlbSubDomain"`
			} `json:"SlbSubDomains"`
		}
		err := d.call(ctx, "DescribeDNSSLBSubDomains", url.Values{"DomainName": {z.Name}, "Rr": {relative(r.Name, z)}, "PageNumber": {strconv.Itoa(page)}, "PageSize": {"100"}}, &out, false)
		if err != nil {
			return err
		}
		if out.Total == nil {
			return failure("aliyun", "UpsertRecord", Precondition, "WEIGHT_GROUP_UNVERIFIED")
		}
		for _, row := range out.Rows.Items {
			name := strings.ToLower(strings.TrimSuffix(row.Name, "."))
			if r.Name == z.Name && name == "@."+z.Name {
				name = z.Name
			}
			if name != r.Name || row.Type != r.Type || !row.Open {
				continue
			}
			for _, alg := range row.Algorithms.Items {
				if alg.Line == r.NativeLineID && alg.Open {
					return nil
				}
			}
		}
		if page*100 >= *out.Total {
			// Structure only (names, flags, counts): no credentials or record values.
			for _, row := range out.Rows.Items {
				lines := []string{}
				for _, alg := range row.Algorithms.Items {
					lines = append(lines, fmt.Sprintf("%s=%t", alg.Line, alg.Open))
				}
				klog.Warnf("aliyun weight switch not on: want=%s/%s/%s total=%d row=%s type=%s records=%d open=%t lines=%v", r.Name, r.Type, r.NativeLineID, *out.Total, row.Name, row.Type, row.Count, row.Open, lines)
			}
			klog.Warnf("aliyun weight switch not on: want=%s/%s/%s total=%d rows=%d", r.Name, r.Type, r.NativeLineID, *out.Total, len(out.Rows.Items))
			return failure("aliyun", "UpsertRecord", Precondition, "WEIGHT_GROUP_DISABLED")
		}
		if len(out.Rows.Items) == 0 {
			return failure("aliyun", "UpsertRecord", Protocol, "PAGINATION")
		}
	}
	return failure("aliyun", "UpsertRecord", Protocol, "PAGINATION_LIMIT")
}
func isWeightGroupDisabled(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Kind == Precondition && e.Code == "WEIGHT_GROUP_DISABLED"
}

// enableWeight opens Aliyun's weight (DNS SLB) switch for one subdomain, type and
// line. Owner decision 2026-12-16 (supersedes the "never open it implicitly"
// part of U-054/U-060): without it a fresh line-group label can never get a
// weighted record, because the switch cannot be opened before the first use.
func (d *aliyun) enableWeight(ctx context.Context, z Zone, r Record) error {
	sub := r.Name
	if r.Name == z.Name {
		sub = "@." + z.Name
	}
	var out struct {
		Request string `json:"RequestId"`
	}
	return d.call(ctx, "SetDNSSLBStatus", url.Values{"DomainName": {z.Name}, "SubDomain": {sub}, "Type": {r.Type}, "Line": {r.NativeLineID}, "Open": {"true"}}, &out, true)
}
func (d *aliyun) write(ctx context.Context, z Zone, r Record, create bool) (Record, error) {
	// Aliyun can only open the weight switch for a subdomain that already has a
	// record (S8 real-account run: SetDNSSLBStatus is rejected otherwise), so a
	// new record is written first and the switch is opened afterwards.
	openAfterWrite := false
	if err := d.weightReady(ctx, z, r); err != nil {
		if !isWeightGroupDisabled(err) {
			return Record{}, err
		}
		if create {
			openAfterWrite = true
		} else if err = d.openWeight(ctx, z, r); err != nil {
			return Record{}, err
		}
	}
	action := "UpdateDomainRecord"
	v := url.Values{"RR": {relative(r.Name, z)}, "Type": {r.Type}, "Value": {r.Values[0]}, "TTL": {strconv.FormatInt(r.TTL, 10)}, "Line": {r.NativeLineID}}
	if create {
		action = "AddDomainRecord"
		v.Set("DomainName", z.Name)
	} else {
		v.Set("RecordId", r.ID)
	}
	var result struct {
		ID string `json:"RecordId"`
	}
	// Aliyun rejects an update that changes nothing, so a weight-only change
	// goes straight to the weight call.
	weightOnly := false
	if !create && r.Weight != nil {
		current, err := d.recordInfo(ctx, r.ID)
		if err != nil {
			return Record{}, err
		}
		now := normalizeRecord(current.record(z))
		weightOnly = current.RR == relative(r.Name, z) && now.Type == r.Type && now.TTL == r.TTL && now.NativeLineID == r.NativeLineID && len(now.Values) == 1 && now.Values[0] == r.Values[0]
	}
	if !weightOnly {
		if err := d.call(ctx, action, v, &result, true); err != nil {
			return Record{}, err
		}
		if !opaqueID(result.ID) || (!create && result.ID != r.ID) {
			e := failure("aliyun", action, Protocol, "RECORD_ID")
			e.Uncertain = true
			return Record{}, e
		}
		r.ID = result.ID
	}
	if r.Weight != nil {
		partial := func(err error) (Record, error) {
			var e *Error
			if errors.As(err, &e) {
				e.Uncertain, e.PartialRecordID = true, r.ID
			}
			return r, err
		}
		if openAfterWrite {
			if err := d.openWeight(ctx, z, r); err != nil {
				return partial(err)
			}
		}
		if err := d.call(ctx, "UpdateDNSSLBWeight", url.Values{"RecordId": {r.ID}, "Weight": {strconv.FormatInt(*r.Weight, 10)}}, &result, true); err != nil {
			return partial(err)
		}
		if result.ID != r.ID {
			return partial(failure("aliyun", "UpdateDNSSLBWeight", Protocol, "RECORD_ID"))
		}
	}
	return r, nil // Provider acknowledgement only; M4-02 must read back.
}

// openWeight opens the switch and reads it back; the caller decides when it is safe to call.
func (d *aliyun) openWeight(ctx context.Context, z Zone, r Record) error {
	if err := d.enableWeight(ctx, z, r); err != nil {
		return err
	}
	return d.weightReady(ctx, z, r)
}
func (d *aliyun) remove(ctx context.Context, _ Zone, id string) error {
	var result struct {
		ID string `json:"RecordId"`
	}
	err := d.call(ctx, "DeleteDomainRecord", url.Values{"RecordId": {id}}, &result, true)
	if err == nil && result.ID != id {
		e := failure("aliyun", "DeleteRecord", Protocol, "RECORD_ID")
		e.Uncertain = true
		return e
	}
	return err
}
func (row aliRecord) record(z Zone) Record {
	zoneID := z.ID
	if strings.ToLower(strings.TrimSuffix(row.Domain, ".")) != z.Name {
		zoneID = ""
	}
	return Record{ID: row.ID, ZoneID: zoneID, Name: fqdn(row.RR, z), Type: row.Type, Values: []string{row.Value}, TTL: row.TTL, Line: mappedLine("aliyun", row.Line, ""), NativeLineID: row.Line, Weight: row.Weight, Enabled: row.Status == "ENABLE", State: row.Status, Description: row.Remark}
}
