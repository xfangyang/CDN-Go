package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// ConfigBlob uses a content address as its actual primary key. / gzip 后字节的 SHA，内容静态加密。
type ConfigBlob struct{ ent.Schema }

func (ConfigBlob) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_config_blob"}}
}
func (ConfigBlob) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").StorageKey("sha256").MaxLen(64).NotEmpty().Immutable(),
		field.Int64("size").Positive(), field.String("content_ciphertext").NotEmpty().Sensitive(),
	}
}
