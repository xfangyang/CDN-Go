package data

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
)

type packageDeleteTable struct {
	schema string
	name   string
}

func (table packageDeleteTable) identifier() string {
	quote := func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
	name := quote(table.name)
	if table.schema != "" {
		return quote(table.schema) + "." + name
	}
	return name
}

// U-037: the M5 master has no site/Stream tables. A nonempty unadapted
// resource table must not be mistaken for a successful empty reference query.
func checkUnknownPackageDeleteReferences(ctx context.Context, client *ent.Client, driver string, covered []string) error {
	tables, err := unknownPackageDeleteTables(ctx, client, driver, covered)
	if err != nil {
		return err
	}
	for _, table := range tables {
		nonempty, err := packageDeleteTableNonempty(ctx, client, table)
		if err != nil {
			return err
		}
		if nonempty {
			return biz.PackageDeleteError(biz.PackageDeleteReasonReferenceUnavailable)
		}
	}
	return nil
}

func unknownPackageDeleteTables(ctx context.Context, client *ent.Client, driver string, covered []string) (_ []packageDeleteTable, err error) {
	query := "SELECT '', name FROM sqlite_master WHERE type = 'table'"
	if driver == "postgres" {
		query = "SELECT table_schema, table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'"
	}
	rows, err := client.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var tables []packageDeleteTable
	for rows.Next() {
		var table packageDeleteTable
		if err = rows.Scan(&table.schema, &table.name); err != nil {
			return nil, err
		}
		name := table.name
		if (name == "cdn_site" || strings.HasPrefix(name, "cdn_site_") ||
			name == "cdn_stream" || strings.HasPrefix(name, "cdn_stream_")) && !slices.Contains(covered, name) {
			tables = append(tables, table)
		}
	}
	return tables, rows.Err()
}

func packageDeleteTableNonempty(ctx context.Context, client *ent.Client, table packageDeleteTable) (exists bool, err error) {
	// The identifier comes exclusively from the schema catalog and is quoted.
	rows, err := client.QueryContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+table.identifier()+")")
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if !rows.Next() {
		return false, errors.Join(sql.ErrNoRows, rows.Err())
	}
	if err = rows.Scan(&exists); err != nil {
		return false, err
	}
	return exists, rows.Err()
}
