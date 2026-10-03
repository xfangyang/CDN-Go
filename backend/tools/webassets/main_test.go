package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

func portalFiles(base string) fstest.MapFS {
	return fstest.MapFS{
		"index.html":   {Data: []byte(`<html><head><link rel="stylesheet" href="` + base + `css/main.css"></head><body><script type="module" src="` + base + `js/main.js"></script></body></html>`)},
		"js/main.js":   {Data: []byte("export const ready = true;")},
		"css/main.css": {Data: []byte("body { color: black; }")},
	}
}

// M0-08：拒绝未构建、错误基路径、缺失文件与混入的配置/源映射。 / Reject missing builds, wrong base paths, absent assets and accidental configuration or source maps.
func TestM008ValidateProductionAssets(t *testing.T) {
	for _, base := range []string{"/", "/admin/"} {
		require.NoError(t, validateAssets(portalFiles(base), base))
	}
	tests := []struct {
		name string
		edit func(fstest.MapFS)
	}{
		{"no index", func(files fstest.MapFS) { delete(files, "index.html") }},
		{"empty index", func(files fstest.MapFS) { files["index.html"].Data = nil }},
		{"missing script", func(files fstest.MapFS) { delete(files, "js/main.js") }},
		{"empty script", func(files fstest.MapFS) { files["js/main.js"].Data = nil }},
		{"external script", func(files fstest.MapFS) {
			files["index.html"].Data = []byte(`<script src="https://example.invalid/main.js"></script>`)
		}},
		{"wrong base", func(files fstest.MapFS) { files["index.html"].Data = []byte(`<script src="/js/main.js"></script>`) }},
		{"no executable", func(files fstest.MapFS) { files["index.html"].Data = []byte(`<html>placeholder</html>`) }},
		{"environment file", func(files fstest.MapFS) { files[".env"] = &fstest.MapFile{Data: []byte("TEST_ONLY=value")} }},
		{"source map", func(files fstest.MapFS) { files["js/main.js.map"] = &fstest.MapFile{Data: []byte("{}")} }},
		{"symlink", func(files fstest.MapFS) {
			files["linked.js"] = &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte("js/main.js")}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			files := portalFiles("/admin/")
			test.edit(files)
			require.Error(t, validateAssets(files, "/admin/"))
		})
	}
}

// M0-08：重新嵌入必须去掉旧块，同时保留另一门户与说明文件。 / Remove stale chunks when embedding again without changing another portal or tracked documentation.
func TestM008CopyCompletePortalWithoutStaleChunks(t *testing.T) {
	source, assets := t.TempDir(), t.TempDir()
	files := portalFiles("/admin/")
	require.NoError(t, os.CopyFS(source, files))
	require.NoError(t, os.MkdirAll(filepath.Join(assets, "web/user"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(assets, "web/user/index.html"), []byte("user sentinel"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(assets, "web/README.md"), []byte("tracked sentinel"), 0644))
	require.NoError(t, copyAssets(source, assets, "admin"))
	destination := filepath.Join(assets, "web/admin")
	require.NoError(t, os.WriteFile(filepath.Join(destination, "stale.js"), []byte("old"), 0644))
	require.NoError(t, copyAssets(source, assets, "admin"))
	_, err := os.Stat(filepath.Join(destination, "stale.js"))
	require.ErrorIs(t, err, fs.ErrNotExist)
	for name, file := range files {
		actual, readErr := os.ReadFile(filepath.Join(destination, name))
		require.NoError(t, readErr)
		require.Equal(t, file.Data, actual)
	}
	for name, expected := range map[string]string{"web/user/index.html": "user sentinel", "web/README.md": "tracked sentinel"} {
		actual, readErr := os.ReadFile(filepath.Join(assets, name))
		require.NoError(t, readErr)
		require.Equal(t, expected, string(actual))
	}
	entries, err := os.ReadDir(assets)
	require.NoError(t, err)
	require.Len(t, entries, 1, "temporary preparation directories must be removed")
}

// M0-08：开发地址和测试桩环境不进入交付构建。 / Exclude inherited dev URLs and fixture flags from production builds.
func TestM008BuildEnvironment(t *testing.T) {
	env := buildEnvironment([]string{"PATH=/test-only/bin", "NODE_ENV=development", "VITE_GLOB_API_URL=https://example.invalid", "VITE_TEST_FIXTURE=true", "VITE_AES_KEY=test-only-unused-value"})
	require.Contains(t, env, "PATH=/test-only/bin")
	require.Contains(t, env, "NODE_ENV=production")
	require.NotContains(t, env, "NODE_ENV=development")
	require.Contains(t, env, "VITE_ARCHIVER=false")
	keys := 0
	for _, entry := range env {
		require.NotContains(t, entry, "example.invalid")
		require.NotContains(t, entry, "FIXTURE")
		if strings.HasPrefix(entry, "VITE_AES_KEY=") {
			keys++
			require.NotEqual(t, "VITE_AES_KEY=test-only-unused-value", entry)
		}
	}
	require.Equal(t, 1, keys)
}
