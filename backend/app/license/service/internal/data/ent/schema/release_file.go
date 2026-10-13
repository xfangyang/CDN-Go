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

// ReleaseFile 遵循 M1-01 独立授权库约定。 / ReleaseFile belongs only to the license database.
type ReleaseFile struct{ ent.Schema }

func (ReleaseFile) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "lic_release_files", Checks: map[string]string{
		"lic_release_files_id_positive":         "id > 0",
		"lic_release_files_sha256_format":       "sha256 ~ '^[0-9a-f]{64}$'",
		"lic_release_files_size_nonnegative":    "size >= 0",
		"lic_release_files_release_id_positive": "release_id > 0",
	}}}
}
func (ReleaseFile) Mixin() []ent.Mixin {
	return []ent.Mixin{businessMixin.BusinessID{}, businessMixin.BusinessTime{}}
}
func (ReleaseFile) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").NotEmpty(),
		field.String("storage_path").NotEmpty(),
		field.String("sha256").NotEmpty().MaxLen(64),
		field.Int64("size").NonNegative(),
		field.Uint64("release_id").SchemaType(map[string]string{dialect.Postgres: "bigint"}).Positive(),
	}
}
func (ReleaseFile) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("release_id", "name").Unique(),
	}
}
func (ReleaseFile) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("release", Release.Type).Ref("release_file_releases").Field("release_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
