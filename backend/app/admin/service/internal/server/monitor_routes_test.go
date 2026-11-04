package server

import (
	"bytes"
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/app/admin/service/internal/service"
	"cdn-go/pkg/licenseclient"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/monitorproto"
	"cdn-go/pkg/routepolicy"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// R-MON-02/R-AUTH-06/U-063: the real communication router keeps separate machine identities and strict bodies.
func TestM405MonitorCommunicationIdentityNonceAndReadOnlyObservation(t *testing.T) {
	cacheServer := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: cacheServer.Addr(), MaxRetries: -1})
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	client := enttest.NewEntClientForTest(t)
	agent := newMachineFixture(t, client, "sqlite3", cache)
	bctx := bootstrap.NewContextWithParam(t.Context(), nil, &conf.Bootstrap{}, bLogger.NopLogger())
	system := data.NewSystemRepo(data.NewCustomerRepo(bctx, client, nil, agent.agents.Secrets))
	repo := data.NewMonitorRepo(agent.agents.Store, system, nil)
	s := &service.MonitorControlService{Repo: repo, Nonces: &data.MonitorNonceCache{Client: cache}, Now: time.Now}
	h, routes, e := communicationRoutes(agent.service, false, s)
	require.NoError(t, e)
	// Monitor completeness stays independent of the separately tested Agent surface.
	require.Len(t, routes, len(AgentRoutes())+7)
	monitorEndpoints := []routepolicy.Endpoint{}
	for _, endpoint := range routes {
		if strings.HasPrefix(endpoint.Path, "/monitor/") {
			monitorEndpoints = append(monitorEndpoints, endpoint)
		}
	}
	require.ElementsMatch(t, []routepolicy.Endpoint{
		{Method: "GET", Path: "/monitor/install.sh"},
		{Method: "POST", Path: "/monitor/v1/register"},
		{Method: "POST", Path: "/monitor/v1/heartbeat"},
		{Method: "GET", Path: "/monitor/v1/targets"},
		{Method: "POST", Path: "/monitor/v1/results"},
		{Method: "GET", Path: "/monitor/v1/installation"},
		{Method: "GET", Path: "/monitor/v1/artifacts/{name}"},
	}, monitorEndpoints)
	makeRegister := func(name string) (uint64, *wire.RegisterRequest, []byte) {
		point, e := repo.CreatePoint(t.Context(), &pb.CreateMonitorPointRequest{Data: &pb.MonitorPoint{Name: &name, Enabled: trans.Ptr(true), HeartbeatIntervalSeconds: trans.Ptr(uint32(15)), PollIntervalSeconds: trans.Ptr(uint32(1)), RequestTimeoutMs: trans.Ptr(uint32(5000)), Concurrency: trans.Ptr(uint32(4))}})
		require.NoError(t, e)
		token := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{byte(point.Id)}, 32))
		_, e = client.Client().MonitorInstallToken.Create().SetPointID(point.Id).SetTokenHash(biz.InstallTokenHash(token)).SetExpiresAt(time.Now().Add(time.Hour)).SetBindingJSON([]byte(`{"version":"1.0.0-test-only"}`)).Save(t.Context())
		require.NoError(t, e)
		// Valid URL-safe 32-byte tokens are unique, and never enter assertion output.
		request := &wire.RegisterRequest{InstallToken: token, InstallationId: uuid.NewString(), RegistrationRequestId: uuid.NewString(), Credential: bytes.Repeat([]byte{0x65}, 32), Hostname: "FAKE_M405_HTTP", Os: "linux", Arch: "amd64", MonitorVersion: "1.0.0-test-only", Capabilities: []string{"monitor-v1"}}
		raw, e := monitorproto.Encode(request)
		require.NoError(t, e)
		return point.Id, request, raw
	}
	id, register, raw := makeRegister("FAKE_M405_A")
	call := func(r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	fresh := func(method, path string, body []byte) *http.Request {
		r := httptest.NewRequest(method, "https://monitor.test"+path, bytes.NewReader(body))
		r.TLS = &tls.ConnectionState{}
		return r
	}
	signed := func(method, path string, body []byte) *http.Request {
		r := fresh(method, path, body)
		nonce, e := monitorproto.NewNonce()
		require.NoError(t, e)
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		signature, e := monitorproto.Sign(monitorproto.Request{Method: method, Path: r.URL.EscapedPath(), PointID: id, Timestamp: stamp, Nonce: nonce, Body: body}, register.Credential)
		require.NoError(t, e)
		r.Header.Set(monitorproto.HeaderPointID, strconv.FormatUint(id, 10))
		r.Header.Set(monitorproto.HeaderTimestamp, stamp)
		r.Header.Set(monitorproto.HeaderNonce, nonce)
		r.Header.Set(monitorproto.HeaderSignature, signature)
		return r
	}
	require.Equal(t, 200, call(fresh("POST", "/monitor/v1/register", raw)).Code)
	hb, e := monitorproto.Encode(&wire.HeartbeatRequest{MonitorVersion: register.MonitorVersion, Capabilities: register.Capabilities})
	require.NoError(t, e)
	request := signed("POST", "/monitor/v1/heartbeat", hb)
	response := call(request.Clone(t.Context()))
	require.Equal(t, 200, response.Code)
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	replay := request.Clone(t.Context())
	replay.Body = io.NopCloser(bytes.NewReader(hb))
	require.Equal(t, 401, call(replay).Code, "same nonce cannot be replayed")
	for _, tc := range []struct {
		name  string
		alter func(*http.Request)
	}{
		{"portal token", func(r *http.Request) { r.Header.Set("Authorization", "Bearer FAKE_M405_PORTAL") }},
		{"node identity", func(r *http.Request) { r.Header.Set("X-Node-Id", strconv.FormatUint(id, 10)) }},
		{"different point", func(r *http.Request) { r.Header.Set(monitorproto.HeaderPointID, strconv.FormatUint(id+100, 10)) }},
		{"duplicate header", func(r *http.Request) { r.Header.Add(monitorproto.HeaderPointID, strconv.FormatUint(id, 10)) }},
		{"malformed identity", func(r *http.Request) { r.Header.Set(monitorproto.HeaderPointID, "01") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := signed("POST", "/monitor/v1/heartbeat", hb)
			tc.alter(r)
			require.Contains(t, []int{400, 401, 404}, call(r).Code)
		})
	}
	r := signed("POST", "/monitor/v1/heartbeat", []byte(`{"monitor_version":"fake","capabilities":["monitor-v1"],"node_id":"1"}`))
	require.Equal(t, 400, call(r).Code)
	r = signed("GET", "/monitor/v1/targets", nil)
	r.URL.RawQuery = "point_id=1"
	require.Equal(t, 400, call(r).Code)
	r = signed("POST", "/monitor/v1/heartbeat", hb)
	r.TLS = nil
	require.Equal(t, 400, call(r).Code)
	r = signed("POST", "/monitor/v1/heartbeat", hb)
	r.Header.Set("X-Signature", strings.Repeat("0", 64))
	require.Equal(t, 401, call(r).Code)
	require.Equal(t, 404, call(fresh("GET", "/api/admin/v1/monitor-points", nil)).Code)
	_, _, unconsumed := makeRegister("FAKE_M405_B")
	attempt, e := agent.agents.Store.License.Begin(t.Context())
	require.NoError(t, e)
	require.NoError(t, agent.agents.Store.License.Accept(t.Context(), attempt, "check", licenseproto.SignedGrant{}, &licenseclient.Failure{Reason: "SUSPENDED"}))
	clear(attempt.Credential)
	require.Equal(t, 200, call(signed("POST", "/monitor/v1/heartbeat", hb)).Code)
	require.Equal(t, 200, call(signed("GET", "/monitor/v1/targets", nil)).Code)
	require.Equal(t, 200, call(fresh("POST", "/monitor/v1/register", raw)).Code, "exact consumed receipt retry changes no credential or inventory")
	require.Equal(t, 403, call(fresh("POST", "/monitor/v1/register", unconsumed)).Code, "read-only never admits new registration")
	cacheServer.Close()
	require.Equal(t, 503, call(signed("POST", "/monitor/v1/heartbeat", hb)).Code, "nonce cache outage closes ingress without masquerading as a probe failure")
}

