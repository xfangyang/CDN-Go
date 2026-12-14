package schema

import (
	"cdn-go/app/admin/service/internal/biz"
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// StreamGroup is a user's own label for organising 四层转发. / §8.11.
type StreamGroup struct{ ent.Schema }

func (StreamGroup) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_stream_group"}}
}
func (StreamGroup) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (StreamGroup) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.String("name").NotEmpty().MaxLen(64),
	}
}
func (StreamGroup) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id", "name").Unique()}
}

// Stream is one TCP/UDP forwarding rule. Listens live in StreamListen so a
// partial unique index keeps (protocol, port) unique. / R-STREAM-01, §8.11.
type Stream struct{ ent.Schema }

func (Stream) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table: "cdn_stream",
		Checks: map[string]string{
			"cdn_stream_revision_positive":   "revision > 0",
			"cdn_stream_deleted_at_disabled": "deleted_at IS NULL OR status = 'DISABLED'",
		},
	}}
}
func (Stream) Mixin() []ent.Mixin { return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}} }
func (Stream) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.Uint64("user_package_id").Positive(),
		field.Uint64("group_id").Positive().Optional().Nillable(),
		field.JSON("origins", []biz.StreamOrigin{}).Default([]biz.StreamOrigin{}),
		field.Enum("balance").Values("ROUND_ROBIN", "HASH_CLIENT_IP").Default("ROUND_ROBIN"),
		field.Bool("proxy_protocol").Default(false),
		field.Uint32("conn_limit_per_ip").Default(0),
		field.JSON("acl_ip_rules", []biz.StreamACLRule{}).Default([]biz.StreamACLRule{}),
		field.Enum("status").Values("ENABLED", "DISABLED").Default("ENABLED"),
		field.JSON("disable_reasons", []string{}).Default([]string{}),
		field.String("remark").MaxLen(255).Default(""),
		field.Uint64("revision").Positive().Default(1),
		field.Time("deleted_at").SchemaType(packageUsageTimestamp).Optional().Nillable(),
	}
}
func (Stream) Edges() []ent.Edge {
	restrict := entsql.OnDelete(entsql.Restrict)
	return []ent.Edge{
		edge.To("user_package", UserPackage.Type).Field("user_package_id").Required().Unique().Annotations(restrict),
		edge.To("group", StreamGroup.Type).Field("group_id").Unique().Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("listens", StreamListen.Type),
	}
}
func (Stream) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "id"),
		index.Fields("user_package_id").Annotations(entsql.IndexWhere("deleted_at IS NULL")),
		index.Fields("group_id"),
	}
}

// StreamListen is one listening port. deleted_at mirrors the owning stream so
// (protocol, port) is unique among live streams. / R-STREAM-01
type StreamListen struct{ ent.Schema }

func (StreamListen) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table:  "cdn_stream_listen",
		Checks: map[string]string{"cdn_stream_listen_port_range": "port >= 1 AND port <= 65535"},
	}}
}
func (StreamListen) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (StreamListen) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("stream_id").Positive().Immutable(),
		field.Enum("protocol").Values("TCP", "UDP").Immutable(),
		field.Int("port").Immutable(),
		field.Time("deleted_at").SchemaType(packageUsageTimestamp).Optional().Nillable(),
	}
}
func (StreamListen) Edges() []ent.Edge {
	return []ent.Edge{edge.From("stream", Stream.Type).Ref("listens").Field("stream_id").Required().Unique().Immutable()}
}
func (StreamListen) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("protocol", "port").Unique().Annotations(entsql.IndexWhere("deleted_at IS NULL")),
		index.Fields("stream_id"),
	}
}

// StreamDefault is one user's 默认设置 for new forwarding rules. / §9.15
type StreamDefault struct{ ent.Schema }

func (StreamDefault) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_stream_default"}}
}
func (StreamDefault) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (StreamDefault) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable().Unique(),
		field.Enum("protocol").Values("TCP", "UDP").Default("TCP"),
		field.Enum("balance").Values("ROUND_ROBIN", "HASH_CLIENT_IP").Default("ROUND_ROBIN"),
		field.Bool("proxy_protocol").Default(false),
	}
}
