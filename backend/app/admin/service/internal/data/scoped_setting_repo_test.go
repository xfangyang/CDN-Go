package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/configvalue"
	"cdn-go/pkg/nginxsetting"
	"context"
	"encoding/json"
	"errors"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"strconv"
	"testing"
)

func TestM309ScopedSettings(t *testing.T) {
	runM309Scoped(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}

// R-CFG-01 / U-048: both entry points, area movement, affected nodes and atomic outbox.
func runM309Scoped(t *testing.T, c *ent.Client, driver string) {
	ctx := t.Context()
	r := NewNodeRepo(c, driver, nil)
	a := c.Area.Create().SetName("TEST ONLY M309 area").SaveX(ctx)
	other := c.Area.Create().SetName("TEST ONLY M309 other").SaveX(ctx)
	n := c.Node.Create().SetName("TEST ONLY M309 node").SetAreaID(a.ID).SetMainIP("192.0.2.9").SetType(node.TypeL1).SetStatus(node.StatusENABLED).SaveX(ctx)
	get := func(category, scope string, id uint64) *pb.ScopedSetting {
		v, e := r.GetScoped(ctx, &pb.GetScopedSettingRequest{Category: category, Scope: scope, ScopeId: id})
		require.NoError(t, e)
		return v
	}
	update := func(category, scope string, id uint64, raw string, remove ...string) *pb.ScopedSetting {
		old := get(category, scope, id)
		v, e := r.UpdateScoped(ctx, &pb.UpdateScopedSettingRequest{Category: category, Scope: scope, ScopeId: id, Revision: old.Revision, ValuesJson: raw, RemovePaths: remove, UpdateMask: m301Mask("values_json")}, 1)
		require.NoError(t, e)
		return v
	}
	initial := get("NGINX", "NODE", n.ID)
	require.Zero(t, initial.Revision)
	require.Equal(t, "DEFAULT", initial.Sources["log_dir"])
	update("NGINX", "GLOBAL", 0, `{"log_dir":"/var/log/global","gzip_vary":true,"large_client_header_buffers":{"count":8,"size_bytes":16384}}`)
	update("NGINX", "AREA", a.ID, `{"gzip_vary":false,"large_client_header_buffers":{"count":2}}`)
	local := update("NGINX", "NODE", n.ID, `{"log_dir":"/var/log/node","server_header":""}`)
	require.Equal(t, "NODE:"+strconv.FormatUint(n.ID, 10), local.Sources["log_dir"])
	require.Equal(t, "AREA:"+strconv.FormatUint(a.ID, 10), local.Sources["gzip_vary"])
	require.Equal(t, "GLOBAL:0", local.Sources["large_client_header_buffers.size_bytes"])
	n = c.Node.GetX(ctx, n.ID)
	require.Equal(t, "/var/log/node", *n.LogDir)
	require.Equal(t, uint64(2), n.Revision)
	oldRevision := local.Revision
	legacy, e := r.Update(ctx, &pb.UpdateNodeRequest{Id: n.ID, Revision: n.Revision, Data: &pb.Node{CacheDir: trans.Ptr("/var/cache/node"), CacheMaxSize: trans.Ptr(uint64(1048576))}, UpdateMask: m301Mask("cache_dir", "cache_max_size")})
	require.NoError(t, e)
	local = get("NGINX", "NODE", n.ID)
	require.Equal(t, oldRevision+1, local.Revision)
	require.Contains(t, local.ValuesJson, "/var/cache/node")
	require.Contains(t, local.ValuesJson, "server_header")
	_, e = r.UpdateScoped(ctx, &pb.UpdateScopedSettingRequest{Category: "NGINX", Scope: "NODE", ScopeId: n.ID, Revision: oldRevision, ValuesJson: `{"log_dir":"/stale"}`, UpdateMask: m301Mask("values_json")}, 1)
	require.Error(t, e)
	update("NGINX", "NODE", n.ID, `{}`, "log_dir")
	_, e = r.Update(ctx, &pb.UpdateNodeRequest{Id: n.ID, Revision: legacy.Revision, Data: &pb.Node{LogDir: trans.Ptr("/stale")}, UpdateMask: m301Mask("log_dir")})
	require.Error(t, e)
	n = c.Node.GetX(ctx, n.ID)
	require.Nil(t, n.LogDir)
	require.Equal(t, "GLOBAL:0", get("NGINX", "NODE", n.ID).Sources["log_dir"])
	_, e = r.Update(ctx, &pb.UpdateNodeRequest{Id: n.ID, Revision: n.Revision, Data: &pb.Node{AreaId: trans.Ptr(other.ID), CacheDir: trans.Ptr("")}, UpdateMask: m301Mask("area_id", "cache_dir", "cache_max_size")})
	require.NoError(t, e)
	local = get("NGINX", "NODE", n.ID)
	require.NotContains(t, local.ValuesJson, "cache_dir")
	require.Equal(t, "GLOBAL:0", local.Sources["gzip_vary"])
	before := c.ChangeOutbox.Query().CountX(ctx)
	update("RESOURCE", "GLOBAL", 0, `{"site":{"daily_log_downloads":0}}`)
	resource := update("RESOURCE", "AREA", a.ID, `{"site":{"daily_log_downloads":5}}`)
	require.Contains(t, resource.EffectiveJson, `"daily_log_downloads":5`)
	require.Equal(t, before, c.ChangeOutbox.Query().CountX(ctx))
	_, e = r.GetScoped(ctx, &pb.GetScopedSettingRequest{Category: "RESOURCE", Scope: "NODE", ScopeId: n.ID})
	require.Error(t, e)
	update("ERROR_PAGE", "GLOBAL", 0, `{"domain_not_configured":"<b>TEST ONLY</b>"}`)
	pages := update("ERROR_PAGE", "NODE", n.ID, `{"domain_not_configured":""}`)
	require.Contains(t, pages.DefaultPages["domain_not_configured"], "域名未配置")
	fail := true
	c.ChangeOutbox.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail {
				return nil, errors.New("TEST ONLY outbox rejection")
			}
			return next.Mutate(ctx, m)
		})
	})
	old := get("NGINX", "NODE", n.ID)
	_, e = r.UpdateScoped(ctx, &pb.UpdateScopedSettingRequest{Category: "NGINX", Scope: "NODE", ScopeId: n.ID, Revision: old.Revision, ValuesJson: `{"log_dir":"/rolled-back"}`, UpdateMask: m301Mask("values_json")}, 1)
	require.Error(t, e)
	require.Equal(t, old, get("NGINX", "NODE", n.ID))
	require.Nil(t, c.Node.GetX(ctx, n.ID).LogDir)
	fail = false
	for _, raw := range []string{`null`, `{"gzip_vary":null}`, `{"bad":1}`, `{"stream":{"proxy_timeout":1,"proxy_timeout":2}}`, `{"proxy_connect_timeout":76}`} {
		_, e = r.UpdateScoped(ctx, &pb.UpdateScopedSettingRequest{Category: "NGINX", Scope: "NODE", ScopeId: n.ID, Revision: old.Revision, ValuesJson: raw, UpdateMask: m301Mask("values_json")}, 1)
		require.Error(t, e)
	}
}
func TestM309PublicationUsesSavedLayers(t *testing.T) {
	c := enttest.NewEntClientForTest(t).Client()
	f := m303Repository(t, c, "sqlite3")
	ctx := t.Context()
	r := f.f.agents.Store
	_, e := r.UpdateScoped(ctx, &pb.UpdateScopedSettingRequest{Category: "NGINX", Scope: "GLOBAL", ValuesJson: `{"proxy_connect_timeout":75}`, UpdateMask: m301Mask("values_json")}, 1)
	require.NoError(t, e)
	job := f.next(t)
	_, e = f.r.Build(ctx, job, f.input(t, job))
	require.Error(t, e, "old agent cannot silently ignore new defaults")
	require.NoError(t, c.NodeAgent.Update().Where(nodeagent.NodeIDEQ(f.id)).SetCapabilities([]string{"config.apply.v1", nginxsetting.Capability}).Exec(ctx))
	_, e = f.r.Build(ctx, job, f.input(t, job))
	require.NoError(t, e)
	version, e := f.r.DesiredVersion(ctx, f.id)
	require.NoError(t, e)
	download, e := f.r.Download(ctx, f.id, version)
	require.NoError(t, e)
	b, e := configbundle.Decode(download.Content)
	require.NoError(t, e)
	require.Equal(t, "75", string(b.Nginx["proxy_connect_timeout"]))
	values, e := configvalue.Object([]byte(`{"worker_connections":65535,"worker_rlimit_nofile":1024}`))
	require.NoError(t, e)
	raw, _ := json.Marshal(values)
	_, e = r.UpdateScoped(ctx, &pb.UpdateScopedSettingRequest{Category: "NGINX", Scope: "NODE", ScopeId: f.id, ValuesJson: string(raw), UpdateMask: m301Mask("values_json")}, 1)
	require.Error(t, e)
}
