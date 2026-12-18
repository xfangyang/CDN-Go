package dnsprovider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// JD Cloud DNS (domainservice, API v2), https://docs.jdcloud.com/cn/jd-cloud-dns/api/overview .
// Credentials: access_key_id, access_key_secret. Requests use the vendor's
// JDCLOUD2-HMAC-SHA256 signature. The region is fixed to cn-north-1 because
// the DNS service is global and the vendor SDK uses the same default.

const (
	jdHost    = "domainservice.jdcloud-api.com"
	jdRegion  = "cn-north-1"
	jdService = "domainservice"
)

type jdcloud struct {
	w          *wire
	key        string
	secret     string
	nonce      func() string // Internal deterministic protocol-vector hook.
	signedTime func() string
}

type jdDomain struct {
	ID     int64  `json:"id"`
	Name   string `json:"domainName"`
	PackID int64  `json:"packId"`
}
type jdRecord struct {
	ID     int64   `json:"id"`
	Host   string  `json:"hostRecord"`
	Value  string  `json:"hostValue"`
	TTL    int64   `json:"ttl"`
	Type   string  `json:"type"`
	Weight *int64  `json:"weight"`
	View   []int64 `json:"viewValue"`
	Status string  `json:"resolvingStatus"`
}
type jdView struct {
	Disabled bool     `json:"disabled"`
	Label    string   `json:"label"`
	Value    int64    `json:"value"`
	Children []jdView `json:"children"`
}

func (d *jdcloud) capabilities() Capabilities {
	return Capabilities{Provider: "jdcloud", Lines: true, Weights: true, Pagination: true}
}

// jdSign returns the Authorization header and the headers that were signed.
// Signed headers: content-type, host, x-jdcloud-date, x-jdcloud-nonce.
func jdSign(key, secret, method, host, path, rawQuery string, body []byte, contentType, nonce, stamp string) string {
	day := stamp[:8]
	digest := sha256.Sum256(body)
	canonical := strings.Join([]string{
		method, path, rawQuery,
		"content-type:" + contentType + "\nhost:" + host + "\nx-jdcloud-date:" + stamp + "\nx-jdcloud-nonce:" + nonce + "\n",
		"content-type;host;x-jdcloud-date;x-jdcloud-nonce",
		hex.EncodeToString(digest[:]),
	}, "\n")
	scope := day + "/" + jdRegion + "/" + jdService + "/jdcloud2_request"
	canonicalDigest := sha256.Sum256([]byte(canonical))
	toSign := "JDCLOUD2-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(canonicalDigest[:])
	mac := func(k []byte, s string) []byte {
		h := hmac.New(sha256.New, k)
		_, _ = h.Write([]byte(s))
		return h.Sum(nil)
	}
	k := mac([]byte("JDCLOUD2"+secret), day)
	for _, part := range []string{jdRegion, jdService, "jdcloud2_request"} {
		k = mac(k, part)
	}
	return "JDCLOUD2-HMAC-SHA256 Credential=" + key + "/" + scope + ", SignedHeaders=content-type;host;x-jdcloud-date;x-jdcloud-nonce, Signature=" + hex.EncodeToString(mac(k, toSign))
}

