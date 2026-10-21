package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// NodeConfigVersion binds immutable bytes and signature to one node/version. / 历史回报与当前状态分开。
type NodeConfigVersion struct{ ent.Schema }

func (NodeConfigVersion) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_node_config_version"}}
}
func (NodeConfigVersion) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (NodeConfigVersion) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("node_id").Positive(), field.Uint64("version").Positive(), field.Uint64("generation").Positive(),
		field.String("blob_sha256").NotEmpty(), field.Uint32("schema_version").Positive(), field.String("signature").NotEmpty(),
		field.Enum("status").Values("PENDING", "APPLYING", "SYNCED", "FAILED").Default("PENDING"),
		field.Uint64("rollback_version").Default(0), field.String("error_code").Default(""),
		field.String("result_ciphertext").Sensitive().Optional(), field.String("result_hash").Optional(),
	}
}
func (NodeConfigVersion) Indexes() []ent.Index {
	return []ent.Index{index.Fields("node_id", "version").Unique(), index.Fields("node_id", "generation").Unique(), index.Fields("blob_sha256")}
}
