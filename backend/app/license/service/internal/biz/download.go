package biz

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/licenseproto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type DownloadRepository interface {
	IssueToken(context.Context, string, string, uint64, time.Time, time.Duration) (time.Time, error)
	AuthorizeToken(context.Context, string, uint64, time.Time) error
	AuthorizeIP(context.Context, string, time.Time) error
}
type Downloads struct {
	Releases *Releases
	Repo     DownloadRepository
	Now      func() time.Time
	TTL      time.Duration
}

// 商店现有页面每 6 位分组；线上的激活协议同时保留原有每 4 位格式。 / Accept the store's display format without changing activation protocol parsing.
func normalizeDownloadCode(raw string) (string, error) {
	if len(raw) == 27 {
		parts := strings.Split(raw, "-")
		if len(parts) != 4 {
			return "", ClientError("ACTIVATION_CODE_INVALID")
		}
		for _, part := range parts {
			if len(part) != 6 {
				return "", ClientError("ACTIVATION_CODE_INVALID")
			}
		}
		raw = strings.Join(parts, "")
	}
	return normalizeCode(raw)
}

// U-018: downloading never confirms pending_ip or authenticates the instance.
func DownloadIP(b *BindingState) string {
	if b.PendingIP != "" {
		return b.PendingIP
	}
	return b.IP
}
func ValidDownloadLicense(l *LicenseState, now time.Time) bool {
	return l.Status == "ACTIVE" && (l.ExpiresAt == nil || now.Before(l.ExpiresAt.AddDate(0, 0, int(l.GraceDays))))
}
func ValidDownloadCode(l *LicenseState, code *ActivationState, bound bool, now time.Time) bool {
	if !ValidDownloadLicense(l, now) || bound || code.Consumed || code.Revoked || !now.Before(code.ExpiresAt) || code.Generation != l.Generation+1 {
		return false
	}
	return (code.Purpose == "INITIAL" && l.ValidFrom == nil) || (code.Purpose == "REBIND" && l.ValidFrom != nil && l.ExpiresAt != nil)
}
func (d *Downloads) Token(ctx context.Context, r *pb.DownloadTokenRequest) (*pb.DownloadTokenResponse, error) {
	if r == nil || r.ReleaseId == 0 || d.TTL <= 0 {
		return nil, AdminError("INVALID_REQUEST")
	}
	code, err := normalizeDownloadCode(r.ActivationCode)
	if err != nil {
		return nil, ClientError("ACTIVATION_CODE_INVALID")
	}
	if _, _, err = d.Releases.Verified(ctx, r.ReleaseId); err != nil {
		return nil, err
	}
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return nil, err
	}
	defer clear(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires, err := d.Repo.IssueToken(ctx, digest([]byte(code)), digest([]byte(token)), r.ReleaseId, d.Now().UTC(), d.TTL)
	if err != nil {
		return nil, err
	}
	return &pb.DownloadTokenResponse{Token: token, ExpiresAt: timestamppb.New(expires)}, nil
}
func (d *Downloads) Authorize(ctx context.Context, ip, authorization string, id uint64) error {
	// U-010: a normal session, Cookie or URL token cannot become another admission path.
	if authorization != "" {
		parts := strings.Split(authorization, " ")
		if len(parts) == 2 && parts[0] == "Bearer" {
			raw, err := base64.RawURLEncoding.Strict().DecodeString(parts[1])
			if err == nil && len(raw) == 32 && base64.RawURLEncoding.EncodeToString(raw) == parts[1] {
				if err = d.Repo.AuthorizeToken(ctx, digest([]byte(parts[1])), id, d.Now().UTC()); err == nil {
					return nil
				} else if reason(err) != "FORBIDDEN" {
					return err
				}
			}
		}
	}
	return d.Repo.AuthorizeIP(ctx, ip, d.Now().UTC())
}
// recentReleases bounds what one check returns; a master only needs newer versions.
const recentReleases = 50

// Recent lists verified releases, newest first, for a bound source IP only: a
// download token names one release and grants no listing. / §14.5、M9-02
func (d *Downloads) Recent(ctx context.Context, ip string) (*pb.ListReleaseResponse, error) {
	if err := d.Repo.AuthorizeIP(ctx, ip, d.Now().UTC()); err != nil {
		return nil, err
	}
	ids, err := d.Releases.Repo.Recent(ctx, recentReleases)
	if err != nil {
		return nil, err
	}
	result := &pb.ListReleaseResponse{Items: []*pb.Release{}}
	for _, id := range ids {
		r, _, err := d.Releases.Verified(ctx, id)
		if err != nil {
			return nil, err
		}
		result.Items = append(result.Items, r.Metadata)
	}
	result.Total = uint64(len(result.Items))
	return result, nil
}
func (d *Downloads) Manifest(ctx context.Context, ip, token string, id uint64) (*pb.Release, error) {
	if err := d.Authorize(ctx, ip, token, id); err != nil {
		return nil, err
	}
	r, _, err := d.Releases.Verified(ctx, id)
	if err != nil {
		return nil, err
	}
	return r.Metadata, nil
}
func (d *Downloads) Open(ctx context.Context, ip, token string, id uint64, name string) (io.ReadSeekCloser, licenseproto.ReleaseFile, error) {
	if !licenseproto.ValidReleaseName(name) {
		return nil, licenseproto.ReleaseFile{}, AdminError("NOT_FOUND")
	}
	if name != licenseproto.InstallerName {
		if err := d.Authorize(ctx, ip, token, id); err != nil {
			return nil, licenseproto.ReleaseFile{}, err
		}
	}
	r, m, err := d.Releases.Verified(ctx, id)
	if err != nil {
		return nil, licenseproto.ReleaseFile{}, err
	}
	for _, f := range m.Files {
		if f.Name == name {
			reader, err := d.Releases.Storage.Open(ctx, r.Paths[name], f)
			return reader, f, err
		}
	}
	return nil, licenseproto.ReleaseFile{}, AdminError("NOT_FOUND")
}
