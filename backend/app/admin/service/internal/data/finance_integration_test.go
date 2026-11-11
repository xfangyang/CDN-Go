//go:build integration

package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/balancetxn"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"
	"cdn-go/app/admin/service/internal/data/ent/order"
	"cdn-go/app/admin/service/internal/data/ent/user"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/app/admin/service/migrations"
	appjwt "cdn-go/pkg/jwt"
	idemHeader "cdn-go/pkg/middleware/idempotency"
	"cdn-go/pkg/migrate"
	"cdn-go/pkg/money"

	atlas "ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	kratosHTTP "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const m505Wallet = "TDYAmdyxXfCJ125Vta6U7ZurFcA7SfWXYg" // synthetic receiving address

// §17.1: the finance migration preserves existing data and rolls back as a unit.
func TestM505PostgresMigrationAndRollback(t *testing.T) {
	db, _ := migrationStartupPostgres(t)
	ctx := t.Context()
	entries, err := fs.ReadDir(migrations.Files, ".")
	require.NoError(t, err)
	priorFiles := fstest.MapFS{}
	var files []atlas.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") || name >= "0027_" {
			continue
		}
		raw, err := migrations.Files.ReadFile(name)
		require.NoError(t, err)
		priorFiles[name] = &fstest.MapFile{Data: raw}
		files = append(files, atlas.NewLocalFile(name, raw))
	}
	checksum, err := atlas.NewHashFile(files)
	require.NoError(t, err)
	raw, err := checksum.MarshalText()
	require.NoError(t, err)
	priorFiles["atlas.sum"] = &fstest.MapFile{Data: raw}
	prior, err := migrate.New(priorFiles, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, prior.Apply(ctx, db))
	const preserved = "FAKE-M505-PRIOR-COUPON"
	_, err = db.ExecContext(ctx, `
		INSERT INTO cdn_coupon (created_at, updated_at, code, discount_type, discount_value, min_amount, categories, plan_ids, starts_at, ends_at)
		VALUES (now(), now(), $1, 'AMOUNT', 1, 0, '[]', '[]', now(), now() + interval '1 hour')`, preserved)
	require.NoError(t, err)
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "CREATE TABLE cdn_balance_txn (probe bigint)")
	require.NoError(t, err)
	require.ErrorContains(t, runner.Apply(ctx, db), "0027_finance.sql")
	require.ErrorIs(t, runner.Check(ctx, db), migrate.ErrPending)
	var empty bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('cdn_order') IS NULL AND to_regclass('cdn_payment_wallet') IS NULL").Scan(&empty))
	require.True(t, empty)
	_, err = db.ExecContext(ctx, "DROP TABLE cdn_balance_txn")
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cdn_coupon WHERE code=$1", preserved).Scan(&count))
	require.Equal(t, 1, count)
}

type m505Fixture struct {
	ctx                 context.Context
	db                  *sql.DB
	client              *ent.Client
	repo                *FinanceRepo
	admin, otherAdmin   uint32
	customer, otherUser uint32
	now                 time.Time
}

func newM505(t *testing.T) *m505Fixture {
	t.Helper()
	return newM505WithDriver(t, "pgx")
}

func newM505WithDriver(t *testing.T, driver string) *m505Fixture {
	t.Helper()
	db, dsn := migrationStartupPostgres(t)
	ctx := enttest.NewSystemViewerCtx(t.Context())
	runner, err := migrate.New(migrations.Files, migrate.Options{Service: migrate.Master})
	require.NoError(t, err)
	require.NoError(t, runner.Apply(ctx, db))
	require.NoError(t, runner.Check(ctx, db))
	if driver != "pgx" {
		db, err = sql.Open(driver, dsn)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, db.Close()) })
		require.NoError(t, db.PingContext(ctx))
	}
	c := ent.NewClient(ent.Driver(&auditDriver{Driver: entsql.OpenDB(dialect.Postgres, db)}))
	r, err := NewFinanceRepo(c, nil)
	require.NoError(t, err)
	account := func(name, kind string) uint32 {
		row, err := c.User.Create().SetUsername(name).SetUserType(kind).SetTenantID(0).SetStatus(user.StatusNormal).Save(ctx)
		require.NoError(t, err)
		return row.ID
	}
	f := &m505Fixture{
		ctx: ctx, db: db, client: c, repo: r, now: time.Date(2026, 5, 31, 16, 0, 0, 0, time.UTC),
		admin: account("test_m505_admin", appjwt.UserTypeAdmin), otherAdmin: account("test_m505_reviewer", appjwt.UserTypeAdmin),
		customer: account("test_m505_customer", appjwt.UserTypeCustomer), otherUser: account("test_m505_other", appjwt.UserTypeCustomer),
	}
	r.now = func() time.Time { return f.now }
	return f
}

