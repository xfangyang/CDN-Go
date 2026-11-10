//go:build development && m405_review

package main

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
)

type m405FixtureReferences struct{ path string }
type m405ReferenceBinding struct {
	RunID        string `json:"runId"`
	LineGroupID  string `json:"lineGroupId"`
	RootDomainID string `json:"rootDomainId"`
}

func (s m405FixtureReferences) binding() (m405ReferenceBinding, error) {
	var value m405ReferenceBinding
	raw, e := os.ReadFile(s.path)
	if e != nil {
		return value, biz.LineError("ROOT_REFERENCE_UNAVAILABLE")
	}
	if json.Unmarshal(raw, &value) != nil || value.RunID == "" {
		return value, biz.LineError("ROOT_REFERENCE_UNAVAILABLE")
	}
	return value, nil
}
func (s m405FixtureReferences) Roots(ctx context.Context, c *ent.Client, id uint64) ([]uint64, error) {
	value, e := s.binding()
	if e != nil {
		return nil, e
	}
	groupID, e := strconv.ParseUint(value.LineGroupID, 10, 63)
	if e != nil || groupID == 0 {
		return nil, biz.LineError("ROOT_REFERENCE_UNAVAILABLE")
	}
	if id != groupID {
		return nil, nil
	}
	rootID, e := strconv.ParseUint(value.RootDomainID, 10, 63)
	if e != nil || rootID == 0 {
		return nil, biz.LineError("ROOT_REFERENCE_UNAVAILABLE")
	}
	g, e := c.LineGroup.Get(ctx, id)
	if e != nil {
		return nil, e
	}
	root, e := c.RootDomain.Get(ctx, rootID)
	if e != nil {
		return nil, e
	}
	account, e := c.DNSAccount.Get(ctx, root.DNSAccountID)
	if e != nil {
		return nil, e
	}
	if !strings.HasPrefix(g.Name, "FAKE_M405_") || root.Domain != "example.test" || root.ZoneID != "FAKE_M405_ZONE" || account.Provider != "cloudflare" {
		return nil, biz.LineError("ROOT_REFERENCE_UNAVAILABLE")
	}
	return []uint64{rootID}, nil
}
func (s m405FixtureReferences) DeletionUsed(ctx context.Context, c *ent.Client, id uint64) (bool, error) {
	roots, e := s.Roots(ctx, c, id)
	return len(roots) > 0, e
}
func (r m405FixtureReferences) PublishingRoots(ctx context.Context, c *ent.Client, lineID uint64) ([]uint64, error) {
	return r.Roots(ctx, c, lineID)
}
func (m405FixtureReferences) KnownTables() []string { return nil }
func configureMonitorFixtureReferences(lines *data.LineGroupRepo) {
	if path := os.Getenv("CDN_M405_REFERENCE_FILE"); path != "" {
		lines.References = m405FixtureReferences{path: path}
	}
}
