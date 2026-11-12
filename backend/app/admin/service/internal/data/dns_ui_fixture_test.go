//go:build integration && m402_review

package data

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/apiauditlog"
	"cdn-go/app/admin/service/internal/data/ent/dnsaccount"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/rootdomain"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
)

type m402LoopbackTransport struct{ target *url.URL }

func (t m402LoopbackTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	u := *r.URL
	if t.target == nil {
		u.Host, u.Scheme = "127.0.0.1:7807", "http"
	} else {
		u.Host, u.Scheme = t.target.Host, t.target.Scheme
	}
	copy.URL = &u
	copy.Host = u.Host
	return http.DefaultTransport.RoundTrip(copy)
}

// Seeds internal desired state, never a new public arbitrary DNS write endpoint.
// Actual login/CRUD/ownership operations are exercised through the running API.
func TestM402SeedBrowserDesired(t *testing.T) {
	file := os.Getenv("CDN_M402_UI_DEPENDENCIES")
	require.NotEmpty(t, file)
	raw, e := os.ReadFile(file)
	require.NoError(t, e)
	var config m402BrowserDependencies
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	if config.OwnerFile == "" {
		require.Empty(t, config.StubURL, "legacy review keeps its fixed loopback protocol endpoint")
		require.Equal(t, "/cdn_go_m402", u.Path)
		require.Contains(t, filepath.ToSlash(config.KeyFile), "/.cache/review/M4-02-final/ui/")
	} else {
		require.NoError(t, validateM402DailyBrowserDependencies(config, inspectM402BrowserContainer))
	}
	var target *url.URL
	if config.StubURL != "" {
		target, e = url.Parse(config.StubURL)
		require.NoError(t, e)
	}
	keys, e := crypto.LoadKeyringFile(config.KeyFile)
	require.NoError(t, e)
	db, e := sql.Open("pgx", config.DSN)
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	ctx := appViewer.NewSystemViewerContext(t.Context())
	account, e := c.DNSAccount.Query().Where(dnsaccount.NameEQ("FAKE M402 UI"), dnsaccount.ProviderEQ("cloudflare")).Only(ctx)
	require.NoError(t, e)
	root, e := c.RootDomain.Query().Where(rootdomain.DomainEQ("example.test"),
		rootdomain.DNSAccountIDEQ(account.ID), rootdomain.ZoneIDEQ("FAKE_M402_ZONE")).Only(ctx)
	require.NoError(t, e)
	nodes := NewNodeRepo(c, "postgres", nil)
	customer := &CustomerRepo{client: c, driver: "postgres", secrets: keys, Now: nodes.Now}
	r := NewDNSRepo(nodes, NewSystemRepo(customer), keys)
	r.BuildProvider = func(c dnsprovider.Config) (dnsprovider.Provider, error) {
		require.Equal(t, "cloudflare", c.Provider)
		require.True(t, strings.HasPrefix(c.Credentials["api_token"], "FAKE_M402_"), "unexpected fixture credential namespace")
		c.HTTPClient = &http.Client{Transport: m402LoopbackTransport{target: target}}
		return dnsprovider.New(c)
	}
	names := []string{"current.example.test", "unknown.example.test", "package.example.test"}
	recordKeys := make([]string, 0, len(names))
	for _, name := range names {
		recordKeys = append(recordKeys, "FAKE_M402_UI_"+name)
	}
	existing := c.DNSRecordState.Query().Where(dnsrecordstate.Or(
		dnsrecordstate.RecordKeyIn(recordKeys...),
		dnsrecordstate.And(dnsrecordstate.RootDomainIDEQ(root.ID), dnsrecordstate.FqdnIn(names...)),
	)).CountX(ctx)
	require.Zero(t, existing, "seed only new M4-02 records; successful data is reused read only")
	for i, name := range names {
		kind, typ, value := "LINE_A", "A", "192.0.2.40"
		if name == "package.example.test" {
			kind, typ, value = "PACKAGE_CNAME", "CNAME", "line.other.test"
		}
		_, e = r.Enqueue(ctx, biz.DNSDesired{Key: recordKeys[i], Kind: kind, Operation: "UPSERT", RootDomainID: root.ID, Record: dnsprovider.Record{Name: name, Type: typ, Values: []string{value}, TTL: 600, Line: "DEFAULT"}})
		require.NoError(t, e)
	}
}

// Read-only reuse of the exact successful browser state; never recreates an account/task or DNS effect.
func TestM402RetainedBrowserReuse(t *testing.T) {
	raw, e := os.ReadFile(os.Getenv("CDN_M402_UI_DEPENDENCIES"))
	require.NoError(t, e)
	var config struct {
		DSN     string `json:"dsn"`
		KeyFile string `json:"keyFile"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/cdn_go_m402", u.Path)
	require.Contains(t, filepath.ToSlash(config.KeyFile), "/.cache/review/M4-02-final/ui/")
	keys, e := crypto.LoadKeyringFile(config.KeyFile)
	require.NoError(t, e)
	db, e := sql.Open("pgx", config.DSN)
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	ctx := appViewer.NewSystemViewerContext(t.Context())
	require.Equal(t, 1, c.DNSAccount.Query().CountX(ctx))
	require.Equal(t, 1, c.RootDomain.Query().CountX(ctx))
	require.Equal(t, 3, c.DNSRecordTask.Query().CountX(ctx))
	rows, e := c.DNSRecordState.Query().All(ctx)
	require.NoError(t, e)
	require.Len(t, rows, 3)
	confirmations := 0
	for _, s := range rows {
		require.Equal(t, s.DesiredGeneration, s.ReadbackGeneration)
		require.Zero(t, s.IntentGeneration)
		require.NotEmpty(t, s.ProviderRecordID)
		task, e := c.Outbox.Get(ctx, s.TaskID)
		require.NoError(t, e)
		require.Equal(t, "SUCCEEDED", string(task.Status))
		if len(s.OwnershipConfirmations) > 0 {
			var receipts []dnsOwnershipReceipt
			require.NoError(t, json.Unmarshal(s.OwnershipConfirmations, &receipts))
			confirmations += len(receipts)
			require.Positive(t, receipts[0].ActorID)
		}
	}
	require.Equal(t, 1, confirmations)
	account := c.DNSAccount.Query().OnlyX(ctx)
	require.NotContains(t, account.CredentialsCiphertext, "FAKE_M402_")
	plain, e := keys.Open(dnsCredentialAAD(account.ID), account.CredentialsCiphertext)
	require.NoError(t, e)
	clear(plain)
	leaked, e := c.ApiAuditLog.Query().Where(apiauditlog.RequestBodyContains("FAKE_M402_BROWSER_TOKEN")).Count(ctx)
	require.NoError(t, e)
	require.Zero(t, leaked)
}
