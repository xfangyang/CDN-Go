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

// DNSRecordTask persists the M4-02 DNS domain. / DNS 可靠写入控制面。
type DNSRecordTask struct{ ent.Schema }

func (DNSRecordTask) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_dns_record_task", Checks: map[string]string{"cdn_dns_record_task_generation_positive": "generation > 0"}}}
}
func (DNSRecordTask) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (DNSRecordTask) Fields() []ent.Field {
	return []ent.Field{field.Uint64("state_id").Positive(), field.Uint64("outbox_id").Positive().Unique(), field.Uint64("generation").Positive(),
		field.Uint64("dns_account_id_snapshot").Positive(), field.Uint64("root_domain_id_snapshot").Positive(),
		field.String("provider_snapshot").NotEmpty(), field.String("zone_id_snapshot").NotEmpty(), field.String("zone_name_snapshot").NotEmpty(),
		field.String("fqdn").NotEmpty(), field.Enum("kind").Values("LINE_A", "PACKAGE_CNAME"), field.Enum("operation").Values("UPSERT", "DELETE"),
		field.JSON("payload_json", json.RawMessage{}),
		field.JSON("node_ids", []uint64{}).Optional(), field.JSON("node_ip_ids", []uint64{}).Optional()}
}
func (DNSRecordTask) Indexes() []ent.Index {
	return []ent.Index{index.Fields("state_id", "generation").Unique(), index.Fields("dns_account_id_snapshot")}
}

func (DNSRecordTask) Edges() []ent.Edge {
	return []ent.Edge{edge.To("state", DNSRecordState.Type).Field("state_id").Unique().Required(), edge.To("outbox", Outbox.Type).Field("outbox_id").Unique().Required()}
}
