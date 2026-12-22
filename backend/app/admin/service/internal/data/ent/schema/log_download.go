package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// LogDownload is one request to export log lines into a file. The task process builds the file and
// removes it once expires_at passes. / §11.3, R-STAT-08
type LogDownload struct{ ent.Schema }

func (LogDownload) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_log_download"}}
}
func (LogDownload) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (LogDownload) Fields() []ent.Field {
	return []ent.Field{
		field.Enum("portal").Values("ADMIN", "USER").Immutable(),
		field.Uint64("requester_id").Positive().Immutable(),
		// Whose lines the file holds; 0 is the whole platform, only from the admin portal.
		field.Uint64("user_id").Default(0).Immutable(),
		field.Enum("kind").Values("ACCESS", "STREAM", "WAF").Immutable(),
		field.Time("from_time").Immutable(),
		field.Time("to_time").Immutable(),
		field.JSON("conditions", map[string]string{}).Immutable(),
		field.Enum("status").Values("PENDING", "RUNNING", "DONE", "FAILED", "EXPIRED").Default("PENDING"),
		field.Uint64("line_count").Default(0),
		field.Uint64("file_size").Default(0),
		field.Bool("truncated").Default(false),
		// A random name inside the download directory; empty until the file is complete.
		field.String("file_name").Default("").MaxLen(64),
		field.String("error_code").Default("").MaxLen(64),
		field.Uint32("attempts").Default(0),
		// A worker that dies leaves a row another may take after this.
		field.Time("lease_until").Optional().Nillable(),
		field.Time("finished_at").Optional().Nillable(),
		// Fixed when the request was accepted; later setting changes do not move it.
		field.Time("expires_at").Immutable(),
	}
}
func (LogDownload) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("portal", "requester_id", "created_at"),
		index.Fields("status", "expires_at"),
	}
}
