package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type PackagePlanAssignment struct{ ent.Schema }

func (PackagePlanAssignment) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_package_plan_assignment"}}
}

func (PackagePlanAssignment) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (PackagePlanAssignment) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("plan_id").Positive().Immutable(),
		field.Uint64("user_id").Positive().Immutable(),
	}
}

func (PackagePlanAssignment) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("plan", PackagePlan.Type).Ref("assignments").Field("plan_id").Required().Unique().Immutable(),
	}
}

func (PackagePlanAssignment) Indexes() []ent.Index {
	return []ent.Index{index.Fields("plan_id", "user_id").Unique(), index.Fields("user_id", "plan_id")}
}
