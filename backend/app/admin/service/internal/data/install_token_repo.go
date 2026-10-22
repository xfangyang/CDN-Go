package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/installtoken"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/pkg/listquery"
	"cdn-go/pkg/nodeartifacts"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"google.golang.org/protobuf/types/known/timestamppb"
	"time"
)

type InstallTokenRepo struct{ store *NodeRepo }

func NewInstallTokenRepo(store *NodeRepo) *InstallTokenRepo { return &InstallTokenRepo{store: store} }
func artifactDTO(files []nodeartifacts.Artifact) []*pb.NodeArtifact {
	result := []*pb.NodeArtifact{}
	for _, f := range files {
		result = append(result, &pb.NodeArtifact{Component: f.Component, Name: f.Name, Sha256: f.SHA256, Size: f.Size})
	}
	return result
}
func NodeReleaseDTO(r nodeartifacts.Release) *pb.NodeRelease {
	return &pb.NodeRelease{Version: r.Version, MinimumUpgradeVersion: r.MinimumUpgradeVersion, Channel: r.Channel, ManifestSha256: r.ManifestSHA256, Files: artifactDTO(r.Files)}
}
func installTokenDTO(row *ent.InstallToken) *pb.InstallToken {
	d := &pb.InstallToken{Id: row.ID, AreaId: row.AreaID, ReleaseVersion: row.ReleaseVersion, ManifestSha256: row.ManifestSha256, Files: artifactDTO(row.Files), ExpiresAt: timestamppb.New(row.ExpiresAt), ConsumedNodeId: row.ConsumedNodeID, CreatedAt: timestamppb.New(row.CreatedAt)}
	if row.ConsumedAt != nil {
		d.ConsumedAt = timestamppb.New(*row.ConsumedAt)
	}
	return d
}
func (r *InstallTokenRepo) Issue(ctx context.Context, actor, areaID uint64, hash string, release nodeartifacts.Release, now, expires time.Time) (result *pb.InstallToken, err error) {
	if actor == 0 || len(hash) != 64 || !expires.After(now) || release.Version == "" || len(release.ManifestSHA256) != 64 || len(release.Files) != 3 {
		return nil, biz.NodeError("INVALID_REQUEST")
	}
	err = r.store.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := requireNodeArea(ctx, tx.Client(), areaID, true); e != nil {
			return e
		}
		// Persisted bindings also fence a rewritten version after process restart.
		changed, e := tx.InstallToken.Query().Where(installtoken.ReleaseVersionEQ(release.Version), installtoken.ManifestSha256NEQ(release.ManifestSHA256)).Exist(ctx)
		if e != nil {
			return e
		}
		if changed {
			return biz.NodeError("RELEASE_CHANGED")
		}
		row, e := tx.InstallToken.Create().SetTokenHash(hash).SetAreaID(areaID).SetReleaseVersion(release.Version).SetManifestSha256(release.ManifestSHA256).SetFiles(release.Files).SetCreatedAt(now).SetExpiresAt(expires).SetCreatedBy(actor).Save(ctx)
		if e == nil {
			result = installTokenDTO(row)
		}
		return e
	})
	return result, err
}
func (r *InstallTokenRepo) Get(ctx context.Context, id uint64) (*pb.InstallToken, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.NodeError("NOT_FOUND")
	}
	row, err := r.store.client.InstallToken.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, biz.NodeError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	return installTokenDTO(row), nil
}
func (r *InstallTokenRepo) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListInstallTokensResponse, error) {
	fields := []string{"id", "area_id", "release_version", "created_at", "expires_at", "consumed_at", "consumed_node_id"}
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, UnsignedFields: map[string]int{"id": 64, "area_id": 64, "consumed_node_id": 64}}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	if err = validateNodeIDFilters(checked); err != nil {
		return nil, err
	}
	repo := crud.NewRepository[ent.InstallTokenQuery, ent.InstallTokenSelect, ent.InstallTokenCreate, ent.InstallTokenCreateBulk, ent.InstallTokenUpdate, ent.InstallTokenUpdateOne, ent.InstallTokenDelete, predicate.InstallToken, pb.InstallToken, ent.InstallToken](mapper.NewCopierMapper[pb.InstallToken, ent.InstallToken]())
	q := r.store.client.InstallToken.Query()
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	result := &pb.ListInstallTokensResponse{Total: ret.Total, Items: []*pb.InstallToken{}}
	for _, item := range ret.Items {
		d, e := r.Get(ctx, item.Id)
		if e != nil {
			return nil, e
		}
		result.Items = append(result.Items, d)
	}
	return result, nil
}
