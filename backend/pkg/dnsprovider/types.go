// Package dnsprovider implements native DNS objects; it never reconciles a name
// or enables group-wide switches on behalf of the caller (M4-01, U-054/U-055).
package dnsprovider

import "context"

type Provider interface {
	Capabilities() Capabilities
	Lines(context.Context, Zone) ([]Line, error)
	VerifyCredentials(context.Context) error
	FindZone(context.Context, string) (Zone, error)
	ListRecords(context.Context, Zone, RecordFilter) ([]Record, error)
	UpsertRecord(context.Context, Zone, Record) (Record, error)
	DeleteRecord(context.Context, Zone, string) error
}

type Capabilities struct {
	Provider                   string
	RecordSets                 bool // One ID may contain several values.
	Lines                      bool
	Weights                    bool // General API support, not zone entitlement.
	Pagination                 bool
	WeightRequiresGroupEnabled bool
}

// Zone IDs are opaque strings, including numeric provider IDs above JS's safe range.
type Zone struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
	Name     string `json:"name"`
}

type Line struct {
	Code       string `json:"code"`
	ProviderID string `json:"provider_id"`
	Name       string `json:"name"`
}

// Record is one native object, never one flattened value of a shared ID.
// Enabled, State, Proxied and Description are read metadata. Updates preserve
// the current provider metadata; creation is enabled and DNS-only.
// An omitted Weight preserves the current weight. It never disables a group.
type Record struct {
	ID             string   `json:"id"`
	ZoneID         string   `json:"zone_id"`
	Name           string   `json:"name"`
	Type           string   `json:"type"`
	Values         []string `json:"values"`
	TTL            int64    `json:"ttl"`
	Line           string   `json:"line"`
	NativeLineID   string   `json:"native_line_id"`
	NativeLineName string   `json:"native_line_name,omitempty"`
	Weight         *int64   `json:"weight,omitempty"`
	Enabled        bool     `json:"enabled"`
	State          string   `json:"state,omitempty"`
	Proxied        bool     `json:"proxied,omitempty"`
	Description    string   `json:"description,omitempty"`
}

// All filters are exact and ANDed. Empty fields do not restrict the results.
// ListRecords exhausts native pagination or returns an error, never a partial page.
type RecordFilter struct {
	ID   string
	Name string
	Type string
	Line string
}
