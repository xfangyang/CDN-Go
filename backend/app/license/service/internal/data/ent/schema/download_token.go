package schema

import (
	businessMixin "cdn-go/pkg/entgo/mixin"
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// DownloadToken 遵循 M1-01 独立授权库约定。 / DownloadToken belongs only to the license database.
type DownloadToken struct{ ent.Schema }

func (DownloadToken) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_download_tokens", Checks: map[string]string{
		"lic_download_tokens_id_positive":                 "id > 0",
		"lic_download_tokens_hash_format":                 "token_hash ~ '^[0-9a-f]{64}$'",
		"lic_download_tokens_activation_code_id_positive": "activation_code_id > 0",
		"lic_download_tokens_release_id_positive":         "release_id > 0",
	}}}
}
func (DownloadToken) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (DownloadToken) Fields() []ent.Field {
	return []ent.Field{
		field.String("token_hash").NotEmpty().MaxLen(64).Sensitive(),
		field.Time("expires_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("revoked_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).Optional().Nillable(),
		field.Uint64("activation_code_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
		field.Uint64("release_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
	}
}
func (DownloadToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("token_hash").Unique(),
		index.Fields("expires_at"),
	}
}
func (DownloadToken) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("activation_code", ActivationCode.Type).Ref("download_token_activation_codes").Field("activation_code_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.From("release", Release.Type).Ref("download_token_releases").Field("release_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
