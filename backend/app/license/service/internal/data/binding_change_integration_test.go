//go:build integration

package data

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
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
	"cdn-go/app/license/service/internal/data/ent/changelog"
	"cdn-go/app/license/service/internal/data/ent/license"
	"cdn-go/app/license/service/internal/data/ent/role"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/idempotency"
	"cdn-go/pkg/licenseproto"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/captcha"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	blog "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// R-LIC-07/08/U-009/U-014/U-017: actual PostgreSQL locks/rollback, Redis, JWT, HTTPS and HMAC.
// 不用内存锁代替额度并发或事务；所有身份和实例材料仅用于本机隔离测试。
func TestM106BindingChanges(t *testing.T) {
	ctx, db, d := modelDatabase(t)
	applyModels(t, ctx, db)
	clock := time.Now().UTC().Truncate(time.Microsecond)
	now := func() time.Time { return clock }
	admin := NewAdminRepo(d)
	registry, err := server.FullRouteRegistry()
	require.NoError(t, err)
	sellerKey, err := admin.Initialize(ctx, registry, filepath.Join(t.TempDir(), "test-only-admin.txt"))
	require.NoError(t, err)
	require.NoError(t, admin.InitializeStore(ctx, registry))
	require.NoError(t, admin.SyncBindings(ctx, registry, assets.OpenAPI))
	repo := NewStoreRepo(d)
	redis := clientRedis(t, ctx)
	cache := NewSessionRepo(redis)
	storeKey, err := repo.StoreSessionKey(ctx)
	require.NoError(t, err)
	tokens, err := auth.NewStoreTokens(storeKey, cache, now)
	require.NoError(t, err)
	buyer, err := d.Client.Role.Query().Where(role.CodeEQ(storeCustomerRole)).Only(ctx)
	require.NoError(t, err)
	newCustomer := func(label string) (biz.StoreIdentity, string) {
		t.Helper()
		a, e := d.Client.Account.Create().SetKind(account.KindSTORE).SetUsername("test-only-" + label + "@example.invalid").SetPasswordHash("TEST ONLY disabled password login").SetMustChangePassword(false).Save(ctx)
		require.NoError(t, e)
		c, e := d.Client.Customer.Create().SetName("TEST ONLY " + label).Save(ctx)
		require.NoError(t, e)
		require.NoError(t, d.Client.StoreAccount.Create().SetAccountID(a.ID).SetCustomerID(c.ID).SetEmail(a.Username).SetEmailVerifiedAt(clock).Exec(ctx))
		require.NoError(t, d.Client.AccountRole.Create().SetAccountID(a.ID).SetRoleID(buyer.ID).Exec(ctx))
		token, e := tokens.Issue(ctx, a.ID, a.Revision)
		require.NoError(t, e)
		return biz.StoreIdentity{AccountID: a.ID, CustomerID: c.ID}, token
	}
	a, tokenA := newCustomer("move-a")
	b, tokenB := newCustomer("move-b")
	self, err := biz.NewSelfService(repo, now)
	require.NoError(t, err)
	template, err := d.Client.Template.Create().SetName("TEST ONLY self-service").SetDurationDays(90).SetNodeLimit(5).Save(ctx)
	require.NoError(t, err)
	signingSeed := sha256.Sum256([]byte("TEST ONLY M1-06 signing"))
	signing := ed25519.NewKeyFromSeed(signingSeed[:])
	client := biz.NewClient(NewClientRepo(d), func(g licenseproto.Grant) (licenseproto.SignedGrant, error) {
		return licenseproto.SignGrant(g, signing)
	}, NewNonceRepo(redis), now)
	serial := 0
	create := func(activated bool) (uint64, biz.ActivateInput) {
		t.Helper()
		serial++
		l, e := d.Client.License.Create().SetCustomerID(a.CustomerID).SetTemplateID(template.ID).SetDurationDays(90).SetNodeLimit(5).Save(ctx)
		require.NoError(t, e)
		code := fmt.Sprintf("TESTONLY%016d", serial)
		require.NoError(t, d.Client.ActivationCode.Create().SetLicenseID(l.ID).SetGeneration(1).SetPurpose(activationcode.PurposeINITIAL).SetCodeHash(testDigest(code)).SetExpiresAt(clock.Add(time.Hour)).Exec(ctx))
		key := sha256.Sum256([]byte("TEST ONLY M1-06 instance " + code))
		in := biz.ActivateInput{Code: code, Deployment: uuid.NewString(), MachineCode: testDigest("TEST ONLY M1-06 machine"), Credential: base64.RawURLEncoding.EncodeToString(key[:]), SourceIP: "192.0.2.1", Version: "test-only"}
		if activated {
			_, e = client.Activate(ctx, in)
			require.NoError(t, e)
		}
		return l.ID, in
	}
	change := func(id uint64, key, target string) (*pb.SelfServiceBinding, error) {
		return self.ChangeIP(ctx, a, key, &pb.ChangeLicenseIPRequest{Id: id, TargetIp: target})
	}
	get := func(id uint64) *pb.SelfServiceBinding {
		t.Helper()
		r, e := self.GetBinding(ctx, a, &pb.GetSelfServiceRequest{Id: id})
		require.NoError(t, e)
		return r
	}
	count := func(id uint64) int {
		t.Helper()
		n, e := d.Client.ChangeLog.Query().Where(changelog.LicenseIDEQ(id), changelog.ActorKindEQ(changelog.ActorKindSTORE)).Count(ctx)
		require.NoError(t, e)
		return n
	}
	seedUse := func(id uint64, action string, at time.Time, kind changelog.ActorKind) {
		t.Helper()
		require.NoError(t, d.Client.ChangeLog.Create().SetLicenseID(id).SetCustomerID(a.CustomerID).SetActorID(a.AccountID).SetActorKind(kind).SetAction(action).SetCreatedAt(at).SetUpdatedAt(at).Exec(ctx))
	}
	assertReason := func(err error, want string) {
		t.Helper()
		var business *kerrors.Error
		require.ErrorAs(t, err, &business)
		require.Equal(t, want, business.Reason)
	}

	// Only this isolated loopback test listener trusts its simulated reverse proxy.
	source, err := server.NewSourceIPPolicy([]string{"127.0.0.1/32"})
	require.NoError(t, err)
	cfg := &conf.Bootstrap{Server: &conf.Server{Rest: &conf.Server_REST{Network: "tcp", Addr: "127.0.0.1:0"}}, Authz: &conf.Authorization{Type: "casbin"}}
	appctx := bootstrap.NewContextWithParam(ctx, nil, cfg, blog.NopLogger())
	enforcer, err := authorizer.NewAuthorizer(appctx, admin)
	require.NoError(t, err)
	defer enforcer.Close()
	require.NoError(t, enforcer.ResetPolicies(ctx))
	sellerTokens, err := auth.NewTokens(sellerKey, cache, now)
	require.NoError(t, err)
	cap := captcha.NewCaptcha(redis, captcha.WithKeyPrefix("test-only-m106"))
	store := &service.StoreServices{Repo: repo, SelfService: self, Auth: biz.NewStoreAuth(repo, cache, tokens, now), Now: now, Authorizer: enforcer}
	rest, err := server.NewRestServer(appctx, service.NewHealthService(), fstest.MapFS{"web/license/index.html": {Data: []byte("TEST ONLY")}}, server.ClientOptions{Service: service.NewClientService(client, nil), Source: source, Seller: &service.SellerServices{Repo: admin, Auth: biz.NewSellerAuth(admin, cache, sellerTokens, cap, now), Authorizer: enforcer}, Store: store})
	require.NoError(t, err)
	tls := httptest.NewTLSServer(rest)
	defer tls.Close()
	send := func(method, path, token, key string, body any) (int, []byte) {
		t.Helper()
		raw, e := json.Marshal(body)
		require.NoError(t, e)
		r, e := http.NewRequestWithContext(ctx, method, tls.URL+path, bytes.NewReader(raw))
		require.NoError(t, e)
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		res, e := tls.Client().Do(r)
		require.NoError(t, e)
		defer func() { require.NoError(t, res.Body.Close()) }()
		out, e := io.ReadAll(res.Body)
		require.NoError(t, e)
		return res.StatusCode, out
	}
	check := func(in biz.ActivateInput, ip, machine string, generation uint64, authenticated bool) (int, *pb.GrantResponse) {
		t.Helper()
		raw, e := protojson.Marshal(&pb.CheckRequest{BindingGeneration: generation, MachineCode: machine, MasterVersion: "test-only"})
		require.NoError(t, e)
		r, e := http.NewRequestWithContext(ctx, "POST", tls.URL+"/license/client/v1/check", bytes.NewReader(raw))
		require.NoError(t, e)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-For", ip)
		if authenticated {
			key, e := base64.RawURLEncoding.DecodeString(in.Credential)
			require.NoError(t, e)
			nonce, e := licenseproto.NewNonce()
			require.NoError(t, e)
			sig := licenseproto.RequestSignature{Method: "POST", Path: "/license/client/v1/check", Body: raw, Deployment: in.Deployment, Timestamp: strconv.FormatInt(clock.Unix(), 10), Nonce: nonce}
			signature, e := licenseproto.SignRequest(sig, key)
			require.NoError(t, e)
			r.Header.Set("X-License-Deployment", in.Deployment)
			r.Header.Set("X-Timestamp", sig.Timestamp)
			r.Header.Set("X-Nonce", sig.Nonce)
			r.Header.Set("X-Signature", signature)
		}
		res, e := tls.Client().Do(r)
		require.NoError(t, e)
		defer func() { require.NoError(t, res.Body.Close()) }()
		out, e := io.ReadAll(res.Body)
		require.NoError(t, e)
		var response pb.GrantResponse
		if res.StatusCode == 200 {
			require.NoError(t, protojson.Unmarshal(out, &response))
		}
		return res.StatusCode, &response
	}

	t.Run("U-017 state matrix and read access", func(t *testing.T) {
		for _, state := range []string{"normal", "grace", "suspended", "revoked", "expired", "unactivated", "unbound"} {
			t.Run(state, func(t *testing.T) {
				id, _ := create(state != "unactivated")
				u := d.Client.License.UpdateOneID(id)
				switch state {
				case "grace", "expired":
					end := clock.Add(-time.Hour)
					if state == "expired" {
						end = clock.Add(-7 * 24 * time.Hour)
					}
					u.SetFirstActivatedAt(clock.Add(-90 * 24 * time.Hour)).SetValidFrom(clock.Add(-90 * 24 * time.Hour)).SetExpiresAt(end)
				case "suspended":
					u.SetStatus(license.StatusSUSPENDED)
				case "revoked":
					u.SetStatus(license.StatusREVOKED)
				case "unbound":
					require.NoError(t, d.Client.Binding.Update().Where(binding.LicenseIDEQ(id)).SetReleasedAt(clock).ClearCredentialCiphertext().Exec(ctx))
				}
				require.NoError(t, u.Exec(ctx))
				r := get(id)
				allowed := state == "normal" || state == "grace"
				require.Equal(t, allowed, r.CanChangeIp)
				require.Equal(t, allowed, r.CanClearMachine)
				before := count(id)
				_, e := change(id, "test-only-state-ip-"+state, "192.0.2.2")
				if allowed {
					require.NoError(t, e)
				} else {
					assertReason(e, "LICENSE_STATE_INVALID")
				}
				_, e = self.ClearMachine(ctx, a, "test-only-state-machine-"+state, &pb.GetSelfServiceRequest{Id: id})
				if allowed {
					require.NoError(t, e)
					require.Equal(t, before+2, count(id))
				} else {
					assertReason(e, "LICENSE_STATE_INVALID")
					require.Equal(t, before, count(id))
					require.Equal(t, uint32(3), get(id).MachineResetsRemaining)
				}
			})
		}
	})
	t.Run("U-017 no-op replays ownership and cross-action keys", func(t *testing.T) {
		id, _ := create(true)
		_, e := change(id, "test-only-noop", "192.0.2.1")
		assertReason(e, "BINDING_CHANGE_NOOP")
		require.Zero(t, count(id))
		first, e := change(id, "test-only-replay", "192.0.2.2")
		require.NoError(t, e)
		again, e := change(id, "test-only-replay", "192.0.2.2")
		require.NoError(t, e)
		require.True(t, proto.Equal(first, again))
		require.Equal(t, 1, count(id))
		_, e = change(id, "test-only-repeat-target", "192.0.2.2")
		assertReason(e, "BINDING_CHANGE_NOOP")
		_, e = self.ClearMachine(ctx, a, "test-only-replay", &pb.GetSelfServiceRequest{Id: id})
		require.ErrorIs(t, e, idempotency.ErrConflict)
		_, e = self.ClearMachine(ctx, a, "test-only-clear", &pb.GetSelfServiceRequest{Id: id})
		require.NoError(t, e)
		_, e = self.ClearMachine(ctx, a, "test-only-clear-new", &pb.GetSelfServiceRequest{Id: id})
		assertReason(e, "BINDING_CHANGE_NOOP")
		back, e := change(id, "test-only-back", "192.0.2.1")
		require.NoError(t, e)
		require.Equal(t, uint64(4), back.Generation)
		require.Equal(t, uint32(1), back.IpChangesRemaining)
		require.Equal(t, uint32(2), back.MachineResetsRemaining)
		require.NoError(t, d.Client.License.UpdateOneID(id).SetStatus(license.StatusSUSPENDED).Exec(ctx))
		again, e = change(id, "test-only-replay", "192.0.2.2")
		require.NoError(t, e)
		require.True(t, proto.Equal(first, again))
		_, e = change(id, "test-only-denied-state", "192.0.2.3")
		assertReason(e, "LICENSE_STATE_INVALID")
		_, e = self.ChangeIP(ctx, b, "test-only-replay", &pb.ChangeLicenseIPRequest{Id: id, TargetIp: "192.0.2.2"})
		assertReason(e, "NOT_FOUND")
		_, e = self.ChangeIP(ctx, biz.StoreIdentity{AccountID: a.AccountID, CustomerID: b.CustomerID}, "test-only-replay", &pb.ChangeLicenseIPRequest{Id: id, TargetIp: "192.0.2.2"})
		assertReason(e, "NOT_FOUND")
		for _, path := range []string{"/binding", "/binding/ip", "/binding/clear-machine"} {
			method := "POST"
			if path == "/binding" {
				method = "GET"
			}
			body := map[string]any{}
			if path == "/binding/ip" {
				body["targetIp"] = "192.0.2.2"
			}
			status, _ := send(method, "/license/store/v1/licenses/"+uintString(id)+path, tokenB, "", body)
			require.Equal(t, 404, status)
		}
		status, raw := send("GET", "/license/store/v1/licenses/"+uintString(id)+"/binding", tokenA, "", nil)
		require.Equal(t, 200, status)
		require.NotContains(t, string(raw), "credential")
		require.NotContains(t, string(raw), "machineCodeHash")
		status, _ = send("POST", "/license/store/v1/licenses/"+uintString(id)+"/binding/ip", tokenA, "", map[string]any{"targetIp": "192.0.2.3", "customerId": uintString(b.CustomerID)})
		require.Equal(t, 400, status)
		status, _ = send("POST", "/license/store/v1/licenses/"+uintString(id)+"/binding/ip", tokenA, "bad key", map[string]any{"targetIp": "192.0.2.3"})
		require.Equal(t, 400, status)
		require.Equal(t, 3, count(id))
	})
	t.Run("R-LIC-07 exact rolling 30 days and independent limits", func(t *testing.T) {
		id, in := create(true)
		base := clock
		defer func() { clock = base }()
		cutoff := clock.Add(-biz.BindingChangeWindow)
		for _, at := range []time.Time{cutoff.Add(-time.Microsecond), cutoff, cutoff.Add(time.Microsecond), cutoff.Add(2 * time.Microsecond)} {
			seedUse(id, biz.ChangeIPAction, at, changelog.ActorKindSTORE)
			seedUse(id, biz.ClearMachineAction, at, changelog.ActorKindSTORE)
		}
		seedUse(id, biz.ChangeIPAction, clock, changelog.ActorKindSELLER)
		require.Equal(t, uint32(1), get(id).IpChangesRemaining)
		require.Equal(t, uint32(1), get(id).MachineResetsRemaining)
		r, e := change(id, "test-only-third", "192.0.2.2")
		require.NoError(t, e)
		require.Zero(t, r.IpChangesRemaining)
		_, e = change(id, "test-only-fourth", "192.0.2.3")
		assertReason(e, "BINDING_CHANGE_LIMIT")
		r, e = self.ClearMachine(ctx, a, "test-only-machine-third", &pb.GetSelfServiceRequest{Id: id})
		require.NoError(t, e)
		require.Zero(t, r.MachineResetsRemaining)
		status, _ := check(in, "192.0.2.2", in.MachineCode, 1, true)
		require.Equal(t, 200, status)
		_, e = self.ClearMachine(ctx, a, "test-only-machine-fourth", &pb.GetSelfServiceRequest{Id: id})
		assertReason(e, "BINDING_CHANGE_LIMIT")
		clock = clock.Add(time.Microsecond)
		require.Equal(t, uint32(1), get(id).IpChangesRemaining)
		require.Equal(t, uint32(1), get(id).MachineResetsRemaining)
		_, e = change(id, "test-only-fourth", "192.0.2.3")
		require.NoError(t, e) // failed keys roll back and can be retried once eligible.
		_, e = self.ClearMachine(ctx, a, "test-only-machine-fourth", &pb.GetSelfServiceRequest{Id: id})
		require.NoError(t, e)
	})
	t.Run("R-LIC-07 concurrent last quota", func(t *testing.T) {
		id, _ := create(true)
		for range 2 {
			seedUse(id, biz.ChangeIPAction, clock.Add(-time.Hour), changelog.ActorKindSTORE)
		}
		start := make(chan struct{})
		results := make(chan error, 8)
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				<-start
				_, e := change(id, fmt.Sprintf("test-only-race-%d", i), fmt.Sprintf("192.0.2.%d", 20+i))
				results <- e
			})
		}
		close(start)
		wg.Wait()
		close(results)
		success := 0
		for e := range results {
			if e == nil {
				success++
			} else {
				assertReason(e, "BINDING_CHANGE_LIMIT")
			}
		}
		require.Equal(t, 1, success)
		require.Equal(t, uint64(2), get(id).Generation)
		require.Equal(t, 3, count(id))
		require.Zero(t, get(id).IpChangesRemaining)
		for range 2 {
			seedUse(id, biz.ClearMachineAction, clock.Add(-time.Hour), changelog.ActorKindSTORE)
		}
		results = make(chan error, 8)
		start = make(chan struct{})
		success = 0
		for i := range 8 {
			wg.Go(func() {
				<-start
				_, e := self.ClearMachine(ctx, a, fmt.Sprintf("test-only-machine-race-%d", i), &pb.GetSelfServiceRequest{Id: id})
				results <- e
			})
		}
		close(start)
		wg.Wait()
		close(results)
		for e := range results {
			if e == nil {
				success++
			} else {
				assertReason(e, "BINDING_CHANGE_NOOP")
			}
		}
		require.Equal(t, 1, success)
		require.Equal(t, uint64(3), get(id).Generation)
		require.Zero(t, get(id).MachineResetsRemaining)
	})
	t.Run("R-LIC-07 audit failure and cancellation roll back binding license quota and key", func(t *testing.T) {
		id, in := create(true)
		before := get(id)
		_, e := db.ExecContext(ctx, `CREATE FUNCTION lic_test_fail_binding_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action LIKE 'binding:%' THEN RAISE EXCEPTION 'TEST ONLY binding audit failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER lic_test_fail_binding_audit BEFORE INSERT ON lic_change_logs FOR EACH ROW EXECUTE FUNCTION lic_test_fail_binding_audit()`)
		require.NoError(t, e)
		_, e = change(id, "test-only-rollback", "192.0.2.2")
		require.Error(t, e)
		require.True(t, proto.Equal(before, get(id)))
		require.Zero(t, count(id))
		_, e = db.ExecContext(ctx, `DROP TRIGGER lic_test_fail_binding_audit ON lic_change_logs; DROP FUNCTION lic_test_fail_binding_audit()`)
		require.NoError(t, e)
		_, e = change(id, "test-only-rollback", "192.0.2.2")
		require.NoError(t, e)
		cancelCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		cancelSelf, e := biz.NewSelfService(&cancelBindingRepo{repo: repo, cancel: cancel}, now)
		require.NoError(t, e)
		before = get(id)
		_, e = cancelSelf.ClearMachine(cancelCtx, a, "test-only-cancel-rollback", &pb.GetSelfServiceRequest{Id: id})
		require.ErrorIs(t, e, context.Canceled)
		require.True(t, proto.Equal(before, get(id)))
		require.Equal(t, 1, count(id))
		_, e = self.ClearMachine(ctx, a, "test-only-cancel-rollback", &pb.GetSelfServiceRequest{Id: id})
		require.NoError(t, e)
		after, e := NewClientRepo(d).FindBinding(ctx, in.Deployment)
		require.NoError(t, e)
		require.NotEmpty(t, after.Ciphertext)
		require.Equal(t, testDigest(string(mustCredential(t, in.Credential))), after.CredentialHash)
	})
	t.Run("R-LIC-01/02/07/08 U-014 authenticated IP migration and first machine recording", func(t *testing.T) {
		id, in := create(true)
		path := "/license/store/v1/licenses/" + uintString(id) + "/binding"
		status, _ := send("POST", path+"/ip", tokenA, "test-only-http-move", map[string]any{"targetIp": "192.0.2.2"})
		require.Equal(t, 200, status)
		status, _ = check(in, "192.0.2.1", in.MachineCode, 1, true)
		require.Equal(t, 403, status)
		status, _ = check(in, "192.0.2.2", testDigest("TEST ONLY wrong machine"), 1, true)
		require.Equal(t, 403, status)
		status, grant := check(in, "192.0.2.2", in.MachineCode, 1, true)
		require.Equal(t, 200, status)
		require.Equal(t, uint64(2), grant.Grant.BindingGeneration)
		require.Equal(t, "192.0.2.2", grant.Grant.BoundIp)
		require.Empty(t, get(id).PendingIp)
		status, _ = send("POST", path+"/clear-machine", tokenA, "test-only-http-machine", map[string]any{})
		require.Equal(t, 200, status)
		newMachine := testDigest("TEST ONLY new machine")
		status, _ = check(in, "192.0.2.2", newMachine, 1, false)
		require.Equal(t, 401, status)
		status, _ = check(in, "192.0.2.1", newMachine, 1, true)
		require.Equal(t, 403, status)
		status, _ = check(in, "192.0.2.2", newMachine, 99, true)
		require.Equal(t, 409, status)
		require.False(t, get(id).MachineRecorded)
		wrong := in
		wrong.Credential = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))
		status, _ = check(wrong, "192.0.2.2", newMachine, 1, true)
		require.Equal(t, 401, status)
		require.False(t, get(id).MachineRecorded)
		status, grant = check(in, "192.0.2.2", newMachine, 1, true)
		require.Equal(t, 200, status)
		require.Equal(t, uint64(3), grant.Grant.BindingGeneration)
		require.True(t, get(id).MachineRecorded)
		status, _ = check(in, "192.0.2.2", in.MachineCode, 3, true)
		require.Equal(t, 403, status)
		stored, e := NewClientRepo(d).FindBinding(ctx, in.Deployment)
		require.NoError(t, e)
		hash, e := licenseproto.HashMachineCode(newMachine)
		require.NoError(t, e)
		require.Equal(t, hash, stored.MachineHash)
		l, e := d.Client.License.Get(ctx, id)
		require.NoError(t, e)
		require.Equal(t, clock.Truncate(time.Second), *l.ValidFrom)
		require.Equal(t, l.ValidFrom.AddDate(0, 0, 90), *l.ExpiresAt)
	})
}

func mustCredential(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	require.NoError(t, err)
	return b
}

type cancelBindingRepo struct {
	repo   *StoreRepo
	cancel context.CancelFunc
}

func (r *cancelBindingRepo) WithBindingChange(ctx context.Context, f func(biz.BindingChangeTx) error) error {
	return r.repo.WithBindingChange(ctx, func(tx biz.BindingChangeTx) error { return f(&cancelBindingTx{tx, r.cancel}) })
}

type cancelBindingTx struct {
	biz.BindingChangeTx
	cancel context.CancelFunc
}

func (t *cancelBindingTx) Save(ctx context.Context, who biz.StoreIdentity, s *biz.BindingChangeState, action string, now time.Time) error {
	if err := t.BindingChangeTx.Save(ctx, who, s, action, now); err != nil {
		return err
	}
	t.cancel()
	return nil
}
