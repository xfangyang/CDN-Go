// dnsproviderprobe is an opt-in manual integration tool, not a master-task worker.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"cdn-go/pkg/dnsprovider"
)

type report struct {
	Provider    string           `json:"provider"`
	Mode        string           `json:"mode"`
	Zone        dnsprovider.Zone `json:"zone"`
	Name        string           `json:"name,omitempty"`
	RecordID    string           `json:"record_id,omitempty"`
	RecordCount int              `json:"record_count"`
	Lines       []string         `json:"lines"`
	Phases      []string         `json:"phases"`
}

type probe struct {
	provider dnsprovider.Provider
	getenv   func(string) string
	wait     func(context.Context) error
}

func main() {
	if len(os.Args) < 2 || len(os.Args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: dnsproviderprobe PROVIDER [check|roundtrip]")
		os.Exit(2)
	}
	mode := "check"
	if len(os.Args) == 3 {
		mode = os.Args[2]
	}
	if mode != "check" && mode != "roundtrip" {
		fmt.Fprintln(os.Stderr, "invalid mode")
		os.Exit(2)
	}
	var credentials map[string]string
	if err := json.Unmarshal([]byte(os.Getenv("CDN_DNS_CREDENTIALS_JSON")), &credentials); err != nil {
		fmt.Fprintln(os.Stderr, "invalid CDN_DNS_CREDENTIALS_JSON; credentials are not displayed")
		os.Exit(2)
	}
	p, err := dnsprovider.New(dnsprovider.Config{Provider: os.Args[1], Credentials: credentials, ContactEmail: os.Getenv("CDN_DNS_CONTACT_EMAIL")})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	runner := probe{provider: p, getenv: os.Getenv, wait: func(ctx context.Context) error {
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}}
	out, err := runner.run(ctx, mode)
	if e := json.NewEncoder(os.Stdout).Encode(out); e != nil {
		fmt.Fprintln(os.Stderr, "cannot encode probe report")
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func (p probe) run(ctx context.Context, mode string) (out report, result error) {
	out = report{Provider: p.provider.Capabilities().Provider, Mode: mode, Phases: []string{}, Lines: []string{}}
	if mode != "check" && mode != "roundtrip" {
		return out, fmt.Errorf("unsupported mode")
	}
	domain := p.getenv("CDN_DNS_DOMAIN")
	if domain == "" {
		return out, fmt.Errorf("CDN_DNS_DOMAIN required")
	}
	if err := p.provider.VerifyCredentials(ctx); err != nil {
		return out, err
	}
	out.Phases = append(out.Phases, "credentials_verified")
	z, err := p.provider.FindZone(ctx, domain)
	if err != nil {
		return out, err
	}
	out.Zone = z
	out.Phases = append(out.Phases, "zone_resolved")
	lines, err := p.provider.Lines(ctx, z)
	if err != nil {
		return out, err
	}
	for _, line := range lines {
		out.Lines = append(out.Lines, line.Code)
	}
	out.Phases = append(out.Phases, "lines_checked")
	name := strings.TrimSuffix(strings.ToLower(p.getenv("CDN_DNS_RECORD_NAME")), ".")
	rows, err := p.provider.ListRecords(ctx, z, dnsprovider.RecordFilter{Name: name})
	if err != nil {
		return out, err
	}
	out.RecordCount = len(rows)
	if mode == "check" {
		out.Phases = append(out.Phases, "records_readonly")
		return out, nil
	}
	if name == "" || name == z.Name || !strings.HasSuffix(name, "."+z.Name) {
		return out, fmt.Errorf("roundtrip requires an explicit child test name")
	}
	out.Name = name
	// Explicit scope is checked against the freshly resolved native zone ID.
	if p.getenv("CDN_DNS_ALLOW_WRITES") != z.ID+":"+name {
		return out, fmt.Errorf("write scope must equal resolved zone ID and exact test name")
	}
	if len(rows) != 0 {
		return out, fmt.Errorf("test name already has records; no adoption or overwrite")
	}
	ttl, err := strconv.ParseInt(p.getenv("CDN_DNS_TTL"), 10, 64)
	if err != nil || ttl <= 0 {
		return out, fmt.Errorf("explicit positive CDN_DNS_TTL required")
	}
	typ := p.getenv("CDN_DNS_RECORD_TYPE")
	if typ == "" {
		typ = "A"
	}
	first, second := p.getenv("CDN_DNS_RECORD_VALUE"), p.getenv("CDN_DNS_RECORD_VALUE_2")
	if first == "" || second == "" || first == second {
		return out, fmt.Errorf("two distinct explicit test values required")
	}
	wanted := dnsprovider.Record{ZoneID: z.ID, Name: name, Type: typ, TTL: ttl, Values: []string{first}, Line: "DEFAULT", Enabled: true}
	next := wanted
	next.Values = []string{second}
	knownID := ""
	deleted := false
	deleteAcknowledged := false
	// Only an ID returned by this creation, with the full expected test object,
	// qualifies for cleanup. A timed-out create with no ID is never adopted.
	defer func() {
		if knownID == "" || deleted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		current, e := p.provider.ListRecords(cleanupCtx, z, dnsprovider.RecordFilter{ID: knownID, Name: name})
		if e != nil {
			result = errors.Join(result, fmt.Errorf("cleanup readback failed: %w", e))
			return
		}
		if len(current) == 0 {
			if deleteAcknowledged {
				out.Phases = append(out.Phases, "cleanup_readback_confirmed")
			} else {
				result = errors.Join(result, fmt.Errorf("cleanup unconfirmed: created ID not visible; inspect reported ID"))
			}
			return
		}
		if len(current) != 1 || !same(current[0], wanted) && !same(current[0], next) {
			result = errors.Join(result, fmt.Errorf("cleanup refused: complete native object changed; inspect reported ID"))
			return
		}
		if e = p.provider.DeleteRecord(cleanupCtx, z, knownID); e != nil {
			result = errors.Join(result, fmt.Errorf("cleanup failed: %w", e))
			return
		}
		if e = p.readback(cleanupCtx, z, name, knownID, nil); e != nil {
			result = errors.Join(result, fmt.Errorf("cleanup confirmation failed: %w", e))
			return
		}
		out.Phases = append(out.Phases, "cleanup_readback_confirmed")
	}()
	out.Phases = append(out.Phases, "empty_name_verified")
	created, err := p.provider.UpsertRecord(ctx, z, wanted)
	knownID = created.ID
	out.RecordID = knownID
	if err != nil {
		return out, err
	}
	if knownID == "" {
		return out, fmt.Errorf("creation returned no native ID; no automatic adoption/cleanup")
	}
	wanted.ID, next.ID = knownID, knownID
	out.Phases = append(out.Phases, "created")
	if err = p.readback(ctx, z, name, knownID, &wanted); err != nil {
		return out, err
	}
	out.Phases = append(out.Phases, "create_readback_confirmed")
	current, err := p.provider.ListRecords(ctx, z, dnsprovider.RecordFilter{Name: name})
	if err != nil {
		return out, err
	}
	if len(current) != 1 || !same(current[0], wanted) {
		return out, fmt.Errorf("test object changed before update")
	}
	if _, err = p.provider.UpsertRecord(ctx, z, next); err != nil {
		return out, err
	}
	out.Phases = append(out.Phases, "updated")
	if err = p.readback(ctx, z, name, knownID, &next); err != nil {
		return out, err
	}
	out.Phases = append(out.Phases, "update_readback_confirmed")
	current, err = p.provider.ListRecords(ctx, z, dnsprovider.RecordFilter{Name: name})
	if err != nil {
		return out, err
	}
	if len(current) != 1 || !same(current[0], next) {
		return out, fmt.Errorf("test object changed before delete")
	}
	if err = p.provider.DeleteRecord(ctx, z, knownID); err != nil {
		return out, err
	}
	deleteAcknowledged = true
	out.Phases = append(out.Phases, "deleted")
	if err = p.readback(ctx, z, name, knownID, nil); err != nil {
		return out, err
	}
	deleted = true
	out.Phases = append(out.Phases, "delete_readback_confirmed")
	return out, nil
}

func (p probe) readback(ctx context.Context, z dnsprovider.Zone, name, id string, want *dnsprovider.Record) error {
	for {
		rows, err := p.provider.ListRecords(ctx, z, dnsprovider.RecordFilter{Name: name})
		if err == nil {
			if want == nil && !slices.ContainsFunc(rows, func(r dnsprovider.Record) bool { return r.ID == id }) {
				return nil
			}
			if want != nil && len(rows) == 1 && rows[0].ID == id && same(rows[0], *want) {
				return nil
			}
		} else {
			var e *dnsprovider.Error
			if !errors.As(err, &e) || !e.Retryable {
				return err
			}
		}
		if err = p.wait(ctx); err != nil {
			return fmt.Errorf("readback deadline: %w", err)
		}
	}
}
func same(a, b dnsprovider.Record) bool {
	values := func(in []string) []string {
		out := slices.Clone(in)
		for i, v := range out {
			if a.Type == "CNAME" {
				out[i] = strings.TrimSuffix(strings.ToLower(v), ".")
			}
		}
		slices.Sort(out)
		return out
	}
	return (b.ID == "" || a.ID == b.ID) && a.ZoneID == b.ZoneID && a.Name == b.Name && a.Type == b.Type && a.TTL == b.TTL && a.Line == b.Line && a.Enabled == b.Enabled && a.Proxied == b.Proxied && slices.Equal(values(a.Values), values(b.Values))
}
