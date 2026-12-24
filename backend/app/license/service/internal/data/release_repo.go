package data

import (
	"context"
	"encoding/base64"
	"time"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/changelog"
	"cdn-go/app/license/service/internal/data/ent/predicate"
	"cdn-go/app/license/service/internal/data/ent/release"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/listquery"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type ReleaseRepo struct{ data *Data }

func NewReleaseRepo(d *Data) *ReleaseRepo { return &ReleaseRepo{d} }
func releaseDTO(row *ent.Release) (*biz.ReleaseRecord, error) {
	signed := licenseproto.SignedRelease{Manifest: row.Manifest, Signature: base64.RawURLEncoding.EncodeToString(row.Signature)}
	envelope, err := biz.SignedReleaseJSON(signed)
	if err != nil {
		return nil, err
	}
	r := &biz.ReleaseRecord{Metadata: &pb.Release{Id: row.ID, Version: row.Version, Channel: string(row.Channel), PublishedAt: timestamppb.New(row.PublishedAt), MinimumUpgradeVersion: row.MinimumUpgradeVersion, SignedManifest: envelope, SigningKeyId: row.SigningKeyID}, Paths: map[string]string{}}
	// File response order follows the signed manifest rather than unspecified SQL order.
	m, err := licenseproto.DecodeRelease(row.Manifest)
	if err != nil {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	for _, f := range m.Files {
		r.Metadata.Files = append(r.Metadata.Files, &pb.ReleaseFile{Name: f.Name, Sha256: f.SHA256, Size: f.Size})
	}
	for _, f := range row.Edges.ReleaseFileReleases {
		r.Paths[f.Name] = f.StoragePath
	}
	return r, nil
}
func (r *ReleaseRepo) Get(ctx context.Context, id uint64) (*biz.ReleaseRecord, error) {
	row, err := r.data.Client.Release.Query().Where(release.IDEQ(id)).WithReleaseFileReleases().Only(ctx)
	if err != nil {
		return nil, readError(err)
	}
	return releaseDTO(row)
}
func (r *ReleaseRepo) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListReleaseResponse, error) {
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: []string{"id", "version", "channel", "published_at"}, SortFields: []string{"id", "version", "published_at"}, ProjectFields: []string{"id", "version", "channel", "published_at", "minimum_upgrade_version"}, UnsignedFields: map[string]int{"id": 64}}, listquery.Scope{Portal: "admin"})
	if err != nil {
		return nil, err
	}
	m := mapper.NewCopierMapper[pb.Release, ent.Release]()
	m.AppendConverters(requiredTimeConverter())
	repo := crud.NewRepository[ent.ReleaseQuery, ent.ReleaseSelect, ent.ReleaseCreate, ent.ReleaseCreateBulk, ent.ReleaseUpdate, ent.ReleaseUpdateOne, ent.ReleaseDelete, predicate.Release, pb.Release, ent.Release](m)
	q := r.data.Client.Release.Query()
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	return &pb.ListReleaseResponse{Items: ret.Items, Total: ret.Total}, nil
}
// Recent returns the newest release IDs.
func (r *ReleaseRepo) Recent(ctx context.Context, limit int) ([]uint64, error) {
	return r.data.Client.Release.Query().Order(ent.Desc(release.FieldPublishedAt), ent.Desc(release.FieldID)).Limit(limit).IDs(ctx)
}
func (r *ReleaseRepo) Create(ctx context.Context, actor uint64, s licenseproto.SignedRelease, m licenseproto.ReleaseManifest, key string, paths map[string]string) (result *biz.ReleaseRecord, err error) {
	err = NewAdminRepo(r.data).transaction(ctx, func(tx *ent.Tx) error {
		signature, err := base64.RawURLEncoding.Strict().DecodeString(s.Signature)
		if err != nil {
			return err
		}
		published, err := time.Parse(time.RFC3339, m.PublishedAt)
		if err != nil {
			return err
		}
		row, err := tx.Release.Create().SetVersion(m.Version).SetChannel(release.Channel(m.Channel)).SetPublishedAt(published).SetMinimumUpgradeVersion(m.MinimumUpgradeVersion).SetManifest(s.Manifest).SetSignature(signature).SetSigningKeyID(key).Save(ctx)
		if ent.IsConstraintError(err) {
			return biz.AdminError("RESOURCE_CONFLICT")
		}
		if err != nil {
			return err
		}
		for _, f := range m.Files {
			if err = tx.ReleaseFile.Create().SetReleaseID(row.ID).SetName(f.Name).SetStoragePath(paths[f.Name]).SetSha256(f.SHA256).SetSize(f.Size).Exec(ctx); err != nil {
				return err
			}
		}
		if err = tx.ChangeLog.Create().SetActorKind(changelog.ActorKindSELLER).SetActorID(actor).SetAction("release:upload").SetDetails(map[string]string{"version": m.Version, "channel": m.Channel, "signing_key_id": key}).Exec(ctx); err != nil {
			return err
		}
		row, err = tx.Release.Query().Where(release.IDEQ(row.ID)).WithReleaseFileReleases().Only(ctx)
		if err != nil {
			return err
		}
		result, err = releaseDTO(row)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
