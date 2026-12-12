package ownership

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// M3-10/U-049: writer ownership survives atomic replacement and rotations;
// discovering a foreign file or symlink never grants deletion ownership.
func TestM310WriterOwnershipRotationAndForeignFile(t *testing.T) {
	root := t.TempDir()
	journal := filepath.Join(root, "ownership.json")
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(os.WriteFile(journal, []byte(`{"schema":1,"owner":"TEST_ONLY_INSTALLATION","files":{},"directories":{}}`), 0600))
	t.Setenv(Environment, journal)
	path := filepath.Join(root, "access.json")
	must(os.WriteFile(path, []byte("TEST_ONLY_LOG"), 0600))
	must(Record(path, false, true))
	rotated := path + "-20261024-123"
	must(os.Rename(path, rotated))
	must(os.WriteFile(path, []byte("TEST_ONLY_NEW"), 0600))
	must(Rotated(path))
	raw, e := os.ReadFile(journal)
	must(e)
	var value struct {
		Files map[string]Entry `json:"files"`
	}
	must(json.Unmarshal(raw, &value))
	if len(value.Files) != 2 || value.Files[rotated].Inode == value.Files[path].Inode {
		t.Fatal("rotation lost original inode")
	}
	foreign := filepath.Join(root, "foreign")
	must(os.WriteFile(foreign, []byte("TEST_ONLY_FOREIGN"), 0600))
	if WriteDeployment(foreign, []byte("OVERWRITE")) == nil {
		t.Fatal("foreign deployment adopted")
	}
	link := filepath.Join(root, "link")
	must(os.Symlink(foreign, link))
	if Record(link, false, true) == nil {
		t.Fatal("followed symlink")
	}
	before := value.Files[rotated]
	// Keep the recorded inode alive outside the rotation pattern so the
	// filesystem cannot hand the same inode number to the replacement.
	must(os.Rename(path, filepath.Join(root, "moved-away")))
	must(os.WriteFile(path, []byte("TEST_ONLY_REPLACEMENT"), 0600))
	// A disappeared recorded log cannot be adopted just by a matching filename.
	must(os.Remove(rotated))
	if Rotated(path) == nil {
		t.Fatal("unproven rotation adopted")
	}
	_ = before
}
