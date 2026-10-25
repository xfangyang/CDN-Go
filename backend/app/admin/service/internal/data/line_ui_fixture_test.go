//go:build integration && m403_review

package data

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/linegroup"
	"cdn-go/app/admin/service/internal/data/ent/node"
	appViewer "cdn-go/pkg/entgo/viewer"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
)

func m403UIClient(t *testing.T) *ent.Client {
	t.Helper()
	raw, e := os.ReadFile(os.Getenv("CDN_M403_UI_DEPENDENCIES"))
	require.NoError(t, e)
	var config struct {
		DSN string `json:"dsn"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/cdn_go_m403", u.Path)
	db, e := sql.Open("pgx", config.DSN)
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
}

// Controlled UI inventory only, not node registration/VM or licensing evidence.
func TestM403SeedBrowserNodes(t *testing.T) {
	c := m403UIClient(t)
	ctx := appViewer.NewSystemViewerContext(t.Context())
	require.Zero(t, c.LineGroup.Query().CountX(ctx))
	require.Zero(t, c.Node.Query().Where(node.NameHasPrefix("FAKE_M403 UI")).CountX(ctx), "seed only a new candidate")
	a, e := c.Area.Create().SetName("FAKE_M403 UI area").Save(ctx)
	require.NoError(t, e)
	n, e := c.Node.Create().SetAreaID(a.ID).SetName("FAKE_M403 UI primary").SetMainIP("192.0.2.120").SetStatus(node.StatusENABLED).SetType(node.TypeL1).Save(ctx)
	require.NoError(t, e)
	_, e = c.NodeIP.Create().SetNodeID(n.ID).SetIP("192.0.2.122").Save(ctx)
	require.NoError(t, e)
	_, e = c.Node.Create().SetAreaID(a.ID).SetName("FAKE_M403 UI backup").SetMainIP("192.0.2.121").SetStatus(node.StatusENABLED).SetType(node.TypeL1).Save(ctx)
	require.NoError(t, e)
}

// The actual lifecycle/config/key/DNS ordering is tested separately on PG.
// This local fixture transition isolates the page's frozen-row presentation.
func TestM403FreezeBrowserNode(t *testing.T) {
	c := m403UIClient(t)
	ctx := appViewer.NewSystemViewerContext(t.Context())
	n, e := c.Node.Query().Where(node.NameEQ("FAKE_M403 UI backup"), node.MainIPEQ("192.0.2.121")).Only(ctx)
	require.NoError(t, e)
	require.Equal(t, node.StatusENABLED, n.Status)
	require.NoError(t, c.Node.UpdateOne(n).SetStatus(node.StatusDISABLED).AddRevision(1).Exec(ctx))
}

func TestM403RetainedBrowserBusiness(t *testing.T) {
	c := m403UIClient(t)
	ctx := appViewer.NewSystemViewerContext(t.Context())
	g, e := c.LineGroup.Query().Where(linegroup.ResolveLabelEQ("m403-ui")).Only(ctx)
	require.NoError(t, e)
	require.Equal(t, "FAKE M403 browser group", g.Name)
	require.Equal(t, 4, c.LineMember.Query().CountX(ctx))
	require.Zero(t, c.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyHasPrefix("line:")).CountX(ctx), "unbound UI never publishes DNS")
	var names []string
	nodes, e := c.Node.Query().Where(node.NameHasPrefix("FAKE_M403 UI")).All(ctx)
	require.NoError(t, e)
	for _, n := range nodes {
		names = append(names, n.Name)
	}
	require.Len(t, names, 2)
	path := filepath.Dir(os.Getenv("CDN_M403_UI_DEPENDENCIES"))
	require.Contains(t, filepath.ToSlash(path), "/.cache/review/M4-03-final")
}
