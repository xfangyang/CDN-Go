package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/announcement"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/timestamppb"
	"time"
)

func announcementDTO(row *ent.Announcement) *pb.CdnAnnouncement {
	return &pb.CdnAnnouncement{Id: row.ID, Title: &row.Title, Content: &row.Content, Link: &row.Link, Popup: &row.Popup, Style: trans.Ptr(string(row.Style)), Visible: &row.Visible, Sort: &row.Sort, Revision: row.Revision, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
}
func systemMapper[D, E any]() *mapper.CopierMapper[D, E] {
	m := mapper.NewCopierMapper[D, E]()
	m.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	m.AppendConverters(copierutil.NewTimeStringConverterPair())
	m.AppendConverters(copierutil.NewGenericTypeConverterPair(time.Time{}, &timestamppb.Timestamp{}, func(t time.Time) *timestamppb.Timestamp { return timestamppb.New(t) }, func(t *timestamppb.Timestamp) time.Time { return t.AsTime() }))
	return m
}
func (r *SystemRepo) ListAnnouncements(ctx context.Context, req *paging.PagingRequest, customer bool) (*pb.ListAnnouncementsResponse, error) {
	// Announcements are shared, visible-only data, with no per-user ownership column. / 用户仍禁止无限分页和归属筛选。
	if customer && (req == nil || req.GetNoPaging() || req.Offset != nil || req.Limit != nil || req.Token != nil) {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	policy := listquery.Policy{FilterFields: []string{"id", "title", "visible", "popup", "style"}, SortFields: []string{"id", "sort", "created_at", "updated_at"}, UnsignedFields: map[string]int{"id": 64}}
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := systemMapper[pb.CdnAnnouncement, ent.Announcement]()
	repo := crud.NewRepository[ent.AnnouncementQuery, ent.AnnouncementSelect, ent.AnnouncementCreate, ent.AnnouncementCreateBulk, ent.AnnouncementUpdate, ent.AnnouncementUpdateOne, ent.AnnouncementDelete, predicate.Announcement, pb.CdnAnnouncement, ent.Announcement](m)
	q := r.client.Announcement.Query().Order(ent.Asc(announcement.FieldSort), ent.Desc(announcement.FieldID))
	if customer {
		q.Where(announcement.VisibleEQ(true))
	}
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	// Value enum + optional proto requires explicit mapping. / 不依赖隐式枚举转换。
	ids := make([]uint64, 0, len(ret.Items))
	for _, d := range ret.Items {
		ids = append(ids, d.Id)
	}
	rows, err := r.client.Announcement.Query().Where(announcement.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[uint64]*ent.Announcement{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	items := make([]*pb.CdnAnnouncement, 0, len(ids))
	for _, id := range ids {
		items = append(items, announcementDTO(byID[id]))
	}
	return &pb.ListAnnouncementsResponse{Items: items, Total: ret.Total}, nil
}
func (r *SystemRepo) GetAnnouncement(ctx context.Context, id uint64, customer bool) (*pb.CdnAnnouncement, error) {
	q := r.client.Announcement.Query().Where(announcement.IDEQ(id))
	if customer {
		q.Where(announcement.VisibleEQ(true))
	}
	row, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.CustomerError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	return announcementDTO(row), nil
}
func (r *SystemRepo) CreateAnnouncement(ctx context.Context, req *pb.CreateAnnouncementRequest) (*pb.CdnAnnouncement, error) {
	if req == nil || req.Data == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	d := req.Data
	if d.Style == nil {
		d.Style = trans.Ptr("INFO")
	}
	if err := biz.ValidateAnnouncement(d); err != nil {
		return nil, err
	}
	row, err := r.client.Announcement.Create().SetTitle(d.GetTitle()).SetContent(d.GetContent()).SetLink(d.GetLink()).SetPopup(d.GetPopup()).SetStyle(announcement.Style(d.GetStyle())).SetVisible(d.GetVisible()).SetSort(d.GetSort()).Save(ctx)
	if err != nil {
		return nil, err
	}
	return announcementDTO(row), nil
}
func (r *SystemRepo) UpdateAnnouncement(ctx context.Context, req *pb.UpdateAnnouncementRequest) (result *pb.CdnAnnouncement, err error) {
	if req == nil || req.Data == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	fields, err := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), "title", "content", "link", "popup", "style", "visible", "sort")
	if err != nil {
		return nil, err
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		q := tx.Announcement.Query().Where(announcement.IDEQ(req.Id))
		if r.driver == "postgres" {
			q.ForUpdate()
		}
		row, e := q.Only(ctx)
		if ent.IsNotFound(e) {
			return biz.CustomerError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		if row.Revision != req.Revision {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		d := announcementDTO(row)
		if fields["title"] {
			d.Title = req.Data.Title
		}
		if fields["content"] {
			d.Content = req.Data.Content
		}
		if fields["link"] {
			d.Link = req.Data.Link
		}
		if fields["popup"] {
			d.Popup = req.Data.Popup
		}
		if fields["style"] {
			d.Style = req.Data.Style
		}
		if fields["visible"] {
			d.Visible = req.Data.Visible
		}
		if fields["sort"] {
			d.Sort = req.Data.Sort
		}
		if e = biz.ValidateAnnouncement(d); e != nil {
			return e
		}
		row, e = tx.Announcement.UpdateOneID(row.ID).SetTitle(d.GetTitle()).SetContent(d.GetContent()).SetLink(d.GetLink()).SetPopup(d.GetPopup()).SetStyle(announcement.Style(d.GetStyle())).SetVisible(d.GetVisible()).SetSort(d.GetSort()).AddRevision(1).Save(ctx)
		if e == nil {
			result = announcementDTO(row)
		}
		return e
	})
	return result, err
}
