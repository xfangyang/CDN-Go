package schema

import (
	"cdn-go/app/admin/service/internal/data/usageschema"
	sqlschema "entgo.io/ent/dialect/sql/schema"
)

// UsageMinuteTable is the model entry for the Ent SQL schema extension. The
// generated migration adapter imports the independent model to avoid privacy cycles.
func UsageMinuteTable() *sqlschema.Table { return usageschema.Table() }
