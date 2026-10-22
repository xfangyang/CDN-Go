package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// NodeESKey records the durable intent before ES effects. Secrets are write-only.
type NodeESKey struct{ ent.Schema }

func (NodeESKey) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node_es_key"}}
}
func (NodeESKey) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (NodeESKey) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("node_id").Positive(),
		field.Uint64("operation_id").Positive().Unique(),
		field.Uint64("generation").Positive(),
		field.String("stable_name").NotEmpty().Unique(),
		field.Enum("status").Values("CREATING", "ACTIVE", "REVOKED").Default("CREATING"),
		field.String("key_id").Optional().Nillable(),
		field.String("credential_ciphertext").Optional().Nillable().Sensitive(),
	}
}
func (NodeESKey) Indexes() []ent.Index {
	return []ent.Index{index.Fields("node_id", "generation").Unique(), index.Fields("node_id", "status")}
}
