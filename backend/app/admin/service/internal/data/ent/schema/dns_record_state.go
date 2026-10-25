package schema

import (
	business "cdn-go/pkg/entgo/mixin"
	"encoding/json"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// DNSRecordState persists the M4-02 DNS domain. / DNS 可靠写入控制面。
type DNSRecordState struct{ ent.Schema }

func (DNSRecordState) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "cdn_dns_record_state", Checks: map[string]string{"cdn_dns_record_state_generations_valid": "desired_generation > 0 AND written_generation >= 0 AND readback_generation >= 0 AND written_generation <= desired_generation AND readback_generation <= desired_generation AND intent_generation >= 0 AND intent_generation <= desired_generation"}}}
}
func (DNSRecordState) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (DNSRecordState) Fields() []ent.Field {
	return []ent.Field{field.String("record_key").NotEmpty().MaxLen(512).Unique(), field.Uint64("root_domain_id").Positive(), field.Uint64("dns_account_id").Positive(),
		field.String("provider").NotEmpty(), field.String("zone_id").NotEmpty(), field.String("zone_name").NotEmpty(), field.String("fqdn").NotEmpty(),
		field.Enum("kind").Values("LINE_A", "PACKAGE_CNAME"), field.Enum("operation").Values("UPSERT", "DELETE"),
		field.JSON("ownership_confirmations", json.RawMessage{}).Optional(),
		field.JSON("desired_json", json.RawMessage{}), field.JSON("applied_json", json.RawMessage{}).Optional(),
		field.Uint64("desired_generation").Default(1), field.Uint64("written_generation").Default(0), field.Uint64("readback_generation").Default(0),
		field.String("provider_record_id").Default(""), field.String("last_error").Default(""), field.Uint64("task_id").Default(0),
		field.Uint64("intent_generation").Default(0), field.String("intent_operation").Default(""), field.JSON("intent_json", json.RawMessage{}).Optional(),
		field.JSON("node_ids", []uint64{}).Optional(), field.JSON("node_ip_ids", []uint64{}).Optional()}
}
func (DNSRecordState) Indexes() []ent.Index {
	return []ent.Index{index.Fields("root_domain_id"), index.Fields("dns_account_id"), index.Fields("fqdn"), index.Fields("provider", "zone_id", "provider_record_id").Unique().Annotations(entsql.IndexWhere("provider_record_id <> ''"))}
}
