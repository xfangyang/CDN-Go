//go:build integration

package data

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/operationauditlog"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// R-FIN-07 / U-079: record independent manual receivables, serialize concurrent
// settlements and keep the persisted audit and history in the same transaction.
func TestM508PostgresReceivableLifecycle(t *testing.T) {
	f := newM505(t)
	repo := NewReceivableRepo(f.client)
	repo.now = func() time.Time { return f.now }
	create := func(req *pb.CreateReceivableRequest) (*pb.Receivable, error) {
		return financeTransaction(f.ctx, f.client, func(ctx context.Context, tx *ent.Tx) (*pb.Receivable, error) {
			return repo.CreateTx(ctx, tx, req, f.admin)
		})
	}
	settle := func(id uint64, actor uint32, note string) (*pb.Receivable, error) {
		return financeTransaction(f.ctx, f.client, func(ctx context.Context, tx *ent.Tx) (*pb.Receivable, error) {
			return repo.SettleTx(ctx, tx, &pb.SettleReceivableRequest{Id: id, SettlementNote: note}, actor)
		})
	}
	dueAt := f.now.Add(-3*time.Hour + time.Nanosecond)
	remark := strings.Repeat("注", 512)
	request := &pb.CreateReceivableRequest{UserId: uint64(f.customer), Amount: "1.2", DueAt: timestamppb.New(dueAt), Remark: " " + remark + " "}
	for _, amount := range []string{"0", "-1", "1.2000000", "100000000000000"} {
		invalid := proto.CloneOf(request)
		invalid.Amount = amount
		_, err := create(invalid)
		require.True(t, pb.IsFinanceErrorReasonInvalidAmount(err), "%v", err)
	}
	invalid := proto.CloneOf(request)
	invalid.UserId = uint64(f.admin)
	_, err := create(invalid)
	require.True(t, pb.IsFinanceErrorReasonNotFound(err), "%v", err)

	var failAudit atomic.Bool
	failure := errors.New("TEST ONLY M508 audit unavailable")
	f.client.OperationAuditLog.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if failAudit.Load() {
				return nil, failure
			}
			return next.Mutate(ctx, m)
		})
	})
	failAudit.Store(true)
	_, err = create(request)
	require.ErrorIs(t, err, failure)
	require.Zero(t, f.client.Receivable.Query().CountX(f.ctx))
	failAudit.Store(false)

	first, err := create(request)
	require.NoError(t, err)
	require.Equal(t, request.UserId, first.UserId)
	require.Equal(t, "1.200000", first.Amount)
	require.Equal(t, "MANUAL", first.Source)
	require.Equal(t, remark, first.Remark)
	require.Equal(t, f.admin, first.CreatedBy)
	require.Equal(t, f.now, first.CreatedAt.AsTime())
	require.Equal(t, dueAt.Truncate(time.Microsecond).Add(time.Microsecond), first.DueAt.AsTime())
	require.Nil(t, first.SettledAt)
	require.Zero(t, first.SettledBy)
	require.Empty(t, first.SettlementNote)
	second, err := create(&pb.CreateReceivableRequest{UserId: uint64(f.otherUser), Amount: "0.000001", DueAt: timestamppb.New(f.now)})
	require.NoError(t, err)
	require.Equal(t, "0.000001", second.Amount)
	require.Empty(t, second.Remark)

	page, err := repo.List(f.ctx, &paging.PagingRequest{PageSize: trans.Ptr(uint32(1))})
	require.NoError(t, err)
	require.EqualValues(t, 2, page.Total)
	require.Len(t, page.Items, 1)
	require.Equal(t, second.Id, page.Items[0].Id)
	byCustomer := &paging.FilterCondition{Field: "user_id", Op: paging.Operator_EQ,
		ValueOneof: &paging.FilterCondition_Value{Value: strconv.FormatUint(uint64(f.customer), 10)}}
	page, err = repo.List(f.ctx, &paging.PagingRequest{
		FilteringType: &paging.PagingRequest_FilterExpr{FilterExpr: &paging.FilterExpr{Type: paging.ExprType_AND, Conditions: []*paging.FilterCondition{byCustomer}}},
		FieldMask:     &fieldmaskpb.FieldMask{Paths: []string{"id", "amount"}},
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	require.Len(t, page.Items, 1)
	require.True(t, proto.Equal(&pb.Receivable{Id: first.Id, Amount: first.Amount}, page.Items[0]))

	f.now = f.now.Add(time.Minute)
	_, err = settle(first.Id, f.admin, "  ")
	require.True(t, pb.IsFinanceErrorReasonReasonRequired(err), "%v", err)
	_, err = settle(second.Id+1, f.admin, "TEST ONLY M508 missing receivable")
	require.True(t, pb.IsFinanceErrorReasonNotFound(err), "%v", err)
	failAudit.Store(true)
	_, err = settle(first.Id, f.admin, "TEST ONLY M508 rollback")
	require.ErrorIs(t, err, failure)
	stored := f.client.Receivable.GetX(f.ctx, first.Id)
	require.Nil(t, stored.SettledAt)
	require.Nil(t, stored.SettledBy)
	require.Nil(t, stored.SettlementNote)
	failAudit.Store(false)

	type outcome struct {
		row *pb.Receivable
		err error
	}
	notes := map[uint32]string{
		f.admin:      "TEST ONLY M508 first reviewer",
		f.otherAdmin: "TEST ONLY M508 second reviewer",
	}
	start := make(chan struct{})
	results := make(chan outcome, 2)
	for actor, note := range notes {
		go func() {
			<-start
			row, err := settle(first.Id, actor, " "+note+" ")
			results <- outcome{row: row, err: err}
		}()
	}
	close(start)
	a, b := <-results, <-results
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	require.True(t, proto.Equal(a.row, b.row))
	require.Equal(t, f.now, a.row.SettledAt.AsTime())
	require.Equal(t, first.CreatedBy, a.row.CreatedBy)
	require.Contains(t, notes, a.row.SettledBy)
	require.Equal(t, notes[a.row.SettledBy], a.row.SettlementNote)

	f.now = f.now.Add(time.Hour)
	again, err := settle(first.Id, f.otherAdmin, "TEST ONLY M508 repeated settlement")
	require.NoError(t, err)
	require.True(t, proto.Equal(a.row, again))
	audit := f.verifyAudit(t, "cdn_receivable", "RECEIVABLE_SETTLE", a.row.SettledBy, "1.200000")
	require.Equal(t, uint64(f.customer), audit.UserID)
	require.Equal(t, 3, f.client.OperationAuditLog.Query().Where(operationauditlog.ResourceTypeEQ("cdn_receivable")).CountX(f.ctx))

	open := &paging.FilterCondition{Field: "settled_at", Op: paging.Operator_IS_NULL}
	page, err = repo.List(f.ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_FilterExpr{
		FilterExpr: &paging.FilterExpr{Type: paging.ExprType_AND, Conditions: []*paging.FilterCondition{open}},
	}})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	require.Len(t, page.Items, 1)
	require.True(t, proto.Equal(second, page.Items[0]))
	require.Zero(t, f.client.Order.Query().CountX(f.ctx))
	require.Zero(t, f.client.BalanceTxn.Query().CountX(f.ctx))
	require.Zero(t, f.client.PaymentWallet.Query().CountX(f.ctx))
}

