package schema

import (
	"context"
	"fmt"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
)

// 历史只追加；业务对象没有通用删除入口。 / History is append-only; business entities have no generic deletion path.
func forbid(operations ent.Op) ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			if mutation.Op().Is(operations) {
				return nil, fmt.Errorf("%s does not allow this mutation", mutation.Type())
			}
			return next.Mutate(ctx, mutation)
		})
	}
}

func (ChangeLog) Hooks() []ent.Hook {
	return []ent.Hook{forbid(ent.OpUpdate | ent.OpUpdateOne | ent.OpDelete | ent.OpDeleteOne)}
}

func (CheckEvent) Hooks() []ent.Hook { return []ent.Hook{forbid(ent.OpUpdate | ent.OpUpdateOne)} }
func (License) Hooks() []ent.Hook    { return []ent.Hook{forbid(ent.OpDelete | ent.OpDeleteOne)} }

// R-FIN-02/03：订单终态和下单快照不可被普通更新覆盖。 / Ordinary updates cannot overwrite terminal orders or purchase snapshots.
func (Order) Hooks() []ent.Hook {
	return []ent.Hook{forbid(ent.OpDelete | ent.OpDeleteOne | ent.OpUpdate), func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			if mutation.Op().Is(ent.OpUpdateOne) {
				status, err := mutation.OldField(ctx, "status")
				if err != nil {
					return nil, err
				}
				// 数据库谓词防止检查与写入之间出现终态竞争。 / A storage predicate closes the read/write terminal-state race.
				where, ok := mutation.(interface{ WhereP(...func(*sql.Selector)) })
				if !ok {
					return nil, fmt.Errorf("order update requires a storage predicate")
				}
				where.WhereP(func(s *sql.Selector) { s.Where(sql.EQ(s.C("status"), fmt.Sprint(status))) })
				switch fmt.Sprint(status) {
				case "APPROVED", "REJECTED", "CANCELLED":
					return nil, fmt.Errorf("terminal orders cannot be updated")
				}
				// Ent 的 JSON append 不出现在 Field/AddedField 中。 / Ent reports JSON appends separately from ordinary fields and numeric additions.
				if features, ok := mutation.(interface{ AppendedFeatures() ([]string, bool) }); ok {
					if _, appended := features.AppendedFeatures(); appended {
						return nil, fmt.Errorf("order snapshots cannot be updated")
					}
				}
				for _, name := range []string{"number", "kind", "customer_id", "store_package_id", "template_id", "payment_wallet_id", "duration_days", "node_limit", "grace_days", "offline_lease_hours", "features", "currency", "network", "wallet_address", "amount_due", "expires_at"} {
					_, added := mutation.AddedField(name)
					if _, changed := mutation.Field(name); changed || added || mutation.FieldCleared(name) {
						return nil, fmt.Errorf("order snapshots cannot be updated")
					}
				}
			}
			return next.Mutate(ctx, mutation)
		})
	}}
}
