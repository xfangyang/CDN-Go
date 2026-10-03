package data

import (
	"context"
	"strings"
	"time"

	permissionV1 "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	entAPI "cdn-go/app/admin/service/internal/data/ent/api"
)

// SyncRegisteredAPIs 保留资源 ID 和授权关系，同步实际登记路由。 / Reconcile registered routes without changing IDs or grants.
// M0-03: 已移除路由停用，手工禁用状态保持。 / Retire removed routes and preserve explicit disablement.
func (r *ApiRepo) SyncRegisteredAPIs(ctx context.Context, routes []*permissionV1.Api) (err error) {
	tx, err := r.entClient.Client().Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			if rollbackErr := tx.Rollback(); rollbackErr != nil {
				r.log.Errorf(ctx, "rollback API synchronization failed: %v", rollbackErr)
			}
			return
		}
		err = tx.Commit()
	}()

	rows, err := tx.Api.Query().All(ctx)
	if err != nil {
		return err
	}
	existing := make(map[string]*ent.Api, len(rows))
	for _, row := range rows {
		if row.Path == nil || row.Method == nil {
			continue
		}
		key := strings.ToUpper(*row.Method) + " " + *row.Path
		if _, duplicate := existing[key]; duplicate {
			return permissionV1.ErrorInternalServerError("duplicate registered API resource: %s", key)
		}
		existing[key] = row
	}

	active := make(map[string]struct{}, len(routes))
	for _, route := range routes {
		if route == nil || route.GetPath() == "" || route.GetMethod() == "" {
			return permissionV1.ErrorBadRequest("invalid registered API resource")
		}
		key := strings.ToUpper(route.GetMethod()) + " " + route.GetPath()
		if _, duplicate := active[key]; duplicate {
			return permissionV1.ErrorBadRequest("duplicate registered API route: %s", key)
		}
		active[key] = struct{}{}
		if row := existing[key]; row != nil {
			builder := tx.Api.UpdateOneID(row.ID).
				SetNillableModule(route.Module).
				SetNillableModuleDescription(route.ModuleDescription).
				SetNillableDescription(route.Description).
				SetNillableOperation(route.Operation).
				SetNillableUpdatedBy(route.UpdatedBy).
				SetUpdatedAt(time.Now())
			if route.BusinessModule != nil && route.GetBusinessModule() != 0 {
				builder.SetNillableBusinessModule(r.businessModuleConverter.ToEntity(route.BusinessModule))
			}
			if err = builder.Exec(ctx); err != nil {
				return err
			}
			continue
		}
		if err = r.newApiCreateWithBuilder(tx.Api.Create(), route).Exec(ctx); err != nil {
			return err
		}
	}
	for _, row := range rows {
		key := ""
		if row.Path != nil && row.Method != nil {
			key = strings.ToUpper(*row.Method) + " " + *row.Path
		}
		if _, registered := active[key]; registered {
			continue
		}
		if err = tx.Api.UpdateOneID(row.ID).SetStatus(entAPI.StatusOff).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}
