package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"cdn-go/pkg/dnsprovider"
)

type fakeProvider struct {
	rows                                             []dnsprovider.Record
	writeCalls, deleteCalls                          int
	failUpdate, foreignUpdate, unknownCreate, hidden bool
}

func (*fakeProvider) Capabilities() dnsprovider.Capabilities {
	return dnsprovider.Capabilities{Provider: "cloudflare"}
}
func (*fakeProvider) VerifyCredentials(context.Context) error { return nil }
func (*fakeProvider) FindZone(context.Context, string) (dnsprovider.Zone, error) {
	return dnsprovider.Zone{Provider: "cloudflare", ID: "zone-1", Name: "example.test"}, nil
}
func (*fakeProvider) Lines(_ context.Context, z dnsprovider.Zone) ([]dnsprovider.Line, error) {
	if z.ID != "zone-1" {
		return nil, fmt.Errorf("zone")
	}
	return []dnsprovider.Line{{Code: "DEFAULT", ProviderID: "default"}}, nil
}
func (f *fakeProvider) ListRecords(_ context.Context, _ dnsprovider.Zone, filter dnsprovider.RecordFilter) ([]dnsprovider.Record, error) {
	rows := []dnsprovider.Record{}
	if f.hidden {
		return rows, nil
	}
	for _, r := range f.rows {
		if (filter.ID == "" || r.ID == filter.ID) && (filter.Name == "" || r.Name == filter.Name) {
			rows = append(rows, r)
		}
	}
	return rows, nil
}
func (f *fakeProvider) UpsertRecord(_ context.Context, _ dnsprovider.Zone, r dnsprovider.Record) (dnsprovider.Record, error) {
	f.writeCalls++
	if r.ID == "" {
		r.ID = "created-only-by-this-probe"
		f.rows = []dnsprovider.Record{r}
		if f.unknownCreate {
			return dnsprovider.Record{}, &dnsprovider.Error{Kind: dnsprovider.Transport, Uncertain: true}
		}
		return r, nil
	}
	if f.rows[0].ID != r.ID {
		return dnsprovider.Record{}, fmt.Errorf("unknown ID")
	}
	f.rows = []dnsprovider.Record{r}
	if f.foreignUpdate {
		f.rows[0].Values = []string{"192.0.2.99", "192.0.2.20"}
	}
	if f.failUpdate {
		return r, &dnsprovider.Error{Kind: dnsprovider.Remote, Uncertain: true, PartialRecordID: r.ID}
	}
	return r, nil
}
func (f *fakeProvider) DeleteRecord(_ context.Context, _ dnsprovider.Zone, id string) error {
	f.deleteCalls++
	if len(f.rows) != 1 || f.rows[0].ID != id {
		return fmt.Errorf("wrong delete ID")
	}
	f.rows = nil
	return nil
}
func environment() map[string]string {
	return map[string]string{
		"CDN_DNS_DOMAIN": "example.test", "CDN_DNS_RECORD_NAME": "m401.example.test", "CDN_DNS_ALLOW_WRITES": "zone-1:m401.example.test",
		"CDN_DNS_TTL": "600", "CDN_DNS_RECORD_VALUE": "192.0.2.10", "CDN_DNS_RECORD_VALUE_2": "192.0.2.20",
	}
}
func runner(f *fakeProvider, env map[string]string) probe {
	return probe{provider: f, getenv: func(k string) string { return env[k] }, wait: func(context.Context) error { return context.DeadlineExceeded }}
}

// M4-01 / U-054: manual scripts default to read-only; exact scope is mandatory.
func TestM401ProbeWriteScope(t *testing.T) {
	for _, scenario := range []string{"readonly", "wrong_zone", "wrong_name", "existing_name", "missing_scope"} {
		t.Run(scenario, func(t *testing.T) {
			f, env := &fakeProvider{}, environment()
			mode := "roundtrip"
			switch scenario {
			case "readonly":
				mode = "check"
			case "wrong_zone":
				env["CDN_DNS_ALLOW_WRITES"] = "zone-2:m401.example.test"
			case "wrong_name":
				env["CDN_DNS_ALLOW_WRITES"] = "zone-1:other.example.test"
			case "missing_scope":
				delete(env, "CDN_DNS_ALLOW_WRITES")
			case "existing_name":
				f.rows = []dnsprovider.Record{{ID: "foreign", Name: env["CDN_DNS_RECORD_NAME"]}}
			}
			out, err := runner(f, env).run(context.Background(), mode)
			if mode == "check" && err != nil {
				t.Fatal(err)
			}
			if mode != "check" && err == nil {
				t.Fatal("missing refusal")
			}
			if f.writeCalls != 0 || f.deleteCalls != 0 {
				t.Fatal("scope failure wrote DNS")
			}
			if mode == "check" && !slices.Contains(out.Phases, "records_readonly") {
				t.Fatal("read-only evidence absent")
			}
		})
	}
}
func TestM401ProbeRoundtripAndPreciseCleanup(t *testing.T) {
	for _, scenario := range []string{"success", "partial_update", "foreign_values", "unknown_create", "invisible_created_id"} {
		t.Run(scenario, func(t *testing.T) {
			f := &fakeProvider{failUpdate: scenario == "partial_update" || scenario == "foreign_values", foreignUpdate: scenario == "foreign_values", unknownCreate: scenario == "unknown_create", hidden: scenario == "invisible_created_id"}
			out, err := runner(f, environment()).run(context.Background(), "roundtrip")
			if scenario == "success" {
				if err != nil || f.writeCalls != 2 || f.deleteCalls != 1 || len(f.rows) != 0 || !slices.Contains(out.Phases, "delete_readback_confirmed") {
					t.Fatalf("roundtrip %+v %v", out, err)
				}
				return
			}
			if err == nil {
				t.Fatal("failure hidden")
			}
			switch scenario {
			case "partial_update":
				if f.deleteCalls != 1 || len(f.rows) != 0 || !slices.Contains(out.Phases, "cleanup_readback_confirmed") {
					t.Fatal("owned partial mutation not cleaned")
				}
			case "foreign_values":
				if f.deleteCalls != 0 || !strings.Contains(err.Error(), "cleanup refused") {
					t.Fatal("foreign values deleted")
				}
			case "unknown_create":
				if f.deleteCalls != 0 || out.RecordID != "" || len(f.rows) != 1 {
					t.Fatal("uncertain create was adopted")
				}
			case "invisible_created_id":
				if f.deleteCalls != 0 || !strings.Contains(err.Error(), "cleanup unconfirmed") {
					t.Fatal("invisible create reported cleaned")
				}
			}
		})
	}
}
