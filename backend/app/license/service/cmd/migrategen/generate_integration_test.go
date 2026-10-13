//go:build integration

package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	entMigrate "cdn-go/app/license/service/internal/data/ent/migrate"
	"cdn-go/app/license/service/migrations"
	"cdn-go/pkg/migrategen"
	"github.com/stretchr/testify/require"
)

// M1-01：两次空库生成逐字节一致，重放完整历史后没有差异。 / Two clean generations are byte-identical and replaying the full history leaves no schema diff.
func TestGenerateDeterministicPostgres17(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "--publish", "127.0.0.1::5432", "--tmpfs", "/var/lib/postgresql/data:rw,size=256m", "--env", "POSTGRES_DB=cdn_go_migrate_dev", "--env", "POSTGRES_USER=cdn_go_migrate_dev", "--env", "POSTGRES_PASSWORD=Test-only-migration-development-password", "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24")
	output, err := command.Output()
	require.NoError(t, err)
	containerID := strings.TrimSpace(string(output))
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		require.NoError(t, exec.CommandContext(cleanup, "docker", "rm", "-f", containerID).Run())
	})
	output, err = exec.CommandContext(ctx, "docker", "port", containerID, "5432/tcp").Output()
	require.NoError(t, err)
	binding := strings.TrimSpace(string(output))
	require.True(t, strings.HasPrefix(binding, "127.0.0.1:"))
	dsn := fmt.Sprintf("postgres://cdn_go_migrate_dev:Test-only-migration-development-password@%s/cdn_go_migrate_dev?sslmode=disable&search_path=public", binding)
	previous := make(map[string][]byte)
	for attempt := range 3 {
		root := t.TempDir()
		for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=Migration Test", "-c", "user.email=migration-test@example.invalid", "commit", "--allow-empty", "-qm", "test generation"}} {
			require.NoError(t, exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...).Run())
		}
		dir := filepath.Join(root, "migrations")
		if attempt == 2 {
			entries, readErr := fs.ReadDir(migrations.Files, ".")
			require.NoError(t, readErr)
			require.NoError(t, os.MkdirAll(dir, 0755))
			for _, entry := range entries {
				content, readErr := migrations.Files.ReadFile(entry.Name())
				require.NoError(t, readErr)
				require.NoError(t, os.WriteFile(filepath.Join(dir, entry.Name()), content, 0644))
			}
			require.NoError(t, migrategen.Run(ctx, migrategen.Options{Directory: dir, Check: true}, dsn, entMigrate.Tables))
			continue
		}
		require.NoError(t, migrategen.Run(ctx, migrategen.Options{Directory: dir, Name: "initial"}, dsn, entMigrate.Tables))
		for _, name := range []string{"0001_initial.sql", "atlas.sum"} {
			actual, readErr := os.ReadFile(filepath.Join(dir, name))
			require.NoError(t, readErr)
			if attempt == 0 {
				previous[name] = actual
			} else {
				require.Equal(t, string(previous[name]), string(actual), name)
			}
		}
		require.NoError(t, migrategen.Run(ctx, migrategen.Options{Directory: dir, Check: true}, dsn, entMigrate.Tables))
	}
}
