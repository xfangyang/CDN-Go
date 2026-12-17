package assets

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// M7-05 (found on the real node): every Lua module under edge/lua must be embedded, otherwise
// init.lua's require() fails at reload and the whole configuration rolls back.
func TestM705EveryEdgeLuaModuleIsEmbedded(t *testing.T) {
	root := filepath.Join("..", "..", "..", "edge")
	count := 0
	err := filepath.WalkDir(filepath.Join(root, "lua"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".lua") {
			return err
		}
		rel, e := filepath.Rel(root, path)
		if e != nil {
			return e
		}
		name := filepath.ToSlash(rel)
		count++
		want, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		if got, ok := Files[name]; !ok || got != string(want) {
			t.Errorf("%s is missing from or stale in the embedded inventory; run go -C backend run ./tools/edgeassets", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count < 30 {
		t.Fatalf("only %d Lua modules found; the test no longer sees edge/lua", count)
	}
}
