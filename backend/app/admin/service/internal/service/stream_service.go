package service

import (
	"context"

	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"

	"google.golang.org/protobuf/types/known/emptypb"
)

// streamPortal is shared by both portals: scope 0 is the admin portal,
// otherwise the calling customer. Writes pass the license gate. / §9.15
type streamPortal struct {
	LicenseWriteGate
	Repo     *data.StreamRepo
	customer bool
}

func (s *streamPortal) scope(ctx context.Context, write bool) (uint32, error) {
	var owner uint32
	if s.customer {
		var err error
		if owner, err = customerOperator(ctx); err != nil {
			return 0, err
		}
	}
	if write {
		return owner, biz.GuardBusiness(ctx, s.License)
	}
	return owner, nil
}

func (s *streamPortal) List(ctx context.Context, q *pb.ListStreamsRequest) (*pb.ListStreamsResponse, error) {
	owner, err := s.scope(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.Repo.List(ctx, owner, q)
}
func (s *streamPortal) Get(ctx context.Context, q *pb.GetStreamRequest) (*pb.Stream, error) {
	owner, err := s.scope(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.Repo.Get(ctx, owner, q.GetId())
}
func (s *streamPortal) Create(ctx context.Context, q *pb.CreateStreamRequest) (*pb.Stream, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	if owner != 0 && q.GetData() != nil && q.GetData().UserId != nil && q.GetData().GetUserId() != uint64(owner) {
		return nil, biz.StreamError("INVALID_REQUEST")
	}
	return s.Repo.Create(ctx, owner, q.GetData())
}
func (s *streamPortal) Update(ctx context.Context, q *pb.UpdateStreamRequest) (*pb.Stream, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.Update(ctx, owner, q)
}
func (s *streamPortal) BatchUpdate(ctx context.Context, q *pb.BatchUpdateStreamsRequest) (*pb.BatchUpdateStreamsResponse, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.BatchUpdate(ctx, owner, q)
}
func (s *streamPortal) Enable(ctx context.Context, q *pb.ChangeStreamStatusRequest) (*pb.Stream, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.SetEnabled(ctx, owner, q.GetId(), q.GetRevision(), true)
}
func (s *streamPortal) Disable(ctx context.Context, q *pb.ChangeStreamStatusRequest) (*pb.Stream, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.SetEnabled(ctx, owner, q.GetId(), q.GetRevision(), false)
}
func (s *streamPortal) Delete(ctx context.Context, q *pb.DeleteStreamRequest) (*emptypb.Empty, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.Delete(ctx, owner, q.GetId(), q.GetRevision())
}
func (s *streamPortal) BatchCreate(ctx context.Context, q *pb.BatchCreateStreamsRequest) (*pb.BatchCreateStreamsResponse, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.BatchCreate(ctx, owner, q)
}
func (s *streamPortal) ListGroups(ctx context.Context, q *pb.ListStreamGroupsRequest) (*pb.ListStreamGroupsResponse, error) {
	owner, err := s.scope(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.Repo.ListGroups(ctx, owner, q.GetUserId())
}
func (s *streamPortal) CreateGroup(ctx context.Context, q *pb.CreateStreamGroupRequest) (*pb.StreamGroup, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.CreateGroup(ctx, owner, q.GetData())
}
func (s *streamPortal) UpdateGroup(ctx context.Context, q *pb.UpdateStreamGroupRequest) (*pb.StreamGroup, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.UpdateGroup(ctx, owner, q)
}
func (s *streamPortal) DeleteGroup(ctx context.Context, q *pb.DeleteStreamGroupRequest) (*emptypb.Empty, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, s.Repo.DeleteGroup(ctx, owner, q.GetId())
}
func (s *streamPortal) GetDefaults(ctx context.Context, q *pb.GetStreamDefaultsRequest) (*pb.StreamDefaults, error) {
	owner, err := s.scope(ctx, false)
	if err != nil {
		return nil, err
	}
	return s.Repo.GetDefaults(ctx, owner, q.GetUserId())
}
func (s *streamPortal) UpdateDefaults(ctx context.Context, q *pb.UpdateStreamDefaultsRequest) (*pb.StreamDefaults, error) {
	owner, err := s.scope(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.Repo.UpdateDefaults(ctx, owner, q.GetData())
}

// StreamService is the admin portal's 四层转发. / 管理端四层转发。
type StreamService struct {
	streamPortal
}

var (
	_ admin.StreamServiceHTTPServer   = (*StreamService)(nil)
	_ user.MyStreamServiceHTTPServer = (*MyStreamService)(nil)
)

func NewStreamService(repo *data.StreamRepo) *StreamService {
	return &StreamService{streamPortal: streamPortal{Repo: repo}}
}

// MyStreamService is the user portal; every call is scoped to the caller. / 用户端四层转发。
type MyStreamService struct {
	streamPortal
}

func NewMyStreamService(repo *data.StreamRepo) *MyStreamService {
	return &MyStreamService{streamPortal: streamPortal{Repo: repo, customer: true}}
}
