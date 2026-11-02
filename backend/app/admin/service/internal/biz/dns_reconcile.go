package biz

import (
	"cdn-go/pkg/dnsprovider"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// DNSReconcileSnapshot commits the target, complete preimage and generation (U-062).
// Orphan deletion never assigns ProviderRecordID to a managed state.
type DNSReconcileSnapshot struct {
	Target                                DNSTarget `json:"target"`
	CredentialRevision                    uint64    `json:"credential_revision"`
	StateID, Generation, IntentGeneration uint64
	OriginalGeneration                    uint64
	Operation, BoundID                    string
	Desired                               dnsprovider.Record
	Actual                                *dnsprovider.Record
	SameName                              []dnsprovider.Record
	OwnedIDs                              []string
}

func DNSCanonicalRecord(r dnsprovider.Record) dnsprovider.Record {
	r.Values = slices.Clone(r.Values)
	slices.Sort(r.Values)
	return r
}
func DNSReconcileDigest(s DNSReconcileSnapshot) (string, error) {
	s.Desired = DNSCanonicalRecord(s.Desired)
	if s.Actual != nil {
		a := DNSCanonicalRecord(*s.Actual)
		s.Actual = &a
	}
	s.SameName = slices.Clone(s.SameName)
	s.OwnedIDs = slices.Clone(s.OwnedIDs)
	slices.Sort(s.OwnedIDs)
	for i := range s.SameName {
		s.SameName[i] = DNSCanonicalRecord(s.SameName[i])
	}
	slices.SortFunc(s.SameName, func(a, b dnsprovider.Record) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	raw, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}

// DNSReconcileAdmission centralizes ownership and whole-object eligibility.
// R-DNS-03/04/U-057/U-062: equal values do not establish ownership.
func DNSReconcileAdmission(s DNSReconcileSnapshot, sameName []dnsprovider.Record) (classification, action, blocked string) {
	if s.StateID == 0 {
		if s.Actual == nil || s.Actual.ID == "" || len(sameName) != 1 || sameName[0].ID != s.Actual.ID || !DNSRecordReady(*s.Actual) {
			return "ORPHAN_CANDIDATE", "", "AMBIGUOUS_OBJECT"
		}
		return "ORPHAN_CANDIDATE", "DELETE", ""
	}
	if s.IntentGeneration != 0 {
		return "REPAIR_UPDATE", "", "UNRESOLVED_INTENT"
	}
	if s.Operation != "UPSERT" {
		return "REPAIR_UPDATE", "", "PENDING_REMOVAL"
	}
	if len(sameName) == 0 {
		return "REPAIR_ADD", "ADD", ""
	}
	for _, other := range sameName {
		if other.ID == "" || !slices.Contains(s.OwnedIDs, other.ID) {
			return "REPAIR_UPDATE", "", "FOREIGN_RECORD"
		}
	}
	if s.BoundID == "" || s.Actual == nil || s.Actual.ID != s.BoundID {
		return "REPAIR_UPDATE", "", "FOREIGN_RECORD"
	}
	a := *s.Actual
	if a.ZoneID != s.Target.Zone.ID || a.Name != s.Desired.Name || a.Type != s.Desired.Type || a.Line != s.Desired.Line || !DNSRecordReady(a) {
		return "REPAIR_UPDATE", "", "TARGET_CHANGED"
	}
	// U-054: provider status/proxy metadata is preserved by the native adapter.
	// A value repair must not claim that it can restore these external controls.
	if a.Enabled != s.Desired.Enabled || a.Proxied != s.Desired.Proxied {
		return "REPAIR_UPDATE", "", "PROVIDER_METADATA_CHANGED"
	}
	if DNSIntentMatches(a, s.Desired) {
		return "REFERENCED", "", ""
	}
	return "REPAIR_UPDATE", "UPDATE", ""
}
