package biz

import (
	"cdn-go/pkg/dnsprovider"
	"github.com/stretchr/testify/require"
	"testing"
)

// R-DNS-03/04/U-062: admission distinguishes established ownership from equality.
func TestM404ReconcileAdmissionAndDigest(t *testing.T) {
	r := dnsprovider.Record{ID: "FAKE_NATIVE", ZoneID: "FAKE_ZONE", Name: "a.example.co.uk", Type: "A", Values: []string{"192.0.2.1", "192.0.2.2"}, Line: "DEFAULT", TTL: 600, Enabled: true, State: "ACTIVE"}
	s := DNSReconcileSnapshot{Target: DNSTarget{Zone: dnsprovider.Zone{ID: r.ZoneID}}, StateID: 9007199254740993, Generation: 1, Operation: "UPSERT", BoundID: r.ID, Desired: r, Actual: &r, SameName: []dnsprovider.Record{r}, OwnedIDs: []string{r.ID}}
	c, a, b := DNSReconcileAdmission(s, s.SameName)
	require.Equal(t, "REFERENCED", c)
	require.Empty(t, a)
	require.Empty(t, b)
	digest, e := DNSReconcileDigest(s)
	require.NoError(t, e)
	copy := DNSCanonicalRecord(r)
	copy.Values = []string{"192.0.2.2", "192.0.2.1"}
	s.Actual = &copy
	s.SameName = []dnsprovider.Record{copy}
	other, e := DNSReconcileDigest(s)
	require.NoError(t, e)
	require.Equal(t, digest, other, "native value order is not a different approval")
	copy.Values = []string{"192.0.2.99"}
	s.Actual = &copy
	c, a, _ = DNSReconcileAdmission(s, s.SameName)
	require.Equal(t, "REPAIR_UPDATE", c)
	require.Equal(t, "UPDATE", a)
	for _, field := range []string{"id", "name", "type", "line", "zone", "state"} {
		t.Run(field, func(t *testing.T) {
			bad := copy
			switch field {
			case "id":
				bad.ID = "OTHER"
			case "name":
				bad.Name = "other.example.co.uk"
			case "type":
				bad.Type = "AAAA"
			case "line":
				bad.Line = "CN"
			case "zone":
				bad.ZoneID = "OTHER"
			case "state":
				bad.State = "PENDING"
			}
			s.Actual = &bad
			_, action, _ := DNSReconcileAdmission(s, s.SameName)
			require.Empty(t, action)
		})
	}
	s.Actual = &copy
	s.BoundID = ""
	_, a, b = DNSReconcileAdmission(s, s.SameName)
	require.Empty(t, a)
	require.Equal(t, "FOREIGN_RECORD", b)
	s.SameName = nil
	s.Actual = nil
	c, a, _ = DNSReconcileAdmission(s, nil)
	require.Equal(t, "REPAIR_ADD", c)
	require.Equal(t, "ADD", a)
	s.IntentGeneration = 1
	_, a, b = DNSReconcileAdmission(s, nil)
	require.Empty(t, a)
	require.Equal(t, "UNRESOLVED_INTENT", b)
	s = DNSReconcileSnapshot{Actual: &r, SameName: []dnsprovider.Record{r}}
	c, a, _ = DNSReconcileAdmission(s, s.SameName)
	require.Equal(t, "ORPHAN_CANDIDATE", c)
	require.Equal(t, "DELETE", a)
	_, a, b = DNSReconcileAdmission(s, []dnsprovider.Record{r, r})
	require.Empty(t, a)
	require.Equal(t, "AMBIGUOUS_OBJECT", b)
}
