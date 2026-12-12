package spool

import (
	"cdn-go/pkg/usageproto"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// M3-10/U-049/U-044: the uninstall check reuses spool identity/checksums and
// fixed expiry. It has no acknowledgement, timestamp reset or deletion effect.
func TestM310ReadOnlyPurgeGuard(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	minute := now.Add(-2 * time.Minute).Unix()
	store, e := Open(filepath.Join(t.TempDir(), "spool"), 7, "TEST_ONLY_INSTALLATION")
	if e != nil {
		t.Fatal(e)
	}
	rows := []usageproto.Row{{ResourceType: "site", ResourceID: "1", Minute: minute, Requests: 1, BytesOut: 20, BodyBytesOut: 10, Status2xx: 1}}
	batch, e := store.New("site", minute, 1, rows, now)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(store.Directory, batch.Key())
	before, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if CheckPurge(store.Directory, 7, "TEST_ONLY_INSTALLATION", usageproto.ExpiresAt(minute).Add(-time.Nanosecond)) == nil {
		t.Fatal("unconfirmed data purge allowed")
	}
	if e = CheckPurge(store.Directory, 7, "TEST_ONLY_INSTALLATION", usageproto.ExpiresAt(minute)); e != nil {
		t.Fatal(e)
	}
	after, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if string(before) != string(after) {
		t.Fatal("purge check mutated accounting")
	}
	if CheckPurge(store.Directory, 8, "OTHER_INSTALLATION", usageproto.ExpiresAt(minute)) == nil {
		t.Fatal("spool identity mismatch ignored")
	}
	batch.Rows[0].BytesOut++
	if e = store.Save(batch); e != nil {
		t.Fatal(e)
	}
	if CheckPurge(store.Directory, 7, "TEST_ONLY_INSTALLATION", usageproto.ExpiresAt(minute)) == nil {
		t.Fatal("checksum corruption ignored")
	}
}
