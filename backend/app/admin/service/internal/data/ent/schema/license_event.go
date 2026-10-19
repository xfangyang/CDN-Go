package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

type LicenseEvent struct{ ent.Schema }

func (LicenseEvent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_license_event"}}
}
func (LicenseEvent) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (LicenseEvent) Fields() []ent.Field {
	return []ent.Field{field.String("action"), field.String("reason"), field.Uint64("runtime_revision"), field.Bool("accepted").Default(false)}
}
