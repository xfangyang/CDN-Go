package migrategen

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	atlasMigrate "ariga.io/atlas/sql/migrate"
	"github.com/stretchr/testify/require"
)

// M0-05：生成器只接受专属回环开发库，不能指向业务库。 / The generator accepts only its dedicated loopback development database.
func TestDevelopmentDatabaseBoundary(t *testing.T) {
	valid := "postgres://cdn_go_migrate_dev:Test-only-password@127.0.0.1:5432/cdn_go_migrate_dev?sslmode=disable&search_path=public"
	require.NoError(t, validateDevURL(valid))
	for _, value := range []string{
		"", "postgres://cdn_go_migrate_dev@192.0.2.1:5432/cdn_go_migrate_dev?sslmode=disable&search_path=public",
		"postgres://cdn_go_migrate_dev@127.0.0.1:5432/business?sslmode=disable&search_path=public",
		"postgres://admin@127.0.0.1:5432/cdn_go_migrate_dev?sslmode=disable&search_path=public",
		"postgres://cdn_go_migrate_dev@127.0.0.1:5432/cdn_go_migrate_dev?sslmode=disable&search_path=private",
		"postgres://cdn_go_migrate_dev@127.0.0.1:5432/cdn_go_migrate_dev?sslmode=disable&search_path=public&host=192.0.2.1",
	} {
		require.Error(t, validateDevURL(value))
	}
}

func writeHistory(t *testing.T, directory string, files map[string]string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(directory, 0755))
	for name, value := range files {
		require.NoError(t, os.WriteFile(filepath.Join(directory, name), []byte(value), 0644))
	}
	dir, err := atlasMigrate.NewLocalDir(directory)
	require.NoError(t, err)
	sum, err := dir.Checksum()
	require.NoError(t, err)
	require.NoError(t, atlasMigrate.WriteSumFile(dir, sum))
}

// M0-05：文件序号、校验和与已提交字节共同保护历史。 / Sequence numbers, checksums, and committed bytes jointly protect history.
func TestHistoryRejectsCorruptionAndCommittedRewrite(t *testing.T) {
	directory := t.TempDir()
	writeHistory(t, directory, map[string]string{"0001_initial.sql": "CREATE TABLE example (id bigint);\n"})
	contents, next, err := readHistory(directory)
	require.NoError(t, err)
	require.Equal(t, 2, next)
	require.NoError(t, os.WriteFile(filepath.Join(directory, "0001_initial.sql"), []byte("changed"), 0644))
	_, _, err = readHistory(directory)
	require.Error(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(directory, "0001_initial.sql"), contents["0001_initial.sql"], 0644))
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", directory}, args...)...)
		output, runErr := cmd.CombinedOutput()
		require.NoError(t, runErr, string(output))
	}
	git("init", "-q")
	git("add", ".")
	git("-c", "user.name=Migration Test", "-c", "user.email=migration-test@example.invalid", "commit", "-qm", "test history")
	require.NoError(t, checkCommittedHistory(context.Background(), directory, contents))
	writeHistory(t, directory, map[string]string{"0001_initial.sql": "CREATE TABLE replaced (id bigint);\n"})
	rewritten, _, err := readHistory(directory)
	require.NoError(t, err)
	require.ErrorContains(t, checkCommittedHistory(context.Background(), directory, rewritten), "append-only")
	require.NoError(t, os.Remove(filepath.Join(directory, "0001_initial.sql")))
	writeHistory(t, directory, map[string]string{"0002_gap.sql": "SELECT 1;\n"})
	_, _, err = readHistory(directory)
	require.ErrorContains(t, err, "sequence")
}

// M0-05：发布时拒绝并发改写，不改已有 SQL，失败不留下半份迁移。 / Publication rejects concurrent rewrites, preserves old SQL, and rolls back partial files on failure.
func TestPublishAppendsAndRejectsConcurrentChanges(t *testing.T) {
	directory := t.TempDir()
	staging := t.TempDir()
	writeHistory(t, directory, map[string]string{"0001_initial.sql": "CREATE TABLE example (id bigint);\n"})
	original, _, err := readHistory(directory)
	require.NoError(t, err)
	writeHistory(t, staging, map[string]string{"0001_initial.sql": string(original["0001_initial.sql"]), "0002_next.sql": "ALTER TABLE example ADD COLUMN title text;\n"})
	require.NoError(t, publish(directory, staging, "0002_next.sql", original))
	published, next, err := readHistory(directory)
	require.NoError(t, err)
	require.Equal(t, 3, next)
	require.Equal(t, original["0001_initial.sql"], published["0001_initial.sql"])
	require.Error(t, publish(directory, staging, "0002_next.sql", original))
	other := t.TempDir()
	writeHistory(t, other, map[string]string{"0001_initial.sql": string(original["0001_initial.sql"])})
	require.NoError(t, os.Remove(filepath.Join(staging, "atlas.sum")))
	require.Error(t, publish(other, staging, "0002_next.sql", original))
	_, err = os.Stat(filepath.Join(other, "0002_next.sql"))
	require.ErrorIs(t, err, os.ErrNotExist)
}
