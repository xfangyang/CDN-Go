package biz

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"math"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/licenseproto"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

type ReleaseRecord struct {
	Metadata *pb.Release
	Paths    map[string]string
}
type ReleaseRepository interface {
	List(context.Context, *paging.PagingRequest) (*pb.ListReleaseResponse, error)
	Get(context.Context, uint64) (*ReleaseRecord, error)
	Recent(context.Context, int) ([]uint64, error)
	Create(context.Context, uint64, licenseproto.SignedRelease, licenseproto.ReleaseManifest, string, map[string]string) (*ReleaseRecord, error)
}
type ReleaseUpload interface {
	Names() []string
	Open(string) (io.ReadCloser, error)
}
type ReleaseStorage interface {
	Stage(context.Context, licenseproto.ReleaseManifest, ReleaseUpload) (map[string]string, func() error, error)
	Open(context.Context, string, licenseproto.ReleaseFile) (io.ReadSeekCloser, error)
}
type Releases struct {
	Repo    ReleaseRepository
	Storage ReleaseStorage
	Key     ed25519.PublicKey
}

// M1-07: immutable releases become visible only after every file has been verified.
// M9 完整门禁尚未接入，不能上传不完整 stable；trial 不宣称通过正式发行验收。
func (s *Releases) Upload(ctx context.Context, actor uint64, raw []byte, files ReleaseUpload) (result *pb.Release, err error) {
	if actor == 0 {
		return nil, AdminError("UNAUTHENTICATED")
	}
	signed, err := licenseproto.DecodeSignedRelease(raw)
	if err != nil {
		return nil, AdminError("INVALID_REQUEST")
	}
	m, err := licenseproto.VerifyRelease(signed, s.Key)
	if err != nil {
		return nil, AdminError("INVALID_REQUEST")
	}
	if m.Channel == "stable" {
		return nil, AdminError("RESOURCE_CONFLICT")
	}
	names := map[string]bool{}
	for _, n := range files.Names() {
		if names[n] {
			return nil, AdminError("INVALID_REQUEST")
		}
		names[n] = true
	}
	if len(names) != len(m.Files) || !names[licenseproto.InstallerName] || len(names) < 2 {
		return nil, AdminError("INVALID_REQUEST")
	}
	for _, f := range m.Files {
		if !names[f.Name] {
			return nil, AdminError("INVALID_REQUEST")
		}
	}
	signed.Manifest, err = m.Canonical()
	if err != nil {
		return nil, err
	}
	paths, remove, err := s.Storage.Stage(ctx, m, files)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, remove())
		}
	}()
	r, err := s.Repo.Create(ctx, actor, signed, m, licenseproto.ReleaseKeyID(s.Key), paths)
	if err != nil {
		return nil, err
	}
	return r.Metadata, nil
}
func (s *Releases) Verified(ctx context.Context, id uint64) (*ReleaseRecord, licenseproto.ReleaseManifest, error) {
	if id == 0 || id > math.MaxInt64 {
		return nil, licenseproto.ReleaseManifest{}, AdminError("INVALID_REQUEST")
	}
	r, err := s.Repo.Get(ctx, id)
	if err != nil {
		return nil, licenseproto.ReleaseManifest{}, err
	}
	signed, err := licenseproto.DecodeSignedRelease([]byte(r.Metadata.SignedManifest))
	if err != nil {
		return nil, licenseproto.ReleaseManifest{}, AdminError("UNAVAILABLE")
	}
	m, err := licenseproto.VerifyRelease(signed, s.Key)
	if err != nil || m.Channel == "stable" || m.Version != r.Metadata.Version || m.Channel != r.Metadata.Channel || r.Metadata.SigningKeyId != licenseproto.ReleaseKeyID(s.Key) || m.PublishedAt != r.Metadata.PublishedAt.AsTime().UTC().Format("2006-01-02T15:04:05Z07:00") || m.MinimumUpgradeVersion != r.Metadata.MinimumUpgradeVersion {
		return nil, m, AdminError("UNAVAILABLE")
	}
	return r, m, nil
}
func (s *Releases) List(ctx context.Context, request *paging.PagingRequest) (*pb.ListReleaseResponse, error) {
	result, err := s.Repo.List(ctx, request)
	if err != nil {
		return nil, err
	}
	for i, item := range result.Items {
		verified, _, err := s.Verified(ctx, item.Id)
		if err != nil {
			return nil, err
		}
		result.Items[i] = verified.Metadata
	}
	return result, nil
}
func SignedReleaseJSON(s licenseproto.SignedRelease) (string, error) {
	raw, err := json.Marshal(s)
	return string(raw), err
}
