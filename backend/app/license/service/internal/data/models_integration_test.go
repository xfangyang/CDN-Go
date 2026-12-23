//go:build integration

package data

import (
	"os"
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	atlas "ariga.io/atlas/sql/migrate"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/account"
	"cdn-go/app/license/service/internal/data/ent/activationcode"
	"cdn-go/app/license/service/internal/data/ent/changelog"
	entMigrate "cdn-go/app/license/service/internal/data/ent/migrate"
	"cdn-go/app/license/service/internal/data/ent/order"
	"cdn-go/app/license/service/migrations"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/idempotency"
	"cdn-go/pkg/migrate"
	"cdn-go/pkg/money"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/lib/pq"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func modelDatabase(t *testing.T) (context.Context, *sql.DB, *Data) {
	t.Helper()
	if admin := os.Getenv("LOCAL_PG"); admin != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		t.Cleanup(cancel)
		root, err := sql.Open("postgres", admin)
		require.NoError(t, err)
		name := fmt.Sprintf("lic_local_%d", time.Now().UnixNano())
		_, err = root.ExecContext(ctx, "CREATE DATABASE "+name)
		require.NoError(t, err)
		db, err := sql.Open("postgres", strings.Replace(admin, "/postgres?", "/"+name+"?", 1))
		require.NoError(t, err)
		t.Cleanup(func() {
			_ = db.Close()
			_, _ = root.ExecContext(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
			_ = root.Close()
		})
		keys, err := crypto.NewKeyring("test-only", map[string][]byte{"test-only": bytes.Repeat([]byte{0x45}, 32)})
		require.NoError(t, err)
		d, err := New(entsql.OpenDB(dialect.Postgres, db), keys)
		require.NoError(t, err)
		return ctx, db, d
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	port := network.MustParsePort("5432/tcp")
	postgres, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24",
			ExposedPorts: []string{"5432/tcp"},
			Tmpfs:        map[string]string{"/var/lib/postgresql/data": "rw,size=256m"},
			Env:          map[string]string{"POSTGRES_DB": "license_models_test", "POSTGRES_USER": "test_only_user", "POSTGRES_PASSWORD": "Test-only-model-password"},
			HostConfigModifier: func(host *container.HostConfig) {
				host.PortBindings = network.PortMap{port: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
			},
			WaitingFor: wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
		}, Started: true,
	})
	if postgres != nil {
		t.Cleanup(func() {
			stop, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			require.NoError(t, postgres.Terminate(stop))
		})
	}
	require.NoError(t, err)
	ports, err := postgres.Ports(ctx)
	require.NoError(t, err)
	require.Len(t, ports[port], 1)
	require.Equal(t, "127.0.0.1", ports[port][0].HostIP.String())
	address := net.JoinHostPort("127.0.0.1", ports[port][0].HostPort)
	db, err := sql.Open("postgres", "postgres://test_only_user:Test-only-model-password@"+address+"/license_models_test?sslmode=disable")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.Eventually(t, func() bool { return db.PingContext(ctx) == nil }, 30*time.Second, 100*time.Millisecond)
	keys, err := crypto.NewKeyring("test-only", map[string][]byte{"test-only": bytes.Repeat([]byte{0x45}, 32)})
	require.NoError(t, err)
	d, err := New(entsql.OpenDB(dialect.Postgres, db), keys)
	require.NoError(t, err)
	return ctx, db, d
}

func applyModels(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.License})
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
}

