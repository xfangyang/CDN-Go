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

// Release 遵循 M1-01 独立授权库约定。 / Release belongs only to the license database.
type Release struct{ ent.Schema }

func (Release) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_releases", Checks: map[string]string{
		"lic_releases_channel_enum": "channel IN ('stable', 'trial')",
		"lic_releases_id_positive":  "id > 0",
	}}}
}
func (Release) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (Release) Fields() []ent.Field {
	return []ent.Field{
		field.String("version").NotEmpty(),
		field.Enum("channel").Values("stable", "trial"),
		field.Time("published_at").SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.String("minimum_upgrade_version").NotEmpty(),
		field.Bytes("manifest"),
		field.Bytes("signature"),
		field.String("signing_key_id").NotEmpty(),
	}
}
func (Release) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("version", "channel").Unique(),
	}
}
func (Release) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("release_file_releases", ReleaseFile.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("download_token_releases", DownloadToken.Type).Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
