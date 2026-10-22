package spool

import (
	"cdn-go/pkg/usageproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// U-044: only the unacknowledged tail belongs in the expiry alarm.
func TestM306ExpiryTailAndPrivateCorruption(t *testing.T) {
	now := time.Now().UTC()
	minute := now.Truncate(time.Minute).Add(-time.Minute).Unix()
	s, e := Open(filepath.Join(t.TempDir(), "private"), 1, "TEST_ONLY_ID")
	if e != nil {
		t.Fatal(e)
	}
	rows := []usageproto.Row{{ResourceType: "site", ResourceID: "1", Minute: minute, Requests: 1, BodyBytesOut: 10, BytesOut: 20}, {ResourceType: "site", ResourceID: "2", Minute: minute, Requests: 1, BodyBytesOut: 30, BytesOut: 40}}
	b, e := s.New("site", minute, 1, rows, now)
	if e != nil {
		t.Fatal(e)
	}
	b.Cursor = 1
	if e = s.Expire(b); e != nil {
		t.Fatal(e)
	}
	if b.Summary.Rows != 1 || b.Summary.BodyBytesOut != "30" || len(b.Rows) != 0 {
		t.Fatal("expiry included confirmed rows")
	}
	raw, e := os.ReadFile(filepath.Join(s.Directory, b.Key()))
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(raw), "resource_id") {
		t.Fatal("full expired row retained")
	}
	wrong, e := Open(s.Directory, 2, "TEST_ONLY_OTHER_ID")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = wrong.Load(); e == nil {
		t.Fatal("cross-identity spool accepted")
	}
	if e = s.Remove(b); e != nil {
		t.Fatal(e)
	}
	b, e = s.New("site", minute, 1, rows, now)
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(s.Directory, b.Key())
	if e = os.Chmod(file, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Load(); e == nil {
		t.Fatal("public state file accepted")
	}
	if e = os.Chmod(file, 0600); e != nil {
		t.Fatal(e)
	}
	raw, e = os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	raw = []byte(strings.Replace(string(raw), `"requests":1`, `"requests":9`, 1))
	if e = os.WriteFile(file, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Load(); e == nil {
		t.Fatal("corrupted totals accepted")
	}
	if _, e = s.Read("../escape.json"); e == nil {
		t.Fatal("spool path traversal accepted")
	}
}
