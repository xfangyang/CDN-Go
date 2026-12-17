package schema

import (
	business "cdn-go/pkg/entgo/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Certificate is a user's TLS certificate. Only metadata lives here; PEM
// material is sealed in CertificateMaterial. / §8.8
type Certificate struct{ ent.Schema }

func (Certificate) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table:  "cdn_certificate",
		Checks: map[string]string{"cdn_certificate_revision_positive": "revision > 0"},
	}}
}
func (Certificate) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (Certificate) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("user_id").Positive().Immutable(),
		field.String("name").NotEmpty().MaxLen(128),
		field.Enum("type").Values("UPLOAD", "LETSENCRYPT", "ZEROSSL").Default("UPLOAD").Immutable(),
		field.JSON("domains", []string{}).Default([]string{}),
		field.Bool("auto_renew").Default(false),
		field.String("dns_api_ref").MaxLen(128).Default(""),
		field.Enum("status").Values("PENDING", "ISSUING", "VALID", "EXPIRING", "EXPIRED", "FAILED").Default("PENDING"),
		field.Time("not_before").SchemaType(packageUsageTimestamp).Optional().Nillable(),
		field.Time("not_after").SchemaType(packageUsageTimestamp).Optional().Nillable(),
		field.String("issuer").MaxLen(512).Default(""),
		field.String("fingerprint").MaxLen(64).Default(""),
		field.Bool("site_bound_auto").Default(false),
		// R-CERT-04: the site a one-click certificate belongs to and is
		// bound to after issuance; 0 for every other certificate.
		field.Uint64("auto_site_id").Default(0),
		field.String("last_error").MaxLen(512).Default(""),
		field.Uint64("revision").Positive().Default(1),
		// R-CERT-05: a renewed CANDIDATE waits for these node/config
		// generations before it becomes ACTIVE.
		field.JSON("candidate_targets", map[string]uint64{}).Optional(),
		field.Time("candidate_since").SchemaType(packageUsageTimestamp).Optional().Nillable(),
		// Automatic renewal pauses until then after a failed or rolled-back run.
		field.Time("renew_retry_at").SchemaType(packageUsageTimestamp).Optional().Nillable(),
		// R-CERT-06: the not_after already announced by CERT_EXPIRY.
		field.Time("expiry_notified_for").SchemaType(packageUsageTimestamp).Optional().Nillable(),
	}
}
func (Certificate) Edges() []ent.Edge {
	return []ent.Edge{edge.To("materials", CertificateMaterial.Type)}
}
func (Certificate) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id", "id"), index.Fields("not_after"), index.Fields("auto_site_id")}
}

// CertificateMaterial holds sealed PEM per slot. A failed renewal never
// overwrites a still-valid ACTIVE slot. / R-CERT-01
type CertificateMaterial struct{ ent.Schema }

func (CertificateMaterial) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{
		Table:  "cdn_certificate_material",
		Checks: map[string]string{"cdn_certificate_material_generation_positive": "generation > 0"},
	}}
}
func (CertificateMaterial) Mixin() []ent.Mixin {
	return []ent.Mixin{business.BusinessID{}, business.BusinessTime{}}
}
func (CertificateMaterial) Fields() []ent.Field {
	return []ent.Field{
		field.Uint64("certificate_id").Positive().Immutable(),
		field.Enum("slot").Values("ACTIVE", "CANDIDATE", "PREVIOUS"),
		field.Text("cert_pem_ciphertext").NotEmpty().Sensitive(),
		field.Text("key_pem_ciphertext").NotEmpty().Sensitive(),
		field.Uint64("generation").Positive(),
	}
}
func (CertificateMaterial) Edges() []ent.Edge {
	return []ent.Edge{edge.From("certificate", Certificate.Type).Ref("materials").Field("certificate_id").
		Required().Unique().Immutable().Annotations(entsql.OnDelete(entsql.Cascade))}
}
func (CertificateMaterial) Indexes() []ent.Index {
	return []ent.Index{index.Fields("certificate_id", "slot").Unique()}
}
