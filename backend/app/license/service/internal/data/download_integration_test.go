//go:build integration

package data

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/cmd/server/assets"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent/account"
	"cdn-go/app/license/service/internal/data/ent/activationcode"
	"cdn-go/app/license/service/internal/data/ent/binding"
	"cdn-go/app/license/service/internal/data/ent/downloadtoken"
	"cdn-go/app/license/service/internal/data/ent/license"
	"cdn-go/app/license/service/internal/data/ent/permission"
	"cdn-go/app/license/service/internal/data/ent/role"
	"cdn-go/app/license/service/internal/data/ent/rolepermission"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/routepolicy"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/captcha"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	blog "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/encoding/protojson"
)

// M1-07/U-010/U-018: real DB, TLS, auth/RBAC, multipart, file bytes and instance HMAC.
func TestM107Downloads(t *testing.T) {
	ctx, db, d := modelDatabase(t)
	applyModels(t, ctx, db)
	clock := time.Now().UTC().Truncate(time.Second)
	now := func() time.Time { return clock }
	registry, err := server.FullRouteRegistry()
	require.NoError(t, err)
	admin := NewAdminRepo(d)
	previousRegistry, err := server.FullRouteRegistry(false)
	require.NoError(t, err)
	sellerKey, err := admin.Initialize(ctx, previousRegistry, filepath.Join(t.TempDir(), "test-only-initial.txt"))
	require.NoError(t, err)
	require.NoError(t, admin.InitializeStore(ctx, registry))
	exists, err := d.Client.Permission.Query().Where(permission.CodeEQ("cdn:license_release:upload")).Exist(ctx)
	require.NoError(t, err)
	require.False(t, exists, "M1-07 upgrade must actually introduce the release permission")
	require.NoError(t, admin.InitializeReleases(ctx, registry))
	point, err := d.Client.Permission.Query().Where(permission.CodeEQ("cdn:license_release:upload")).Only(ctx)
	require.NoError(t, err)
	rootRole, err := d.Client.Role.Query().Where(role.CodeEQ("super_admin")).Only(ctx)
	require.NoError(t, err)
	_, err = d.Client.RolePermission.Delete().Where(rolepermission.RoleIDEQ(rootRole.ID), rolepermission.PermissionIDEQ(point.ID)).Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, admin.InitializeReleases(ctx, registry))
	exists, err = d.Client.RolePermission.Query().Where(rolepermission.RoleIDEQ(rootRole.ID), rolepermission.PermissionIDEQ(point.ID)).Exist(ctx)
	require.NoError(t, err)
	require.False(t, exists, "a later startup must not restore a revoked release grant")
	require.NoError(t, d.Client.RolePermission.Create().SetRoleID(rootRole.ID).SetPermissionID(point.ID).Exec(ctx))
	require.NoError(t, admin.SyncBindings(ctx, registry, assets.OpenAPI))
	require.NoError(t, admin.SyncMenus(ctx))
	redis := clientRedis(t, ctx)
	cache := NewSessionRepo(redis)
	seller, err := d.Client.Account.Query().Where(account.UsernameEQ("admin")).Only(ctx)
	require.NoError(t, err)
	secret, err := d.secrets.Encrypt(biz.SecretRef{Purpose: biz.AccountTOTP, ID: seller.ID}, []byte("TEST ONLY unused seed"))
	require.NoError(t, err)
	require.NoError(t, d.Client.Account.UpdateOneID(seller.ID).SetMustChangePassword(false).SetTotpCiphertext(secret).Exec(ctx))
	tokens, err := auth.NewTokens(sellerKey, cache, now)
	require.NoError(t, err)
	sellerToken, err := tokens.Issue(ctx, seller.ID, seller.Revision)
	require.NoError(t, err)
	noperm, err := d.Client.Account.Create().SetKind(account.KindSELLER).SetUsername("test-only-no-permission").SetPasswordHash("TEST ONLY login disabled").SetMustChangePassword(false).SetTotpCiphertext(secret).Save(ctx)
	require.NoError(t, err)
	noneToken, err := tokens.Issue(ctx, noperm.ID, noperm.Revision)
	require.NoError(t, err)
	storeRepo := NewStoreRepo(d)
	storeKey, err := storeRepo.StoreSessionKey(ctx)
	require.NoError(t, err)
	storeTokens, err := auth.NewStoreTokens(storeKey, cache, now)
	require.NoError(t, err)
	buyer, err := d.Client.Role.Query().Where(role.CodeEQ(storeCustomerRole)).Only(ctx)
	require.NoError(t, err)
	person, err := d.Client.Account.Create().SetKind(account.KindSTORE).SetUsername("test-only-download@example.invalid").SetPasswordHash("TEST ONLY login disabled").SetMustChangePassword(false).Save(ctx)
	require.NoError(t, err)
	customer, err := d.Client.Customer.Create().SetName("TEST ONLY download customer").Save(ctx)
	require.NoError(t, err)
	require.NoError(t, d.Client.StoreAccount.Create().SetAccountID(person.ID).SetCustomerID(customer.ID).SetEmail(person.Username).SetEmailVerifiedAt(clock).Exec(ctx))
	require.NoError(t, d.Client.AccountRole.Create().SetAccountID(person.ID).SetRoleID(buyer.ID).Exec(ctx))
	userToken, err := storeTokens.Issue(ctx, person.ID, person.Revision)
	require.NoError(t, err)
	storeNone, err := d.Client.Account.Create().SetKind(account.KindSTORE).SetUsername("test-only-no-permission@example.invalid").SetPasswordHash("TEST ONLY login disabled").SetMustChangePassword(false).Save(ctx)
	require.NoError(t, err)
	storeNoneCustomer, err := d.Client.Customer.Create().SetName("TEST ONLY no permission").Save(ctx)
	require.NoError(t, err)
	require.NoError(t, d.Client.StoreAccount.Create().SetAccountID(storeNone.ID).SetCustomerID(storeNoneCustomer.ID).SetEmail(storeNone.Username).SetEmailVerifiedAt(clock).Exec(ctx))
	storeNoneToken, err := storeTokens.Issue(ctx, storeNone.ID, storeNone.Revision)
	require.NoError(t, err)
	releaseSeed := sha256.Sum256([]byte("TEST ONLY M1-07 release signing"))
	releaseKey := ed25519.NewKeyFromSeed(releaseSeed[:])
	repo := NewReleaseRepo(d)
	storage, err := NewReleaseStorage(t.TempDir(), 1<<20)
	require.NoError(t, err)
	defer func() { require.NoError(t, storage.Close()) }()
	releases := &biz.Releases{Repo: repo, Storage: storage, Key: releaseKey.Public().(ed25519.PublicKey)}
	downloads := &biz.Downloads{Releases: releases, Repo: repo, Now: now, TTL: 15 * time.Minute}
	grantSeed := sha256.Sum256([]byte("TEST ONLY M1-07 grant signing"))
	grantKey := ed25519.NewKeyFromSeed(grantSeed[:])
	client := biz.NewClient(NewClientRepo(d), func(g licenseproto.Grant) (licenseproto.SignedGrant, error) {
		return licenseproto.SignGrant(g, grantKey)
	}, NewNonceRepo(redis), now)
	cfg := &conf.Bootstrap{Server: &conf.Server{Rest: &conf.Server_REST{Addr: "127.0.0.1:0", Network: "tcp"}}, Authz: &conf.Authorization{Type: "casbin"}}
	appctx := bootstrap.NewContextWithParam(ctx, nil, cfg, blog.NopLogger())
	enforcer, err := authorizer.NewAuthorizer(appctx, admin)
	require.NoError(t, err)
	defer enforcer.Close()
	require.NoError(t, enforcer.ResetPolicies(ctx))
	options := server.ClientOptions{Service: service.NewClientService(client, nil), Seller: &service.SellerServices{Repo: admin, Auth: biz.NewSellerAuth(admin, cache, tokens, captcha.NewCaptcha(redis), now), Authorizer: enforcer}, Store: &service.StoreServices{Repo: storeRepo, Auth: biz.NewStoreAuth(storeRepo, cache, storeTokens, now), Authorizer: enforcer}, Releases: &service.ReleaseServices{Releases: releases, Downloads: downloads, UploadLimit: 1 << 20}}
	options.Source, err = server.NewSourceIPPolicy([]string{"127.0.0.1/32"})
	require.NoError(t, err)
	portal := fstest.MapFS{"web/license/index.html": {Data: []byte("<!doctype html>test-only license")}}
	srv, err := server.NewRestServer(appctx, service.NewHealthService(), portal, options)
	require.NoError(t, err)
	tls := httptest.NewTLSServer(srv)
	defer tls.Close()
	send := func(method, path, token, ip, contentType string, body io.Reader, headers map[string]string) (int, []byte, http.Header) {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, method, tls.URL+path, body)
		require.NoError(t, err)
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		if ip != "" {
			request.Header.Set("X-Forwarded-For", ip)
		}
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		for k, v := range headers {
			request.Header.Set(k, v)
		}
		response, err := tls.Client().Do(request)
		require.NoError(t, err)
		defer func() { require.NoError(t, response.Body.Close()) }()
		raw, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response.StatusCode, raw, response.Header
	}
	files := testReleaseFiles{"install-master.sh": "# TEST ONLY; no installation\n", "test-only-master.tar.gz": "TEST ONLY; not a distributable archive\n"}
	m := testManifest(files)
	upload := func(manifest licenseproto.ReleaseManifest, content testReleaseFiles) (*bytes.Buffer, string) {
		t.Helper()
		signed, err := licenseproto.SignRelease(manifest, releaseKey)
		require.NoError(t, err)
		raw, err := json.Marshal(signed)
		require.NoError(t, err)
		body := new(bytes.Buffer)
		w := multipart.NewWriter(body)
		require.NoError(t, w.WriteField("manifest", string(raw)))
		for name, value := range content {
			part, err := w.CreateFormFile("files", name)
			require.NoError(t, err)
			_, err = part.Write([]byte(value))
			require.NoError(t, err)
		}
		require.NoError(t, w.Close())
		return body, w.FormDataContentType()
	}
	var releaseID uint64
	t.Run("auth before multipart and full registry negative coverage", func(t *testing.T) {
		for _, token := range []string{"", noneToken, userToken} {
			body := &neverReadBody{t: t}
			req := httptest.NewRequest("POST", "https://test.invalid/license/admin/v1/releases/upload", body)
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			req.Header.Set("Content-Type", "multipart/form-data; boundary=test-only")
			response := httptest.NewRecorder()
			srv.ServeHTTP(response, req)
			require.Contains(t, []int{401, 403}, response.Code)
		}
		for _, r := range registry.Routes() {
			if r.Public || (r.Portal != routepolicy.PortalAdmin && r.Portal != routepolicy.PortalUser) {
				continue
			}
			path := strings.ReplaceAll(r.Path, "{id}", "1")
			withoutPermission := noneToken
			if r.Portal == routepolicy.PortalUser {
				withoutPermission = storeNoneToken
			}
			for _, tok := range []string{"", withoutPermission} {
				status, _, _ := send(r.Method, path, tok, "", "", strings.NewReader("invalid multipart or json"), nil)
				if tok == "" {
					require.Contains(t, []int{401, 403}, status, path)
				} else {
					require.Equal(t, 403, status, path)
				}
			}
		}
	})
	t.Run("signed immutable upload rejects bad files stable and audit failure atomically", func(t *testing.T) {
		bad := testReleaseFiles{"install-master.sh": files["install-master.sh"], "test-only-master.tar.gz": "tampered"}
		body, ct := upload(m, bad)
		status, _, _ := send("POST", "/license/admin/v1/releases/upload", sellerToken, "", ct, body, nil)
		require.Equal(t, 400, status)
		stable := m
		stable.Channel = "stable"
		body, ct = upload(stable, files)
		status, _, _ = send("POST", "/license/admin/v1/releases/upload", sellerToken, "", ct, body, nil)
		require.Equal(t, 409, status)
		_, err = db.ExecContext(ctx, `CREATE FUNCTION lic_test_release_audit_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='release:upload' THEN RAISE EXCEPTION 'TEST ONLY release audit failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER lic_test_release_audit_fail BEFORE INSERT ON lic_change_logs FOR EACH ROW EXECUTE FUNCTION lic_test_release_audit_fail()`)
		require.NoError(t, err)
		body, ct = upload(m, files)
		status, _, _ = send("POST", "/license/admin/v1/releases/upload", sellerToken, "", ct, body, nil)
		require.Equal(t, 503, status)
		count, err := d.Client.Release.Query().Count(ctx)
		require.NoError(t, err)
		require.Zero(t, count)
		_, err = db.ExecContext(ctx, `DROP TRIGGER lic_test_release_audit_fail ON lic_change_logs; DROP FUNCTION lic_test_release_audit_fail()`)
		require.NoError(t, err)
		body, ct = upload(m, files)
		status, raw, _ := send("POST", "/license/admin/v1/releases/upload", sellerToken, "", ct, body, nil)
		require.Equal(t, 200, status, string(raw))
		var release pb.Release
		require.NoError(t, protojson.Unmarshal(raw, &release))
		releaseID = release.Id
		body, ct = upload(m, files)
		status, _, _ = send("POST", "/license/admin/v1/releases/upload", sellerToken, "", ct, body, nil)
		require.Equal(t, 409, status)
		status, raw, _ = send("GET", "/license/store/v1/releases", userToken, "", "", nil, nil)
		require.Equal(t, 200, status, string(raw))
		require.Contains(t, string(raw), "test-only-master.tar.gz")
		require.NotContains(t, string(raw), "storagePath")
	})
	base := "/license/download/v1/releases/" + strconv.FormatUint(releaseID, 10) + "/files/"
	manifestPath := "/license/client/v1/releases/" + strconv.FormatUint(releaseID, 10) + "/manifest"
	template, err := d.Client.Template.Create().SetName("TEST ONLY downloads").SetDurationDays(30).SetNodeLimit(5).Save(ctx)
	require.NoError(t, err)
	l, err := d.Client.License.Create().SetCustomerID(customer.ID).SetTemplateID(template.ID).SetDurationDays(30).SetNodeLimit(5).Save(ctx)
	require.NoError(t, err)
	code := "TESTONLYM107DOWNLOAD0001"
	a, err := d.Client.ActivationCode.Create().SetLicenseID(l.ID).SetGeneration(1).SetPurpose(activationcode.PurposeINITIAL).SetCodeHash(testDigest(code)).SetExpiresAt(clock.Add(time.Hour)).Save(ctx)
	require.NoError(t, err)
	var downloadToken string
	t.Run("U-010 token scope expiry revocation consumption Range and header-only", func(t *testing.T) {
		status, raw, h := send("GET", base+"install-master.sh", "", "", "", nil, nil)
		require.Equal(t, 200, status)
		require.Equal(t, files["install-master.sh"], string(raw))
		require.Equal(t, "no-store", h.Get("Cache-Control"))
		for _, token := range []string{"", sellerToken, userToken} {
			status, _, _ = send("GET", base+"test-only-master.tar.gz", token, "", "", nil, nil)
			require.Equal(t, 403, status)
			status, _, _ = send("GET", manifestPath, token, "", "", nil, nil)
			require.Equal(t, 403, status)
			// M9-02: listing needs a bound source IP; no token or session grants it.
			status, _, _ = send("GET", "/license/client/v1/releases", token, "", "", nil, nil)
			require.Equal(t, 403, status)
		}
		status, _, _ = send("GET", base+"test-only-master.tar.gz?token=test-only", "", "", "", nil, nil)
		require.Equal(t, 400, status)
		for _, headers := range []map[string]string{{"Cookie": "Authorization=TEST-ONLY"}, {"X-Real-IP": "192.0.2.1"}} {
			status, _, _ = send("GET", base+"test-only-master.tar.gz", "", "", "", nil, headers)
			require.Equal(t, 403, status)
		}
		exchange := func() string {
			t.Helper()
			payload, _ := json.Marshal(&pb.DownloadTokenRequest{ReleaseId: releaseID, ActivationCode: "TESTON-LYM107-DOWNLO-AD0001"})
			status, raw, h := send("POST", "/license/client/v1/download-token", "", "", "application/json", bytes.NewReader(payload), nil)
			require.Equal(t, 200, status, string(raw))
			require.Equal(t, "no-store", h.Get("Cache-Control"))
			var v pb.DownloadTokenResponse
			require.NoError(t, protojson.Unmarshal(raw, &v))
			require.WithinDuration(t, clock.Add(15*time.Minute), v.ExpiresAt.AsTime(), time.Second)
			return v.Token
		}
		downloadToken = exchange()
		stored, err := d.Client.DownloadToken.Query().Only(ctx)
		require.NoError(t, err)
		require.True(t, stored.TokenHash != downloadToken)
		require.Equal(t, testDigest(downloadToken), stored.TokenHash)
		status, raw, h = send("GET", base+"test-only-master.tar.gz", downloadToken, "", "", nil, map[string]string{"Range": "bytes=5-8"})
		require.Equal(t, 206, status)
		require.Equal(t, files["test-only-master.tar.gz"][5:9], string(raw))
		require.Contains(t, h.Get("Content-Range"), "bytes 5-8/")
		status, raw, h = send("HEAD", base+"test-only-master.tar.gz", downloadToken, "", "", nil, nil)
		require.Equal(t, 200, status)
		require.Empty(t, raw)
		require.Equal(t, strconv.Itoa(len(files["test-only-master.tar.gz"])), h.Get("Content-Length"))
		status, _, _ = send("GET", manifestPath, downloadToken, "", "", nil, nil)
		require.Equal(t, 200, status)
		status, _, _ = send("GET", base+"missing.tar.gz", downloadToken, "", "", nil, nil)
		require.Equal(t, 404, status)
		status, _, _ = send("GET", base+"test-only-master.tar.gz", downloadToken, "", "", nil, map[string]string{"Range": "bytes=999999-"})
		require.Equal(t, 416, status)
		status, _, _ = send("GET", strings.Replace(base, "/"+strconv.FormatUint(releaseID, 10)+"/", "/99999/", 1)+"test-only-master.tar.gz", downloadToken, "", "", nil, nil)
		require.Equal(t, 403, status)
		clock = clock.Add(15 * time.Minute)
		status, _, _ = send("GET", base+"test-only-master.tar.gz", downloadToken, "", "", nil, nil)
		require.Equal(t, 403, status)
		downloadToken = exchange()
		require.NoError(t, d.Client.ActivationCode.UpdateOneID(a.ID).SetRevokedAt(clock).Exec(ctx))
		status, _, _ = send("GET", base+"test-only-master.tar.gz", downloadToken, "", "", nil, nil)
		require.Equal(t, 403, status)
		require.NoError(t, d.Client.ActivationCode.UpdateOneID(a.ID).ClearRevokedAt().Exec(ctx))
		// U-010: suspend/resume does not revive a token, and failed suspension revokes nothing.
		licenseAdmin := biz.NewLicenseAdmin(admin, now)
		before, err := d.Client.License.Get(ctx, l.ID)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `CREATE FUNCTION lic_test_suspend_audit_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='license:suspend' THEN RAISE EXCEPTION 'TEST ONLY suspend audit failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER lic_test_suspend_audit_fail BEFORE INSERT ON lic_change_logs FOR EACH ROW EXECUTE FUNCTION lic_test_suspend_audit_fail()`)
		require.NoError(t, err)
		_, err = licenseAdmin.Action(ctx, seller.ID, "suspend", &pb.LicenseActionRequest{Id: l.ID, Revision: before.Revision, Reason: "TEST ONLY rollback"})
		require.Error(t, err)
		status, _, _ = send("GET", base+"test-only-master.tar.gz", downloadToken, "", "", nil, nil)
		require.Equal(t, 200, status)
		_, err = db.ExecContext(ctx, `DROP TRIGGER lic_test_suspend_audit_fail ON lic_change_logs; DROP FUNCTION lic_test_suspend_audit_fail()`)
		require.NoError(t, err)
		paused, err := licenseAdmin.Action(ctx, seller.ID, "suspend", &pb.LicenseActionRequest{Id: l.ID, Revision: before.Revision, Reason: "TEST ONLY pause"})
		require.NoError(t, err)
		_, err = licenseAdmin.Action(ctx, seller.ID, "resume", &pb.LicenseActionRequest{Id: l.ID, Revision: paused.Revision, Reason: "TEST ONLY resume"})
		require.NoError(t, err)
		status, _, _ = send("GET", base+"test-only-master.tar.gz", downloadToken, "", "", nil, nil)
		require.Equal(t, 403, status, "resuming must not revive old tokens")
		oldToken, err := d.Client.DownloadToken.Query().Where(downloadtoken.TokenHashEQ(testDigest(downloadToken))).Only(ctx)
		require.NoError(t, err)
		require.NotNil(t, oldToken.RevokedAt)
		downloadToken = exchange()
		for _, state := range []license.Status{license.StatusSUSPENDED, license.StatusREVOKED} {
			require.NoError(t, d.Client.License.UpdateOneID(l.ID).SetStatus(state).Exec(ctx))
			status, _, _ = send("GET", base+"test-only-master.tar.gz", downloadToken, "", "", nil, nil)
			require.Equal(t, 403, status)
		}
		require.NoError(t, d.Client.License.UpdateOneID(l.ID).SetStatus(license.StatusACTIVE).Exec(ctx))
	})
	key := sha256.Sum256([]byte("TEST ONLY M1-07 instance credential"))
	in := biz.ActivateInput{Code: code, Deployment: "12345678-1234-4234-8234-123456789abc", MachineCode: testDigest("TEST ONLY M1-07 machine"), Credential: base64.RawURLEncoding.EncodeToString(key[:]), SourceIP: "192.0.2.1", Version: "test-only"}
	_, err = client.Activate(ctx, in)
	require.NoError(t, err)
	b, err := d.Client.Binding.Query().Where(binding.LicenseIDEQ(l.ID), binding.ReleasedAtIsNil()).Only(ctx)
	require.NoError(t, err)
	t.Run("U-018 pending target only download never confirms HMAC still required", func(t *testing.T) {
		status, _, _ := send("GET", base+"test-only-master.tar.gz", downloadToken, "", "", nil, nil)
		require.Equal(t, 403, status, "consuming activation immediately invalidates token")
		status, _, _ = send("GET", base+"test-only-master.tar.gz", "", "192.0.2.1", "", nil, nil)
		require.Equal(t, 200, status)
		// M9-02 / §14.5: the bound IP, and only it, lists signed releases.
		status, listing, header := send("GET", "/license/client/v1/releases", "", "192.0.2.1", "", nil, nil)
		require.Equal(t, 200, status, string(listing))
		require.Equal(t, "no-store", header.Get("Cache-Control"))
		var listed pb.ListReleaseResponse
		require.NoError(t, protojson.Unmarshal(listing, &listed))
		require.Len(t, listed.Items, 1)
		require.Equal(t, releaseID, listed.Items[0].Id)
		require.NotEmpty(t, listed.Items[0].SignedManifest)
		status, _, _ = send("GET", "/license/client/v1/releases", "", "192.0.2.9", "", nil, nil)
		require.Equal(t, 403, status)
		self, err := biz.NewSelfService(storeRepo, now)
		require.NoError(t, err)
		who := biz.StoreIdentity{AccountID: person.ID, CustomerID: customer.ID}
		for i, target := range []string{"192.0.2.2", "192.0.2.3", "192.0.2.1"} {
			_, err = self.ChangeIP(ctx, who, "test-only-m107-move-"+strconv.Itoa(i), &pb.ChangeLicenseIPRequest{Id: l.ID, TargetIp: target})
			require.NoError(t, err)
			for _, source := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"} {
				status, _, _ = send("GET", base+"test-only-master.tar.gz", "", source, "", nil, nil)
				want := 403
				if source == target {
					want = 200
				}
				require.Equal(t, want, status, source)
			}
			current, err := d.Client.Binding.Get(ctx, b.ID)
			require.NoError(t, err)
			require.Equal(t, in.SourceIP, current.BoundIP)
			require.Equal(t, target, *current.PendingIP)
			status, _, _ = send("POST", "/license/client/v1/check", "", target, "application/json", strings.NewReader(`{}`), nil)
			require.Equal(t, 401, status)
		}
		body, err := protojson.Marshal(&pb.CheckRequest{BindingGeneration: 1, MachineCode: in.MachineCode, MasterVersion: in.Version})
		require.NoError(t, err)
		request := licenseproto.RequestSignature{Method: "POST", Path: "/license/client/v1/check", Body: body, Deployment: in.Deployment, Timestamp: strconv.FormatInt(clock.Unix(), 10), Nonce: "00112233445566778899aabbccddeeff"}
		request.Signature, err = licenseproto.SignRequest(request, key[:])
		require.NoError(t, err)
		status, raw, _ := send("POST", request.Path, "", in.SourceIP, "application/json", bytes.NewReader(body), map[string]string{licenseproto.HeaderDeployment: request.Deployment, licenseproto.HeaderTimestamp: request.Timestamp, licenseproto.HeaderNonce: request.Nonce, licenseproto.HeaderSignature: request.Signature})
		require.Equal(t, 200, status, string(raw))
		current, err := d.Client.Binding.Get(ctx, b.ID)
		require.NoError(t, err)
		require.Nil(t, current.PendingIP)
		require.Equal(t, uint64(4), current.Generation)
		status, _, _ = send("GET", base+"test-only-master.tar.gz", "", in.SourceIP, "", nil, nil)
		require.Equal(t, 200, status)
		// A genuine untrusted peer cannot spoof a licensed IP through forwarding headers.
		options.Source, err = server.NewSourceIPPolicy(nil)
		require.NoError(t, err)
		isolated, err := server.NewRestServer(appctx, service.NewHealthService(), portal, options)
		require.NoError(t, err)
		req := httptest.NewRequest("GET", "https://test.invalid"+base+"test-only-master.tar.gz", nil)
		req.RemoteAddr = "198.51.100.99:1234"
		req.Header.Set("X-Forwarded-For", in.SourceIP)
		response := httptest.NewRecorder()
		isolated.ServeHTTP(response, req)
		require.Equal(t, 403, response.Code)
	})
	t.Run("bound IP expiry grace suspension revocation release and API method errors", func(t *testing.T) {
		for _, state := range []license.Status{license.StatusSUSPENDED, license.StatusREVOKED} {
			require.NoError(t, d.Client.License.UpdateOneID(l.ID).SetStatus(state).Exec(ctx))
			status, _, _ := send("GET", base+"test-only-master.tar.gz", "", in.SourceIP, "", nil, nil)
			require.Equal(t, 403, status)
		}
		end := clock.Add(-time.Hour)
		require.NoError(t, d.Client.License.UpdateOneID(l.ID).SetStatus(license.StatusACTIVE).SetValidFrom(end.Add(-time.Hour)).SetExpiresAt(end).Exec(ctx))
		status, _, _ := send("GET", base+"test-only-master.tar.gz", "", in.SourceIP, "", nil, nil)
		require.Equal(t, 200, status)
		clock = end.AddDate(0, 0, 7)
		status, _, _ = send("GET", base+"test-only-master.tar.gz", "", in.SourceIP, "", nil, nil)
		require.Equal(t, 403, status)
		require.NoError(t, d.Client.License.UpdateOneID(l.ID).SetExpiresAt(clock.Add(time.Hour)).Exec(ctx))
		require.NoError(t, d.Client.Binding.UpdateOneID(b.ID).SetReleasedAt(clock).ClearCredentialCiphertext().Exec(ctx))
		status, _, _ = send("GET", base+"test-only-master.tar.gz", "", in.SourceIP, "", nil, nil)
		require.Equal(t, 403, status)
		for _, tc := range []struct {
			method, path string
			status       int
		}{{"POST", base + "test-only-master.tar.gz", 405}, {"GET", "/license/client/v1/missing", 404}, {"GET", base + "missing.tar.gz", 403}, {"GET", base + "%2e%2e", 400}} {
			status, raw, _ := send(tc.method, tc.path, "", "", "", nil, nil)
			require.Equal(t, tc.status, status)
			require.NotContains(t, string(raw), "<!doctype")
		}
	})
	t.Run("metadata tampering and failed HTTP TLS deny", func(t *testing.T) {
		require.NoError(t, d.Client.Release.UpdateOneID(releaseID).SetVersion("0.0.1-tampered").Exec(ctx))
		status, _, _ := send("GET", base+"install-master.sh", "", "", "", nil, nil)
		require.Equal(t, 503, status)
		require.NoError(t, d.Client.Release.UpdateOneID(releaseID).SetVersion(m.Version).Exec(ctx))
		req := httptest.NewRequest("GET", "http://test.invalid"+base+"install-master.sh", nil)
		response := httptest.NewRecorder()
		srv.ServeHTTP(response, req)
		require.Equal(t, 403, response.Code)
		status, raw, _ := send("GET", base+"install-master.sh", "", "", "", nil, nil)
		require.Equal(t, 200, status)
		require.Equal(t, files["install-master.sh"], string(raw))
	})
}

type neverReadBody struct{ t *testing.T }

func (r *neverReadBody) Read([]byte) (int, error) {
	r.t.Fatal("M1-07 unauthorized multipart body was read")
	return 0, io.EOF
}
func (*neverReadBody) Close() error { return nil }
