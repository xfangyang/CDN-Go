package data

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/dnsprovider"

	"github.com/go-acme/lego/v5/challenge/dns01"
)

// dnsAPIRef names the DNS credentials used for DNS-01: an operator DNS
// account ("dns_account:<id>", admin portal only) or one of the user's DNS
// APIs ("user_dns_api:<id>"). / §13, decision 0008
type dnsAPIRef struct {
	kind string
	id   uint64
}

const (
	dnsRefAccount = "dns_account"
	dnsRefUserAPI = "user_dns_api"
)

func parseDNSAPIRef(raw string) (dnsAPIRef, bool) {
	kind, id, ok := strings.Cut(raw, ":")
	if !ok || (kind != dnsRefAccount && kind != dnsRefUserAPI) {
		return dnsAPIRef{}, false
	}
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || n == 0 || strconv.FormatUint(n, 10) != id {
		return dnsAPIRef{}, false
	}
	return dnsAPIRef{kind: kind, id: n}, true
}

func (r dnsAPIRef) String() string { return r.kind + ":" + strconv.FormatUint(r.id, 10) }

// checkDNSAPIRef validates the reference for its owner. Customers cannot
// borrow operator accounts.
func (r *CertificateRepo) checkDNSAPIRef(ctx context.Context, c *ent.Client, owner uint64, admin bool, raw string) (string, error) {
	ref, ok := parseDNSAPIRef(raw)
	if !ok {
		return "", biz.ACMEError("INVALID_DNS_API")
	}
	switch ref.kind {
	case dnsRefAccount:
		if !admin {
			return "", biz.ACMEError("INVALID_DNS_API")
		}
		row, err := c.DNSAccount.Get(ctx, ref.id)
		if ent.IsNotFound(err) || (err == nil && !row.Enabled) {
			return "", biz.ACMEError("INVALID_DNS_API")
		}
		if err != nil {
			return "", err
		}
	default:
		if _, err := r.userDNSAPI(ctx, c, ref.id, owner); err != nil {
			return "", biz.ACMEError("INVALID_DNS_API")
		}
	}
	return ref.String(), nil
}

// dnsProvider opens the credentials behind a stored reference.
func (r *CertificateRepo) dnsProvider(ctx context.Context, c *ent.Client, owner uint64, raw string) (dnsprovider.Provider, int64, error) {
	ref, ok := parseDNSAPIRef(raw)
	if !ok {
		return nil, 0, biz.ACMEError("INVALID_DNS_API")
	}
	dns := r.packages.dns
	if ref.kind == dnsRefAccount {
		row, err := c.DNSAccount.Get(ctx, ref.id)
		if err != nil {
			return nil, 0, err
		}
		if !row.Enabled {
			return nil, 0, biz.ACMEError("INVALID_DNS_API")
		}
		p, err := dns.provider(row)
		return p, int64(row.TTL), err
	}
	cfg, err := r.userDNSAPI(ctx, c, ref.id, owner)
	if err != nil {
		return nil, 0, err
	}
	p, err := dns.BuildProvider(cfg)
	if err != nil {
		return nil, 0, dnsProviderFailure(err)
	}
	return p, 600, nil
}

// userDNSAPI opens one of the owner's DNS APIs. The user-portal entity is
// not built yet, so every reference is rejected for now.
func (r *CertificateRepo) userDNSAPI(context.Context, *ent.Client, uint64, uint64) (dnsprovider.Config, error) {
	return dnsprovider.Config{}, biz.ACMEError("INVALID_DNS_API")
}

// dnsTXT01 writes the DNS-01 TXT value with pkg/dnsprovider and removes it
// afterwards. lego computes the value and checks propagation. / decision 0008
type dnsTXT01 struct {
	provider dnsprovider.Provider
	ttl      int64
	mu       sync.Mutex
	written  map[string]dnsWrittenTXT
}

type dnsWrittenTXT struct {
	zone   dnsprovider.Zone
	record dnsprovider.Record
}

func newDNSTXT01(p dnsprovider.Provider, ttl int64) *dnsTXT01 {
	if ttl <= 0 {
		ttl = 600
	}
	return &dnsTXT01{provider: p, ttl: ttl, written: map[string]dnsWrittenTXT{}}
}

// Timeout leaves room for slow provider propagation.
func (p *dnsTXT01) Timeout() (timeout, interval time.Duration) { return 10 * time.Minute, 10 * time.Second }

func (p *dnsTXT01) Present(ctx context.Context, domain, _, keyAuth string) error {
	info := dns01.GetChallengeInfo(ctx, domain, keyAuth)
	return p.present(ctx, info.EffectiveFQDN, info.Value)
}

func (p *dnsTXT01) present(ctx context.Context, fqdn, value string) error {
	name := strings.TrimSuffix(strings.ToLower(fqdn), ".")
	zone, err := p.provider.FindZone(ctx, name)
	if err != nil {
		return err
	}
	record := dnsprovider.Record{Name: name, Type: "TXT", Values: []string{value}, TTL: p.ttl, Line: "DEFAULT"}
	// A record set carries every value of the name, e.g. example.com and
	// *.example.com in one order; other providers take one record per value.
	if p.provider.Capabilities().RecordSets {
		rows, err := p.provider.ListRecords(ctx, zone, dnsprovider.RecordFilter{Name: name, Type: "TXT", Line: "DEFAULT"})
		if err != nil {
			return err
		}
		if len(rows) > 1 {
			return fmt.Errorf("ACME_DNS_TXT_AMBIGUOUS: %d TXT sets at %s", len(rows), name)
		}
		if len(rows) == 1 {
			record.ID = rows[0].ID
			record.Values = append(slices.Clone(rows[0].Values), value)
			slices.Sort(record.Values)
			record.Values = slices.Compact(record.Values)
		}
	}
	written, err := p.provider.UpsertRecord(ctx, zone, record)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.written[name+" "+value] = dnsWrittenTXT{zone: zone, record: written}
	p.mu.Unlock()
	return nil
}

func (p *dnsTXT01) CleanUp(ctx context.Context, domain, _, keyAuth string) error {
	info := dns01.GetChallengeInfo(ctx, domain, keyAuth)
	return p.cleanUp(ctx, info.EffectiveFQDN, info.Value)
}

func (p *dnsTXT01) cleanUp(ctx context.Context, fqdn, value string) error {
	name := strings.TrimSuffix(strings.ToLower(fqdn), ".")
	p.mu.Lock()
	w, ok := p.written[name+" "+value]
	delete(p.written, name+" "+value)
	p.mu.Unlock()
	if !ok {
		return nil
	}
	if p.provider.Capabilities().RecordSets {
		// Re-read: a sibling value may already be gone.
		rows, err := p.provider.ListRecords(ctx, w.zone, dnsprovider.RecordFilter{ID: w.record.ID})
		if err != nil {
			return err
		}
		if len(rows) == 1 {
			rest := slices.DeleteFunc(slices.Clone(rows[0].Values), func(v string) bool { return v == value })
			if len(rest) > 0 {
				_, err = p.provider.UpsertRecord(ctx, w.zone, dnsprovider.Record{ID: rows[0].ID, Name: name, Type: "TXT", Values: rest, TTL: rows[0].TTL, Line: "DEFAULT"})
				return err
			}
		}
	}
	return p.provider.DeleteRecord(ctx, w.zone, w.record.ID)
}

// optionalString leaves an empty column unset in the response.
func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
