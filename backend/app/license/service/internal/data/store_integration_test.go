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
	"cdn-go/app/license/service/internal/data/ent/changelog"
	"cdn-go/app/license/service/internal/data/ent/license"
	"cdn-go/app/license/service/internal/data/ent/outbox"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/service"
	lictask "cdn-go/app/license/service/internal/task"
	"cdn-go/internal/testsmtp"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/idempotency"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/mailer"
	"cdn-go/pkg/money"
	"cdn-go/pkg/routepolicy"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/hibiken/asynq"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/captcha"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	blog "github.com/tx7do/kratos-bootstrap/logger"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func testOnlyTRONAddress(label string) string {
	h := sha256.Sum256([]byte("TEST ONLY public address " + label))
	raw := append([]byte{0x41}, h[:20]...)
	sum := sha256.Sum256(raw)
	sum = sha256.Sum256(sum[:])
	raw = append(raw, sum[:4]...)
	n := new(big.Int).SetBytes(raw)
	var result []byte
	alphabet := "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	for n.Sign() > 0 {
		var r big.Int
		n.QuoRem(n, big.NewInt(58), &r)
		result = append(result, alphabet[r.Int64()])
	}
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	return string(result)
}

// M1-05: real PostgreSQL/Redis/HTTPS/SMTP; no external mail, chain or wallet operation.
// 全流程只使用隔离库、回环 SMTP 和明显的测试邮箱。
func TestM105StoreTransactionsAndHTTP(t *testing.T) {
	ctx, db, d := modelDatabase(t)
	applyModels(t, ctx, db)
	redisClient := clientRedis(t, ctx)
	cache := NewSessionRepo(redisClient)
	clock := time.Now().UTC().Truncate(time.Second)
	now := func() time.Time { return clock }
	admin := NewAdminRepo(d)
	registry, err := server.FullRouteRegistry()
	require.NoError(t, err)
	sellerKey, err := admin.Initialize(ctx, registry, filepath.Join(t.TempDir(), "test-only-initial.txt"))
	require.NoError(t, err)
	require.NoError(t, admin.InitializeStore(ctx, registry))
	require.NoError(t, admin.InitializeStore(ctx, registry))
	require.NoError(t, admin.SyncBindings(ctx, registry, assets.OpenAPI))
	require.NoError(t, admin.SyncMenus(ctx))
	seller, err := d.Client.Account.Query().Where(account.UsernameEQ("admin"), account.KindEQ(account.KindSELLER)).Only(ctx)
	require.NoError(t, err)
	seed, err := d.secrets.Encrypt(biz.SecretRef{Purpose: biz.AccountTOTP, ID: seller.ID}, []byte("TEST ONLY unused seed"))
	require.NoError(t, err)
	require.NoError(t, d.Client.Account.UpdateOneID(seller.ID).SetMustChangePassword(false).SetTotpCiphertext(seed).Exec(ctx))
	sellerTokens, err := auth.NewTokens(sellerKey, cache, now)
	require.NoError(t, err)
	sellerToken, err := sellerTokens.Issue(ctx, seller.ID, seller.Revision)
	require.NoError(t, err)
	repo := NewStoreRepo(d)
	storeKey, err := repo.StoreSessionKey(ctx)
	require.NoError(t, err)
	require.False(t, bytes.Equal(sellerKey, storeKey))
	storeTokens, err := auth.NewStoreTokens(storeKey, cache, now)
	require.NoError(t, err)
	storeAuth := biz.NewStoreAuth(repo, cache, storeTokens, now)
	orders, err := biz.NewOrders(repo, now, 24*time.Hour)
	require.NoError(t, err)
	sink, err := testsmtp.New()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sink.Close()) })
	_, port, err := net.SplitHostPort(sink.Addr())
	require.NoError(t, err)
	smtpPort, err := strconv.ParseUint(port, 10, 32)
	require.NoError(t, err)
	settings, err := repo.SaveStoreSettings(ctx, seller.ID, &pb.StoreSetting{Title: "Test only store", SmtpHost: "127.0.0.1", SmtpPort: uint32(smtpPort), SmtpFrom: "test-only-sender@example.invalid", SmtpTlsMode: "NONE"})
	require.NoError(t, err)
	require.Empty(t, settings.SmtpPassword)
	worker := &lictask.Tasks{Repo: repo, Now: now, Config: lictask.Config{OrderTimeout: 24 * time.Hour, CodeTTL: 24 * time.Hour, EventRetention: 90 * 24 * time.Hour, BatchSize: 100}, Send: func(c context.Context, j *biz.MailJob) error {
		return mailer.SendMail(c, *j.Config, []string{j.To}, j.Subject, j.Body)
	}}
	drain := func() {
		t.Helper()
		ids, e := repo.PendingMail(ctx, clock, 100)
		require.NoError(t, e)
		for _, id := range ids {
			job, e := lictask.NewMail(id)
			require.NoError(t, e)
			require.NoError(t, worker.Mail(ctx, job))
		}
	}
	register := func(email string) (biz.StoreIdentity, string) {
		t.Helper()
		require.NoError(t, storeAuth.SendCode(ctx, &pb.StoreEmailRequest{Email: email, Purpose: "REGISTER"}, "192.0.2.1"))
		drain()
		mail, e := sink.Wait(ctx, email)
		require.NoError(t, e)
		match := regexp.MustCompile(`verification code is ([0-9]{6})`).FindStringSubmatch(mail.Body)
		require.Len(t, match, 2)
		require.NoError(t, storeAuth.Register(ctx, &pb.StoreRegisterRequest{Email: email, Code: match[1], Password: "TestOnly-Store1!"}, "192.0.2.1", false))
		a, e := repo.StoreAccountByEmail(ctx, email)
		require.NoError(t, e)
		login, e := storeAuth.Login(ctx, &pb.StoreLoginRequest{Email: email, Password: "TestOnly-Store1!"}, "192.0.2.1")
		require.NoError(t, e)
		return biz.StoreIdentity{AccountID: a.ID, CustomerID: a.Profile.CustomerId}, login.AccessToken
	}
	manual, err := d.Client.Customer.Create().SetName("test-only manual").SetEmail("test-only-a@example.invalid").Save(ctx)
	require.NoError(t, err)
	a, tokenA := register("test-only-a@example.invalid")
	b, tokenB := register("test-only-b@example.invalid")
	require.NotEqual(t, manual.ID, a.CustomerID)
	template, err := d.Client.Template.Create().SetName("test-only template").SetDurationDays(30).SetNodeLimit(5).SetFeatures([]string{"waf"}).Save(ctx)
	require.NoError(t, err)
	wallet, err := repo.SavePaymentWallet(ctx, seller.ID, &pb.CreatePaymentWalletRequest{Data: &pb.PaymentWallet{Name: "test-only wallet", Address: testOnlyTRONAddress("one"), Currency: "USDT", Network: "TRC20", Enabled: true}}, nil)
	require.NoError(t, err)
	product, err := repo.SaveStorePackage(ctx, seller.ID, &pb.CreateStorePackageRequest{Data: &pb.StorePackage{Name: "test-only package", TemplateId: template.ID, Price: "10.123456", Currency: "USDT", Enabled: true}}, nil)
	require.NoError(t, err)
	request := &pb.CreateOrderRequest{StorePackageId: product.Id, PaymentWalletId: wallet.Id}
	create := func(who biz.StoreIdentity) *pb.Order {
		t.Helper()
		o, e := orders.Create(ctx, who, "", request)
		require.NoError(t, e)
		return o
	}
	proof := func(o *pb.Order, who biz.StoreIdentity, hash string) *pb.Order {
		t.Helper()
		v, e := orders.Proof(ctx, who, "", &pb.SubmitOrderProofRequest{Id: o.Id, TransactionHash: hash})
		require.NoError(t, e)
		return v
	}
	approve := func(o *pb.Order) *pb.Order {
		t.Helper()
		v, e := orders.Review(ctx, seller.ID, "", &pb.ReviewOrderRequest{Id: o.Id, Approve: true, TransactionHash: o.TransactionHash, AmountReceived: o.AmountDue})
		require.NoError(t, e)
		return v
	}

	cap := captcha.NewCaptcha(redisClient, captcha.WithKeyPrefix("test-only-m105-captcha"))
	cfg := &conf.Bootstrap{Server: &conf.Server{Rest: &conf.Server_REST{Network: "tcp", Addr: "127.0.0.1:0"}}, Authz: &conf.Authorization{Type: "casbin"}}
	appctx := bootstrap.NewContextWithParam(ctx, nil, cfg, blog.NopLogger())
	enforcer, err := authorizer.NewAuthorizer(appctx, admin)
	require.NoError(t, err)
	defer enforcer.Close()
	require.NoError(t, enforcer.ResetPolicies(ctx))
	signingSeed := sha256.Sum256([]byte("TEST ONLY M1-05 signing"))
	signing := ed25519.NewKeyFromSeed(signingSeed[:])
	client := biz.NewClient(NewClientRepo(d), func(g licenseproto.Grant) (licenseproto.SignedGrant, error) {
		return licenseproto.SignGrant(g, signing)
	}, NewNonceRepo(redisClient), now)
	selfService, err := biz.NewSelfService(repo, now)
	require.NoError(t, err)
	storeServices := &service.StoreServices{Repo: repo, Auth: storeAuth, Orders: orders, SelfService: selfService, Now: now, CodeTTL: 24 * time.Hour, Authorizer: enforcer}
	rest, err := server.NewRestServer(appctx, service.NewHealthService(), fstest.MapFS{"web/license/index.html": {Data: []byte("test-only")}}, server.ClientOptions{Service: service.NewClientService(client, nil), Seller: &service.SellerServices{Repo: admin, Auth: biz.NewSellerAuth(admin, cache, sellerTokens, cap, now), Licenses: biz.NewLicenseAdmin(admin, now), Activations: admin, Now: now, CodeTTL: 24 * time.Hour, Authorizer: enforcer, CaptchaClient: cap}, Store: storeServices})
	require.NoError(t, err)
	tls := httptest.NewTLSServer(rest)
	defer tls.Close()
	send := func(method, path, token, key string, body any) (int, []byte, http.Header) {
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
		output, e := io.ReadAll(res.Body)
		require.NoError(t, e)
		return res.StatusCode, output, res.Header
	}

	t.Run("R-AUTH-06 every protected route and portal isolation", func(t *testing.T) {
		emptySeller, err := d.Client.Account.Create().SetKind(account.KindSELLER).SetUsername("test-only-no-permission").SetPasswordHash("TEST ONLY disabled login").SetTotpCiphertext(seed).SetMustChangePassword(false).Save(ctx)
		require.NoError(t, err)
		emptySellerToken, err := sellerTokens.Issue(ctx, emptySeller.ID, emptySeller.Revision)
		require.NoError(t, err)
		emptyStore, err := d.Client.Account.Create().SetKind(account.KindSTORE).SetUsername("test-only-empty@example.invalid").SetPasswordHash("TEST ONLY disabled login").SetMustChangePassword(false).Save(ctx)
		require.NoError(t, err)
		emptyCustomer, err := d.Client.Customer.Create().SetName("test-only empty").Save(ctx)
		require.NoError(t, err)
		require.NoError(t, d.Client.StoreAccount.Create().SetAccountID(emptyStore.ID).SetCustomerID(emptyCustomer.ID).SetEmail("test-only-empty@example.invalid").SetEmailVerifiedAt(clock).Exec(ctx))
		emptyStoreToken, err := storeTokens.Issue(ctx, emptyStore.ID, emptyStore.Revision)
		require.NoError(t, err)
		for _, route := range registry.Routes() {
			if route.Public {
				continue
			}
			path := strings.ReplaceAll(route.Path, "{id}", "42")
			status, _, _ := send(route.Method, path, "", "", nil)
			require.Contains(t, []int{401, 403}, status, path)
			noPermission, other := emptySellerToken, tokenA
			if route.Portal == routepolicy.PortalUser {
				noPermission, other = emptyStoreToken, sellerToken
			}
			status, _, _ = send(route.Method, path, noPermission, "", nil)
			require.Equal(t, 403, status, path)
			status, _, _ = send(route.Method, path, other, "", nil)
			require.Equal(t, 401, status, path)
		}
		for _, key := range []string{"bad key", strings.Repeat("a", 129)} {
			status, _, _ := send("POST", "/license/store/v1/orders", tokenA, key, request)
			require.Equal(t, 400, status)
		}
		status, _, _ := send("POST", "/license/store/v1/orders", tokenA, "", map[string]any{"storePackageId": uintString(product.Id), "paymentWalletId": uintString(wallet.Id), "amountDue": "0", "customerId": uintString(b.CustomerID)})
		require.Equal(t, 400, status)
		for _, path := range []string{"/license/admin/v1/store-packages", "/license/admin/v1/payment-wallets", "/license/admin/v1/store-accounts", "/license/admin/v1/store-settings/mail-deliveries"} {
			status, raw, _ := send("GET", path, sellerToken, "", nil)
			require.Equal(t, 200, status, string(raw))
		}
	})
	t.Run("U-016 zero price rejects create update catalog and order with rollback", func(t *testing.T) {
		before, err := d.Client.StorePackage.Query().Count(ctx)
		require.NoError(t, err)
		_, err = repo.SaveStorePackage(ctx, seller.ID, &pb.CreateStorePackageRequest{Data: &pb.StorePackage{Name: "test-only zero", TemplateId: template.ID, Price: "0", Currency: "USDT", Enabled: true}}, nil)
		require.Error(t, err)
		after, err := d.Client.StorePackage.Query().Count(ctx)
		require.NoError(t, err)
		require.Equal(t, before, after)
		_, err = repo.SaveStorePackage(ctx, seller.ID, nil, &pb.UpdateStorePackageRequest{Id: product.Id, Revision: product.Revision, Data: &pb.StorePackage{Price: "0"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"price"}}})
		require.Error(t, err)
		stored, err := d.Client.StorePackage.Get(ctx, product.Id)
		require.NoError(t, err)
		require.Equal(t, product.Price, stored.Price.String())
		require.Equal(t, product.Revision, stored.Revision)
		zero, err := d.Client.StorePackage.Create().SetName("test-only legacy zero").SetTemplateID(template.ID).SetPrice(money.Amount{}).SetEnabled(true).Save(ctx)
		require.NoError(t, err)
		catalog, err := repo.CatalogPackages(ctx)
		require.NoError(t, err)
		for _, p := range catalog.Items {
			require.NotEqual(t, zero.ID, p.Id)
		}
		status, raw, _ := send("GET", "/license/store/v1/catalog/packages", "", "", nil)
		require.Equal(t, 200, status)
		var public pb.ListStorePackageResponse
		require.NoError(t, protojson.Unmarshal(raw, &public))
		for _, p := range public.Items {
			require.NotEqual(t, zero.ID, p.Id)
		}
		status, _, _ = send("POST", "/license/store/v1/orders", tokenA, "test-only-http-zero", map[string]any{"storePackageId": uintString(zero.ID), "paymentWalletId": uintString(wallet.Id)})
		require.Equal(t, 400, status)
		orderCount, err := d.Client.Order.Query().Count(ctx)
		require.NoError(t, err)
		cacheCount, err := d.Client.IdempotencyRecord.Query().Count(ctx)
		require.NoError(t, err)
		_, err = orders.Create(ctx, a, "test-only-zero-retry", &pb.CreateOrderRequest{StorePackageId: zero.ID, PaymentWalletId: wallet.Id})
		require.Error(t, err)
		nextOrders, err := d.Client.Order.Query().Count(ctx)
		require.NoError(t, err)
		require.Equal(t, orderCount, nextOrders)
		nextCache, err := d.Client.IdempotencyRecord.Query().Count(ctx)
		require.NoError(t, err)
		require.Equal(t, cacheCount, nextCache)
		positive, err := money.Parse("1")
		require.NoError(t, err)
		require.NoError(t, d.Client.StorePackage.UpdateOneID(zero.ID).SetPrice(positive).Exec(ctx))
		_, err = orders.Create(ctx, a, "test-only-zero-retry", &pb.CreateOrderRequest{StorePackageId: zero.ID, PaymentWalletId: wallet.Id})
		require.NoError(t, err)
	})
	var approved *pb.Order
	t.Run("R-FIN-02/03 snapshots isolation idempotency review rollback and uniqueness", func(t *testing.T) {
		o, err := orders.Create(ctx, a, "test-only-shared-key", request)
		require.NoError(t, err)
		replayed, err := orders.Create(ctx, a, "test-only-shared-key", request)
		require.NoError(t, err)
		require.Equal(t, o.Id, replayed.Id)
		_, err = orders.Proof(ctx, a, "test-only-shared-key", &pb.SubmitOrderProofRequest{Id: o.Id, TransactionHash: strings.Repeat("A", 64)})
		require.ErrorIs(t, err, idempotency.ErrConflict)
		_, err = orders.Cancel(ctx, b, "", &pb.GetOrderRequest{Id: o.Id})
		require.Equal(t, 404, httpErrorCode(err))
		status, _, _ := send("GET", "/license/store/v1/orders/"+uintString(o.Id), tokenB, "", nil)
		require.Equal(t, 404, status)
		status, raw, _ := send("GET", "/license/store/v1/orders?page=1&pageSize=100", tokenB, "", nil)
		require.Equal(t, 200, status)
		var listed pb.ListOrderResponse
		require.NoError(t, protojson.Unmarshal(raw, &listed))
		require.Zero(t, listed.Total)
		_, err = biz.ClaimActivation(ctx, repo, a, &pb.ClaimActivationRequest{Id: o.Id}, clock, time.Hour)
		require.Error(t, err)
		newPrice, err := money.Parse("20.111111")
		require.NoError(t, err)
		require.NoError(t, d.Client.StorePackage.UpdateOneID(product.Id).SetPrice(newPrice).Exec(ctx))
		require.NoError(t, d.Client.Template.UpdateOneID(template.ID).SetNodeLimit(9).Exec(ctx))
		require.NoError(t, d.Client.PaymentWallet.UpdateOneID(wallet.Id).SetAddress(testOnlyTRONAddress("two")).Exec(ctx))
		snapshot, err := repo.GetOrder(ctx, o.Id, a.CustomerID)
		require.NoError(t, err)
		require.Equal(t, "10.123456", snapshot.AmountDue)
		require.Equal(t, uint32(5), snapshot.NodeLimit)
		require.Equal(t, wallet.Address, snapshot.WalletAddress)
		o = proof(o, a, strings.Repeat("A", 64))
		require.Equal(t, strings.Repeat("a", 64), o.TransactionHash)
		_, err = orders.Cancel(ctx, a, "", &pb.GetOrderRequest{Id: o.Id})
		require.Error(t, err)
		for _, r := range []*pb.ReviewOrderRequest{{Id: o.Id, Approve: true, TransactionHash: o.TransactionHash, AmountReceived: "10"}, {Id: o.Id, Approve: true, TransactionHash: strings.Repeat("b", 64), AmountReceived: o.AmountDue}, {Id: o.Id, Reason: " "}} {
			_, err = orders.Review(ctx, seller.ID, "", r)
			require.Error(t, err)
		}
		_, err = db.ExecContext(ctx, `CREATE FUNCTION lic_test_fail_order_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='order:review' THEN RAISE EXCEPTION 'test-only order audit failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER lic_test_fail_order_audit BEFORE INSERT ON lic_change_logs FOR EACH ROW EXECUTE FUNCTION lic_test_fail_order_audit()`)
		require.NoError(t, err)
		before, err := d.Client.License.Query().Count(ctx)
		require.NoError(t, err)
		_, err = orders.Review(ctx, seller.ID, "test-only-review-rollback", &pb.ReviewOrderRequest{Id: o.Id, Approve: true, TransactionHash: o.TransactionHash, AmountReceived: o.AmountDue})
		require.Error(t, err)
		after, err := d.Client.License.Query().Count(ctx)
		require.NoError(t, err)
		require.Equal(t, before, after)
		still, err := repo.GetOrder(ctx, o.Id, a.CustomerID)
		require.NoError(t, err)
		require.Equal(t, "PENDING_REVIEW", still.Status)
		_, err = db.ExecContext(ctx, `DROP TRIGGER lic_test_fail_order_audit ON lic_change_logs; DROP FUNCTION lic_test_fail_order_audit()`)
		require.NoError(t, err)
		results := make(chan *pb.Order, 2)
		failures := make(chan error, 2)
		var wg sync.WaitGroup
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				result, e := orders.Review(ctx, seller.ID, "", &pb.ReviewOrderRequest{Id: o.Id, Approve: true, TransactionHash: o.TransactionHash, AmountReceived: o.AmountDue})
				results <- result
				failures <- e
			}()
		}
		wg.Wait()
		close(results)
		close(failures)
		for e := range failures {
			require.NoError(t, e)
		}
		for result := range results {
			if approved == nil {
				approved = result
			} else {
				require.Equal(t, approved.LicenseId, result.LicenseId)
			}
		}
		require.NotZero(t, approved.LicenseId)
		count, err := d.Client.ChangeLog.Query().Where(changelog.ActionEQ("order:review")).Count(ctx)
		require.NoError(t, err)
		require.Equal(t, 1, count)
		// A second order with the same proof cannot keep its newly-created grant.
		duplicate := proof(create(b), b, o.TransactionHash)
		before, err = d.Client.License.Query().Count(ctx)
		require.NoError(t, err)
		_, err = orders.Review(ctx, seller.ID, "", &pb.ReviewOrderRequest{Id: duplicate.Id, Approve: true, TransactionHash: duplicate.TransactionHash, AmountReceived: duplicate.AmountDue})
		require.Error(t, err)
		after, err = d.Client.License.Query().Count(ctx)
		require.NoError(t, err)
		require.Equal(t, before, after)
		// No wallet means no new order; existing snapshot remains intact.
		require.NoError(t, d.Client.PaymentWallet.UpdateOneID(wallet.Id).SetEnabled(false).Exec(ctx))
		_, err = orders.Create(ctx, a, "", request)
		require.Error(t, err)
		require.NoError(t, d.Client.PaymentWallet.UpdateOneID(wallet.Id).SetEnabled(true).Exec(ctx))
		require.NoError(t, d.Client.Template.UpdateOneID(template.ID).SetNodeLimit(5).Exec(ctx))
	})
	require.NotNil(t, approved)
	t.Run("R-LIC-11 seller issues and owner claims a code for a hand-made licence", func(t *testing.T) {
		require.NoError(t, admin.InitializeActivation(ctx, registry))
		require.NoError(t, admin.InitializeActivation(ctx, registry))
		require.NoError(t, enforcer.ResetPolicies(ctx))
		made, err := admin.CreateLicense(ctx, seller.ID, a.CustomerID, template.ID)
		require.NoError(t, err)
		path := "/license/admin/v1/licenses/" + uintString(made.Id) + "/activation-code"
		action := map[string]any{"id": uintString(made.Id), "revision": uintString(made.Revision), "reason": "test-only issue"}
		status, raw, headers := send("POST", path, sellerToken, "", action)
		require.Equal(t, 200, status, string(raw))
		require.Equal(t, "no-store", headers.Get("Cache-Control"))
		var issued pb.ClaimActivationResponse
		require.NoError(t, protojson.Unmarshal(raw, &issued))
		require.Len(t, issued.ActivationCode, 24)
		require.Equal(t, "INITIAL", issued.Purpose)
		// The store token is not a seller token, and a stale revision is refused.
		status, _, _ = send("POST", path, tokenA, "", action)
		require.NotEqual(t, 200, status)
		_, err = biz.IssueActivation(ctx, admin, seller.ID, &pb.LicenseActionRequest{Id: made.Id, Revision: made.Revision + 1, Reason: "test-only"}, clock, time.Hour)
		require.Equal(t, 409, httpErrorCode(err))
		// Another customer cannot see it; the owner can replace the open code.
		_, err = biz.ClaimLicenseActivation(ctx, repo, b, &pb.ClaimActivationRequest{Id: made.Id, Reclaim: true}, clock, time.Hour)
		require.Equal(t, 404, httpErrorCode(err))
		_, err = biz.ClaimLicenseActivation(ctx, repo, a, &pb.ClaimActivationRequest{Id: made.Id}, clock, time.Hour)
		require.Equal(t, 409, httpErrorCode(err))
		status, raw, _ = send("POST", "/license/store/v1/licenses/"+uintString(made.Id)+"/claim", tokenA, "", map[string]any{"id": uintString(made.Id), "reclaim": true})
		require.Equal(t, 200, status, string(raw))
		var claimed pb.ClaimActivationResponse
		require.NoError(t, protojson.Unmarshal(raw, &claimed))
		credential := sha256.Sum256([]byte("TEST ONLY hand-made credential"))
		in := biz.ActivateInput{Code: issued.ActivationCode, Deployment: "22345678-1234-4234-8234-123456789abc", MachineCode: testDigest("TEST ONLY hand-made machine"), Credential: base64.RawURLEncoding.EncodeToString(credential[:]), Version: "test-only", SourceIP: "127.0.0.1"}
		_, err = client.Activate(ctx, in)
		require.Error(t, err)
		in.Code = claimed.ActivationCode
		_, err = client.Activate(ctx, in)
		require.NoError(t, err)
		// A bound licence gets no further code.
		_, err = biz.IssueActivation(ctx, admin, seller.ID, &pb.LicenseActionRequest{Id: made.Id, Revision: made.Revision, Reason: "test-only"}, clock, time.Hour)
		require.Equal(t, 409, httpErrorCode(err))
		logs, err := d.Client.ChangeLog.Query().Where(changelog.ActionEQ("license:activation-code")).All(ctx)
		require.NoError(t, err)
		require.Len(t, logs, 1)
		var leaked int
		for _, code := range []string{issued.ActivationCode, claimed.ActivationCode} {
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM lic_change_logs WHERE details::text LIKE $1 OR reason LIKE $1", "%"+code+"%").Scan(&leaked))
			require.Zero(t, leaked)
		}
	})
	t.Run("U-008 claim reclaim hashed only and R-LIC-09 renewals", func(t *testing.T) {
		_, err := biz.ClaimActivation(ctx, repo, b, &pb.ClaimActivationRequest{Id: approved.Id}, clock, time.Hour)
		require.Equal(t, 404, httpErrorCode(err))
		status, raw, headers := send("POST", "/license/store/v1/orders/"+uintString(approved.Id)+"/claim", tokenA, "test-only-do-not-cache-secret", map[string]any{"id": uintString(approved.Id)})
		require.Equal(t, 200, status)
		require.Equal(t, "no-store", headers.Get("Cache-Control"))
		var first pb.ClaimActivationResponse
		require.NoError(t, protojson.Unmarshal(raw, &first))
		require.True(t, len(first.ActivationCode) == 24)
		_, err = biz.ClaimActivation(ctx, repo, a, &pb.ClaimActivationRequest{Id: approved.Id}, clock, time.Hour)
		require.Error(t, err)
		second, err := biz.ClaimActivation(ctx, repo, a, &pb.ClaimActivationRequest{Id: approved.Id, Reclaim: true}, clock, time.Hour)
		require.NoError(t, err)
		require.True(t, first.ActivationCode != second.ActivationCode)
		codes, err := d.Client.ActivationCode.Query().Where(activationcode.LicenseIDEQ(approved.LicenseId)).All(ctx)
		require.NoError(t, err)
		require.Len(t, codes, 2)
		revoked := 0
		for _, c := range codes {
			if c.RevokedAt != nil {
				revoked++
			}
		}
		require.Equal(t, 1, revoked)
		for _, c := range codes {
			require.True(t, c.CodeHash != first.ActivationCode && c.CodeHash != second.ActivationCode)
		}
		var cached int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM lic_idempotency_records WHERE encode(result,'escape') LIKE $1", "%"+second.ActivationCode+"%").Scan(&cached))
		require.Zero(t, cached)
		renewRequest := &pb.CreateOrderRequest{StorePackageId: product.Id, PaymentWalletId: wallet.Id, RenewLicenseId: approved.LicenseId}
		renew, err := orders.Create(ctx, a, "", renewRequest)
		require.NoError(t, err)
		approve(proof(renew, a, strings.Repeat("c", 64)))
		l, err := d.Client.License.Get(ctx, approved.LicenseId)
		require.NoError(t, err)
		require.Equal(t, int32(60), l.DurationDays)
		require.Nil(t, l.ExpiresAt)
		credential := sha256.Sum256([]byte("TEST ONLY activation credential"))
		in := biz.ActivateInput{Code: first.ActivationCode, Deployment: "12345678-1234-4234-8234-123456789abc", MachineCode: testDigest("TEST ONLY m105 machine"), Credential: base64.RawURLEncoding.EncodeToString(credential[:]), Version: "test-only", SourceIP: "127.0.0.1"}
		_, err = client.Activate(ctx, in)
		require.Error(t, err)
		in.Code = second.ActivationCode
		_, err = client.Activate(ctx, in)
		require.NoError(t, err)
		_, err = biz.ClaimActivation(ctx, repo, a, &pb.ClaimActivationRequest{Id: approved.Id, Reclaim: true}, clock, time.Hour)
		require.Error(t, err)
		l, err = d.Client.License.Get(ctx, approved.LicenseId)
		require.NoError(t, err)
		oldEnd := *l.ExpiresAt
		require.NoError(t, d.Client.License.UpdateOneID(l.ID).SetStatus(license.StatusSUSPENDED).Exec(ctx))
		renew, err = orders.Create(ctx, a, "", renewRequest)
		require.NoError(t, err)
		approve(proof(renew, a, strings.Repeat("d", 64)))
		l, err = d.Client.License.Get(ctx, l.ID)
		require.NoError(t, err)
		require.Equal(t, license.StatusSUSPENDED, l.Status)
		require.True(t, l.ExpiresAt.Equal(oldEnd.AddDate(0, 0, 30)))
		require.Equal(t, int32(7), l.GraceDays)
		require.NoError(t, d.Client.License.UpdateOneID(l.ID).SetStatus(license.StatusREVOKED).Exec(ctx))
		_, err = orders.Create(ctx, a, "", renewRequest)
		require.Error(t, err)
		// Changed entitlements do not silently turn renewal into an upgrade.
		require.NoError(t, d.Client.Template.UpdateOneID(template.ID).SetNodeLimit(99).Exec(ctx))
		_, err = orders.Create(ctx, a, "", renewRequest)
		require.Error(t, err)
	})
	t.Run("U-012 verified link and occupied-customer refusal", func(t *testing.T) {
		c, _ := register("test-only-link@example.invalid")
		s, err := repo.StoreAccountByID(ctx, c.AccountID)
		require.NoError(t, err)
		linked, err := repo.LinkStoreCustomer(ctx, seller.ID, &pb.LinkStoreCustomerRequest{Id: s.Profile.Id, CustomerId: manual.ID})
		require.NoError(t, err)
		require.Equal(t, manual.ID, linked.CustomerId)
		s, err = repo.StoreAccountByID(ctx, a.AccountID)
		require.NoError(t, err)
		_, err = repo.LinkStoreCustomer(ctx, seller.ID, &pb.LinkStoreCustomerRequest{Id: s.Profile.Id, CustomerId: manual.ID})
		require.Error(t, err)
	})
	t.Run("R-AUTH-02 TOTP ticket reset and logout invalidate sessions", func(t *testing.T) {
		enrollment, err := storeAuth.Enroll(ctx, b)
		require.NoError(t, err)
		uri, err := url.Parse(enrollment.EnrollmentUri)
		require.NoError(t, err)
		code, err := totp.GenerateCode(uri.Query().Get("secret"), clock)
		require.NoError(t, err)
		require.NoError(t, storeAuth.SetTOTP(ctx, b, &pb.StoreTOTPRequest{Enabled: true, Password: "TestOnly-Store1!", Code: code}))
		_, _, err = storeAuth.Authenticate(ctx, "Bearer "+tokenB)
		require.Error(t, err)
		clock = clock.Add(30 * time.Second)
		login, err := storeAuth.Login(ctx, &pb.StoreLoginRequest{Email: "test-only-b@example.invalid", Password: "TestOnly-Store1!"}, "192.0.2.2")
		require.NoError(t, err)
		require.True(t, login.Ticket != "" && login.AccessToken == "")
		ttl, err := redisClient.TTL(ctx, auth.StoreKey("ticket", login.Ticket)).Result()
		require.NoError(t, err)
		require.InDelta(t, (5 * time.Minute).Seconds(), ttl.Seconds(), 2)
		code, err = totp.GenerateCode(uri.Query().Get("secret"), clock)
		require.NoError(t, err)
		verified, err := storeAuth.Verify(ctx, &pb.StoreVerifyRequest{Ticket: login.Ticket, Code: code}, "192.0.2.2")
		require.NoError(t, err)
		_, err = storeAuth.Verify(ctx, &pb.StoreVerifyRequest{Ticket: login.Ticket, Code: code}, "192.0.2.2")
		require.Error(t, err)
		p, _, err := storeAuth.Authenticate(ctx, "Bearer "+verified.AccessToken)
		require.NoError(t, err)
		require.NoError(t, storeAuth.Logout(ctx, p))
		_, _, err = storeAuth.Authenticate(ctx, "Bearer "+verified.AccessToken)
		require.Error(t, err)
		login, err = storeAuth.Login(ctx, &pb.StoreLoginRequest{Email: "test-only-b@example.invalid", Password: "TestOnly-Store1!"}, "192.0.2.2")
		require.NoError(t, err)
		for range 5 {
			_, err = storeAuth.Verify(ctx, &pb.StoreVerifyRequest{Ticket: login.Ticket, Code: "bad"}, "192.0.2.2")
			require.Error(t, err)
		}
		_, err = storeAuth.Verify(ctx, &pb.StoreVerifyRequest{Ticket: login.Ticket, Code: code}, "192.0.2.2")
		require.Error(t, err)
	})
	t.Run("U-011 batch timeout leaves review and terminal orders and audit intact", func(t *testing.T) {
		for range 3 {
			create(a)
		}
		pending := proof(create(a), a, strings.Repeat("e", 64))
		clock = clock.Add(24 * time.Hour)
		count, err := repo.TimeoutOrders(ctx, clock, 2)
		require.NoError(t, err)
		require.Equal(t, 2, count)
		o, err := repo.GetOrder(ctx, pending.Id, a.CustomerID)
		require.NoError(t, err)
		require.Equal(t, "PENDING_REVIEW", o.Status)
		o, err = repo.GetOrder(ctx, approved.Id, a.CustomerID)
		require.NoError(t, err)
		require.Equal(t, "APPROVED", o.Status)
		_, err = repo.CleanupCheckEvents(ctx, clock, 0)
		require.Error(t, err)
		_, err = repo.CleanupIdempotency(ctx, clock, 1001)
		require.Error(t, err)
	})
	t.Run("R-TASK-01 durable mail retry lease recovery and periodic dedup", func(t *testing.T) {
		sink.Fail(true)
		require.NoError(t, repo.TestStoreMail(ctx, seller.ID, "test-only-retry@example.invalid", clock))
		ids, err := repo.PendingMail(ctx, clock, 100)
		require.NoError(t, err)
		require.Len(t, ids, 1)
		job, err := lictask.NewMail(ids[0])
		require.NoError(t, err)
		require.Error(t, worker.Mail(ctx, job))
		row, err := d.Client.Outbox.Get(ctx, ids[0])
		require.NoError(t, err)
		require.Equal(t, outbox.StatusRETRY, row.Status)
		require.Equal(t, int32(1), row.Attempts)
		require.True(t, row.NextAttemptAt.Equal(clock.Add(time.Minute)))
		require.Equal(t, "SMTP delivery failed (SMTP 451)", row.LastError)
		clock = clock.Add(time.Minute)
		sink.Fail(false)
		restarted := &lictask.Tasks{Repo: NewStoreRepo(d), Now: now, Send: worker.Send, Config: worker.Config}
		require.NoError(t, restarted.Mail(ctx, job))
		count := len(sink.Messages())
		require.NoError(t, restarted.Mail(ctx, job))
		require.Len(t, sink.Messages(), count)
		row, err = d.Client.Outbox.Get(ctx, row.ID)
		require.NoError(t, err)
		require.Equal(t, outbox.StatusSUCCEEDED, row.Status)
		payload, err := d.secrets.Decrypt(biz.SecretRef{Purpose: biz.OutboxPayload, ID: row.ID}, row.PayloadCiphertext)
		require.NoError(t, err)
		require.Equal(t, "{}", string(payload))
		require.NoError(t, repo.TestStoreMail(ctx, seller.ID, "test-only-lease@example.invalid", clock))
		ids, err = repo.PendingMail(ctx, clock, 100)
		require.NoError(t, err)
		require.Len(t, ids, 1)
		leased, err := repo.LeaseMail(ctx, ids[0], clock, time.Minute)
		require.NoError(t, err)
		require.NotNil(t, leased)
		again, err := repo.LeaseMail(ctx, ids[0], clock, time.Minute)
		require.NoError(t, err)
		require.Nil(t, again)
		clock = clock.Add(time.Minute)
		job, err = lictask.NewMail(ids[0])
		require.NoError(t, err)
		require.NoError(t, restarted.Mail(ctx, job))
		require.NoError(t, repo.TestStoreMail(ctx, seller.ID, "test-only-expired@example.invalid", clock))
		ids, err = repo.PendingMail(ctx, clock, 100)
		require.NoError(t, err)
		require.Len(t, ids, 1)
		clock = clock.Add(24 * time.Hour)
		job, err = lictask.NewMail(ids[0])
		require.NoError(t, err)
		require.NoError(t, restarted.Mail(ctx, job))
		row, err = d.Client.Outbox.Get(ctx, ids[0])
		require.NoError(t, err)
		require.Equal(t, outbox.StatusFAILED, row.Status)
		mails, err := repo.ListStoreMail(ctx, &paging.PagingRequest{})
		require.NoError(t, err)
		require.NotZero(t, mails.Total)
		queue := asynq.NewClient(asynq.RedisClientOpt{Addr: redisClient.Options().Addr, DB: 2})
		defer func() { require.NoError(t, queue.Close()) }()
		for _, periodic := range lictask.PeriodicTasks() {
			_, err = queue.EnqueueContext(ctx, periodic, lictask.PeriodicOptions()...)
			require.NoError(t, err)
			_, err = queue.EnqueueContext(ctx, periodic, lictask.PeriodicOptions()...)
			require.ErrorIs(t, err, asynq.ErrDuplicateTask)
		}
	})
	t.Run("U-011 cleanup cutoff and batch boundaries", func(t *testing.T) {
		before := clock.Add(-90 * 24 * time.Hour)
		for range 3 {
			require.NoError(t, d.Client.CheckEvent.Create().SetSourceIP("127.0.0.1").SetResult("test-only-old").SetCreatedAt(before.Add(-time.Second)).Exec(ctx))
		}
		boundary, err := d.Client.CheckEvent.Create().SetSourceIP("127.0.0.1").SetResult("test-only-boundary").SetCreatedAt(before).Save(ctx)
		require.NoError(t, err)
		n, err := repo.CleanupCheckEvents(ctx, before, 2)
		require.NoError(t, err)
		require.Equal(t, 2, n)
		n, err = repo.CleanupCheckEvents(ctx, before, 2)
		require.NoError(t, err)
		require.Equal(t, 1, n)
		_, err = d.Client.CheckEvent.Get(ctx, boundary.ID)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO lic_idempotency_records(created_at,updated_at,service,identity_kind,identity_id,key_hash,fingerprint,result,writer_xid,expires_at) VALUES(now(),now(),'license','account',$1,$2,'v1:test-only',decode('','hex'),pg_current_xact_id()::text,$3)`, a.AccountID, strings.Repeat("f", 64), clock)
		require.NoError(t, err)
		n, err = repo.CleanupIdempotency(ctx, clock, 1)
		require.NoError(t, err)
		require.LessOrEqual(t, n, 1)
		var kept int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM lic_idempotency_records WHERE key_hash=$1", strings.Repeat("f", 64)).Scan(&kept))
		require.Equal(t, 1, kept)
		approvedRow, err := d.Client.Order.Get(ctx, approved.Id)
		require.NoError(t, err)
		require.Equal(t, "APPROVED", string(approvedRow.Status))
	})
}

func httpErrorCode(err error) int { return int(kerrors.Code(err)) }
