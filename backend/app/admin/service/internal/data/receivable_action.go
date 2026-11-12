package data

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	appjwt "cdn-go/pkg/jwt"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/proto"
)

const (
	receivableCreate = "finance:receivable:create"
	receivableSettle = "finance:receivable:settle"
)

type ReceivableActions struct {
	repo       *ReceivableRepo
	finance    *FinanceRepo
	projection *ArrearsProjection
	nodes      *NodeRepo
}

func NewReceivableActions(nodes *NodeRepo, finance *FinanceRepo, projection *ArrearsProjection) *ReceivableActions {
	repo := NewReceivableRepo(nodes.client)
	repo.now = nodes.Now
	return &ReceivableActions{repo: repo, finance: finance, projection: projection, nodes: nodes}
}

func (r *ReceivableActions) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListReceivablesResponse, error) {
	return r.repo.List(ctx, req)
}

func (r *ReceivableActions) Create(ctx context.Context, req *pb.CreateReceivableRequest, actor uint32) (*pb.Receivable, error) {
	return r.mutate(ctx, req, actor, receivableCreate, func(ctx context.Context, tx *ent.Tx) (*pb.Receivable, error) {
		return r.repo.CreateTx(ctx, tx, req, actor)
	})
}

func (r *ReceivableActions) Settle(ctx context.Context, req *pb.SettleReceivableRequest, actor uint32) (*pb.Receivable, error) {
	return r.mutate(ctx, req, actor, receivableSettle, func(ctx context.Context, tx *ent.Tx) (*pb.Receivable, error) {
		return r.repo.SettleTx(ctx, tx, req, actor)
	})
}

func (r *ReceivableActions) mutate(ctx context.Context, req proto.Message, actor uint32, action string,
	write func(context.Context, *ent.Tx) (*pb.Receivable, error),
) (*pb.Receivable, error) {
	return financeMutation(ctx, r.finance, actor, appjwt.UserTypeAdmin, action, req, &pb.Receivable{}, nil,
		func(ctx context.Context, tx *ent.Tx) (*pb.Receivable, error) {
			if err := r.nodes.lockInventoryTx(ctx, tx); err != nil {
				return nil, err
			}
			value, err := write(ctx, tx)
			if err != nil {
				return nil, err
			}
			if err = r.projection.ApplyUserTx(ctx, tx, value.UserId); err != nil {
				return nil, err
			}
			return value, nil
		})
}
