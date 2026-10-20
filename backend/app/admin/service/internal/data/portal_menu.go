package data

import (
	permission "cdn-go/api/gen/go/permission/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/menu"
	"context"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
)

// AlignPortalOverview updates only the known former overview component. / M2-07 保留 ID、状态、顺序和自定义菜单。
func (r *MenuRepo) AlignPortalOverview(ctx context.Context) error {
	rows, err := r.entClient.Client().Menu.Query().Where(menu.NameEQ("Analytics"), menu.PathEQ("/analytics"), menu.ComponentEQ("dashboard/analytics/index.vue")).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		meta := &permission.MenuMeta{}
		if row.Meta != nil {
			meta = proto.Clone(row.Meta).(*permission.MenuMeta)
		}
		meta.Title = trans.Ptr("overview.title")
		meta.Authority = []string{"cdn:overview:view"}
		if err := r.entClient.Client().Menu.UpdateOneID(row.ID).SetComponent("dashboard/cdn/index.vue").SetMeta(meta).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}
