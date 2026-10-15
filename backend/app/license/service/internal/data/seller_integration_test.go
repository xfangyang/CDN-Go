//go:build integration

package data

import (
	"bytes"
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/cmd/server/assets"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent/account"
	"cdn-go/app/license/service/internal/data/ent/activationcode"
	"cdn-go/app/license/service/internal/data/ent/binding"
	"cdn-go/app/license/service/internal/data/ent/changelog"
	"cdn-go/app/license/service/internal/data/ent/permission"
	"cdn-go/app/license/service/internal/data/ent/permissionapi"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/licenseproto"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/captcha"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	blog "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/durationpb"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

// M1-04/U-015/R-AUTH-02/05/06：真实 PostgreSQL、Redis 和 HTTPS；无测试旁路 API。
func TestM104SellerHTTPSAndTransactions(t *testing.T) {
	ctx, db, d := modelDatabase(t)
	applyModels(t, ctx, db)
	redisClient := clientRedis(t, ctx)
	repo := NewAdminRepo(d)
	registry, err := server.FullRouteRegistry(false)
	require.NoError(t, err)
	initial := filepath.Join(t.TempDir(), "test-only-initial-admin.txt")
	key, err := repo.Initialize(ctx, registry, initial)
	require.NoError(t, err)
	keyAgain, err := repo.Initialize(ctx, registry, initial)
	require.NoError(t, err)
	require.Equal(t, key, keyAgain)
	require.NoError(t, repo.SyncBindings(ctx, registry, assets.OpenAPI))
	require.NoError(t, repo.SyncMenus(ctx))
	clock := time.Date(2026, 10, 15, 1, 0, 0, 0, time.UTC)
	cache := NewSessionRepo(redisClient)
	tokens, err := auth.NewTokens(key, cache, func() time.Time { return clock })
	require.NoError(t, err)
	cap := captcha.NewCaptcha(redisClient, captcha.WithKeyPrefix("test-only-license-captcha"))
	cfg := &conf.Bootstrap{Server: &conf.Server{Rest: &conf.Server_REST{Network: "tcp", Addr: "127.0.0.1:0", Timeout: durationpb.New(10 * time.Second)}}, Authz: &conf.Authorization{Type: "casbin"}}
	appctx := bootstrap.NewContextWithParam(ctx, nil, cfg, blog.NopLogger())
	provider := &recoveringPolicyProvider{Provider: repo}
	enforcer, err := authorizer.NewAuthorizer(appctx, provider)
	require.NoError(t, err)
	defer enforcer.Close()
	require.NoError(t, enforcer.ResetPolicies(ctx))
	signingSeed := sha256.Sum256([]byte("TEST ONLY M1-04 signing"))
	signingKey := ed25519.NewKeyFromSeed(signingSeed[:])
	signer := func(g licenseproto.Grant) (licenseproto.SignedGrant, error) {
		return licenseproto.SignGrant(g, signingKey)
	}
	client := biz.NewClient(NewClientRepo(d), signer, NewNonceRepo(redisClient), func() time.Time { return clock })
	authbiz := biz.NewSellerAuth(repo, cache, tokens, cap, func() time.Time { return clock })
	adminbiz := biz.NewLicenseAdmin(repo, func() time.Time { return clock })
	services := &service.SellerServices{Report: func(err error) { t.Logf("internal operation diagnostic: %v", err) }, Repo: repo, Auth: authbiz, Licenses: adminbiz, Authorizer: enforcer, CaptchaClient: cap, SyncAPIs: func(c context.Context) error { return repo.SyncBindings(c, registry, assets.OpenAPI) }}
	rest, err := server.NewRestServer(appctx, service.NewHealthService(), fstest.MapFS{"web/license/index.html": {Data: []byte("test-only portal")}}, server.ClientOptions{Service: service.NewClientService(client, nil), Seller: services})
	require.NoError(t, err)
	tls := httptest.NewTLSServer(rest)
	defer tls.Close()
	send := func(method, path, token string, body any) (int, []byte) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, err = json.Marshal(body)
			require.NoError(t, err)
		}
		r, err := http.NewRequestWithContext(ctx, method, tls.URL+path, bytes.NewReader(raw))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := tls.Client().Do(r)
		require.NoError(t, err)
		defer func() { require.NoError(t, res.Body.Close()) }()
		out, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return res.StatusCode, out
	}
	t.Run("anonymous and no-permission every protected route", func(t *testing.T) {
		cipher, err := d.secrets.Encrypt(biz.SecretRef{Purpose: biz.AccountTOTP, ID: 9007199254740993}, []byte("TEST ONLY unused seed"))
		require.NoError(t, err)
		empty, err := d.Client.Account.Create().SetID(9007199254740993).SetKind(account.KindSELLER).SetUsername("test-only-no-permission").SetPasswordHash("TEST ONLY no-login-hash").SetTotpCiphertext(cipher).SetMustChangePassword(false).Save(ctx)
		require.NoError(t, err)
		token, err := tokens.Issue(ctx, empty.ID, empty.Revision)
		require.NoError(t, err)
		for _, route := range registry.Routes() {
			if route.Public {
				continue
			}
			path := strings.ReplaceAll(route.Path, "{id}", "42")
			status, _ := send(route.Method, path, "", nil)
			require.Contains(t, []int{401, 403}, status, route.Path)
			status, _ = send(route.Method, path, token, nil)
			require.Equal(t, 403, status, route.Path)
		}
		// A STORE identity signed with the seller key still cannot enter the seller portal.
		store, err := d.Client.Account.Create().SetKind(account.KindSTORE).SetUsername("test-only-store").SetPasswordHash("TEST ONLY no-login-hash").SetTotpCiphertext(cipher).SetMustChangePassword(false).Save(ctx)
		require.NoError(t, err)
		token, err = tokens.Issue(ctx, store.ID, store.Revision)
		require.NoError(t, err)
		status, _ := send("GET", "/license/admin/v1/overview", token, nil)
		require.Equal(t, 401, status)
	})
	var token string
	t.Run("real captcha password change and TOTP", func(t *testing.T) {
		status, raw := send("GET", "/license/admin/v1/auth/captcha", "", nil)
		require.Equal(t, 200, status)
		var captchaResponse pb.CaptchaResponse
		require.NoError(t, json.Unmarshal(raw, &captchaResponse))
		answer, err := redisClient.Get(ctx, "test-only-license-captcha:"+captchaResponse.Id).Result()
		require.NoError(t, err)
		password, err := os.ReadFile(initial)
		require.NoError(t, err)
		status, raw = send("POST", "/license/admin/v1/auth/login", "", map[string]any{"username": "admin", "password": strings.TrimSpace(string(password)), "captchaId": captchaResponse.Id, "captchaValue": answer})
		require.Equal(t, 200, status, string(raw))
		var response struct {
			Ticket, EnrollmentURI string
			MustChangePassword    bool
		}
		require.NoError(t, json.Unmarshal(raw, &response))
		require.True(t, response.MustChangePassword)
		require.NotEmpty(t, response.Ticket)
		status, _ = send("GET", "/license/admin/v1/overview", response.Ticket, nil)
		require.Equal(t, 401, status)
		enrollment, err := url.Parse(response.EnrollmentURI)
		require.NoError(t, err)
		code, err := totp.GenerateCode(enrollment.Query().Get("secret"), clock)
		require.NoError(t, err)
		status, raw = send("POST", "/license/admin/v1/auth/verify", "", map[string]any{"ticket": response.Ticket, "code": code, "newPassword": "TestOnly-Changed2!"})
		require.Equal(t, 200, status, string(raw))
		var result struct{ AccessToken string }
		require.NoError(t, json.Unmarshal(raw, &result))
		token = result.AccessToken
		require.NotEmpty(t, token)
		status, raw = send("GET", "/license/admin/v1/auth/me", token, nil)
		require.Equal(t, 200, status, string(raw))
		require.NotContains(t, string(raw), "password")
		require.NotContains(t, string(raw), "Ciphertext")
	})
	var created pb.License
	t.Run("CRUD snapshot list and rejected revision", func(t *testing.T) {
		status, raw := send("POST", "/license/admin/v1/customers", token, map[string]any{"data": map[string]any{"name": "test-only customer"}})
		require.Equal(t, 200, status, string(raw))
		var customer struct{ ID string }
		require.NoError(t, json.Unmarshal(raw, &customer))
		status, raw = send("POST", "/license/admin/v1/templates", token, map[string]any{"data": map[string]any{"name": "test-only template", "durationDays": 30, "nodeLimit": 5, "graceDays": 7, "offlineLeaseHours": 72, "enabled": true}})
		require.Equal(t, 200, status, string(raw))
		var template struct{ ID string }
		require.NoError(t, json.Unmarshal(raw, &template))
		status, raw = send("POST", "/license/admin/v1/licenses", token, map[string]any{"data": map[string]any{"customerId": customer.ID, "templateId": template.ID}})
		require.Equal(t, 200, status, string(raw))
		require.NoError(t, protojson.Unmarshal(raw, &created))
		require.Equal(t, int32(5), created.NodeLimit)
		require.Nil(t, created.ValidFrom)
		status, raw = send("GET", "/license/admin/v1/licenses?page=1&pageSize=10", token, nil)
		require.Equal(t, 200, status, string(raw))
		require.Contains(t, string(raw), "LICENSE_STATUS_ACTIVE")
		status, raw = send("GET", "/license/admin/v1/licenses?query="+url.QueryEscape(`{"status":"LICENSE_STATUS_ACTIVE"}`), token, nil)
		require.Equal(t, 200, status, string(raw))
		require.Contains(t, string(raw), "LICENSE_STATUS_ACTIVE")
		status, _ = send("GET", "/license/admin/v1/licenses?pageSize=101", token, nil)
		require.Equal(t, 400, status)
		status, _ = send("GET", "/license/admin/v1/licenses?query=%7B%22unknown%22%3A%22x%22%7D", token, nil)
		require.Equal(t, 400, status)
	})
	t.Run("U-015 terminal state and audit rollback", func(t *testing.T) {
		_, err := adminbiz.Action(ctx, 1, "suspend", &pb.LicenseActionRequest{Id: created.Id, Revision: 1, Reason: "test-only"})
		require.NoError(t, err)
		_, err = adminbiz.Action(ctx, 1, "extend", &pb.LicenseActionRequest{Id: created.Id, Revision: 2, Days: 5, Reason: "test-only"})
		require.NoError(t, err)
		out, err := adminbiz.Action(ctx, 1, "revoke", &pb.LicenseActionRequest{Id: created.Id, Revision: 3, Reason: "test-only"})
		require.NoError(t, err)
		require.Equal(t, pb.LicenseStatus_LICENSE_STATUS_REVOKED, out.Status)
		before, err := d.Client.License.Get(ctx, created.Id)
		require.NoError(t, err)
		count, err := d.Client.ChangeLog.Query().Where(changelog.LicenseIDEQ(created.Id)).Count(ctx)
		require.NoError(t, err)
		for _, action := range []string{"resume", "extend", "node-limit", "suspend", "revoke"} {
			r := &pb.LicenseActionRequest{Id: created.Id, Revision: 4, Reason: "test-only"}
			if action == "extend" {
				r.Days = 5
			}
			if action == "node-limit" {
				r.NodeLimit = 1
			}
			_, err = adminbiz.Action(ctx, 1, action, r)
			require.Error(t, err)
		}
		after, err := d.Client.License.Get(ctx, created.Id)
		require.NoError(t, err)
		beforeJSON, err := json.Marshal(before)
		require.NoError(t, err)
		afterJSON, err := json.Marshal(after)
		require.NoError(t, err)
		require.JSONEq(t, string(beforeJSON), string(afterJSON))
		next, err := d.Client.ChangeLog.Query().Where(changelog.LicenseIDEQ(created.Id)).Count(ctx)
		require.NoError(t, err)
		require.Equal(t, count, next)
		// PostgreSQL failure injection, scoped to this disposable database; production audit stays mandatory.
		_, err = db.ExecContext(ctx, `CREATE FUNCTION lic_test_fail_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test-only audit unavailable'; END $$; CREATE TRIGGER lic_test_fail_audit BEFORE INSERT ON lic_change_logs FOR EACH ROW EXECUTE FUNCTION lic_test_fail_audit()`)
		require.NoError(t, err)
		_, err = adminbiz.Create(ctx, 1, &pb.CreateLicenseRequest{Data: &pb.License{CustomerId: created.CustomerId, TemplateId: created.TemplateId}})
		require.Error(t, err)
		total, err := d.Client.License.Query().Count(ctx)
		require.NoError(t, err)
		require.Equal(t, 1, total)
		_, err = db.ExecContext(ctx, `DROP TRIGGER lic_test_fail_audit ON lic_change_logs; DROP FUNCTION lic_test_fail_audit()`)
		require.NoError(t, err)
	})
	t.Run("U-015 unbind revoked releases deployment and kills credentials", func(t *testing.T) {
		dep := "12345678-1234-4234-8234-123456789abc"
		secret := bytes.Repeat([]byte{0x55}, 32)
		// Establish a historical bound license, then revoke through the business action.
		a, err := d.Client.License.Create().SetCustomerID(created.CustomerId).SetTemplateID(created.TemplateId).SetDurationDays(30).SetNodeLimit(5).SetBindingGeneration(1).Save(ctx)
		require.NoError(t, err)
		sealed, err := d.secrets.Encrypt(biz.SecretRef{Purpose: biz.InstanceCredential, ID: 9007199254740994}, secret)
		require.NoError(t, err)
		bound, err := d.Client.Binding.Create().SetID(9007199254740994).SetLicenseID(a.ID).SetGeneration(1).SetDeploymentID(dep).SetBoundIP("192.0.2.1").SetCredentialHash(testDigest(string(secret))).SetCredentialCiphertext(sealed).Save(ctx)
		require.NoError(t, err)
		out, err := adminbiz.Action(ctx, 1, "revoke", &pb.LicenseActionRequest{Id: a.ID, Revision: 1, Reason: "test-only"})
		require.NoError(t, err)
		require.True(t, out.Bound)
		out, err = adminbiz.Action(ctx, 1, "unbind", &pb.LicenseActionRequest{Id: a.ID, Revision: 2, Reason: "test-only"})
		require.NoError(t, err)
		require.Equal(t, pb.LicenseStatus_LICENSE_STATUS_REVOKED, out.Status)
		require.False(t, out.Bound)
		historical, err := d.Client.Binding.Get(ctx, bound.ID)
		require.NoError(t, err)
		require.NotNil(t, historical.ReleasedAt)
		require.Nil(t, historical.CredentialCiphertext)
		replacement, err := d.Client.License.Create().SetCustomerID(created.CustomerId).SetTemplateID(created.TemplateId).SetDurationDays(30).SetNodeLimit(5).Save(ctx)
		require.NoError(t, err)
		code := "TESTONLY" + strings.Repeat("A", 16)
		_, err = d.Client.ActivationCode.Create().SetLicenseID(replacement.ID).SetPurpose(activationcode.PurposeINITIAL).SetGeneration(1).SetCodeHash(testDigest(code)).SetExpiresAt(clock.Add(time.Hour)).Save(ctx)
		require.NoError(t, err)
		_, err = client.Activate(ctx, biz.ActivateInput{Code: code, Deployment: dep, MachineCode: testDigest("TEST ONLY machine"), Credential: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x66}, 32)), Version: "test-only", SourceIP: "192.0.2.1"})
		require.NoError(t, err)
		bindings, err := d.Client.Binding.Query().Where(binding.DeploymentIDEQ(dep), binding.ReleasedAtIsNil()).All(ctx)
		require.NoError(t, err)
		require.Len(t, bindings, 1)
		require.Equal(t, replacement.ID, bindings[0].LicenseID)
	})
	t.Run("registry is sole binding source and missing code fails", func(t *testing.T) {
		point, err := d.Client.Permission.Query().Where(permission.CodeEQ("cdn:license_customer:read")).Only(ctx)
		require.NoError(t, err)
		require.NoError(t, point.Update().SetCode("test-only-missing-registered-code").Exec(ctx))
		require.Error(t, repo.SyncBindings(ctx, registry, assets.OpenAPI))
		require.NoError(t, point.Update().SetCode("cdn:license_customer:read").Exec(ctx))
		extra, err := d.Client.API.Create().SetMethod("GET").SetPath("/test-only-unregistered").SetOperation("test-only").SetPortal("admin").Save(ctx)
		require.NoError(t, err)
		require.NoError(t, d.Client.PermissionAPI.Create().SetPermissionID(point.ID).SetAPIID(extra.ID).Exec(ctx))
		require.NoError(t, repo.SyncBindings(ctx, registry, assets.OpenAPI))
		n, err := d.Client.PermissionAPI.Query().Where(permissionapi.APIIDEQ(extra.ID)).Count(ctx)
		require.NoError(t, err)
		require.Zero(t, n)
	})
	t.Run("policy reload detaches cancellation and recovers after 503", func(t *testing.T) {
		detached, cancel := context.WithCancel(ctx)
		cancel()
		require.NoError(t, enforcer.ResetPolicies(detached))
		provider.fail.Store(true)
		require.Error(t, enforcer.ResetPolicies(detached))
		status, raw := send("GET", "/license/admin/v1/overview", token, nil)
		require.Equal(t, 503, status)
		require.Contains(t, string(raw), "AUTHZ_UNAVAILABLE")
		provider.fail.Store(false)
		require.Eventually(t, func() bool { status, _ := send("GET", "/license/admin/v1/overview", token, nil); return status == 200 }, 5*time.Second, 100*time.Millisecond)
	})

}

type recoveringPolicyProvider struct {
	authorizer.Provider
	fail atomic.Bool
}

func (p *recoveringPolicyProvider) ProvidePolicies(ctx context.Context) (authorizer.PermissionDataMap, error) {
	if p.fail.Load() {
		return nil, fmt.Errorf("test-only-policy-unavailable")
	}
	return p.Provider.ProvidePolicies(ctx)
}
