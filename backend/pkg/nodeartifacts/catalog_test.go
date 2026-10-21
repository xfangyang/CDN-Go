package nodeartifacts_test

import (
	"cdn-go/internal/testnodeartifacts"
	"cdn-go/pkg/nodeartifacts"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestM301U039TrustedLocalCatalogVerifiesEveryComponent(t *testing.T) {
	for _, damage := range []string{"none", "wrong-key", "missing-manifest", "missing-file", "changed-bytes", "symlink-file", "symlink-version", "writable-file", "version", "signature", "component-map", "duplicate-component", "extra-config-field", "changed-version"} {
		t.Run(damage, func(t *testing.T) {
			f, err := testnodeartifacts.Create(t.TempDir())
			require.NoError(t, err)
			key, err := nodeartifacts.LoadPublicKey(f.KeyFile)
			require.NoError(t, err)
			if damage == "wrong-key" {
				key, _, err = ed25519.GenerateKey(rand.Reader)
				require.NoError(t, err)
			}
			if damage == "component-map" || damage == "duplicate-component" || damage == "extra-config-field" {
				raw, e := os.ReadFile(f.ConfigFile)
				require.NoError(t, e)
				value := string(raw)
				switch damage {
				case "component-map":
					value = strings.ReplaceAll(value, "test-only-filebeat.txt", "not-listed.txt")
				case "duplicate-component":
					value = strings.ReplaceAll(value, "test-only-filebeat.txt", "test-only-agent.txt")
				default:
					value = strings.Replace(value, `{"releases":`, `{"unknown":1,"releases":`, 1)
				}
				require.NoError(t, os.WriteFile(f.ConfigFile, []byte(value), 0600))
			}
			c, err := nodeartifacts.Load(f.ConfigFile, key)
			if damage == "duplicate-component" || damage == "extra-config-field" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			file := filepath.Join(f.Directory, "test-only-agent.txt")
			switch damage {
			case "missing-manifest":
				require.NoError(t, os.Remove(filepath.Join(f.Directory, "manifest.json")))
			case "missing-file":
				require.NoError(t, os.Remove(file))
			case "changed-bytes":
				require.NoError(t, os.WriteFile(file, []byte("TEST ONLY tampered"), 0600))
			case "symlink-file":
				raw, e := os.ReadFile(file)
				require.NoError(t, e)
				outside := filepath.Join(t.TempDir(), "outside.txt")
				require.NoError(t, os.WriteFile(outside, raw, 0600))
				require.NoError(t, os.Remove(file))
				require.NoError(t, os.Symlink(outside, file))
			case "symlink-version":
				outside := filepath.Join(filepath.Dir(f.Directory), "test-only-moved")
				require.NoError(t, os.Rename(f.Directory, outside))
				require.NoError(t, os.Symlink(outside, f.Directory))
			case "writable-file":
				require.NoError(t, os.Chmod(file, 0666))
			case "version":
				f.Manifest.Version = "0.0.1-test-only-other"
				require.NoError(t, f.SaveManifest())
			case "signature":
				raw, e := os.ReadFile(filepath.Join(f.Directory, "manifest.json"))
				require.NoError(t, e)
				var v map[string]any
				require.NoError(t, json.Unmarshal(raw, &v))
				v["signature"] = "TEST-ONLY-invalid-signature"
				raw, e = json.Marshal(v)
				require.NoError(t, e)
				require.NoError(t, os.WriteFile(filepath.Join(f.Directory, "manifest.json"), raw, 0600))
			case "changed-version":
				_, e := c.Get(testnodeartifacts.Version)
				require.NoError(t, e)
				f.Manifest.PublishedAt = "2026-10-22T00:00:00Z"
				require.NoError(t, f.SaveManifest())
			}
			releases, err := c.List()
			if damage != "none" {
				require.ErrorIs(t, err, nodeartifacts.ErrUnavailable)
				require.NotContains(t, err.Error(), f.Directory)
				return
			}
			require.NoError(t, err)
			require.Len(t, releases, 1)
			require.Len(t, releases[0].Files, 3)
			require.Len(t, releases[0].ManifestSHA256, 64)
			require.Equal(t, "agent", releases[0].Files[0].Component)
			_, err = c.Get("unknown-test-only-version")
			require.Error(t, err)
		})
	}
	var c *nodeartifacts.Catalog
	require.False(t, c.Configured())
	list, err := c.List()
	require.NoError(t, err)
	require.Empty(t, list)
	_, err = c.Get("anything")
	require.Error(t, err)
}
