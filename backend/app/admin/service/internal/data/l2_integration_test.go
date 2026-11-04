//go:build integration && m406_review

package data

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	atlas "ariga.io/atlas/sql/migrate"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/l2member"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/migrations"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

var m406PGCases = []string{"crud", "snapshot", "atomic", "concurrent", "references", "upgrade"}

func m406PG(t *testing.T, suffix string, create bool) (*sql.DB, *ent.Client) {
	t.Helper()
	raw, e := os.ReadFile(os.Getenv("CDN_M406_DEPENDENCIES"))
	require.NoError(t, e)
	var config struct {
		DSN      string `json:"dsn"`
		Database string `json:"database"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "cdn_go_m406_tests", config.Database)
	require.True(t, slices.Contains(m406PGCases, suffix))
	if create {
		admin, e := sql.Open("pgx", config.DSN)
		require.NoError(t, e)
		_, e = admin.ExecContext(t.Context(), "CREATE DATABASE cdn_go_m406_"+suffix)
		require.NoError(t, e, "create each candidate once; retained passed data use read-only reuse test")
		require.NoError(t, admin.Close())
	}
	u.Path = "/cdn_go_m406_" + suffix
	db, e := sql.Open("pgx", u.String())
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db, ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
}
func m406Migrate(t *testing.T, db *sql.DB) {
	t.Helper()
	r, e := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, r.Apply(t.Context(), db))
	require.NoError(t, r.Apply(t.Context(), db))
	require.NoError(t, r.Check(t.Context(), db))
}

type m406Receipt struct {
	Count  int    `json:"count"`
	SHA256 string `json:"sha256"`
}

func m406PGSnapshot(t *testing.T, db *sql.DB) map[string]m406Receipt {
	t.Helper()
	rows, e := db.QueryContext(t.Context(), "SELECT tablename FROM pg_tables WHERE schemaname=current_schema() ORDER BY tablename")
	require.NoError(t, e)
	var names []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		names = append(names, name)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	result := map[string]m406Receipt{}
	for _, name := range names {
		var raw string
		var count int
		require.NoError(t, db.QueryRowContext(t.Context(), "SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb)::text,count(*) FROM \""+strings.ReplaceAll(name, "\"", "\"\"")+"\" t").Scan(&raw, &count))
		sum := sha256.Sum256([]byte(raw))
		result[name] = m406Receipt{count, hex.EncodeToString(sum[:])}
	}
	return result
}
func m406Passed(t *testing.T, db *sql.DB, suffix string) {
	t.Helper()
	require.False(t, t.Failed())
	raw, e := json.MarshalIndent(m406PGSnapshot(t, db), "", "  ")
	require.NoError(t, e)
	path := filepath.Join(filepath.Dir(os.Getenv("CDN_M406_DEPENDENCIES")), "pg-"+suffix+".json")
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	require.NoError(t, e, "never overwrite a retained passed receipt")
	_, e = f.Write(append(raw, '\n'))
	require.NoError(t, e)
	require.NoError(t, f.Close())
}
func TestM406PostgresDomains(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T, *ent.Client, string)
	}{{"crud", runM406CRUD}, {"snapshot", runM406Snapshot}, {"atomic", runM406Atomic}} {
		t.Run(tc.name, func(t *testing.T) {
			db, c := m406PG(t, tc.name, true)
			m406Migrate(t, db)
			tc.run(t, c, "postgres")
			m406Passed(t, db, tc.name)
		})
	}
}
func TestM406PostgresConcurrentRevision(t *testing.T) {
	db, c := m406PG(t, "concurrent", true)
	m406Migrate(t, db)
	f := newM406(t, c, "postgres")
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			_, e := f.repo.SaveMembers(f.ctx, &pb.SaveL2MembersRequest{Id: f.config.Id, Revision: f.config.Revision, Members: []*pb.L2MemberInput{{NodeId: f.l2.ID}}})
			results <- e
		})
	}
	wg.Wait()
	close(results)
	success := 0
	for e := range results {
		if e == nil {
			success++
		} else {
			require.ErrorContains(t, e, "CONFLICT_REVISION")
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, uint64(2), c.L2Config.GetX(f.ctx, f.config.Id).Revision)
	require.Equal(t, 1, c.L2Member.Query().CountX(f.ctx))
	require.Error(t, c.L2Member.Create().SetL2ConfigID(f.config.Id).SetNodeID(f.l2.ID).Exec(f.ctx), "real PG unique key prevents duplicate unconditional member")
	for _, weight := range []uint32{0, 101} {
		_, e := db.ExecContext(f.ctx, "INSERT INTO cdn_l2_member(l2_config_id,node_id,weight,condition_id,revision,created_at,updated_at) VALUES($1,$2,$3,$4,1,now(),now())", f.config.Id, f.other.ID, weight, weight)
		require.Error(t, e, "real PG weight check")
	}
	m406Passed(t, db, "concurrent")
}
func TestM406PostgresConcurrentReferences(t *testing.T) {
	db, c := m406PG(t, "references", true)
	m406Migrate(t, db)
	for _, kind := range []string{"condition", "line", "type", "delete"} {
		t.Run(kind, func(t *testing.T) {
			f := newM406(t, c, "postgres")
			var first, second func() error
			switch kind {
			case "condition":
				condition, e := f.repo.CreateCondition(f.ctx, &pb.CreateL2ConditionRequest{Data: &pb.L2Condition{Name: trans.Ptr("FAKE_M406 race"), ExpressionJson: trans.Ptr(builtinOverseasExpression)}})
				require.NoError(t, e)
				first = func() error {
					_, e := f.repo.SaveMembers(f.ctx, &pb.SaveL2MembersRequest{Id: f.config.Id, Revision: f.config.Revision, Members: []*pb.L2MemberInput{{NodeId: f.l2.ID, ConditionId: condition.Id}}})
					return e
				}
				second = func() error { return f.repo.DeleteCondition(f.ctx, condition.Id, condition.Revision) }
			case "line":
				lines := NewLineGroupRepo(&DNSRepo{Nodes: f.nodes})
				first = func() error {
					_, e := lines.Create(f.ctx, &pb.CreateLineGroupRequest{Data: &pb.LineGroup{Name: trans.Ptr("FAKE_M406 race line"), AreaId: trans.Ptr(f.local.Id), L2ConfigId: trans.Ptr(f.config.Id)}})
					return e
				}
				second = func() error { return f.repo.DeleteConfig(f.ctx, f.config.Id, f.config.Revision) }
			case "type":
				first = func() error {
					_, e := f.repo.SaveMembers(f.ctx, &pb.SaveL2MembersRequest{Id: f.config.Id, Revision: f.config.Revision, Members: []*pb.L2MemberInput{{NodeId: f.l2.ID}}})
					return e
				}
				second = func() error {
					_, e := f.nodes.Update(f.ctx, &pb.UpdateNodeRequest{Id: f.l2.ID, Revision: f.l2.Revision, Data: &pb.Node{Type: trans.Ptr(pb.NodeType_NODE_TYPE_L1)}, UpdateMask: m301Mask("type")})
					return e
				}
			case "delete":
				keys, e := crypto.NewKeyring("fake-m406", map[string][]byte{"fake-m406": bytes.Repeat([]byte{0x4d}, 32)})
				require.NoError(t, e)
				system := NewSystemRepo(&CustomerRepo{client: c, driver: "postgres", secrets: keys, Now: f.nodes.Now})
				first = func() error {
					_, e := f.repo.SaveMembers(f.ctx, &pb.SaveL2MembersRequest{Id: f.config.Id, Revision: f.config.Revision, Members: []*pb.L2MemberInput{{NodeId: f.l2.ID}}})
					return e
				}
				second = func() error {
					_, e := NewNodeLifecycleRepo(f.nodes, nil, system, nil).Start(f.ctx, biz.NodeLifecycleInput{NodeID: f.l2.ID, Revision: f.l2.Revision, Action: biz.NodeDelete})
					return e
				}
			}
			var wg sync.WaitGroup
			results := make(chan error, 2)
			for _, run := range []func() error{first, second} {
				wg.Go(func() { results <- run() })
			}
			wg.Wait()
			close(results)
			success := 0
			for e := range results {
				if e == nil {
					success++
				}
			}
			require.Equal(t, 1, success, "the reference or the destructive change wins, never both")
			members, e := c.L2Member.Query().Where(l2member.L2ConfigIDEQ(f.config.Id)).All(f.ctx)
			require.NoError(t, e)
			for _, m := range members {
				n, e := c.Node.Get(f.ctx, m.NodeID)
				require.NoError(t, e)
				require.Equal(t, node.TypeL2, *n.Type)
				require.NotEqual(t, node.StatusDELETING, n.Status)
				if m.ConditionID != 0 {
					_, e = c.L2Condition.Get(f.ctx, m.ConditionID)
					require.NoError(t, e)
				}
			}
		})
	}
	m406Passed(t, db, "references")
}
func m406PriorFiles(t *testing.T) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	files := []atlas.File{}
	require.NoError(t, fs.WalkDir(migrations.Files, ".", func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() || !strings.HasSuffix(name, ".sql") || name > "0021_zz" {
			return nil
		}
		raw, e := migrations.Files.ReadFile(name)
		if e != nil {
			return e
		}
		out[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
		return nil
	}))
	hashes, e := atlas.NewHashFile(files)
	require.NoError(t, e)
	raw, e := hashes.MarshalText()
	require.NoError(t, e)
	out["atlas.sum"] = &fstest.MapFile{Data: raw}
	return out
}
func TestM406PostgresUpgrade0021(t *testing.T) {
	db, c := m406PG(t, "upgrade", true)
	prior, e := migrate.New(m406PriorFiles(t), migrate.Options{Service: migrate.Master})
	require.NoError(t, e)
	require.NoError(t, prior.Apply(t.Context(), db))
	_, e = db.ExecContext(t.Context(), "INSERT INTO cdn_area(id,name,enabled,l2_probe_port,sort,revision,created_at,updated_at) VALUES(9007199254740993,'FAKE_M406 retained prior area',true,80,0,1,now(),now())")
	require.NoError(t, e)
	_, e = db.ExecContext(t.Context(), "INSERT INTO cdn_node(id,name,area_id,main_ip,type,status,bandwidth_limit_bps,sort,remark,revision,lifecycle_operation_id,created_at,updated_at) VALUES(9007199254740993,'FAKE_M406 retained prior node',9007199254740993,'192.0.2.100','L1','ENABLED',0,0,'',1,0,now(),now())")
	require.NoError(t, e)
	m406Migrate(t, db)
	area, e := c.Area.Get(t.Context(), 9007199254740993)
	require.NoError(t, e)
	require.Equal(t, "FAKE_M406 retained prior area", area.Name)
	require.False(t, area.IsOverseas)
	n, e := c.Node.Get(t.Context(), 9007199254740993)
	require.NoError(t, e)
	require.Equal(t, "FAKE_M406 retained prior node", n.Name)
	require.Empty(t, n.Labels)
	ctx := context.Background()
	repo := NewL2Repo(NewNodeRepo(c, "postgres", nil))
	require.NoError(t, repo.EnsureBuiltin(ctx))
	require.NoError(t, repo.EnsureBuiltin(ctx))
	require.Equal(t, 1, c.L2Condition.Query().CountX(ctx))
	m406Passed(t, db, "upgrade")
}

// The retained data path performs no migrations, seeding, writes or fixture replay.
func TestM406RetainedPostgresReuse(t *testing.T) {
	for _, suffix := range m406PGCases {
		t.Run(suffix, func(t *testing.T) {
			db, _ := m406PG(t, suffix, false)
			raw, e := os.ReadFile(filepath.Join(filepath.Dir(os.Getenv("CDN_M406_DEPENDENCIES")), "pg-"+suffix+".json"))
			require.NoError(t, e)
			var expected map[string]m406Receipt
			require.NoError(t, json.Unmarshal(raw, &expected))
			require.Equal(t, expected, m406PGSnapshot(t, db))
		})
	}
}
