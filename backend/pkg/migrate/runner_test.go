package migrate

import (
	"io/fs"
	"sort"
	"testing"
	"testing/fstest"
	"time"

	atlas "ariga.io/atlas/sql/migrate"
	"github.com/stretchr/testify/require"
)

func migrationFS(t *testing.T, contents map[string]string) fstest.MapFS {
	t.Helper()
	source := fstest.MapFS{}
	names := make([]string, 0, len(contents))
	for name := range contents {
		names = append(names, name)
	}
	sort.Strings(names)
	files := make([]atlas.File, 0, len(names))
	for _, name := range names {
		source[name] = &fstest.MapFile{Data: []byte(contents[name])}
		files = append(files, atlas.NewLocalFile(name, []byte(contents[name])))
	}
	sums, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	raw, err := sums.MarshalText()
	require.NoError(t, err)
	source[atlas.HashFileName] = &fstest.MapFile{Data: raw}
	return source
}

// M0-05：清单及全部 SQL 必须在连接数据库前完成校验。 / Validate the manifest and every SQL file before any database access.
func TestM005Manifest(t *testing.T) {
	empty, err := newMasterRunner(migrationFS(t, nil))
	require.NoError(t, err)
	require.Empty(t, empty.migrations)
	valid := map[string]string{"0001_initial.sql": "CREATE TABLE sample (id bigint);"}
	tests := map[string]func(fstest.MapFS){
		"file-edited": func(source fstest.MapFS) {
			source["0001_initial.sql"].Data = []byte("CREATE TABLE changed (id bigint);")
		},
		"file-deleted":     func(source fstest.MapFS) { delete(source, "0001_initial.sql") },
		"file-added":       func(source fstest.MapFS) { source["0002_extra.sql"] = &fstest.MapFile{Data: []byte("SELECT 1;")} },
		"manifest-corrupt": func(source fstest.MapFS) { source["atlas.sum"].Data = []byte("h1:invalid\n") },
		"manifest-missing": func(source fstest.MapFS) { delete(source, "atlas.sum") },
		"unexpected-file":  func(source fstest.MapFS) { source["notes.txt"] = &fstest.MapFile{Data: []byte("test")} },
		"nested-directory": func(source fstest.MapFS) { source["nested"] = &fstest.MapFile{Mode: fs.ModeDir} },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			source := migrationFS(t, valid)
			mutate(source)
			_, err := newMasterRunner(source)
			require.Error(t, err)
		})
	}
	_, err = newMasterRunner(migrationFS(t, map[string]string{"0001_one.sql": "SELECT 1;", "0001_two.sql": "SELECT 2;"}))
	require.Error(t, err)
	_, err = newMasterRunner(migrationFS(t, map[string]string{"0001_empty.sql": "-- no SQL"}))
	require.Error(t, err)
	_, err = newMasterRunner(nil)
	require.Error(t, err)
	source := migrationFS(t, valid)
	runner, err := newMasterRunner(source)
	require.NoError(t, err)
	source["0001_initial.sql"].Data = []byte("COMMIT;")
	require.Equal(t, "CREATE TABLE sample (id bigint);", runner.migrations[0].statements[0])
}

// M0-05：允许函数内分号与注释，但拒绝事务边界和不可事务化语句。 / Allow function semicolons and comments while rejecting transaction boundaries and nontransactional operations.
func TestM005SQLSafety(t *testing.T) {
	for _, statement := range []string{
		"BEGIN;", "COMMIT;", "END;", "ROLLBACK;", "ABORT;", "START TRANSACTION;", "SAVEPOINT x;", "RELEASE SAVEPOINT x;", "PREPARE TRANSACTION 'x';", "SET autocommit=on;", "CALL unsafe();", "VACUUM;", "REINDEX TABLE sample;", "CLUSTER;", "CREATE DATABASE x;", "DROP DATABASE x;", "ALTER DATABASE x SET TABLESPACE y;", "CREATE TABLESPACE x LOCATION '/tmp/test-only';", "ALTER SYSTEM SET work_mem='4MB';", "CREATE SUBSCRIPTION x CONNECTION 'test-only' PUBLICATION y;", "DROP SUBSCRIPTION x;", "CREATE UNIQUE INDEX /* nested /* comment */ done */ CONCURRENTLY sample_idx ON sample(id);", "DROP INDEX CONCURRENTLY sample_idx;", "ALTER TABLE p DETACH PARTITION c CONCURRENTLY;", "-- header\n/* comment */ COMMIT;", "CREATE TABLE sample(id int); COMMIT;", "-- atlas:txmode none\nSELECT 1;", "-- atlas:delimiter //\nCREATE TABLE sample(id int); COMMIT;//", "-- atlas:sum ignore\nSELECT 1;", "-- prefix atlas:sum ignore\nSELECT 1;", "SELECT 'unterminated;",
	} {
		t.Run(statement, func(t *testing.T) {
			_, err := newMasterRunner(migrationFS(t, map[string]string{"0001_initial.sql": statement}))
			require.Error(t, err)
		})
	}
	source := migrationFS(t, map[string]string{"0001_function.sql": `-- setup; comment
CREATE FUNCTION sample_fn() RETURNS text LANGUAGE plpgsql AS $body$
BEGIN
 -- COMMIT inside a comment must not split the function;
 RETURN 'hello; world';
END;
$body$;
/* nested /* semicolon ; */ comment */ SELECT sample_fn();
CREATE TABLE "CONCURRENTLY" ("COMMIT" text DEFAULT 'literal;');
`})
	runner, err := newMasterRunner(source)
	require.NoError(t, err)
	require.Len(t, runner.migrations[0].statements, 3)
}

func newMasterRunner(source fs.FS) (*Runner, error) { return New(source, Options{Service: Master}) }

// M0-R1：服务身份为必填，历史表和锁空间互相独立。 / Require explicit service identity and independent histories and locks.
func TestM0R1ServiceOptions(t *testing.T) {
	source := migrationFS(t, nil)
	for _, service := range []Service{"", "unknown"} {
		_, err := New(source, Options{Service: service})
		require.Error(t, err)
	}
	master, err := New(source, Options{Service: Master})
	require.NoError(t, err)
	license, err := New(source, Options{Service: License})
	require.NoError(t, err)
	require.Equal(t, "public.cdn_schema_migrations", master.historyTable)
	require.Equal(t, "public.lic_schema_migrations", license.historyTable)
	require.NotEqual(t, master.lockID, license.lockID)
	require.Equal(t, 30*time.Second, master.lockTimeout)
	_, err = New(source, Options{Service: Master, LockTimeout: -time.Second})
	require.Error(t, err)
}
