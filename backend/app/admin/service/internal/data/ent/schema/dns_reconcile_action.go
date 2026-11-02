package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"encoding/json"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// DNSReconcileAction is an immutable approval, not an ownership claim or another queue.
type DNSReconcileAction struct{ ent.Schema }

func (DNSReconcileAction) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_dns_reconcile_action"}}
}
func (DNSReconcileAction) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (DNSReconcileAction) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("outbox_id").Positive().Unique(),
		field.Uint64("root_domain_id").Positive(), field.Uint64("dns_account_id").Positive(),
		field.Uint64("state_id").Default(0), field.String("action").NotEmpty(),
		field.String("fqdn").NotEmpty(), field.String("object_digest").NotEmpty(),
		field.JSON("approval_json", json.RawMessage{}), field.Uint32("actor_id").Positive(),
		field.Bool("intent_started").Default(false), field.Bool("readback_confirmed").Default(false),
	}
}
func (DNSReconcileAction) Indexes() []ent.Index {
	return []ent.Index{
		// Required many-to-one edges do not retain a field's Unique annotation
		// in Ent's target schema; the approval/outbox relation is explicitly one-to-one.
		index.Fields("outbox_id").Unique().StorageKey("cdn_dns_reconcile_action_outbox_id_key"),
		index.Fields("root_domain_id"), index.Fields("dns_account_id"), index.Fields("state_id"),
	}
}
func (DNSReconcileAction) Edges() []ent.Edge {
	return []ent.Edge{edge.To("outbox", Outbox.Type).Field("outbox_id").Unique().Required()}
}
