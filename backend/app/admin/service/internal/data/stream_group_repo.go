package data

import (
	"context"
	"strings"
	"unicode/utf8"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/stream"
	"cdn-go/app/admin/service/internal/data/ent/streamdefault"
	"cdn-go/app/admin/service/internal/data/ent/streamgroup"
	appViewer "cdn-go/pkg/entgo/viewer"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// 分组管理 and 默认设置 for 四层转发: a user's own labels and defaults; they
// never reach the node bundle. / §9.15

func errorReason(err error) (string, string) {
	e := kerrors.FromError(err)
	return e.Reason, e.Message
}

func streamGroupOwned(id, owner uint64) []predicate.StreamGroup {
	return []predicate.StreamGroup{streamgroup.IDEQ(id), streamgroup.UserIDEQ(owner)}
}

func streamGroupName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > 64 || strings.ContainsAny(n, "\r\n\t") {
		return "", biz.StreamError("INVALID_GROUP")
	}
	return n, nil
}

func streamGroupDTO(ctx context.Context, c *ent.Client, g *ent.StreamGroup) (*pb.StreamGroup, error) {
	n, err := c.Stream.Query().Where(stream.GroupIDEQ(g.ID), stream.DeletedAtIsNil()).Count(ctx)
	if err != nil {
		return nil, err
	}
	owner := g.UserID
	return &pb.StreamGroup{Id: g.ID, UserId: &owner, Name: g.Name, StreamCount: uint64(n)}, nil
}

func streamGroupRow(ctx context.Context, c *ent.Client, id uint64, ownerScope uint32) (*ent.StreamGroup, error) {
	q := c.StreamGroup.Query().Where(streamgroup.IDEQ(id))
	if ownerScope != 0 {
		q.Where(streamgroup.UserIDEQ(uint64(ownerScope)))
	}
	g, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.StreamError("GROUP_NOT_FOUND")
	}
	return g, err
}

// ListGroups lists the caller's groups (admin: one user's, or every user's for 0).
func (r *StreamRepo) ListGroups(ctx context.Context, ownerScope uint32, userID uint64) (*pb.ListStreamGroupsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	q := c.StreamGroup.Query().Order(ent.Asc(streamgroup.FieldName), ent.Asc(streamgroup.FieldID))
	switch {
	case ownerScope != 0:
		q.Where(streamgroup.UserIDEQ(uint64(ownerScope)))
	case userID != 0:
		q.Where(streamgroup.UserIDEQ(userID))
	}
	rows, err := q.Limit(1000).All(ctx)
	if err != nil {
		return nil, err
	}
	out := &pb.ListStreamGroupsResponse{Items: []*pb.StreamGroup{}}
	for _, g := range rows {
		item, err := streamGroupDTO(ctx, c, g)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (r *StreamRepo) CreateGroup(ctx context.Context, ownerScope uint32, d *pb.StreamGroup) (*pb.StreamGroup, error) {
	if d == nil {
		return nil, biz.StreamError("INVALID_REQUEST")
	}
	owner, err := streamOwner(ownerScope, d.GetUserId())
	if err != nil {
		return nil, err
	}
	name, err := streamGroupName(d.GetName())
	if err != nil {
		return nil, err
	}
	var out *pb.StreamGroup
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		taken, err := tx.StreamGroup.Query().Where(streamgroup.UserIDEQ(owner), streamgroup.NameEQ(name)).Exist(ctx)
		if err != nil {
			return err
		}
		if taken {
			return biz.StreamError("GROUP_TAKEN")
		}
		now := r.nodes().Now()
		g, err := tx.StreamGroup.Create().SetUserID(owner).SetName(name).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		out, err = streamGroupDTO(ctx, tx.Client(), g)
		return err
	})
	return out, err
}

