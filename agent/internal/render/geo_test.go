package render

import (
	"os"
	"path/filepath"
	"testing"

	"cdn-go/agent/internal/assets"
)

// R-CC-06 / §15: the database sits once under the Agent's geo/ directory, is left alone while it
// is intact and is replaced when damaged.
func TestM8GeoDatabaseIsWrittenOnceAndRepaired(t *testing.T) {
	work := t.TempDir()
	r := Renderer{EdgeRoot: filepath.Join(work, "edge"), GeoRoot: filepath.Join(work, "agent")}
	path, err := r.ensureGeo()
	if err != nil || path != filepath.Join(work, "agent", "geo", "ip2region_v4.xdb") {
		t.Fatalf("%q %v", path, err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.ensureGeo(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(path); !os.SameFile(before, after) {
		t.Fatal("an intact database was rewritten")
	}
	if err = os.WriteFile(path, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ensureGeo(); err != nil {
		t.Fatal(err)
	}
	want, err := assets.Geo()
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); len(got) != len(want) {
		t.Fatalf("not repaired: %d bytes", len(got))
	}
}
