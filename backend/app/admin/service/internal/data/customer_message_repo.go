package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnmessage"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func messageDTO(row *ent.CDNMessage) *pb.CdnMessage {
	d := &pb.CdnMessage{Id: row.ID, UserId: row.UserID, Type: row.Type, Title: row.Title, Content: row.Content, UserPackageId: row.UserPackageID, SiteId: row.SiteID, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
	if row.ReadAt != nil {
		d.ReadAt = timestamppb.New(*row.ReadAt)
	}
	return d
}
func (r *SystemRepo) ListCustomerMessages(ctx context.Context, req *paging.PagingRequest, uid uint64) (*pb.ListCustomerMessagesResponse, error) {
	scope := listquery.Scope{Portal: "admin"}
	if uid != 0 {
		scope = listquery.Scope{Portal: "user", UserID: uid}
	}
	fields := []string{"id", "user_id", "type", "title", "user_package_id", "site_id", "read_at", "created_at"}
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: []string{"id", "created_at", "read_at"}, UnsignedFields: map[string]int{"id": 64, "user_id": 64, "user_package_id": 64, "site_id": 64}}, scope)
	if err != nil {
		return nil, err
	}
	repo := crud.NewRepository[ent.CDNMessageQuery, ent.CDNMessageSelect, ent.CDNMessageCreate, ent.CDNMessageCreateBulk, ent.CDNMessageUpdate, ent.CDNMessageUpdateOne, ent.CDNMessageDelete, predicate.CDNMessage, pb.CdnMessage, ent.CDNMessage](systemMapper[pb.CdnMessage, ent.CDNMessage]())
	q := r.client.CDNMessage.Query().Order(ent.Desc(cdnmessage.FieldID))
	if uid != 0 {
		q.Where(cdnmessage.UserIDEQ(uid))
	}
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	return &pb.ListCustomerMessagesResponse{Items: ret.Items, Total: ret.Total}, nil
}
func (r *SystemRepo) GetCustomerMessage(ctx context.Context, id, uid uint64) (*pb.CdnMessage, error) {
	q := r.client.CDNMessage.Query().Where(cdnmessage.IDEQ(id))
	if uid != 0 {
		q.Where(cdnmessage.UserIDEQ(uid))
	}
	row, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.CustomerError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	return messageDTO(row), nil
}
func (r *SystemRepo) MarkCustomerMessageRead(ctx context.Context, id, uid uint64) (*pb.CdnMessage, error) {
	if uid == 0 {
		return nil, biz.CustomerError("FORBIDDEN")
	}
	exists, err := r.client.CDNMessage.Query().Where(cdnmessage.IDEQ(id), cdnmessage.UserIDEQ(uid)).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, biz.CustomerError("NOT_FOUND")
	}
	if _, err = r.client.CDNMessage.Update().Where(cdnmessage.IDEQ(id), cdnmessage.UserIDEQ(uid), cdnmessage.ReadAtIsNil()).SetReadAt(r.Now()).Save(ctx); err != nil {
		return nil, err
	}
	return r.GetCustomerMessage(ctx, id, uid)
}
func (r *SystemRepo) MarkAllCustomerMessagesRead(ctx context.Context, uid uint64) error {
	if uid == 0 {
		return biz.CustomerError("FORBIDDEN")
	}
	_, err := r.client.CDNMessage.Update().Where(cdnmessage.UserIDEQ(uid), cdnmessage.ReadAtIsNil()).SetReadAt(r.Now()).Save(ctx)
	return err
}
func persistCustomerMessage(ctx context.Context, tx *ent.Tx, event biz.NotificationSnapshot) error {
	return tx.CDNMessage.CreateBulk(tx.CDNMessage.Create().SetUserID(event.UserID).SetEventKey(event.EventKey).SetType(event.MessageType).SetTitle(event.Title).SetContent(event.Content).SetNillableUserPackageID(event.UserPackageID).SetNillableSiteID(event.SiteID)).OnConflictColumns(cdnmessage.FieldUserID, cdnmessage.FieldEventKey).DoNothing().Exec(ctx)
}