// M1-01/R-LIC-01：整批迁移失败无残留；合法旧空历史升级且两次执行不重复。
// Batch failure leaves no partial tables; valid empty history upgrades idempotently.
func TestM101MigrationRollbackAndEmptyHistoryUpgrade(t *testing.T) {
	ctx, db, _ := modelDatabase(t)
	initial, err := migrations.Files.ReadFile("0001_initial.sql")
	require.NoError(t, err)
	broken := []byte("CREATE TABLE lic_test_partial(id bigint); SELECT missing_function_for_test();")
	hash, err := atlas.NewHashFile([]atlas.File{atlas.NewLocalFile("0001_initial.sql", initial), atlas.NewLocalFile("0002_test_failure.sql", broken)})
	require.NoError(t, err)
	sum, err := hash.MarshalText()
	require.NoError(t, err)
	files := fstest.MapFS{"0001_initial.sql": {Data: initial}, "0002_test_failure.sql": {Data: broken}, "atlas.sum": {Data: sum}}
	runner, err := migrate.New(files, migrate.Options{Service: migrate.License})
	require.NoError(t, err)
	require.Error(t, runner.Apply(ctx, db))
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public'").Scan(&count))
	require.Zero(t, count)
	_, err = db.ExecContext(ctx, `CREATE TABLE lic_schema_migrations(position bigint PRIMARY KEY, name text NOT NULL UNIQUE, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP)`)
	require.NoError(t, err)
	runner, err = migrate.New(migrations.Files, migrate.Options{Service: migrate.License})
	require.NoError(t, err)
	require.ErrorIs(t, runner.Check(ctx, db), migrate.ErrPending)
	applyModels(t, ctx, db)
	applyModels(t, ctx, db)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM lic_schema_migrations").Scan(&count))
	require.Equal(t, 2, count)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public'").Scan(&count))
	require.Equal(t, len(entMigrate.Tables)+1, count)
	// bigint 身份、UTC 时间和数值精度从真实目录读取，不只检查生成代码。
	// Inspect real PostgreSQL types, not only generated descriptors.
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name <> 'lic_schema_migrations' AND (column_name='id' OR column_name LIKE '%\_id' ESCAPE '\') AND column_name NOT IN ('deployment_id','signing_key_id') AND data_type <> 'bigint'`).Scan(&count))
	require.Zero(t, count)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND column_name LIKE '%\_at' ESCAPE '\' AND data_type <> 'timestamp with time zone'`).Scan(&count))
	require.Zero(t, count)
	var precision, scale int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT numeric_precision,numeric_scale FROM information_schema.columns WHERE table_name='lic_orders' AND column_name='amount_due'`).Scan(&precision, &scale))
	require.Equal(t, 20, precision)
	require.Equal(t, 6, scale)
}

type modelSeed struct{ customer, template, license, wallet, product, reviewer uint64 }

func seedModels(t *testing.T, ctx context.Context, c *ent.Client) modelSeed {
	t.Helper()
	customer, err := c.Customer.Create().SetID(9007199254740993).SetName("test-only-customer").Save(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(9007199254740993), customer.ID)
	template, err := c.Template.Create().SetName("test-only-template").SetDurationDays(30).SetNodeLimit(5).Save(ctx)
	require.NoError(t, err)
	license, err := c.License.Create().SetCustomerID(customer.ID).SetTemplateID(template.ID).SetDurationDays(30).SetNodeLimit(5).Save(ctx)
	require.NoError(t, err)
	wallet, err := c.PaymentWallet.Create().SetName("test-only-wallet").SetAddress("test-only-not-a-real-wallet").Save(ctx)
	require.NoError(t, err)
	price, err := money.Parse("12.345678")
	require.NoError(t, err)
	product, err := c.StorePackage.Create().SetName("test-only-package").SetTemplateID(template.ID).SetPrice(price).Save(ctx)
	require.NoError(t, err)
	reviewer, err := c.Account.Create().SetKind(account.KindSELLER).SetUsername("test-only-seller").SetPasswordHash("test-only-not-a-password-hash").Save(ctx)
	require.NoError(t, err)
	return modelSeed{customer.ID, template.ID, license.ID, wallet.ID, product.ID, reviewer.ID}
}

func createOrder(c *ent.Client, s modelSeed, number string, due money.Amount) *ent.OrderCreate {
	return c.Order.Create().SetNumber(number).SetKind(order.KindPURCHASE).SetCustomerID(s.customer).SetTemplateID(s.template).SetStorePackageID(s.product).SetPaymentWalletID(s.wallet).SetWalletAddress("test-only-not-a-real-wallet").SetDurationDays(30).SetNodeLimit(5).SetAmountDue(due).SetExpiresAt(time.Now().UTC().Add(24 * time.Hour))
}

// R-FIN-02/03、U-012/013：金额无损、账号一一对应、已审核交易哈希并发唯一，快照和终态不可普通更新。
// Exact money, one-to-one ownership, concurrent payment uniqueness, immutable snapshots and terminal states.
func TestM101MoneyOwnershipAndApprovedOrderConstraints(t *testing.T) {
	ctx, db, d := modelDatabase(t)
	applyModels(t, ctx, db)
	s := seedModels(t, ctx, d.Client)
	for i, value := range []string{"0", "0.000001", "12.345678", "99999999999999.999999"} {
		amount, err := money.Parse(value)
		require.NoError(t, err)
		created, err := createOrder(d.Client, s, fmt.Sprintf("test-money-%d", i), amount).Save(ctx)
		require.NoError(t, err)
		read, err := d.Client.Order.Get(ctx, created.ID)
		require.NoError(t, err)
		require.Equal(t, value, read.AmountDue.String())
		require.Nil(t, read.AmountReceived)
		_, err = d.Client.Order.UpdateOneID(created.ID).SetNodeLimit(99).Save(ctx)
		require.Error(t, err)
		_, err = d.Client.Order.UpdateOneID(created.ID).AddNodeLimit(1).Save(ctx)
		require.Error(t, err)
		_, err = d.Client.Order.UpdateOneID(created.ID).AppendFeatures([]string{"test-only-unpurchased-feature"}).Save(ctx)
		require.Error(t, err)
	}
	for _, invalid := range []string{"1.0000001", "100000000000000", "NaN", "1e3"} {
		_, err := money.Parse(invalid)
		require.Error(t, err)
	}
	negative, err := money.Parse("-1")
	require.NoError(t, err)
	_, err = createOrder(d.Client, s, "test-negative", negative).Save(ctx)
	require.Error(t, err)
	store, err := d.Client.Account.Create().SetKind(account.KindSTORE).SetUsername("test-only-store").SetPasswordHash("test-only-password-hash").Save(ctx)
	require.NoError(t, err)
	_, err = d.Client.StoreAccount.Create().SetAccountID(store.ID).SetCustomerID(s.customer).SetEmail("test-store@example.invalid").Save(ctx)
	require.NoError(t, err)
	_, err = d.Client.StoreAccount.Create().SetAccountID(store.ID).SetCustomerID(s.customer).SetEmail("another@example.invalid").Save(ctx)
	require.Error(t, err)
	err = d.Client.Customer.DeleteOneID(s.customer).Exec(ctx)
	require.Error(t, err)
	due, err := money.Parse("12.345678")
	require.NoError(t, err)
	first, err := createOrder(d.Client, s, "test-race-1", due).SetStatus(order.StatusPENDING_REVIEW).SetTransactionHash(strings.Repeat("a", 64)).Save(ctx)
	require.NoError(t, err)
	second, err := createOrder(d.Client, s, "test-race-2", due).SetStatus(order.StatusPENDING_REVIEW).SetTransactionHash(strings.Repeat("a", 64)).Save(ctx)
	require.NoError(t, err)
	start := make(chan struct{})
	results := make(chan error, 2)
	var group sync.WaitGroup
	for _, id := range []uint64{first.ID, second.ID} {
		group.Go(func() {
			<-start
			_, err := d.Client.Order.UpdateOneID(id).SetStatus(order.StatusAPPROVED).SetLicenseID(s.license).SetReviewerID(s.reviewer).SetReviewedAt(time.Now().UTC()).SetAmountReceived(due).Save(ctx)
			results <- err
		})
	}
	close(start)
	group.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else {
			require.True(t, ent.IsConstraintError(err), "loser must fail at the unique constraint")
		}
	}
	require.Equal(t, 1, success)
	approved, err := d.Client.Order.Query().Where(order.StatusEQ(order.StatusAPPROVED)).Only(ctx)
	require.NoError(t, err)
	_, err = d.Client.Order.UpdateOneID(approved.ID).SetStatus(order.StatusCANCELLED).Save(ctx)
	require.Error(t, err)
	_, err = d.Client.Order.Update().SetStatus(order.StatusCANCELLED).Save(ctx)
	require.Error(t, err)
	require.Error(t, d.Client.Order.DeleteOneID(approved.ID).Exec(ctx))
	_, err = createOrder(d.Client, s, "invalid-approved", due).SetStatus(order.StatusAPPROVED).Save(ctx)
	require.Error(t, err)
	log, err := d.Client.ChangeLog.Create().SetAction("test-only-action").SetActorKind(changelog.ActorKindSELLER).SetActorID(s.reviewer).SetLicenseID(s.license).Save(ctx)
	require.NoError(t, err)
	_, err = d.Client.ChangeLog.UpdateOneID(log.ID).SetReason("rewrite").Save(ctx)
	require.Error(t, err)
	require.Error(t, d.Client.ChangeLog.DeleteOneID(log.ID).Exec(ctx))
}

// R-LIC-01/03、U-008/009：未显式解绑的记录占用唯一性；旧码撤销才允许重领，密文不跨归属复用。
// Unreleased bindings remain unique; revocation precedes a replacement code; ciphertext is owner-bound.
func TestM101BindingActivationAndSecretPersistence(t *testing.T) {
	ctx, db, d := modelDatabase(t)
	applyModels(t, ctx, db)
	s := seedModels(t, ctx, d.Client)
	ref := biz.SecretRef{Purpose: biz.InstanceCredential, ID: 9007199254740995}
	sealed, err := d.secrets.Encrypt(ref, []byte("test-only-instance-credential"))
	require.NoError(t, err)
	build := func() *ent.BindingCreate {
		return d.Client.Binding.Create().SetID(ref.ID).SetLicenseID(s.license).SetGeneration(1).SetDeploymentID("00000000-0000-4000-8000-000000000001").SetBoundIP("192.0.2.1").SetCredentialHash(strings.Repeat("b", 64)).SetCredentialCiphertext(sealed)
	}
	active, err := build().Save(ctx)
	require.NoError(t, err)
	read, err := d.Client.Binding.Get(ctx, active.ID)
	require.NoError(t, err)
	plain, err := d.secrets.Decrypt(ref, *read.CredentialCiphertext)
	require.NoError(t, err)
	require.Equal(t, "test-only-instance-credential", string(plain))
	_, err = d.secrets.Decrypt(biz.SecretRef{Purpose: biz.AccountTOTP, ID: ref.ID}, *read.CredentialCiphertext)
	require.Error(t, err)
	_, err = d.secrets.Decrypt(biz.SecretRef{Purpose: ref.Purpose, ID: ref.ID + 1}, *read.CredentialCiphertext)
	require.Error(t, err)
	_, err = build().SetID(ref.ID + 1).SetGeneration(2).SetDeploymentID("00000000-0000-4000-8000-000000000002").Save(ctx)
	require.Error(t, err)
	other, err := d.Client.License.Create().SetCustomerID(s.customer).SetTemplateID(s.template).SetDurationDays(1).SetNodeLimit(1).Save(ctx)
	require.NoError(t, err)
	_, err = build().SetID(ref.ID + 2).SetLicenseID(other.ID).Save(ctx)
	require.Error(t, err)
	// R-LIC-08：两个并发激活候选即使部署不同，也不能占用同一授权。
	// Distinct deployments racing for the same license cannot both bind.
	start := make(chan struct{})
	results := make(chan error, 2)
	var competitors sync.WaitGroup
	for i := range 2 {
		competitors.Go(func() {
			<-start
			_, err := build().SetID(ref.ID + 10 + uint64(i)).SetLicenseID(other.ID).SetGeneration(uint64(i + 1)).SetDeploymentID(fmt.Sprintf("00000000-0000-4000-8000-%012d", i+10)).Save(ctx)
			results <- err
		})
	}
	close(start)
	competitors.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		} else {
			require.True(t, ent.IsConstraintError(err))
		}
	}
	require.Equal(t, 1, winners)
	_, err = d.Client.Binding.UpdateOneID(active.ID).SetReleasedAt(time.Now().UTC()).ClearCredentialCiphertext().Save(ctx)
	require.NoError(t, err)
	_, err = build().SetID(ref.ID + 3).SetGeneration(2).SetCredentialCiphertext("test-only-plaintext").Save(ctx)
	require.Error(t, err)
	_, err = build().SetID(ref.ID + 3).SetGeneration(2).Save(ctx)
	require.NoError(t, err)
	code := func() *ent.ActivationCodeCreate {
		return d.Client.ActivationCode.Create().SetLicenseID(s.license).SetPurpose(activationcode.PurposeINITIAL).SetGeneration(1).SetCodeHash(strings.Repeat("c", 64)).SetExpiresAt(time.Now().UTC().Add(time.Hour))
	}
	initial, err := code().Save(ctx)
	require.NoError(t, err)
	_, err = code().SetCodeHash(strings.Repeat("d", 64)).Save(ctx)
	require.Error(t, err)
	_, err = d.Client.ActivationCode.UpdateOneID(initial.ID).SetRevokedAt(time.Now().UTC()).Save(ctx)
	require.NoError(t, err)
	_, err = code().SetCodeHash(strings.Repeat("d", 64)).SetGeneration(2).Save(ctx)
	require.NoError(t, err)
	_, err = d.Client.License.UpdateOneID(s.license).SetFirstActivatedAt(time.Now().UTC()).Save(ctx)
	require.Error(t, err)
	_, err = d.Client.Customer.Create().SetID(^uint64(0)).SetName("out-of-signed-bigint").Save(ctx)
	require.Error(t, err)
}

// M1-01/第 6.2 节第 11 条：授权库幂等与业务行共享事务，nil 结果存空字节，失败/取消/异常回滚。
// License idempotency shares the business transaction and stores non-null empty results; all failure paths roll back.
func TestM101TransactionIdempotencyAndRollback(t *testing.T) {
	ctx, db, d := modelDatabase(t)
	applyModels(t, ctx, db)
	executor, err := idempotency.New("cdn-license", "test-action")
	require.NoError(t, err)
	req := idempotency.Request{Identity: idempotency.Identity{Kind: "seller", ID: 9007199254740993}, Key: "test-only-key", Action: "test-action", Normalized: []byte("test")}
	authorize := func(context.Context) error { return nil }
	work := func(repos biz.TransactionRepositories, fail bool) error {
		_, err := executor.Execute(ctx, repos.Idempotency(), req, authorize, func(ctx context.Context) ([]byte, error) {
			tx := repos.(*transactionRepositories).idempotency.tx
			if _, err := tx.Customer.Create().SetName("transaction-only").Save(ctx); err != nil {
				return nil, err
			}
			return nil, nil
		})
		if err != nil {
			return err
		}
		if fail {
			return fmt.Errorf("test-only-business-failure")
		}
		return nil
	}
	require.Error(t, d.WithinTransaction(ctx, func(r biz.TransactionRepositories) error { return work(r, true) }))
	count, err := d.Client.Customer.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	count, err = d.Client.IdempotencyRecord.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	require.NoError(t, d.WithinTransaction(ctx, func(r biz.TransactionRepositories) error { return work(r, false) }))
	require.NoError(t, d.WithinTransaction(ctx, func(r biz.TransactionRepositories) error {
		result, err := executor.Execute(ctx, r.Idempotency(), req, authorize, func(context.Context) ([]byte, error) { return nil, fmt.Errorf("must not run on replay") })
		require.True(t, result.Replayed)
		return err
	}))
	var empty bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT result IS NOT NULL AND octet_length(result)=0 FROM lic_idempotency_records").Scan(&empty))
	require.True(t, empty)
	require.NoError(t, d.WithinTransaction(ctx, func(r biz.TransactionRepositories) error {
		changed := req
		changed.Normalized = []byte("different")
		_, err := executor.Execute(ctx, r.Idempotency(), changed, authorize, func(context.Context) ([]byte, error) { return nil, nil })
		require.ErrorIs(t, err, idempotency.ErrConflict)
		return nil
	}))
	require.Panics(t, func() {
		_ = d.WithinTransaction(ctx, func(r biz.TransactionRepositories) error {
			_, err := r.(*transactionRepositories).idempotency.tx.Customer.Create().SetName("must-rollback-panic").Save(ctx)
			require.NoError(t, err)
			panic("test-only-panic")
		})
	})
	cancelCtx, cancel := context.WithCancel(ctx)
	require.Error(t, d.WithinTransaction(cancelCtx, func(r biz.TransactionRepositories) error {
		_, err := r.(*transactionRepositories).idempotency.tx.Customer.Create().SetName("must-rollback-cancel").Save(cancelCtx)
		cancel()
		return err
	}))
	count, err = d.Client.Customer.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}