// R-AUTH-06/R-LIC-05: every actual BFF route is private and has the narrow reviewed scope.
func TestM405MonitorManagementRouteBoundaries(t *testing.T) {
	r, e := NewRouteRegistry("/events")
	require.NoError(t, e)
	count := 0
	for _, v := range r.Routes() {
		if !strings.Contains(v.Operation, ".Monitor") {
			continue
		}
		count++
		require.Equal(t, routepolicy.PortalAdmin, v.Portal)
		require.False(t, v.Public)
		if v.Method == "GET" {
			require.Equal(t, "cdn:monitor:view", v.Permission)
			require.Equal(t, routepolicy.LicenseRead, v.License)
		} else {
			permission := "cdn:monitor:manage"
			if strings.Contains(v.Operation, "MonitorSettingsService") {
				permission = "cdn:settings:manage"
			}
			require.Equal(t, permission, v.Permission)
			require.Equal(t, routepolicy.LicenseBusiness, v.License)
		}
	}
	require.Equal(t, 25, count)
}

type m405WriteFailure struct{ header http.Header }

func (w *m405WriteFailure) Header() http.Header { return w.header }
func (*m405WriteFailure) WriteHeader(int)       {}
func (*m405WriteFailure) Write([]byte) (int, error) {
	return 0, errors.New("FAKE_M405_CLIENT_DISCONNECTED")
}
func TestM405MonitorInstallerWriteFailureIsReported(t *testing.T) {
	reported := false
	s := &service.MonitorControlService{Report: func(error) { reported = true }}
	h, _, e := communicationRoutes(nil, false, s)
	require.NoError(t, e)
	r := httptest.NewRequest("GET", "https://monitor.test/monitor/install.sh", nil)
	r.TLS = &tls.ConnectionState{}
	h.ServeHTTP(&m405WriteFailure{header: http.Header{}}, r)
	require.True(t, reported)
}
