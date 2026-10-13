package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"cdn-go/pkg/money"
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

// StorePackage 遵循 M1-01 独立授权库约定。 / StorePackage belongs only to the license database.
type StorePackage struct{ ent.Schema }

func (StorePackage) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_store_packages", Checks: map[string]string{
		"lic_store_packages_currency_enum":        "currency IN ('USDT')",
		"lic_store_packages_id_positive":          "id > 0",
		"lic_store_packages_price_nonnegative":    "price >= 0",
		"lic_store_packages_template_id_positive": "template_id > 0",
		"lic_store_packages_revision_positive":    "revision > 0",
	}}}
}
func (StorePackage) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (StorePackage) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty(),
		money.EntField("price", false),
		field.Enum("currency").Values("USDT").Default("USDT"),
		field.Bool("enabled").Default(false),
		field.Uint64("template_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("revision").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive().Default(1),
	}
}
func (StorePackage) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("template", Template.Type).Ref("store_package_templates").Field("template_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("order_store_packages", Order.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
