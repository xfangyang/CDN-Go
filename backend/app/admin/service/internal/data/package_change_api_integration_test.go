//go:build integration

package data

import (
	"context"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/money"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// U-084/R-FIN-08: the HTTP DTO exposes a fresh signed quote on conflict,
// and a successful retry replays the first committed result.
func TestM511PostgresPackageChangeAPIQuoteAndReplay(t *testing.T) {
	f := newM506(t)
	bought, start := m511Start(t, f, "30", "100")
	target := m511Plan(t, f, "TEST ONLY M511 replay", "45", f.group.Id, &f.backup.Id, 0)
	repo := NewPackageChangeRepo(f.purchase, nil, nil)
	preview := m511Preview(t, f, repo, m511Customer, bought.Term.UserPackageId, target.Id, false)
	request := &pb.ApplyPackageChangeRequest{
		Id: preview.UserPackageID, TargetPlanId: preview.TargetPlanID,
		Revision: preview.Revision, Confirmation: preview.Confirmation,
	}
	apply := func(ctx context.Context) (*pb.PackageChangeResult, error) {
		return repo.Apply(ctx, m511Customer, request)
	}
	// Changing one price makes the previous quote stale even if all identities
	// and the sold package revision remain unchanged.
	price, err := money.Parse("50")
	require.NoError(t, err)
	require.NoError(t, f.c.PackagePlan.UpdateOneID(target.Id).SetPriceMonth(price).Exec(f.ctx))
	before := f.counts()
	failed, err := m505Idempotent(f.ctx, "TEST-M511-stale", apply)
	require.Nil(t, failed)
	require.Error(t, err)
	status := kerrors.FromError(err)
	require.Equal(t, "PACKAGE_CHANGE_QUOTE_CHANGED", status.Reason)
	require.Equal(t, before, f.counts())
	var updated pb.PackageChangeQuote
	require.NoError(t, protojson.Unmarshal([]byte(status.Metadata["quote"]), &updated))
	require.Equal(t, "20.00", updated.ChargedAmount)
	require.NotEmpty(t, updated.Confirmation)
	require.NotContains(t, err.Error(), updated.Confirmation)
	request.Confirmation = updated.Confirmation
	committed, err := m505Idempotent(f.ctx, "TEST-M511-commit", apply)
	require.NoError(t, err)
	require.Equal(t, committed.OrderId, committed.Term.OrderId)
	require.Equal(t, "20.00", committed.Change.ChargedAmount)
	require.Equal(t, "50", committed.Term.Amount)
	after := f.counts()
	f.dns.now = start.Add(24 * time.Hour)
	replayed, err := m505Idempotent(f.ctx, "TEST-M511-commit", apply)
	require.NoError(t, err)
	require.True(t, proto.Equal(committed, replayed))
	require.Equal(t, after, f.counts())
	f.balance(t, m506Customer, "50")
}