func (d *jdcloud) call(ctx context.Context, op, method, path string, query url.Values, payload any, out any, mutation bool) error {
	var body []byte
	if payload != nil {
		var err error
		if body, err = json.Marshal(payload); err != nil {
			return failure("jdcloud", op, Invalid, "REQUEST_BODY")
		}
	}
	nonceValue := ""
	if d.nonce != nil {
		nonceValue = d.nonce()
	} else {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return failure("jdcloud", op, Transport, "NONCE")
		}
		nonceValue = hex.EncodeToString(b)
	}
	stamp := d.w.now().UTC().Format("20060102T150405Z")
	if d.signedTime != nil {
		stamp = d.signedTime()
	}
	rawQuery := ""
	if len(query) != 0 {
		keys := make([]string, 0, len(query))
		for k := range query {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, percent(k)+"="+percent(query.Get(k)))
		}
		rawQuery = strings.Join(parts, "&")
	}
	const contentType = "application/json"
	endpoint := "https://" + jdHost + path
	if rawQuery != "" {
		endpoint += "?" + rawQuery
	}
	headers := http.Header{
		"X-Jdcloud-Date":  {stamp},
		"X-Jdcloud-Nonce": {nonceValue},
		"Authorization":   {jdSign(d.key, d.secret, method, jdHost, path, rawQuery, body, contentType, nonceValue, stamp)},
	}
	raw, err := d.w.request(ctx, op, method, endpoint, contentType, body, headers, mutation)
	if err != nil {
		return err
	}
	var envelope struct {
		Error struct {
			Status int64  `json:"status"`
			Code   int64  `json:"code"`
			Msg    string `json:"message"`
		} `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err = decode("jdcloud", op, raw, &envelope, mutation); err != nil {
		return err
	}
	if envelope.Error.Code != 0 || envelope.Error.Status != 0 {
		kind, word := Remote, "PROVIDER_REJECTED"
		switch envelope.Error.Status {
		case 401, 403:
			kind, word = Unauthorized, "AUTHORIZATION"
		case 404:
			kind, word = NotFound, "NOT_FOUND"
		case 409:
			kind, word = Conflict, "CONFLICT"
		case 429:
			kind, word = RateLimited, "RATE_LIMIT"
		case 400:
			kind, word = Invalid, "PARAMETER"
		}
		e := failure("jdcloud", op, kind, word)
		e.Retryable = kind == RateLimited || envelope.Error.Status >= 500
		return e
	}
	if out == nil {
		return nil
	}
	if len(bytes.TrimSpace(envelope.Result)) == 0 || string(bytes.TrimSpace(envelope.Result)) == "null" {
		e := failure("jdcloud", op, Protocol, "RESULT_MISSING")
		e.Uncertain = mutation
		return e
	}
	return decode("jdcloud", op, envelope.Result, out, mutation)
}

func (d *jdcloud) domains(ctx context.Context, op string, q url.Values, each func(jdDomain) bool) error {
	for page := 1; page <= maxPages; page++ {
		v := url.Values{"pageNumber": {strconv.Itoa(page)}, "pageSize": {"100"}}
		for k := range q {
			v.Set(k, q.Get(k))
		}
		var res struct {
			Data  []jdDomain `json:"dataList"`
			Total int64      `json:"totalCount"`
			Pages int        `json:"totalPage"`
		}
		if err := d.call(ctx, op, "GET", "/v2/regions/"+jdRegion+"/domain", v, nil, &res, false); err != nil {
			return err
		}
		for _, row := range res.Data {
			if !each(row) {
				return nil
			}
		}
		if res.Pages < 1 {
			return failure("jdcloud", op, Protocol, "PAGINATION")
		}
		if page >= res.Pages {
			return nil
		}
		if len(res.Data) == 0 {
			return failure("jdcloud", op, Protocol, "PAGINATION")
		}
	}
	return failure("jdcloud", op, Protocol, "PAGINATION_LIMIT")
}

func (d *jdcloud) verify(ctx context.Context) error {
	var res struct {
		Data []jdDomain `json:"dataList"`
	}
	return d.call(ctx, "VerifyCredentials", "GET", "/v2/regions/"+jdRegion+"/domain", url.Values{"pageNumber": {"1"}, "pageSize": {"10"}}, nil, &res, false)
}

func (d *jdcloud) findZone(ctx context.Context, name string) (Zone, error) {
	var found []jdDomain
	err := d.domains(ctx, "FindZone", url.Values{"domainName": {name}}, func(row jdDomain) bool {
		if strings.TrimSuffix(strings.ToLower(row.Name), ".") == name {
			found = append(found, row)
		}
		return true
	})
	switch {
	case err != nil:
		return Zone{}, err
	case len(found) == 0:
		return Zone{}, failure("jdcloud", "FindZone", NotFound, "ZONE")
	case len(found) > 1:
		return Zone{}, failure("jdcloud", "FindZone", Conflict, "AMBIGUOUS_ZONE")
	}
	return Zone{Provider: "jdcloud", ID: strconv.FormatInt(found[0].ID, 10), Name: name}, nil
}

func (d *jdcloud) lines(ctx context.Context, z Zone) ([]Line, error) {
	id, _ := strconv.ParseInt(z.ID, 10, 64)
	var pack int64 = -1
	err := d.domains(ctx, "Lines", url.Values{"domainId": {z.ID}}, func(row jdDomain) bool {
		if row.ID == id {
			pack = row.PackID
			return false
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	if pack < 0 {
		return nil, failure("jdcloud", "Lines", NotFound, "ZONE")
	}
	var res struct {
		Data []jdView `json:"data"`
	}
	q := url.Values{"packId": {strconv.FormatInt(pack, 10)}, "viewId": {"-1"}}
	if err = d.call(ctx, "Lines", "GET", "/v2/regions/"+jdRegion+"/domain/"+z.ID+"/viewTree", q, nil, &res, false); err != nil {
		return nil, err
	}
	rows := make([]Line, 0, len(res.Data))
	var walk func([]jdView)
	walk = func(nodes []jdView) {
		for _, n := range nodes {
			if !n.Disabled && chineseLine(n.Label) != "" {
				rows = append(rows, Line{ProviderID: strconv.FormatInt(n.Value, 10), Name: n.Label})
			}
			walk(n.Children)
		}
	}
	walk(res.Data)
	return normalizeLines("jdcloud", rows)
}

func (r jdRecord) record(z Zone, codes map[string]string) Record {
	out := Record{ID: strconv.FormatInt(r.ID, 10), ZoneID: z.ID, Name: fqdn(r.Host, z), Type: strings.ToUpper(r.Type), Values: []string{r.Value}, TTL: r.TTL,
		Enabled: r.Status != "4", State: r.Status}
	if len(r.View) == 1 {
		out.NativeLineID = strconv.FormatInt(r.View[0], 10)
		out.Line = codes[out.NativeLineID]
	}
	if weighted(out.Type) && r.Weight != nil && *r.Weight > 0 {
		out.Weight = ptrWeight(*r.Weight)
	}
	return out
}

func (d *jdcloud) lineCodes(ctx context.Context, z Zone) (map[string]string, error) {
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

func (d *jdcloud) list(ctx context.Context, z Zone) ([]Record, error) {
	codes, err := d.lineCodes(ctx, z)
	if err != nil {
		return nil, err
	}
	out := []Record{}
	for page := 1; page <= maxPages; page++ {
		var res struct {
			Data  []jdRecord `json:"dataList"`
			Pages int        `json:"totalPage"`
		}
		q := url.Values{"pageNumber": {strconv.Itoa(page)}, "pageSize": {"100"}}
		if err = d.call(ctx, "ListRecords", "GET", "/v2/regions/"+jdRegion+"/domain/"+z.ID+"/ResourceRecord", q, nil, &res, false); err != nil {
			return nil, err
		}
		if res.Pages < 1 {
			return nil, failure("jdcloud", "ListRecords", Protocol, "PAGINATION")
		}
		for _, row := range res.Data {
			out = append(out, row.record(z, codes))
		}
		if page >= res.Pages {
			return out, nil
		}
		if len(res.Data) == 0 {
			return nil, failure("jdcloud", "ListRecords", Protocol, "PAGINATION")
		}
	}
	return nil, failure("jdcloud", "ListRecords", Protocol, "PAGINATION_LIMIT")
}

// get has no single-record call in the vendor API: it reads the zone's list.
func (d *jdcloud) get(ctx context.Context, z Zone, id string) (Record, error) {
	rows, err := d.list(ctx, z)
	if err != nil {
		return Record{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			return r, nil
		}
	}
	return Record{}, failure("jdcloud", "GetRecord", NotFound, "RECORD")
}

func (d *jdcloud) write(ctx context.Context, z Zone, r Record, create bool) (Record, error) {
	if !nativeWeightOK(r.Weight, 1, 100) || r.Weight != nil && !weighted(r.Type) {
		return Record{}, failure("jdcloud", "UpsertRecord", Unsupported, "WEIGHT")
	}
	view, err := strconv.ParseInt(r.NativeLineID, 10, 64)
	if err != nil {
		return Record{}, failure("jdcloud", "UpsertRecord", Unsupported, "LINE")
	}
	req := map[string]any{"hostRecord": relative(r.Name, z), "hostValue": r.Values[0], "ttl": r.TTL, "type": r.Type, "viewValue": view}
	if r.Weight != nil {
		req["weight"] = *r.Weight
	}
	base := "/v2/regions/" + jdRegion + "/domain/" + z.ID + "/ResourceRecord"
	if create {
		var out struct {
			Data struct {
				ID int64 `json:"id"`
			} `json:"dataList"`
		}
		if err = d.call(ctx, "UpsertRecord", "POST", base, nil, map[string]any{"req": req}, &out, true); err != nil {
			return Record{}, err
		}
		if out.Data.ID == 0 {
			e := failure("jdcloud", "UpsertRecord", Protocol, "RECORD_ID")
			e.Uncertain = true
			return Record{}, e
		}
		return d.readBack(ctx, z, strconv.FormatInt(out.Data.ID, 10))
	}
	req["domainName"] = z.Name
	if err = d.call(ctx, "UpsertRecord", "PUT", base+"/"+r.ID, nil, map[string]any{"req": req}, nil, true); err != nil {
		return Record{}, err
	}
	return d.readBack(ctx, z, r.ID)
}

func (d *jdcloud) readBack(ctx context.Context, z Zone, id string) (Record, error) {
	row, err := d.get(ctx, z, id)
	if err != nil {
		e := failure("jdcloud", "UpsertRecord", Protocol, "READBACK")
		e.Uncertain, e.PartialRecordID = true, id
		return Record{}, e
	}
	return row, nil
}

func (d *jdcloud) remove(ctx context.Context, z Zone, id string) error {
	return d.call(ctx, "DeleteRecord", "DELETE", "/v2/regions/"+jdRegion+"/domain/"+z.ID+"/ResourceRecord/"+id, nil, nil, nil, true)
}
