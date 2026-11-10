package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type PackageGroup struct{ ent.Schema }

func (PackageGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table:  "cdn_package_group",
		Checks: map[string]string{"cdn_package_group_revision_positive": "revision > 0"},
	}}
}

func (PackageGroup) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}

func (PackageGroup) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty().MaxLen(128),
		field.Uint32("sort").Default(0),
		field.Bool("visible").Default(true),
		field.Uint64("revision").Default(1),
	}
}
