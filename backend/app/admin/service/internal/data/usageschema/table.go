package usageschema

import (
	"entgo.io/ent/dialect/entsql"
	sqlschema "entgo.io/ent/dialect/sql/schema"
	"entgo.io/ent/schema/field"
)

// UsageMinuteTable is an Ent SQL schema extension: Ent entity IDs cannot represent
// this four-column PK. Repositories use the existing Ent transaction/execquery API.
// No synthetic ID, foreign-key placeholder or second ORM is introduced. / R-USE-01。
func Table() *sqlschema.Table {
	columns := []*sqlschema.Column{
		{Name: "node_id", Type: field.TypeUint64},
		{Name: "resource_type", Type: field.TypeString, Size: 8},
		{Name: "resource_id", Type: field.TypeUint64},
		{Name: "minute", Type: field.TypeTime, SchemaType: map[string]string{"postgres": "timestamptz"}},
	}
	names := []string{"requests", "body_bytes_out", "bytes_out", "bytes_in", "origin_bytes", "cache_hits", "status_2xx", "status_3xx", "status_4xx", "status_5xx", "blocked", "peak_connections"}
	checks := map[string]string{"cdn_usage_minute_identity": "node_id > 0 AND resource_id > 0 AND resource_type IN ('site','stream')", "cdn_usage_minute_utc_minute": "EXTRACT(SECOND FROM minute) = 0"}
	for _, name := range names {
		columns = append(columns, &sqlschema.Column{Name: name, Type: field.TypeUint64, Default: 0})
		checks["cdn_usage_minute_"+name] = name + " >= 0"
	}
	user := &sqlschema.Column{Name: "user_id", Type: field.TypeUint64, Nullable: true}
	userPackage := &sqlschema.Column{Name: "user_package_id", Type: field.TypeUint64, Nullable: true}
	// Which layer the node was when the minute was first stored; nodes can change layer later.
	secondLayer := &sqlschema.Column{Name: "second_layer", Type: field.TypeBool, Default: false}
	columns = append(columns, user, userPackage, secondLayer)
	checks["cdn_usage_minute_ownership"] = "((user_id IS NULL AND user_package_id IS NULL) OR (user_id IS NOT NULL AND user_package_id IS NOT NULL AND user_id > 0 AND user_package_id > 0))"
	checks["cdn_usage_minute_billable"] = "body_bytes_out <= bytes_out AND cache_hits <= requests AND blocked <= requests AND status_2xx + status_3xx + status_4xx + status_5xx <= requests"
	checks["cdn_usage_minute_stream"] = "resource_type <> 'stream' OR (cache_hits = 0 AND status_2xx = 0 AND status_3xx = 0 AND status_4xx = 0 AND status_5xx = 0)"
	return &sqlschema.Table{
		Name:       "cdn_usage_minute",
		Columns:    columns,
		PrimaryKey: columns[:4],
		Indexes: []*sqlschema.Index{
			{Name: "cdn_usage_minute_minute", Columns: []*sqlschema.Column{columns[3]}},
			{Name: "cdn_usage_minute_user_package_minute", Columns: []*sqlschema.Column{userPackage, columns[3]}},
		},
		Annotation: &entsql.Annotation{Table: "cdn_usage_minute", Checks: checks},
	}
}
