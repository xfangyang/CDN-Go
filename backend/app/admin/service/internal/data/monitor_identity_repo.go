package data

import (
	"bytes"
	wire "cdn-go/api/gen/go/cdn/monitor/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/monitorinstalltoken"
	"cdn-go/app/admin/service/internal/data/ent/monitorpoint"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/monitorproto"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/types/known/timestamppb"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type monitorArtifactEntry struct {
	Version string `json:"version"`
	Monitor string `json:"monitor"`
}
type MonitorArtifactCatalog struct {
	root    string
	key     ed25519.PublicKey
	entries []monitorArtifactEntry
	mu      sync.Mutex
	seen    map[string]string
}

func LoadMonitorArtifactCatalog(path, keyFile string) (*MonitorArtifactCatalog, error) {
	if path == "" && keyFile == "" {
		return nil, nil
	}
	if path == "" {
		return nil, nil
	}
	key, e := nodeartifacts.LoadPublicKey(keyFile)
	if e != nil {
		return nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
	}
	raw, e := monitorReadRegular(path, 1<<20)
	if e != nil {
		return nil, e
	}
	var cfg struct {
		Releases []monitorArtifactEntry `json:"releases"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&cfg) != nil || d.Decode(new(any)) != io.EOF || len(cfg.Releases) == 0 || len(cfg.Releases) > 128 {
		return nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
	}
	seen := map[string]bool{}
	for _, entry := range cfg.Releases {
		if !licenseproto.ValidReleaseName(entry.Version) || !licenseproto.ValidReleaseName(entry.Monitor) || seen[entry.Version] {
			return nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
		}
		seen[entry.Version] = true
	}
	return &MonitorArtifactCatalog{root: filepath.Dir(path), key: key, entries: cfg.Releases, seen: map[string]string{}}, nil
}
func (c *MonitorArtifactCatalog) VerificationKeySHA256() string {
	if c == nil {
		return ""
	}
	der, e := x509.MarshalPKIXPublicKey(c.key)
	if e != nil {
		return ""
	}
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}
func monitorReadRegular(path string, max int64) (raw []byte, err error) {
	before, e := os.Lstat(path)
	if e != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0022 != 0 {
		return nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	actual, e := f.Stat()
	if e != nil || !os.SameFile(before, actual) {
		return nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
	}
	raw, e = io.ReadAll(io.LimitReader(f, max+1))
	if e != nil || int64(len(raw)) > max {
		return nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
	}
	return raw, nil
}
func (c *MonitorArtifactCatalog) Get(version string) (*wire.InstallationResponse, []byte, error) {
	if c == nil {
		return nil, nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
	}
	for _, entry := range c.entries {
		if entry.Version != version {
			continue
		}
		dir := filepath.Join(c.root, version)
		info, e := os.Lstat(dir)
		if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
			return nil, nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
		}
		raw, e := monitorReadRegular(filepath.Join(dir, "manifest.json"), licenseproto.MaxDocumentBytes)
		if e != nil {
			return nil, nil, e
		}
		signed, e := licenseproto.DecodeSignedRelease(raw)
		if e != nil {
			return nil, nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
		}
		manifest, e := licenseproto.VerifyRelease(signed, c.key)
		if e != nil || manifest.Version != version {
			return nil, nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
		}
		canonical, e := manifest.Canonical()
		if e != nil {
			return nil, nil, e
		}
		sum := sha256.Sum256(canonical)
		digest := hex.EncodeToString(sum[:])
		c.mu.Lock()
		prior := c.seen[version]
		if prior == "" {
			c.seen[version] = digest
		}
		c.mu.Unlock()
		if prior != "" && prior != digest {
			return nil, nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
		}
		for _, f := range manifest.Files {
			if f.Name != entry.Monitor {
				continue
			}
			if f.Size > 256<<20 {
				return nil, nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
			}
			body, e := monitorReadRegular(filepath.Join(dir, f.Name), f.Size)
			if e != nil {
				return nil, nil, e
			}
			sum := sha256.Sum256(body)
			if int64(len(body)) != f.Size || hex.EncodeToString(sum[:]) != f.SHA256 {
				return nil, nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
			}
			return &wire.InstallationResponse{Version: version, ManifestSha256: digest, Name: f.Name, Sha256: f.SHA256, Size: uint64(f.Size), Manifest: signed.Manifest, Signature: signed.Signature}, body, nil
		}
	}
	return nil, nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
}
func (c *MonitorArtifactCatalog) Versions() ([]string, error) {
	out := []string{}
	if c == nil {
		return out, nil
	}
	for _, entry := range c.entries {
		if _, _, e := c.Get(entry.Version); e != nil {
			return nil, e
		}
		out = append(out, entry.Version)
	}
	return out, nil
}
func pointRuntime(p *ent.MonitorPoint) *wire.RuntimeParameters {
	return &wire.RuntimeParameters{HeartbeatIntervalSeconds: p.HeartbeatIntervalSeconds, PollIntervalSeconds: p.PollIntervalSeconds, RequestTimeoutMs: p.RequestTimeoutMs, Concurrency: p.Concurrency}
}
func (r *MonitorRepo) activePoint(ctx context.Context, c *ent.Client, id uint64) (*ent.MonitorPoint, error) {
	p, e := c.MonitorPoint.Get(ctx, id)
	if e != nil || p.DeletedAt != nil || !p.Enabled || p.CredentialCiphertext == nil {
		return nil, biz.MonitorFailure("AUTHENTICATION_FAILED")
	}
	return p, nil
}
func (r *MonitorRepo) Credential(ctx context.Context, id uint64) ([]byte, error) {
	p, e := r.activePoint(appViewer.NewSystemViewerContext(ctx), r.Nodes.client, id)
	if e != nil {
		return nil, e
	}
	plain, e := r.System.secrets.Open(monitorproto.CredentialAAD(id), *p.CredentialCiphertext)
	if e != nil || p.CredentialHash == nil || len(plain) != 32 || subtle.ConstantTimeCompare([]byte(monitorproto.CredentialHash(plain)), []byte(*p.CredentialHash)) != 1 {
		clear(plain)
		return nil, biz.MonitorFailure("AUTHENTICATION_FAILED")
	}
	return plain, nil
}
func (r *MonitorRepo) Register(ctx context.Context, req *wire.RegisterRequest) (out *wire.RegisterResponse, err error) {
	if monitorproto.ValidateRegister(req) != nil {
		return nil, biz.MonitorFailure("INVALID_REGISTER")
	}
	err = r.System.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if r.Nodes.driver == "postgres" {
			if _, e := tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(493921436752901)); e != nil {
				return e
			}
		}
		token, e := tx.MonitorInstallToken.Query().Where(monitorinstalltoken.TokenHashEQ(biz.InstallTokenHash(req.InstallToken))).Only(ctx)
		if e != nil {
			return biz.MonitorFailure("AUTHENTICATION_FAILED")
		}
		p, e := tx.MonitorPoint.Get(ctx, token.PointID)
		if e != nil || p.DeletedAt != nil || !p.Enabled {
			return biz.MonitorFailure("TOKEN_CONFLICT")
		}
		hash := monitorproto.CredentialHash(req.Credential)
		if token.ConsumedAt != nil {
			if p.InstallationID == nil || *p.InstallationID != req.InstallationId || p.RegistrationRequestID == nil || *p.RegistrationRequestID != req.RegistrationRequestId || p.CredentialHash == nil || *p.CredentialHash != hash {
				return biz.MonitorFailure("TOKEN_CONFLICT")
			}
		} else {
			if r.Nodes.License != nil {
				if e = r.Nodes.License.CheckWriteClient(ctx, tx.Client()); e != nil {
					return e
				}
			}
			if !r.Now().Before(token.ExpiresAt) || p.CredentialHash != nil {
				return biz.MonitorFailure("TOKEN_CONFLICT")
			}
			duplicate, e := tx.MonitorPoint.Query().Where(monitorpoint.Or(monitorpoint.InstallationIDEQ(req.InstallationId), monitorpoint.RegistrationRequestIDEQ(req.RegistrationRequestId), monitorpoint.CredentialHashEQ(hash))).Exist(ctx)
			if e != nil {
				return e
			}
			if duplicate {
				return biz.MonitorFailure("TOKEN_CONFLICT")
			}
			sealed, e := r.System.secrets.Seal(monitorproto.CredentialAAD(p.ID), req.Credential)
			if e != nil {
				return e
			}
			p, e = tx.MonitorPoint.UpdateOne(p).SetInstallationID(req.InstallationId).SetRegistrationRequestID(req.RegistrationRequestId).SetCredentialHash(hash).SetCredentialCiphertext(sealed).SetHostname(req.Hostname).SetOs(req.Os).SetArch(req.Arch).SetMonitorVersion(req.MonitorVersion).SetCapabilities(req.Capabilities).Save(ctx)
			if e != nil {
				return e
			}
			if e = tx.MonitorInstallToken.UpdateOne(token).SetConsumedAt(r.Now()).Exec(ctx); e != nil {
				return e
			}
		}
		out = &wire.RegisterResponse{PointId: p.ID, Runtime: pointRuntime(p), ServerTime: timestamppb.New(r.Now())}
		return nil
	})
	return out, err
}
func (r *MonitorRepo) Heartbeat(ctx context.Context, id uint64, req *wire.HeartbeatRequest) (out *wire.HeartbeatResponse, err error) {
	if monitorproto.ValidateHeartbeat(req) != nil {
		return nil, biz.MonitorFailure("INVALID_HEARTBEAT")
	}
	err = r.observe(ctx, func(ctx context.Context, tx *ent.Tx) error {
		p, e := r.activePoint(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if e = tx.MonitorPoint.UpdateOne(p).SetLastHeartbeatAt(r.Now()).SetMonitorVersion(req.MonitorVersion).SetCapabilities(req.Capabilities).Exec(ctx); e != nil {
			return e
		}
		out = &wire.HeartbeatResponse{ServerTime: timestamppb.New(r.Now()), Runtime: pointRuntime(p)}
		return nil
	})
	return out, err
}
func (r *MonitorRepo) PreviewInstallation(ctx context.Context, id uint64) (*pb.MonitorInstallation, error) {
	p, e := r.GetPoint(ctx, id)
	if e != nil {
		return nil, e
	}
	out := &pb.MonitorInstallation{Point: p, AvailableVersions: []string{}, BlockedReasons: []string{}}
	if p.Registered {
		out.BlockedReasons = append(out.BlockedReasons, "ALREADY_REGISTERED")
	}
	versions, e := r.Artifacts.Versions()
	if e != nil {
		return nil, e
	}
	out.AvailableVersions = versions
	if len(versions) == 0 {
		out.BlockedReasons = append(out.BlockedReasons, "ARTIFACT_UNCONFIGURED")
	}
	if !p.GetEnabled() {
		out.BlockedReasons = append(out.BlockedReasons, "POINT_DISABLED")
	}
	if r.InstallationPreview != nil {
		out.CommunicationUrl, out.CaSha256, out.Command, out.BlockedReasons = r.installationMetadata(out.BlockedReasons)
	} else {
		out.BlockedReasons = append(out.BlockedReasons, "COMMUNICATION_UNCONFIGURED")
	}
	out.Ready = len(out.BlockedReasons) == 0
	return out, nil
}
func (r *MonitorRepo) installationMetadata(reasons []string) (string, string, string, []string) {
	u, ca, command, blocked := r.InstallationPreview()
	return u, ca, command, append(reasons, blocked...)
}
func (r *MonitorRepo) IssueInstallation(ctx context.Context, req *pb.IssueMonitorInstallationRequest) (out *pb.MonitorInstallation, err error) {
	if req == nil || req.Revision == 0 || req.ValidForSeconds == 0 || req.ValidForSeconds > 86400 {
		return nil, biz.MonitorFailure("INVALID_INSTALLATION")
	}
	preview, e := r.PreviewInstallation(ctx, req.Id)
	if e != nil {
		return nil, e
	}
	if !preview.Ready {
		return nil, biz.MonitorFailure("INSTALLATION_NOT_READY")
	}
	binding, _, e := r.Artifacts.Get(req.Version)
	if e != nil {
		return nil, e
	}
	var raw [32]byte
	if _, e = rand.Read(raw[:]); e != nil {
		return nil, e
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	clear(raw[:])
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		p, e := tx.MonitorPoint.Query().Where(monitorpoint.IDEQ(req.Id), monitorpoint.DeletedAtIsNil()).Only(ctx)
		if e != nil {
			return monitorError(e)
		}
		if p.Revision != req.Revision {
			return biz.MonitorFailure("REVISION_CONFLICT")
		}
		if p.CredentialHash != nil {
			return biz.MonitorFailure("TOKEN_CONFLICT")
		}
		binding.Runtime = pointRuntime(p)
		expires := r.Now().Add(time.Duration(req.ValidForSeconds) * time.Second)
		if _, e = tx.MonitorInstallToken.Create().SetPointID(p.ID).SetTokenHash(biz.InstallTokenHash(token)).SetExpiresAt(expires).SetBindingJSON(monitorJSON(binding)).Save(ctx); e != nil {
			return e
		}
		out = preview
		out.InstallToken = token
		out.ExpiresAt = timestamppb.New(expires)
		out.Version = binding.Version
		out.Command = strings.ReplaceAll(out.Command, "<VERSION>", binding.Version)
		return nil
	})
	return out, err
}
func (r *MonitorRepo) InstallationMetadata(ctx context.Context, pointID uint64, token string) (*wire.InstallationResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	var row *ent.MonitorInstallToken
	var e error
	if token != "" {
		row, e = r.Nodes.client.MonitorInstallToken.Query().Where(monitorinstalltoken.TokenHashEQ(biz.InstallTokenHash(token)), monitorinstalltoken.ConsumedAtIsNil(), monitorinstalltoken.ExpiresAtGT(r.Now())).Only(ctx)
	} else {
		if _, e = r.activePoint(ctx, r.Nodes.client, pointID); e != nil {
			return nil, e
		}
		row, e = r.Nodes.client.MonitorInstallToken.Query().Where(monitorinstalltoken.PointIDEQ(pointID), monitorinstalltoken.ConsumedAtNotNil()).Order(ent.Desc(monitorinstalltoken.FieldID)).First(ctx)
	}
	if e != nil {
		return nil, biz.MonitorFailure("AUTHENTICATION_FAILED")
	}
	p, e := r.Nodes.client.MonitorPoint.Get(ctx, row.PointID)
	if e != nil || p.DeletedAt != nil || !p.Enabled {
		return nil, biz.MonitorFailure("AUTHENTICATION_FAILED")
	}
	binding := new(wire.InstallationResponse)
	if e = json.Unmarshal(row.BindingJSON, binding); e != nil {
		return nil, e
	}
	current, _, e := r.Artifacts.Get(binding.Version)
	if e != nil {
		return nil, e
	}
	if current.ManifestSha256 != binding.ManifestSha256 || current.Name != binding.Name {
		return nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
	}
	binding.Runtime = pointRuntime(p)
	return binding, nil
}
func (r *MonitorRepo) Artifact(ctx context.Context, id uint64, token, name string) ([]byte, error) {
	binding, e := r.InstallationMetadata(ctx, id, token)
	if e != nil {
		return nil, e
	}
	if binding.Name != name {
		return nil, biz.MonitorFailure("AUTHENTICATION_FAILED")
	}
	proof, body, e := r.Artifacts.Get(binding.Version)
	if e != nil {
		return nil, e
	}
	if proof.ManifestSha256 != binding.ManifestSha256 {
		return nil, biz.MonitorFailure("ARTIFACT_UNAVAILABLE")
	}
	return body, nil
}

type MonitorNonceCache struct{ Client *redis.Client }

func (c *MonitorNonceCache) Claim(ctx context.Context, id uint64, nonce string, ttl time.Duration) (bool, error) {
	if c == nil || c.Client == nil {
		return false, monitorproto.ErrNonceStore
	}
	return c.Client.SetNX(ctx, monitorproto.NonceKey(id, nonce), "1", ttl).Result()
}
