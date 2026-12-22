package data

import (
	"context"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/announcement"
	"cdn-go/app/admin/service/internal/data/ent/cdnmessage"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/user"
	appViewer "cdn-go/pkg/entgo/viewer"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type PortalRepo struct {
	System  *SystemRepo
	License biz.LicenseRepository
	Version string
	// Logs is nil when no log store is configured; Now is the clock, replaced in tests.
	Logs OverviewLogs
	Now  func() time.Time
}

func (r *PortalRepo) AdminOverview(ctx context.Context, a biz.PortalAccess) (*pb.AdminPortalOverview, error) {
	if a.Account.GetId() == 0 || a.Account.GetUserType() != "ADMIN" {
		return nil, biz.CustomerError("FORBIDDEN")
	}
	// Approved aggregate reads ignore organization-created_by scope, but explicitly stay in tenant zero. / 不把平台查询用于客户数据接口。
	ctx = appViewer.NewSystemViewerContext(ctx)
	result := &pb.AdminPortalOverview{Account: a.Account, Version: r.Version, GeneratedAt: timestamppb.New(time.Now())}
	if a.Allows("cdn:customer:view") {
		customers, err := r.System.client.User.Query().Where(user.TenantIDEQ(0), user.UserTypeEQ("CUSTOMER")).Count(ctx)
		if err != nil {
			return nil, err
		}
		result.Accounts = &pb.PortalAccountCounts{Customers: uint64(customers)}
		if a.Allows("user:view") {
			admins, err := r.System.client.User.Query().Where(user.TenantIDEQ(0), user.UserTypeEQ("ADMIN")).Count(ctx)
			if err != nil {
				return nil, err
			}
			result.Accounts.Administrators = trans.Ptr(uint64(admins))
		}
	}
	if a.Allows("cdn:task:view") {
		result.Tasks = &pb.PortalTaskCounts{}
		for status, target := range map[outbox.Status]*uint64{outbox.StatusPENDING: &result.Tasks.Pending, outbox.StatusRUNNING: &result.Tasks.Running, outbox.StatusRETRY: &result.Tasks.Retry, outbox.StatusFAILED: &result.Tasks.Failed} {
			count, err := r.System.client.Outbox.Query().Where(outbox.StatusEQ(status)).Count(ctx)
			if err != nil {
				return nil, err
			}
			*target = uint64(count)
		}
		// 失败任务终态后不再更新，updated_at 即失败时间。
		recent, err := r.System.client.Outbox.Query().Where(outbox.StatusEQ(outbox.StatusFAILED), outbox.UpdatedAtGTE(biz.RecentFailureSince(r.now()))).Count(ctx)
		if err != nil {
			return nil, err
		}
		result.Tasks.FailedRecent = uint64(recent)
	}
	if a.Allows("cdn:license:view") {
		status, err := r.License.Status(ctx)
		if err != nil {
			return nil, err
		}
		result.License = status
	}
	// A real read is required even for accounts without business statistics. / 不能把缺失依赖伪装成健康。
	if _, err := r.System.client.User.Query().Where(user.IDEQ(a.Account.Id), user.TenantIDEQ(0), user.UserTypeEQ("ADMIN")).Only(ctx); err != nil {
		return nil, err
	}
	result.DatabaseStatus = "AVAILABLE"
	return result, nil
}
func (r *PortalRepo) UserOverview(ctx context.Context, a biz.PortalAccess) (*pb.UserPortalOverview, error) {
	if a.Account.GetId() == 0 || a.Account.GetUserType() != "CUSTOMER" {
		return nil, biz.CustomerError("FORBIDDEN")
	}
	zone, err := r.System.SiteDisplayTimeZone(ctx)
	if err != nil {
		return nil, err
	}
	result := &pb.UserPortalOverview{
		Account: a.Account, GeneratedAt: timestamppb.New(time.Now()), TimeZone: zone,
	}
	if a.Allows("cdn:my-announcement:view") {
		count, err := r.System.client.Announcement.Query().Where(announcement.VisibleEQ(true)).Count(ctx)
		if err != nil {
			return nil, err
		}
		result.Announcements = trans.Ptr(uint64(count))
		rows, err := r.System.client.Announcement.Query().Where(announcement.VisibleEQ(true)).Order(ent.Asc(announcement.FieldSort), ent.Desc(announcement.FieldID)).Limit(3).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			result.RecentAnnouncements = append(result.RecentAnnouncements, &pb.PortalAnnouncementPreview{Id: row.ID, Title: row.Title})
		}
	}
	if a.Allows("cdn:my-message:view") {
		owned := r.System.client.CDNMessage.Query().Where(cdnmessage.UserIDEQ(uint64(a.Account.Id)))
		count, err := owned.Clone().Count(ctx)
		if err != nil {
			return nil, err
		}
		unread, err := owned.Where(cdnmessage.ReadAtIsNil()).Count(ctx)
		if err != nil {
			return nil, err
		}
		result.Messages = trans.Ptr(uint64(count))
		result.UnreadMessages = trans.Ptr(uint64(unread))
	}
	return result, nil
}

// SiteDisplayTimeZone returns the public display setting without reading site secrets.
func (r *SystemRepo) SiteDisplayTimeZone(ctx context.Context) (string, error) {
	site, err := r.client.CDNSetting.Query().
		Where(cdnsetting.SectionEQ("site"), cdnsetting.KeyEQ("default")).
		Select(cdnsetting.FieldValueJSON).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return "", err
	}
	if site != nil {
		if zone, _ := site.ValueJSON["timeZone"].(string); zone != "" {
			return zone, nil
		}
	}
	return "Asia/Shanghai", nil
}
