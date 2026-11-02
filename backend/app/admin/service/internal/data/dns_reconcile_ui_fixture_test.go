//go:build integration && m404_review

package data

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
)

type m404UIConfig struct {
	DSN     string `json:"dsn"`
	KeyFile string `json:"keyFile"`
	RunID   string `json:"runId"`
}
type m404UITransport struct{}

func (m404UITransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != "api.cloudflare.com" {
		return nil, biz.DNSError("TARGET_CHANGED")
	}
	copy := req.Clone(req.Context())
	u := *req.URL
	u.Scheme = "http"
	u.Host = "127.0.0.1:7826"
	copy.URL = &u
	copy.Host = u.Host
	return http.DefaultTransport.RoundTrip(copy)
}
func m404UIRepo(t *testing.T) (*DNSRepo, contextConfig) {
	t.Helper()
	raw, e := os.ReadFile(os.Getenv("CDN_M404_UI_DEPENDENCIES"))
	require.NoError(t, e)
	var config m404UIConfig
	require.NoError(t, json.Unmarshal(raw, &config))
	clear(raw)
	u, e := url.Parse(config.DSN)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/cdn_go_m404_ui", u.Path)
	require.NotEmpty(t, config.RunID)
	keys, e := crypto.LoadKeyringFile(config.KeyFile)
	require.NoError(t, e)
	db, e := sql.Open("pgx", config.DSN)
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	c := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	nodes := NewNodeRepo(c, "postgres", nil)
	cust := &CustomerRepo{client: c, driver: "postgres", secrets: keys, Now: nodes.Now}
	r := NewDNSRepo(nodes, NewSystemRepo(cust), keys)
	r.BuildProvider = func(config dnsprovider.Config) (dnsprovider.Provider, error) {
		require.Equal(t, "cloudflare", config.Provider)
		require.True(t, strings.HasPrefix(config.Credentials["api_token"], "FAKE_M404_"))
		config.HTTPClient = &http.Client{Transport: m404UITransport{}}
		return dnsprovider.New(config)
	}
	return r, contextConfig{config: config}
}

type contextConfig struct{ config m404UIConfig }

func m404Control(t *testing.T, runID string, body map[string]any) {
	t.Helper()
	body["runId"] = runID
	raw, e := json.Marshal(body)
	require.NoError(t, e)
	req, e := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://127.0.0.1:7826/__m404_control", bytes.NewReader(raw))
	require.NoError(t, e)
	req.Header.Set("Content-Type", "application/json")
	resp, e := http.DefaultClient.Do(req)
	require.NoError(t, e)
	defer resp.Body.Close()
	data, e := io.ReadAll(resp.Body)
	require.NoError(t, e)
	require.Equal(t, http.StatusOK, resp.StatusCode, string(data))
}

