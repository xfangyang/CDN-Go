package migrategen

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	atlasMigrate "ariga.io/atlas/sql/migrate"
)

var migrationName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
var migrationFile = regexp.MustCompile(`^([0-9]{4})_[a-z][a-z0-9_]*\.sql$`)

func validateDevURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil {
		return fmt.Errorf("invalid development database URL")
	}
	ip := net.ParseIP(parsed.Hostname())
	if parsed.Scheme != "postgres" || ip == nil || !ip.IsLoopback() || parsed.Port() == "" || parsed.Path != "/cdn_go_migrate_dev" || parsed.User == nil || parsed.User.Username() != "cdn_go_migrate_dev" {
		return fmt.Errorf("migration generator requires its isolated loopback PostgreSQL development database")
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil || query.Get("sslmode") != "disable" || query.Get("search_path") != "public" || len(query) != 2 {
		return fmt.Errorf("development database must use only sslmode=disable and search_path=public")
	}
	return nil
}

func readHistory(directory string) (map[string][]byte, int, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, 0, err
	}
	contents := make(map[string][]byte)
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") && name != "atlas.sum" {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, 0, fmt.Errorf("migration entry %s must be a regular file", name)
		}
		if name != "atlas.sum" {
			if !migrationFile.MatchString(name) {
				return nil, 0, fmt.Errorf("invalid migration filename %s", name)
			}
			names = append(names, name)
		}
		content, readErr := os.ReadFile(filepath.Join(directory, name))
		if readErr != nil {
			return nil, 0, readErr
		}
		contents[name] = content
	}
	sort.Strings(names)
	for index, name := range names {
		number, _ := strconv.Atoi(name[:4])
		if number != index+1 {
			return nil, 0, fmt.Errorf("migration sequence must append after %04d", index)
		}
	}
	if len(names) >= 9999 {
		return nil, 0, fmt.Errorf("migration sequence exhausted")
	}
	dir, err := atlasMigrate.NewLocalDir(directory)
	if err != nil {
		return nil, 0, err
	}
	if err = atlasMigrate.Validate(dir); err != nil {
		return nil, 0, fmt.Errorf("validate atlas.sum: %w", err)
	}
	return contents, len(names) + 1, nil
}

// Git 中已提交的 SQL 必须原样保留；重新计算校验和不能掩盖历史改写。 / Recomputing a checksum cannot hide modifications to committed SQL history.
func checkCommittedHistory(ctx context.Context, directory string, contents map[string][]byte) error {
	absolute, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return err
	}
	absolute, err = filepath.Abs(absolute)
	if err != nil {
		return err
	}
	rootBytes, err := exec.CommandContext(ctx, "git", "-C", absolute, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return fmt.Errorf("migration generation requires a Git worktree: %w", err)
	}
	root := strings.TrimSpace(string(rootBytes))
	relative, err := filepath.Rel(root, absolute)
	if err != nil {
		return err
	}
	listed, err := exec.CommandContext(ctx, "git", "-C", root, "ls-tree", "-r", "--name-only", "HEAD", "--", filepath.ToSlash(relative)).Output()
	if err != nil {
		return fmt.Errorf("read committed migration history: %w", err)
	}
	for _, path := range strings.Split(strings.TrimSpace(string(listed)), "\n") {
		if !strings.HasSuffix(path, ".sql") {
			continue
		}
		name := filepath.Base(path)
		if filepath.ToSlash(filepath.Dir(path)) != filepath.ToSlash(relative) {
			return fmt.Errorf("nested historical SQL is not supported")
		}
		prior, readErr := exec.CommandContext(ctx, "git", "-C", root, "show", "HEAD:"+path).Output()
		if readErr != nil {
			return fmt.Errorf("read committed %s: %w", name, readErr)
		}
		if !bytes.Equal(prior, contents[name]) {
			return fmt.Errorf("committed migration %s was changed or removed; history is append-only", name)
		}
	}
	return nil
}

func publish(directory, staging, name string, original map[string][]byte) (err error) {
	current, _, err := readHistory(directory)
	if err != nil {
		return err
	}
	if len(current) != len(original) {
		return fmt.Errorf("migration directory changed during generation")
	}
	for file, content := range original {
		if !bytes.Equal(content, current[file]) {
			return fmt.Errorf("migration directory changed during generation")
		}
	}
	generated, err := os.ReadFile(filepath.Join(staging, name))
	if err != nil {
		return err
	}
	manifest, err := os.ReadFile(filepath.Join(staging, "atlas.sum"))
	if err != nil {
		return err
	}
	outputPath := filepath.Join(directory, name)
	output, err := os.OpenFile(outputPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, os.Remove(outputPath))
		}
	}()
	_, writeErr := output.Write(generated)
	err = errors.Join(writeErr, output.Sync(), output.Close())
	if err != nil {
		return err
	}
	sum, err := os.CreateTemp(directory, ".atlas.sum-*")
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := os.Remove(sum.Name()); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	_, writeErr = sum.Write(manifest)
	err = errors.Join(writeErr, sum.Sync(), sum.Close())
	if err != nil {
		return err
	}
	if err = os.Chmod(sum.Name(), 0644); err != nil {
		return err
	}
	if err = os.Rename(sum.Name(), filepath.Join(directory, "atlas.sum")); err != nil {
		return err
	}
	committed = true
	return nil
}