// m505Idempotent goes through the actual middleware header extractor.
func m505Idempotent[T any](ctx context.Context, key string, work func(context.Context) (T, error)) (value T, err error) {
	srv := kratosHTTP.NewServer(kratosHTTP.Middleware(idemHeader.Server()))
	srv.Route("/").POST("/test", func(h kratosHTTP.Context) error {
		_, err = h.Middleware(func(ctx context.Context, _ any) (any, error) {
			value, err = work(ctx)
			return nil, err
		})(h, nil)
		return err
	})
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/test", nil)
	req.Header.Set(idemHeader.Header, key)
	srv.ServeHTTP(httptest.NewRecorder(), req)
	return value, err
}

func (f *m505Fixture) wallet(t *testing.T, enabled bool) *pb.PaymentWallet {
	t.Helper()
	got, err := f.repo.CreateWallet(f.ctx, f.admin, &pb.CreatePaymentWalletRequest{
		Data: &pb.PaymentWalletInput{Name: trans.Ptr("FAKE M5-05 wallet"), Address: trans.Ptr(m505Wallet), Enabled: &enabled},
	})
	require.NoError(t, err)
	return got
}

func (f *m505Fixture) recharge(t *testing.T, who uint32, wallet uint64) *pb.Order {
	t.Helper()
	got, err := f.repo.CreateRecharge(f.ctx, who, &pb.CreateRechargeRequest{WalletId: wallet, Amount: "10.000001"})
	require.NoError(t, err)
	return got
}

func (f *m505Fixture) proof(t *testing.T, who uint32, id uint64, hash string) *pb.Order {
	t.Helper()
	got, err := f.repo.SubmitRechargeProof(f.ctx, who, &pb.SubmitRechargeProofRequest{Id: id, TxHash: hash})
	require.NoError(t, err)
	return got
}

func (f *m505Fixture) balance(t *testing.T, who uint32, want string) {
	t.Helper()
	got, err := f.repo.GetBalance(f.ctx, uint64(who))
	require.NoError(t, err)
	require.Equal(t, want, got.Amount)
	require.Equal(t, "USDT", got.Currency)
}

func (f *m505Fixture) verifyAudit(t *testing.T, resource string, eventName string, operator uint32, amount string) financeAudit {
	t.Helper()
	rows, err := f.client.OperationAuditLog.Query().Where(operationauditlog.ResourceTypeEQ(resource), operationauditlog.SuccessEQ(true)).All(f.ctx)
	require.NoError(t, err)
	var found []financeAudit
	for _, row := range rows {
		require.NotNil(t, row.AfterData)
		var event financeAudit
		require.NoError(t, json.Unmarshal([]byte(*row.AfterData), &event))
		if event.Event == eventName {
			require.Equal(t, operator, *row.UserID)
			require.Equal(t, amount, event.Amount)
			found = append(found, event)
		}
	}
	require.Len(t, found, 1, "event %s", eventName)
	return found[0]
}

