package service

import (
	"context"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/middleware/auth"
)

func (s *UserPackageService) PreviewDelete(ctx context.Context, req *pb.PreviewUserPackageDeleteRequest) (*pb.UserPackageDeletePreview, error) {
	actor, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	mode := userPackageDeleteMode(req.GetMode())
	preview, err := s.Deletion.Preview(ctx, req.GetId(), mode, actor.UserId)
	if err != nil {
		return nil, err
	}
	result := &pb.UserPackageDeletePreview{
		Id: preview.ID, UserId: preview.UserID, Revision: preview.Revision,
		Name: preview.Name, Cname: preview.CNAME, Mode: req.GetMode(),
		Allowed: preview.Allowed, Reason: preview.Reason, Confirmation: preview.Confirmation,
	}
	for _, resource := range preview.Resources {
		result.Resources = append(result.Resources, &pb.UserPackageDeleteResource{
			Kind: resource.Kind, Id: resource.ID, Name: resource.Name,
		})
	}
	return result, nil
}

func (s *UserPackageService) Delete(ctx context.Context, req *pb.DeleteUserPackageRequest) (*pb.AdminUserPackage, error) {
	if err := biz.GuardBusiness(ctx, s.License); err != nil {
		return nil, err
	}
	actor, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.Deletion.Delete(ctx, biz.PackageDeleteRequest{
		ID: req.GetId(), Revision: req.GetRevision(), Mode: userPackageDeleteMode(req.GetMode()),
		Confirmation: req.GetConfirmation(),
	}, actor.UserId)
}

func userPackageDeleteMode(mode pb.UserPackageDeleteMode) biz.PackageDeleteMode {
	switch mode {
	case pb.UserPackageDeleteMode_USER_PACKAGE_DELETE_MODE_PACKAGE_ONLY:
		return biz.PackageDeleteOnly
	case pb.UserPackageDeleteMode_USER_PACKAGE_DELETE_MODE_WITH_RESOURCES:
		return biz.PackageDeleteCascade
	default:
		return ""
	}
}