// U-079: enforce amount, manual source and settlement audit consistency in PG.
func TestM508PostgresReceivableConstraints(t *testing.T) {
	f := newM505(t)
	repo := NewReceivableRepo(f.client)
	row, err := financeTransaction(f.ctx, f.client, func(ctx context.Context, tx *ent.Tx) (*pb.Receivable, error) {
		return repo.CreateTx(ctx, tx, &pb.CreateReceivableRequest{
			UserId: uint64(f.customer), Amount: "1", DueAt: timestamppb.New(f.now),
		}, f.admin)
	})
	require.NoError(t, err)
	for _, invalid := range []string{
		"amount = 0",
		"amount = -1",
		"amount = 'NaN'",
		"created_by = 0",
		"source = 'OTHER'",
		"settled_at = CURRENT_TIMESTAMP",
		"settled_by = 1",
		"settlement_note = 'TEST ONLY incomplete settlement'",
		"settled_at = CURRENT_TIMESTAMP, settled_by = 1, settlement_note = ''",
	} {
		_, err := f.db.ExecContext(f.ctx, "UPDATE cdn_receivable SET "+invalid+" WHERE id = $1", row.Id)
		var postgresErr *pgconn.PgError
		require.ErrorAs(t, err, &postgresErr, "%s", invalid)
		require.Equal(t, "23514", postgresErr.Code, "%s", invalid)
	}
}
