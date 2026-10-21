package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// ConfigState is the current publication projection, never the version history. / R-CFG-03。
type ConfigState struct{ ent.Schema }

func (ConfigState) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node_config_state"}}
}
func (ConfigState) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (ConfigState) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("node_id").Positive().Unique(),
		field.Uint64("desired_version").Default(0), field.Uint64("applied_version").Default(0),
		field.Uint64("requested_generation").Default(0), field.Uint64("built_generation").Default(0),
		field.Enum("status").Values("SYNCED", "PENDING", "APPLYING", "FAILED").Default("PENDING"),
		field.String("last_error").Default(""),
		field.String("key_day").Default(""), field.String("keys_ciphertext").Sensitive().Optional(),
	}
}
