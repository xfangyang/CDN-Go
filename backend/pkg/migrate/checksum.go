package migrate

import (
	"bytes"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	atlas "ariga.io/atlas/sql/migrate"
	"ariga.io/atlas/sql/postgres"
)

type migration struct {
	name, checksum string
	statements     []string
}

var filename = regexp.MustCompile(`^[0-9]+_[A-Za-z0-9_-]+\.sql$`)
var directive = regexp.MustCompile(`(?mi)^[ \t]*(?:--|/\*)[ \t]*atlas:(?:delimiter|txmode|sum)\b`)

// load 校验完整清单后保存不可变快照，不在执行时重新读取 FS。 / Validate the complete manifest and retain an immutable snapshot.
func load(source fs.FS) ([]migration, error) {
	if source == nil {
		return nil, fmt.Errorf("migration source is nil")
	}
	entries, err := fs.ReadDir(source, ".")
	if err != nil {
		return nil, fmt.Errorf("read migration directory: %w", err)
	}
	var files []atlas.File
	versions := make(map[string]bool)
	for _, entry := range entries {
		name := entry.Name()
		if name == atlas.HashFileName {
			if !entry.Type().IsRegular() {
				return nil, fmt.Errorf("atlas.sum must be a regular file")
			}
			continue
		}
		if entry.IsDir() || !entry.Type().IsRegular() || !filename.MatchString(name) {
			return nil, fmt.Errorf("unexpected migration entry %q", name)
		}
		version := strings.SplitN(name, "_", 2)[0]
		if versions[version] {
			return nil, fmt.Errorf("duplicate migration version %q", version)
		}
		versions[version] = true
		data, err := fs.ReadFile(source, name)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", name, err)
		}
		if directive.Match(data) {
			return nil, fmt.Errorf("migration %s contains an unsupported Atlas execution directive", name)
		}
		files = append(files, atlas.NewLocalFile(name, data))
	}
	slices.SortFunc(files, func(a, b atlas.File) int { return strings.Compare(a.Name(), b.Name()) })
	actual, err := atlas.NewHashFile(files)
	if err != nil {
		return nil, fmt.Errorf("calculate Atlas checksum: %w", err)
	}
	if len(actual) != len(files) {
		return nil, fmt.Errorf("all SQL files must be included in atlas.sum")
	}
	raw, err := fs.ReadFile(source, atlas.HashFileName)
	if err != nil {
		return nil, fmt.Errorf("read atlas.sum: %w", err)
	}
	var expected atlas.HashFile
	if err = expected.UnmarshalText(raw); err != nil {
		return nil, fmt.Errorf("parse atlas.sum: %w", err)
	}
	canonical, err := expected.MarshalText()
	if err != nil {
		return nil, fmt.Errorf("encode atlas.sum: %w", err)
	}
	if !bytes.Equal(raw, canonical) || !slices.Equal(expected, actual) {
		return nil, fmt.Errorf("migration manifest does not match SQL files")
	}
	result := make([]migration, 0, len(files))
	for index, file := range files {
		statements, err := (&postgres.Driver{}).ScanStmts(string(file.Bytes()))
		if err != nil {
			return nil, fmt.Errorf("scan %s: %w", file.Name(), err)
		}
		item := migration{name: file.Name(), checksum: actual[index].H}
		for _, statement := range statements {
			if err = validateStatement(statement.Text); err != nil {
				return nil, fmt.Errorf("validate %s statement at %d: %w", file.Name(), statement.Pos, err)
			}
			item.statements = append(item.statements, statement.Text)
		}
		if len(item.statements) == 0 {
			return nil, fmt.Errorf("migration %s contains no SQL statements", file.Name())
		}
		result = append(result, item)
	}
	return result, nil
}

// validateStatement 限制顶层命令；函数体由 PostgreSQL 的显式事务边界约束。 / Restrict top-level commands; PostgreSQL enforces transaction boundaries inside function bodies.
func validateStatement(sql string) error {
	words := sqlWords(sql)
	if len(words) == 0 {
		return fmt.Errorf("empty SQL statement")
	}
	switch words[0] {
	case "CREATE", "ALTER", "DROP", "COMMENT", "INSERT", "UPDATE", "DELETE", "SELECT", "WITH", "DO", "GRANT", "REVOKE", "TRUNCATE":
	default:
		return fmt.Errorf("SQL command %s is not permitted in an atomic migration", words[0])
	}
	for _, word := range words {
		if word == "CONCURRENTLY" {
			return fmt.Errorf("CONCURRENTLY is not permitted in an atomic migration")
		}
	}
	if len(words) > 1 && (words[0] == "CREATE" || words[0] == "ALTER" || words[0] == "DROP") {
		switch words[1] {
		case "DATABASE", "TABLESPACE", "SUBSCRIPTION", "SYSTEM":
			return fmt.Errorf("%s %s is not permitted in an atomic migration", words[0], words[1])
		}
	}
	return nil
}

// sqlWords 仅用于命令分类；Atlas 已负责 SQL 分句和语法边界。 / Extract unquoted command words only; Atlas owns statement scanning.
func sqlWords(sql string) []string {
	var words []string
	for i := 0; i < len(sql); {
		switch {
		case strings.HasPrefix(sql[i:], "--"):
			if end := strings.IndexByte(sql[i:], '\n'); end >= 0 {
				i += end + 1
			} else {
				i = len(sql)
			}
		case strings.HasPrefix(sql[i:], "/*"):
			i += 2
			depth := 1
			for i < len(sql) && depth > 0 {
				if strings.HasPrefix(sql[i:], "/*") {
					depth++
					i += 2
				} else if strings.HasPrefix(sql[i:], "*/") {
					depth--
					i += 2
				} else {
					i++
				}
			}
		case sql[i] == '\'' || sql[i] == '"':
			quote := sql[i]
			i++
			for i < len(sql) {
				if sql[i] == quote {
					i++
					if i < len(sql) && sql[i] == quote {
						i++
						continue
					}
					break
				}
				if sql[i] == '\\' && quote == '\'' && i+1 < len(sql) {
					i += 2
				} else {
					i++
				}
			}
		case sql[i] == '$':
			end := i + 1
			for end < len(sql) && ((sql[end] >= 'a' && sql[end] <= 'z') || (sql[end] >= 'A' && sql[end] <= 'Z') || (sql[end] >= '0' && sql[end] <= '9') || sql[end] == '_') {
				end++
			}
			if end < len(sql) && sql[end] == '$' {
				tag := sql[i : end+1]
				if closeAt := strings.Index(sql[end+1:], tag); closeAt >= 0 {
					i = end + 1 + closeAt + len(tag)
					continue
				}
			}
			i++
		case (sql[i] >= 'a' && sql[i] <= 'z') || (sql[i] >= 'A' && sql[i] <= 'Z') || sql[i] == '_':
			start := i
			for i < len(sql) && ((sql[i] >= 'a' && sql[i] <= 'z') || (sql[i] >= 'A' && sql[i] <= 'Z') || (sql[i] >= '0' && sql[i] <= '9') || sql[i] == '_') {
				i++
			}
			words = append(words, strings.ToUpper(sql[start:i]))
		default:
			i++
		}
	}
	return words
}
