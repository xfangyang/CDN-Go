package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cdn-go/pkg/licenseproto"
	"github.com/stretchr/testify/require"
)

type testReleaseFiles map[string]string

func (f testReleaseFiles) Names() []string {
	var names []string
	for name := range f {
		names = append(names, name)
	}
	return names
}
func (f testReleaseFiles) Open(name string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(f[name])), nil
}
func testManifest(files testReleaseFiles) licenseproto.ReleaseManifest {
	m := licenseproto.ReleaseManifest{Schema: "v1", Version: "0.0.0-test-only", Channel: "trial", PublishedAt: "2026-10-16T00:00:00Z", MinimumUpgradeVersion: "0.0.0"}
	for name, content := range files {
		sum := sha256.Sum256([]byte(content))
		m.Files = append(m.Files, licenseproto.ReleaseFile{Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content))})
	}
	return m
}

// M1-07: all content is temporary test-only bytes, never a distributable archive.
func TestM107ReleaseStorageIntegrityAndPaths(t *testing.T) {
	root := t.TempDir()
	store, err := NewReleaseStorage(root, 4096)
	require.NoError(t, err)
	defer func() { require.NoError(t, store.Close()) }()
	files := testReleaseFiles{"install-master.sh": "# TEST ONLY no installation\n", "test-only.tar.gz": "TEST ONLY not an archive\n"}
	m := testManifest(files)
	paths, remove, err := store.Stage(t.Context(), m, files)
	require.NoError(t, err)
	for _, f := range m.Files {
		r, e := store.Open(t.Context(), paths[f.Name], f)
		require.NoError(t, e)
		b, e := io.ReadAll(r)
		require.NoError(t, e)
		require.Equal(t, files[f.Name], string(b))
		require.NoError(t, r.Close())
	}
	name := m.Files[0].Name
	path := filepath.Join(root, paths[name])
	require.NoError(t, os.Chmod(path, 0600))
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("x", len(files[name]))), 0600))
	_, err = store.Open(t.Context(), paths[name], m.Files[0])
	require.Error(t, err)
	require.NoError(t, os.Remove(path))
	target := filepath.Join(t.TempDir(), "test-only-secret")
	require.NoError(t, os.WriteFile(target, []byte(files[name]), 0600))
	require.NoError(t, os.Symlink(target, path))
	_, err = store.Open(t.Context(), paths[name], m.Files[0])
	require.Error(t, err)
	for _, path := range []string{"../test-only-secret", "/etc/passwd", "release-test-only/../test-only-secret", "release-test-only\\file", "release-test-only/%2e%2e"} {
		_, err = store.Open(t.Context(), path, m.Files[0])
		require.Error(t, err)
	}
	require.NoError(t, remove())
	bad := testManifest(files)
	bad.Files[0].Size++
	_, _, err = store.Stage(t.Context(), bad, files)
	require.Error(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err = store.Stage(ctx, m, files)
	require.ErrorIs(t, err, context.Canceled)
	tiny, err := NewReleaseStorage(t.TempDir(), 1)
	require.NoError(t, err)
	defer func() { require.NoError(t, tiny.Close()) }()
	_, _, err = tiny.Stage(t.Context(), m, files)
	require.Error(t, err)
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Empty(t, entries)
	_, err = NewReleaseStorage(filepath.Join(root, "link"), 0)
	require.Error(t, err)
	link := filepath.Join(root, "linked-root")
	require.NoError(t, os.Symlink(t.TempDir(), link))
	_, err = NewReleaseStorage(link, 1024)
	require.Error(t, err)
	_, err = store.Open(t.Context(), "release-missing/test-only.tar.gz", m.Files[0])
	require.True(t, err != nil && !errors.Is(err, context.Canceled))
}
