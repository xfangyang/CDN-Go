package apply

import (
	"cdn-go/agent/internal/ownership"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// M3-10/U-049: prefix creation owns nginx's early error log and temporary
// directories before -t/start; retry preserves log bytes and foreign resources.
func TestM310RuntimePrefixCreationOwnershipAndRetry(t *testing.T) {
	root := t.TempDir()
	journal := filepath.Join(root, "ownership.json")
	must(t, os.WriteFile(journal, []byte(`{"schema":1,"owner":"TEST_ONLY_M310","files":{},"directories":{}}`), 0600))
	t.Setenv(ownership.Environment, journal)
	prefix := filepath.Join(root, "prefix")
	must(t, prepareRuntimePrefix(prefix))
	path := filepath.Join(prefix, "logs/error.log")
	must(t, os.WriteFile(path, []byte("TEST_ONLY_NGINX_DIAGNOSTIC"), 0600))
	must(t, prepareRuntimePrefix(prefix))
	raw, err := os.ReadFile(path)
	must(t, err)
	if string(raw) != "TEST_ONLY_NGINX_DIAGNOSTIC" {
		t.Fatal("prefix retry truncated diagnostics")
	}
	raw, err = os.ReadFile(journal)
	must(t, err)
	var value struct {
		Files       map[string]ownership.Entry `json:"files"`
		Directories map[string]ownership.Entry `json:"directories"`
	}
	must(t, json.Unmarshal(raw, &value))
	if value.Files[path].Inode == 0 || !value.Files[path].Retain || len(value.Directories) != 7 {
		t.Fatal("nginx-created prefix resources cannot be proven for purge")
	}
	foreign := filepath.Join(root, "foreign")
	must(t, os.MkdirAll(filepath.Join(foreign, "logs"), 0700))
	foreignLog := filepath.Join(foreign, "logs/error.log")
	must(t, os.WriteFile(foreignLog, []byte("TEST_ONLY_FOREIGN"), 0600))
	must(t, prepareRuntimePrefix(foreign))
	raw, err = os.ReadFile(journal)
	must(t, err)
	must(t, json.Unmarshal(raw, &value))
	if _, adopted := value.Files[foreignLog]; adopted {
		t.Fatal("existing log was adopted")
	}
}

func TestM310RuntimePrefixRejectsUnsafeResources(t *testing.T) {
	for _, kind := range []string{"directory-link", "log-link", "public-log"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			outside := filepath.Join(root, "outside")
			must(t, os.WriteFile(outside, []byte("TEST_ONLY_FOREIGN"), 0600))
			prefix := filepath.Join(root, "prefix")
			must(t, os.Mkdir(prefix, 0700))
			if kind == "directory-link" {
				must(t, os.Symlink(root, filepath.Join(prefix, "logs")))
			} else {
				must(t, os.Mkdir(filepath.Join(prefix, "logs"), 0700))
				if kind == "log-link" {
					must(t, os.Symlink(outside, filepath.Join(prefix, "logs/error.log")))
				} else {
					must(t, os.WriteFile(filepath.Join(prefix, "logs/error.log"), nil, 0644))
				}
			}
			if prepareRuntimePrefix(prefix) == nil {
				t.Fatal("unsafe prefix accepted")
			}
			raw, err := os.ReadFile(outside)
			must(t, err)
			if string(raw) != "TEST_ONLY_FOREIGN" {
				t.Fatal("foreign target changed")
			}
		})
	}
}
