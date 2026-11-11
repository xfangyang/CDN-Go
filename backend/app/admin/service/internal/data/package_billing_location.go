package data

import (
	"context"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
)

// packageBillingLocation reads the current site setting from the checkout's
// own client so period calculation uses the configuration observed at settlement.
func packageBillingLocation(ctx context.Context, c *ent.Client) (*time.Location, error) {
	setting, err := c.CDNSetting.Query().Where(cdnsetting.SectionEQ("site"), cdnsetting.KeyEQ("default")).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	var zone string
	if setting != nil {
		if value, found := setting.ValueJSON["timeZone"]; found {
			var ok bool
			zone, ok = value.(string)
			if !ok {
				return nil, pb.ErrorPackagePurchaseErrorReasonBillingTimeZoneInvalid("请在站点设置中配置有效的 IANA 时区")
			}
		}
	}
	return biz.LoadPackageBillingLocation(zone)
}