// All native effects here belong to an obvious fake loopback fixture and a fresh M404 database.
func TestM404SeedBrowserReconcile(t *testing.T) {
	r, cfg := m404UIRepo(t)
	ctx := appViewer.NewSystemViewerContext(t.Context())
	c := r.Nodes.client
	require.Zero(t, c.DNSAccount.Query().CountX(ctx), "one-time fresh fixture only")
	raw, _ := json.Marshal(biz.DNSCredentials{Credentials: map[string]string{"api_token": "FAKE_M404_BROWSER_TOKEN_0001"}})
	account, e := r.CreateAccount(ctx, &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{Name: trans.Ptr("FAKE M404 account"), Provider: trans.Ptr("cloudflare"), CredentialsJson: trans.Ptr(string(raw)), Ttl: trans.Ptr(uint32(600))}})
	require.NoError(t, e)
	root, e := r.CreateRoot(ctx, &pb.CreateRootDomainRequest{Data: &pb.RootDomain{Domain: trans.Ptr("example.test"), DnsAccountId: trans.Ptr(account.Id)}})
	require.NoError(t, e)
	empty, e := r.CreateRoot(ctx, &pb.CreateRootDomainRequest{Data: &pb.RootDomain{Domain: trans.Ptr("empty.example.test"), DnsAccountId: trans.Ptr(account.Id)}})
	require.NoError(t, e)
	states := map[string]*ent.DNSRecordState{}
	for _, name := range []string{"missing", "foreign", "drift", "matching", "failure"} {
		s, e := r.Enqueue(ctx, biz.DNSDesired{Key: "FAKE_M404_UI_" + name, Kind: "LINE_A", Operation: "UPSERT", RootDomainID: root.Id, Record: dnsprovider.Record{Name: name + ".example.test", Type: "A", Values: []string{"192.0.2.40"}, TTL: 600, Line: "DEFAULT"}})
		require.NoError(t, e)
		states[name] = s
		if name == "missing" || name == "foreign" {
			o := c.Outbox.GetX(ctx, s.TaskID)
			_, e = r.System.CancelTask(ctx, &pb.CancelSystemTaskRequest{Id: o.ID, Revision: o.Revision})
			require.NoError(t, e)
			continue
		}
		if name == "failure" {
			m404Control(t, cfg.config.RunID, map[string]any{"operation": "fail-next", "name": "failure.example.test", "method": "POST", "status": 403})
		}
		job, e := r.System.ClaimTask(ctx, r.Nodes.Now(), []string{biz.DNSRecordTaskType})
		require.NoError(t, e)
		require.NotNil(t, job)
		require.Equal(t, s.TaskID, job.ID)
		runErr := r.Execute(ctx, job)
		if name != "failure" {
			require.NoError(t, runErr)
		} else {
			require.Error(t, runErr)
		}
		require.NoError(t, r.System.FinishTask(ctx, job, r.Nodes.Now(), runErr, ""))
		if name == "failure" {
			o := c.Outbox.GetX(ctx, s.TaskID)
			require.Equal(t, outbox.StatusRETRY, o.Status)
			require.Zero(t, c.DNSRecordState.GetX(ctx, s.ID).IntentGeneration)
			c.Outbox.UpdateOne(o).SetNextAttemptAt(r.Nodes.Now().Add(24 * time.Hour)).SaveX(ctx)
		}
	}
	drift := c.DNSRecordState.GetX(ctx, states["drift"].ID)
	for _, row := range []map[string]any{{"id": drift.ProviderRecordID, "name": "drift.example.test", "type": "A", "content": "192.0.2.99", "ttl": 600, "proxied": false, "zone_id": "FAKE_M404_ZONE"}, {"id": "FAKE_M404_FOREIGN", "name": "foreign.example.test", "type": "A", "content": "192.0.2.40", "ttl": 600, "proxied": false, "zone_id": "FAKE_M404_ZONE"}, {"id": "FAKE_M404_ORPHAN", "name": "orphan.example.test", "type": "A", "content": "192.0.2.90", "ttl": 600, "proxied": false, "zone_id": "FAKE_M404_ZONE"}, {"id": "FAKE_M404_OTHER_ORPHAN", "name": "other-orphan.example.test", "type": "A", "content": "192.0.2.91", "ttl": 600, "proxied": false, "zone_id": "FAKE_M404_ZONE"}} {
		m404Control(t, cfg.config.RunID, map[string]any{"operation": "upsert-native", "record": row})
	}
	data := map[string]any{"rootDomainId": strconv.FormatUint(root.Id, 10), "emptyRootDomainId": strconv.FormatUint(empty.Id, 10), "matchingFqdn": "matching.example.test", "otherOrphanFqdn": "other-orphan.example.test", "missingFqdn": "missing.example.test", "driftFqdn": "drift.example.test", "foreignFqdn": "foreign.example.test", "orphanFqdn": "orphan.example.test", "failureTaskId": strconv.FormatUint(states["failure"].TaskID, 10), "driftStateId": strconv.FormatUint(states["drift"].ID, 10), "driftProviderRecordId": drift.ProviderRecordID}
	out, e := json.MarshalIndent(data, "", "  ")
	require.NoError(t, e)
	require.NotEmpty(t, os.Getenv("CDN_M404_UI_DATA"))
	require.NoError(t, os.WriteFile(os.Getenv("CDN_M404_UI_DATA"), append(out, '\n'), 0600))
}

// The explicit controller operation invalidates a stale browser generation; no fixture is reset.
func TestM404ChangeBrowserGeneration(t *testing.T) {
	r, _ := m404UIRepo(t)
	ctx := appViewer.NewSystemViewerContext(t.Context())
	s, e := r.Nodes.client.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyEQ("FAKE_M404_UI_drift")).Only(ctx)
	require.NoError(t, e)
	var want dnsprovider.Record
	require.NoError(t, json.Unmarshal(s.DesiredJSON, &want))
	_, e = r.Enqueue(ctx, biz.DNSDesired{Key: s.RecordKey, Kind: string(s.Kind), Operation: "UPSERT", RootDomainID: s.RootDomainID, Record: want, Force: true})
	require.NoError(t, e)
}