func TestM505PostgresRechargeLifecycle_R_FIN_01_02_03_06_08(t *testing.T) {
	f := newM505(t)
	w := f.wallet(t, false)
	input := &pb.CreateRechargeRequest{WalletId: w.Id, Amount: "10.000001"}
	_, err := f.repo.CreateRecharge(f.ctx, f.customer, input)
	require.True(t, pb.IsFinanceErrorReasonWalletUnavailable(err), "%v", err)
	w = f.wallet(t, true)
	input.WalletId = w.Id
	created, err := m505Idempotent(f.ctx, "TEST-M505-create", func(ctx context.Context) (*pb.Order, error) {
		return f.repo.CreateRecharge(ctx, f.customer, input)
	})
	require.NoError(t, err)
	require.Equal(t, pb.OrderStatus_ORDER_STATUS_AWAITING_TRANSFER, created.Status)
	require.Equal(t, "10.000001", created.PayableAmount)
	require.Equal(t, m505Wallet, created.Wallet.Address)
	require.Equal(t, "TRC20", created.Wallet.Network)
	rejectOrder := f.recharge(t, f.customer, w.Id)
	cancelOrder := f.recharge(t, f.customer, w.Id)
	other := f.recharge(t, f.otherUser, w.Id)

	change := &pb.UpdatePaymentWalletRequest{Id: w.Id, Revision: w.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"enabled", "name"}},
		Data: &pb.PaymentWalletInput{Enabled: trans.Ptr(false), Name: trans.Ptr("FAKE edited wallet")}}
	updatedWallet, err := f.repo.UpdateWallet(f.ctx, f.admin, change)
	require.NoError(t, err)
	require.False(t, updatedWallet.Enabled)
	_, err = f.repo.UpdateWallet(f.ctx, f.admin, change)
	require.True(t, pb.IsFinanceErrorReasonConflictRevision(err), "%v", err)
	available, err := f.repo.ListPaymentDestinations(f.ctx, &paging.PagingRequest{})
	require.NoError(t, err)
	require.Zero(t, available.Total)
	_, err = f.repo.CreateRecharge(f.ctx, f.customer, input)
	require.True(t, pb.IsFinanceErrorReasonWalletUnavailable(err), "%v", err)
	replay, err := m505Idempotent(f.ctx, "TEST-M505-create", func(ctx context.Context) (*pb.Order, error) {
		return f.repo.CreateRecharge(ctx, f.customer, input)
	})
	require.NoError(t, err)
	require.True(t, proto.Equal(created, replay))

	_, err = f.repo.GetOwnOrder(f.ctx, f.customer, other.Id)
	require.True(t, pb.IsFinanceErrorReasonNotFound(err), "%v", err)
	_, err = f.repo.CancelRecharge(f.ctx, f.otherUser, &pb.CancelRechargeRequest{Id: created.Id})
	require.True(t, pb.IsFinanceErrorReasonNotFound(err), "%v", err)
	hash := strings.Repeat("aB", 32)
	_, err = f.repo.SubmitRechargeProof(f.ctx, f.customer, &pb.SubmitRechargeProofRequest{Id: created.Id, TxHash: "FAKE-malformed"})
	require.True(t, pb.IsFinanceErrorReasonInvalidHash(err), "%v", err)
	_, err = f.repo.SubmitRechargeProof(f.ctx, f.otherUser, &pb.SubmitRechargeProofRequest{Id: created.Id, TxHash: hash})
	require.True(t, pb.IsFinanceErrorReasonNotFound(err), "%v", err)
	proof := func(hash string) (*pb.Order, error) {
		return m505Idempotent(f.ctx, "TEST-M505-proof", func(ctx context.Context) (*pb.Order, error) {
			return f.repo.SubmitRechargeProof(ctx, f.customer, &pb.SubmitRechargeProofRequest{Id: created.Id, TxHash: hash})
		})
	}
	submitted, err := proof(hash)
	require.NoError(t, err)
	require.Equal(t, strings.ToLower(hash), submitted.GetTxHash())
	_, err = f.repo.CancelRecharge(f.ctx, f.customer, &pb.CancelRechargeRequest{Id: created.Id})
	require.True(t, pb.IsFinanceErrorReasonInvalidOrderState(err), "%v", err)
	_, err = m505Idempotent(f.ctx, "TEST-M505-proof", func(ctx context.Context) (*pb.Order, error) {
		return f.repo.CancelRecharge(ctx, f.customer, &pb.CancelRechargeRequest{Id: cancelOrder.Id})
	})
	require.Contains(t, kerrors.Reason(err), "IDEMPOTENCY_CONFLICT")
	f.balance(t, f.customer, "0")

	approve := func(hash, amount string) (*pb.AdminOrder, error) {
		return m505Idempotent(f.ctx, "TEST-M505-approve", func(ctx context.Context) (*pb.AdminOrder, error) {
			return f.repo.ApproveRecharge(ctx, f.admin, &pb.ApproveRechargeRequest{Id: created.Id, TxHash: hash, ReceivedAmount: amount, Note: "TEST-ONLY admin review"})
		})
	}
	_, err = approve(strings.Repeat("c", 64), "11.250001")
	require.True(t, pb.IsFinanceErrorReasonHashMismatch(err), "%v", err)
	_, err = approve(hash, "10")
	require.True(t, pb.IsFinanceErrorReasonUnderpaid(err), "%v", err)
	approved, err := approve(hash, "11.250001")
	require.NoError(t, err)
	require.Equal(t, "11.250001", approved.Order.GetReceivedAmount())
	require.Equal(t, "10.000001", approved.Order.PayableAmount)
	require.Equal(t, w.Name, approved.Order.Wallet.Name)
	require.Equal(t, w.Address, approved.Order.Wallet.Address)
	replayed, err := approve(strings.ToLower(hash), "011.250001")
	require.NoError(t, err)
	require.True(t, proto.Equal(approved, replayed))
	replayedProof, err := proof(strings.ToLower(hash))
	require.NoError(t, err)
	require.True(t, proto.Equal(submitted, replayedProof))
	f.balance(t, f.customer, "11.250001")
	f.balance(t, f.otherUser, "0")
	event := f.verifyAudit(t, "cdn_order", "RECHARGE_APPROVE", f.admin, "11.250001")
	require.Equal(t, created.Id, event.OrderID)
	ledger, err := f.client.BalanceTxn.Query().Where(balancetxn.OrderIDEQ(created.Id)).Only(f.ctx)
	require.NoError(t, err)
	require.Equal(t, ledger.ID, event.LedgerID)
	require.Equal(t, "11.250001", ledger.Amount.String())

	f.proof(t, f.customer, rejectOrder.Id, strings.Repeat("d", 64))
	_, err = f.repo.RejectRecharge(f.ctx, f.admin, &pb.RejectRechargeRequest{Id: rejectOrder.Id, Reason: " "})
	require.True(t, pb.IsFinanceErrorReasonReasonRequired(err), "%v", err)
	_, err = f.repo.RejectRecharge(f.ctx, f.admin, &pb.RejectRechargeRequest{Id: rejectOrder.Id, Reason: " TEST-ONLY rejection "})
	require.NoError(t, err)
	f.verifyAudit(t, "cdn_order", "RECHARGE_REJECT", f.admin, "")
	rejected, err := f.repo.GetOwnOrder(f.ctx, f.customer, rejectOrder.Id)
	require.NoError(t, err)
	require.Equal(t, "TEST-ONLY rejection", rejected.GetRejectionReason())
	_, err = f.repo.ApproveRecharge(f.ctx, f.admin, &pb.ApproveRechargeRequest{Id: rejectOrder.Id, TxHash: strings.Repeat("d", 64), ReceivedAmount: "10.000001"})
	require.True(t, pb.IsFinanceErrorReasonInvalidOrderState(err), "%v", err)
	canceled, err := f.repo.CancelRecharge(f.ctx, f.customer, &pb.CancelRechargeRequest{Id: cancelOrder.Id})
	require.NoError(t, err)
	require.Equal(t, pb.OrderStatus_ORDER_STATUS_CANCELLED, canceled.Status)
	_, err = f.repo.SubmitRechargeProof(f.ctx, f.customer, &pb.SubmitRechargeProofRequest{Id: canceled.Id, TxHash: hash})
	require.True(t, pb.IsFinanceErrorReasonInvalidOrderState(err), "%v", err)
	items, err := f.repo.ListOwnOrders(f.ctx, f.customer, &paging.PagingRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 3, items.Total)
	_, err = f.repo.ListOwnOrders(f.ctx, f.customer, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"userId":"1"}`}})
	require.Error(t, err)
	rows, err := f.repo.ListOrders(f.ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"status":"ORDER_STATUS_APPROVED"}`}})
	require.NoError(t, err)
	require.EqualValues(t, 1, rows.Total)
	own, err := f.repo.GetOwnOrder(f.ctx, f.customer, created.Id)
	require.NoError(t, err)
	body, err := protojson.Marshal(own)
	require.NoError(t, err)
	require.NotContains(t, string(body), "TEST-ONLY admin review")
	require.NotContains(t, string(body), "reviewedBy")
}