func (r *StreamRepo) UpdateGroup(ctx context.Context, ownerScope uint32, req *pb.UpdateStreamGroupRequest) (*pb.StreamGroup, error) {
	name, err := streamGroupName(req.GetName())
	if err != nil {
		return nil, err
	}
	var out *pb.StreamGroup
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		g, err := streamGroupRow(ctx, tx.Client(), req.GetId(), ownerScope)
		if err != nil {
			return err
		}
		taken, err := tx.StreamGroup.Query().Where(streamgroup.UserIDEQ(g.UserID), streamgroup.NameEQ(name), streamgroup.IDNEQ(g.ID)).Exist(ctx)
		if err != nil {
			return err
		}
		if taken {
			return biz.StreamError("GROUP_TAKEN")
		}
		if g, err = g.Update().SetName(name).SetUpdatedAt(r.nodes().Now()).Save(ctx); err != nil {
			return err
		}
		out, err = streamGroupDTO(ctx, tx.Client(), g)
		return err
	})
	return out, err
}

// DeleteGroup removes the label; its rules stay, ungrouped.
func (r *StreamRepo) DeleteGroup(ctx context.Context, ownerScope uint32, id uint64) error {
	return r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		g, err := streamGroupRow(ctx, tx.Client(), id, ownerScope)
		if err != nil {
			return err
		}
		if _, err = tx.Stream.Update().Where(stream.GroupIDEQ(g.ID)).ClearGroupID().Save(ctx); err != nil {
			return err
		}
		return tx.StreamGroup.DeleteOne(g).Exec(ctx)
	})
}

func streamDefaultsDTO(owner uint64, d biz.StreamDefaults) *pb.StreamDefaults {
	balance := streamBalanceEnum(d.Balance)
	return &pb.StreamDefaults{UserId: &owner, Protocol: streamProtocolEnum[d.Protocol], Balance: balance, ProxyProtocol: d.ProxyProtocol}
}

// GetDefaults returns the owner's 默认设置 (built-in values until saved).
func (r *StreamRepo) GetDefaults(ctx context.Context, ownerScope uint32, userID uint64) (*pb.StreamDefaults, error) {
	owner, err := streamOwner(ownerScope, userID)
	if err != nil {
		return nil, err
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	d, err := readStreamDefaults(ctx, r.nodes().client, owner)
	if err != nil {
		return nil, err
	}
	return streamDefaultsDTO(owner, d), nil
}

// UpdateDefaults saves the owner's 默认设置; existing rules are unchanged.
func (r *StreamRepo) UpdateDefaults(ctx context.Context, ownerScope uint32, d *pb.StreamDefaults) (*pb.StreamDefaults, error) {
	if d == nil {
		return nil, biz.StreamError("INVALID_REQUEST")
	}
	owner, err := streamOwner(ownerScope, d.GetUserId())
	if err != nil {
		return nil, err
	}
	balance, err := streamBalanceName(d.GetBalance())
	if err != nil {
		return nil, err
	}
	if d.GetProtocol() != pb.StreamProtocol_STREAM_PROTOCOL_TCP && d.GetProtocol() != pb.StreamProtocol_STREAM_PROTOCOL_UDP {
		return nil, biz.StreamError("INVALID_PROTOCOL")
	}
	value := biz.StreamDefaults{Protocol: streamProtocolName(d.GetProtocol()), Balance: balance, ProxyProtocol: d.GetProxyProtocol()}
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		now := r.nodes().Now()
		return tx.StreamDefault.Create().SetUserID(owner).SetProtocol(streamdefault.Protocol(value.Protocol)).
			SetBalance(streamdefault.Balance(value.Balance)).SetProxyProtocol(value.ProxyProtocol).
			SetCreatedAt(now).SetUpdatedAt(now).
			OnConflictColumns(streamdefault.FieldUserID).
			Update(func(u *ent.StreamDefaultUpsert) {
				u.UpdateProtocol().UpdateBalance().UpdateProxyProtocol().UpdateUpdatedAt()
			}).Exec(ctx)
	})
	if err != nil {
		return nil, err
	}
	return streamDefaultsDTO(owner, value), nil
}