func TestM505PostgresDuplicateHashAndSingleLedger_R_FIN_03_08(t *testing.T) {
	for _, driver := range []string{"pgx", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			verifyM505DuplicateHash(t, driver)
		})
	}
}

func verifyM505DuplicateHash(t *testing.T, driver string) {
	t.Helper()
	f := newM505WithDriver(t, driver)
	w := f.wallet(t, true)
	a, b := f.recharge(t, f.customer, w.Id), f.recharge(t, f.otherUser, w.Id)
	hash := strings.Repeat("e", 64)
	f.proof(t, f.customer, a.Id, hash)
	f.proof(t, f.otherUser, b.Id, strings.ToUpper(hash))
	type outcome struct {
		order *pb.AdminOrder
		err   error
	}
	start, results := make(chan struct{}), make(chan outcome, 2)
	for i, row := range []*pb.Order{a, b} {
		go func() {
			<-start
			admin := []uint32{f.admin, f.otherAdmin}[i]
			approved, err := f.repo.ApproveRecharge(f.ctx, admin, &pb.ApproveRechargeRequest{Id: row.Id, TxHash: hash, ReceivedAmount: "10.000001"})
			results <- outcome{approved, err}
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first.err != nil {
		first, second = second, first
	}
	require.NoError(t, first.err)
	require.True(t, pb.IsFinanceErrorReasonHashAlreadyApproved(second.err), "%v", second.err)
	all, err := f.client.BalanceTxn.Query().All(f.ctx)
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, first.order.Order.Id, *all[0].OrderID)
	require.Equal(t, first.order.UserId, all[0].UserID)
	f.verifyAudit(t, "cdn_order", "RECHARGE_APPROVE", uint32(first.order.GetReviewedBy()), "10.000001")
	n, err := f.client.Order.Query().Where(order.StatusEQ(order.StatusPENDING_REVIEW)).Count(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	_, err = f.db.ExecContext(f.ctx, "UPDATE cdn_order SET tx_hash=$1 WHERE status='PENDING_REVIEW'", strings.ToUpper(hash))
	require.Error(t, err, "PostgreSQL requires canonical lowercase hashes")
	_, err = f.db.ExecContext(f.ctx, "UPDATE cdn_order SET original_amount='NaN', payable_amount='NaN' WHERE status='PENDING_REVIEW'")
	require.Error(t, err, "PostgreSQL must reject non-finite order prices")
	_, err = f.db.ExecContext(f.ctx, "UPDATE cdn_order SET received_amount='NaN' WHERE status='APPROVED'")
	require.Error(t, err, "PostgreSQL must reject non-finite amounts received")
	_, err = f.db.ExecContext(f.ctx, "UPDATE cdn_balance_txn SET amount='NaN'")
	require.Error(t, err, "PostgreSQL must reject non-finite ledger entries")
}

func TestM505PostgresWalletDisableFencesCreateAndActiveReceipt_U070(t *testing.T) {
	f := newM505(t)
	license, private := m206Runtime(t, m202Repository(t, f.client, "postgres"))
	defer clear(private)
	m206Activate(t, license, private)
	f.repo.license = license
	w := f.wallet(t, true)
	tx, err := f.client.Tx(f.ctx)
	require.NoError(t, err)
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Errorf("rollback wallet fixture: %v", err)
		}
	}()
	require.NoError(t, tx.PaymentWallet.UpdateOneID(w.Id).SetEnabled(false).Exec(f.ctx))
	create := func(ctx context.Context) (*pb.Order, error) {
		if err := license.CheckWritePreflight(ctx); err != nil {
			return nil, err
		}
		return m505Idempotent(ctx, "TEST-M505-wallet-lock", func(ctx context.Context) (*pb.Order, error) {
			return f.repo.CreateRecharge(ctx, f.customer, &pb.CreateRechargeRequest{WalletId: w.Id, Amount: "10"})
		})
	}
	result := make(chan error, 1)
	go func() {
		_, err := create(f.ctx)
		result <- err
	}()
	require.EventuallyWithT(t, func(check *assert.CollectT) {
		var waiting bool
		err := f.db.QueryRowContext(f.ctx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_stat_activity
				WHERE pid <> pg_backend_pid() AND wait_event_type = 'Lock'
					AND query LIKE '%cdn_payment_wallet%FOR SHARE%'
			)`).Scan(&waiting)
		assert.NoError(check, err)
		assert.True(check, waiting, "checkout must wait for the selected wallet row")
	}, 5*time.Second, 25*time.Millisecond)
	// The first request holds the license row while waiting for the wallet.
	// Preflight must let this duplicate reach the active receipt without waiting for commit.
	retryCtx, cancel := context.WithTimeout(f.ctx, 2*time.Second)
	defer cancel()
	_, err = create(retryCtx)
	require.Contains(t, kerrors.Reason(err), "IDEMPOTENCY_IN_PROGRESS")
	require.NoError(t, tx.Commit())
	err = <-result
	require.True(t, pb.IsFinanceErrorReasonWalletUnavailable(err), "%v", err)
	count, err := f.client.Order.Query().Count(f.ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	require.NoError(t, f.client.PaymentWallet.UpdateOneID(w.Id).SetEnabled(true).Exec(f.ctx))
	_, err = create(f.ctx)
	require.NoError(t, err, "failed checkout rolls back the receipt and permits a safe retry")
}

func TestM505PostgresSettlementAndAdminAdjustment_R_FIN_01_04_05_08(t *testing.T) {
	f := newM505(t)
	credit := &pb.AdjustBalanceRequest{UserId: uint64(f.customer), Amount: "10.000001", Reason: "TEST-ONLY adjustment"}
	adjust := func(req *pb.AdjustBalanceRequest) (*pb.AdminBalanceTxn, error) {
		return m505Idempotent(f.ctx, "TEST-M505-adjust", func(ctx context.Context) (*pb.AdminBalanceTxn, error) {
			return f.repo.AdjustBalance(ctx, f.admin, req)
		})
	}
	initial, err := adjust(credit)
	require.NoError(t, err)
	replayed, err := adjust(credit)
	require.NoError(t, err)
	require.True(t, proto.Equal(initial, replayed))
	f.verifyAudit(t, "cdn_balance_txn", "ADMIN_CREDIT", f.admin, "10.000001")
	amount, err := money.Parse("7")
	require.NoError(t, err)
	input := FinanceSettlement{UserID: f.customer, OperatorID: f.customer, Kind: order.TypePACKAGE_NEW,
		Original: amount, Payable: amount, Snapshot: json.RawMessage(`{"product":"TEST-ONLY"}`)}
	settle := func(ctx context.Context, tx *ent.Tx) (*ent.Order, error) {
		return f.repo.CompleteOrderTx(ctx, tx, input)
	}
	start, result := make(chan struct{}), make(chan error, 2)
	go func() {
		<-start
		_, err := financeTransaction(f.ctx, f.client, settle)
		result <- err
	}()
	go func() {
		<-start
		_, err := f.repo.AdjustBalance(f.ctx, f.admin, &pb.AdjustBalanceRequest{UserId: uint64(f.customer), Amount: "-7", Reason: "TEST-ONLY debit"})
		result <- err
	}()
	close(start)
	a, b := <-result, <-result
	if a != nil {
		a, b = b, a
	}
	require.NoError(t, a)
	require.True(t, pb.IsFinanceErrorReasonInsufficientBalance(b), "%v", b)
	f.balance(t, f.customer, "3.000001")
	entries, err := f.client.BalanceTxn.Query().Order(balancetxn.ByID()).All(f.ctx)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "-7", entries[1].Amount.String())
	orderCount, err := f.client.Order.Query().Count(f.ctx)
	require.NoError(t, err)
	if entries[1].Type == balancetxn.TypePURCHASE {
		require.Equal(t, 1, orderCount)
		require.NotNil(t, entries[1].OrderID)
		f.verifyAudit(t, "cdn_order", "ORDER_SETTLE", f.customer, "7")
	} else {
		require.Equal(t, balancetxn.TypeADMIN_DEBIT, entries[1].Type)
		require.Zero(t, orderCount)
		f.verifyAudit(t, "cdn_balance_txn", "ADMIN_DEBIT", f.admin, "-7")
	}
	_, err = financeTransaction(f.ctx, f.client, settle)
	require.True(t, pb.IsFinanceErrorReasonInsufficientBalance(err), "%v", err)
	rollback := errors.New("TEST-ONLY fulfillment rejected")
	input.Original, err = money.Parse("3")
	require.NoError(t, err)
	input.Payable = input.Original
	_, err = financeTransaction(f.ctx, f.client, func(ctx context.Context, tx *ent.Tx) (*ent.Order, error) {
		_, err := settle(ctx, tx)
		require.NoError(t, err)
		return nil, rollback
	})
	require.ErrorIs(t, err, rollback)
	f.balance(t, f.customer, "3.000001")
	count, err := f.client.Order.Query().Count(f.ctx)
	require.NoError(t, err)
	require.Equal(t, orderCount, count)

	input.Discount, input.Payable = input.Original, money.Amount{}
	free, err := financeTransaction(f.ctx, f.client, settle)
	require.NoError(t, err)
	require.Equal(t, order.StatusPAID, free.Status)
	input.Original, input.Discount, input.Kind, input.OperatorID = money.Amount{}, money.Amount{}, order.TypeADMIN_ASSIGN, f.admin
	assign, err := financeTransaction(f.ctx, f.client, settle)
	require.NoError(t, err)
	require.Equal(t, order.PaymentMethodNONE, assign.PaymentMethod)
	count, err = f.client.BalanceTxn.Query().Count(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 2, count)
}

func TestM505PostgresSettlementRequiresFreshBalanceSnapshot_R_FIN_01_04(t *testing.T) {
	f := newM505(t)
	f.db.SetMaxOpenConns(1)
	f.db.SetMaxIdleConns(1)
	_, err := f.db.ExecContext(f.ctx, "SET default_transaction_isolation TO 'repeatable read'")
	require.NoError(t, err)
	_, err = m505Idempotent(f.ctx, "TEST-M505-isolation", func(ctx context.Context) (*pb.AdminBalanceTxn, error) {
		return f.repo.AdjustBalance(ctx, f.admin, &pb.AdjustBalanceRequest{
			UserId: uint64(f.customer), Amount: "5", Reason: "TEST-ONLY isolation credit",
		})
	})
	require.NoError(t, err, "the finance-owned transaction overrides the session default")

	tx, err := f.client.Tx(f.ctx)
	require.NoError(t, err)
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Errorf("rollback isolation fixture: %v", err)
		}
	}()
	amount, err := money.Parse("5")
	require.NoError(t, err)
	_, err = f.repo.CompleteOrderTx(f.ctx, tx, FinanceSettlement{
		UserID: f.customer, OperatorID: f.customer, Kind: order.TypePACKAGE_NEW,
		Original: amount, Payable: amount, Snapshot: json.RawMessage(`{"product":"TEST-ONLY"}`),
	})
	require.ErrorContains(t, err, "requires READ COMMITTED isolation")
	require.NoError(t, tx.Rollback())
	f.balance(t, f.customer, "5")
	count, err := f.client.Order.Query().Count(f.ctx)
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestM505PostgresAuditRollbackAndStatistics_U070_R_FIN_08(t *testing.T) {
	f := newM505(t)
	w := f.wallet(t, true)
	first, later := f.recharge(t, f.customer, w.Id), f.recharge(t, f.otherUser, w.Id)
	firstHash, laterHash := strings.Repeat("1", 64), strings.Repeat("2", 64)
	f.proof(t, f.customer, first.Id, firstHash)
	f.proof(t, f.otherUser, later.Id, laterHash)
	credit := &pb.AdjustBalanceRequest{UserId: uint64(f.customer), Amount: "100", Reason: "TEST-ONLY manual adjustment"}
	_, err := f.repo.AdjustBalance(f.ctx, f.admin, credit)
	require.NoError(t, err)
	var fail atomic.Bool
	failure := errors.New("TEST-ONLY finance audit unavailable")
	f.client.OperationAuditLog.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail.Load() {
				return nil, failure
			}
			return next.Mutate(ctx, m)
		})
	})
	approve := func() (*pb.AdminOrder, error) {
		return m505Idempotent(f.ctx, "TEST-M505-audit-rollback", func(ctx context.Context) (*pb.AdminOrder, error) {
			return f.repo.ApproveRecharge(ctx, f.admin, &pb.ApproveRechargeRequest{Id: first.Id, TxHash: firstHash, ReceivedAmount: "10.123456"})
		})
	}
	fail.Store(true)
	_, err = approve()
	require.ErrorIs(t, err, failure)
	f.balance(t, f.customer, "100")
	read, err := f.repo.GetOrder(f.ctx, first.Id)
	require.NoError(t, err)
	require.Equal(t, pb.OrderStatus_ORDER_STATUS_PENDING_REVIEW, read.Order.Status)
	fail.Store(false)
	approved, err := approve()
	require.NoError(t, err)
	replayed, err := approve()
	require.NoError(t, err)
	require.True(t, proto.Equal(approved, replayed))
	f.balance(t, f.customer, "110.123456")
	f.verifyAudit(t, "cdn_order", "RECHARGE_APPROVE", f.admin, "10.123456")
	dayStart := f.now
	f.now = f.now.AddDate(0, 0, 1)
	_, err = f.repo.ApproveRecharge(f.ctx, f.admin, &pb.ApproveRechargeRequest{Id: later.Id, TxHash: laterHash, ReceivedAmount: "12"})
	require.NoError(t, err)
	req := &pb.RechargeStatisticsRequest{StartAt: timestamppb.New(dayStart), EndAt: timestamppb.New(f.now),
		Interval: pb.RechargeStatisticsInterval_RECHARGE_STATISTICS_INTERVAL_DAY, TimeZone: "Asia/Shanghai"}
	got, err := f.repo.RechargeStatistics(f.ctx, req)
	require.NoError(t, err)
	require.Equal(t, "10.123456", got.Amount)
	require.EqualValues(t, 1, got.ApprovedCount)
	require.Len(t, got.Items, 1)
	require.Equal(t, "Asia/Shanghai", got.TimeZone)
	require.Equal(t, dayStart, got.Items[0].StartAt.AsTime())
	req.StartAt = timestamppb.New(dayStart.Add(time.Nanosecond))
	got, err = f.repo.RechargeStatistics(f.ctx, req)
	require.NoError(t, err)
	require.Zero(t, got.ApprovedCount)
	req.StartAt, req.EndAt = timestamppb.New(dayStart), timestamppb.New(f.now.Add(time.Nanosecond))
	req.Interval = pb.RechargeStatisticsInterval_RECHARGE_STATISTICS_INTERVAL_MONTH
	req.UserId = trans.Ptr(uint64(f.otherUser))
	got, err = f.repo.RechargeStatistics(f.ctx, req)
	require.NoError(t, err)
	require.Equal(t, "12", got.Amount)
	require.Len(t, got.Items, 1)
	require.Equal(t, dayStart, got.Items[0].StartAt.AsTime())
}

func TestM505PostgresRechargeStatisticsTimeZone_U073(t *testing.T) {
	f := newM505(t)
	ctx := f.ctx
	zone, err := f.repo.GetRechargeStatisticsTimeZone(ctx)
	require.NoError(t, err)
	require.Equal(t, "Asia/Shanghai", zone.TimeZone)
	site, err := f.client.CDNSetting.Create().SetSection("site").SetKey("default").
		SetValueJSON(map[string]any{"name": "TEST-ONLY finance site"}).Save(ctx)
	require.NoError(t, err)
	zone, err = f.repo.GetRechargeStatisticsTimeZone(ctx)
	require.NoError(t, err)
	require.Equal(t, "Asia/Shanghai", zone.TimeZone, "a site without a configured timeZone still uses the default")

	const testUnknownZone = "Test/FinanceUnknown"
	supported, err := postgresSupportsTimeZone(ctx, f.client, testUnknownZone)
	require.NoError(t, err)
	require.False(t, supported)

	shanghaiStart := f.now
	utcStart := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	shanghaiEnd, utcEnd := shanghaiStart.AddDate(0, 0, 1), utcStart.AddDate(0, 0, 1)
	wallet := f.wallet(t, true)
	for _, transfer := range []struct {
		at     time.Time
		digit  string
		amount string
	}{
		{shanghaiStart, "a", "10.01"},
		{utcStart, "b", "11.01"},
		{shanghaiEnd, "c", "12.01"},
		{utcEnd, "d", "13.01"},
	} {
		f.now = transfer.at
		row := f.recharge(t, f.customer, wallet.Id)
		hash := strings.Repeat(transfer.digit, 64)
		f.proof(t, f.customer, row.Id, hash)
		_, err := f.repo.ApproveRecharge(ctx, f.admin, &pb.ApproveRechargeRequest{
			Id: row.Id, TxHash: hash, ReceivedAmount: transfer.amount,
		})
		require.NoError(t, err)
	}
	shanghaiRequest := &pb.RechargeStatisticsRequest{
		StartAt: timestamppb.New(shanghaiStart), EndAt: timestamppb.New(shanghaiEnd),
		Interval: pb.RechargeStatisticsInterval_RECHARGE_STATISTICS_INTERVAL_DAY,
	}
	_, err = f.repo.RechargeStatistics(ctx, shanghaiRequest)
	require.True(t, pb.IsFinanceErrorReasonStatisticsTimeZoneInvalid(err), "%v", err)
	shanghaiRequest.TimeZone = zone.TimeZone
	shanghai, err := f.repo.RechargeStatistics(ctx, shanghaiRequest)
	require.NoError(t, err)
	require.EqualValues(t, 2, shanghai.ApprovedCount)
	require.Equal(t, "21.02", shanghai.Amount)
	require.Len(t, shanghai.Items, 1)
	require.Equal(t, shanghaiStart, shanghai.Items[0].StartAt.AsTime())

	settings := NewSystemRepo(&CustomerRepo{client: f.client, driver: "postgres"})
	saveZone := func(revision uint64, name string) {
		t.Helper()
		values, err := structpb.NewStruct(map[string]any{"timeZone": name})
		require.NoError(t, err)
		_, err = settings.UpdateSection(ctx, &pb.UpdateSystemSettingRequest{
			Section: "site", Revision: revision, Data: &pb.SystemSetting{Values: values},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"time_zone"}},
		})
		require.NoError(t, err)
	}
	saveZone(site.Revision, "UTC")
	_, err = f.repo.RechargeStatistics(ctx, shanghaiRequest)
	require.True(t, pb.IsFinanceErrorReasonStatisticsTimeZoneChanged(err), "%v", err)
	zone, err = f.repo.GetRechargeStatisticsTimeZone(ctx)
	require.NoError(t, err)
	require.Equal(t, "UTC", zone.TimeZone)
	utcRequest := &pb.RechargeStatisticsRequest{
		StartAt: timestamppb.New(utcStart), EndAt: timestamppb.New(utcEnd),
		Interval: pb.RechargeStatisticsInterval_RECHARGE_STATISTICS_INTERVAL_DAY, TimeZone: "utc",
	}
	_, err = f.repo.RechargeStatistics(ctx, utcRequest)
	require.True(t, pb.IsFinanceErrorReasonStatisticsTimeZoneChanged(err), "the supplied zone must match exactly: %v", err)
	utcRequest.TimeZone = zone.TimeZone
	utc, err := f.repo.RechargeStatistics(ctx, utcRequest)
	require.NoError(t, err)
	require.EqualValues(t, 2, utc.ApprovedCount)
	require.Equal(t, "23.02", utc.Amount)
	require.Len(t, utc.Items, 1)
	require.Equal(t, utcStart, utc.Items[0].StartAt.AsTime())

	for _, invalid := range []any{"Local", testUnknownZone, float64(7), nil} {
		historical, err := f.client.CDNSetting.UpdateOneID(site.ID).SetValueJSON(map[string]any{
			"name": "TEST-ONLY finance site", "timeZone": invalid,
		}).AddRevision(1).Save(ctx)
		require.NoError(t, err)
		_, err = f.repo.GetRechargeStatisticsTimeZone(ctx)
		require.True(t, pb.IsFinanceErrorReasonStatisticsTimeZoneInvalid(err), "value %v, error %v", invalid, err)
		_, err = f.repo.RechargeStatistics(ctx, utcRequest)
		require.True(t, pb.IsFinanceErrorReasonStatisticsTimeZoneInvalid(err), "value %v, error %v", invalid, err)
		site, err = f.client.CDNSetting.Get(ctx, site.ID)
		require.NoError(t, err)
		require.Equal(t, historical.Revision, site.Revision)
		require.Equal(t, historical.ValueJSON, site.ValueJSON)
	}
	saveZone(site.Revision, "Asia/Shanghai")
	restored, err := f.repo.RechargeStatistics(ctx, shanghaiRequest)
	require.NoError(t, err)
	require.True(t, proto.Equal(shanghai, restored), "repairing the setting preserves historical statistics")
}
