package data

import (
	"context"
	"crypto/x509"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/certificate"
	"cdn-go/app/admin/service/internal/data/ent/certificatematerial"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/site"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// CertificateExpiringWindow marks a certificate EXPIRING. / R-CERT-05 window
const CertificateExpiringWindow = 30 * 24 * time.Hour

// CertificateRepo owns uploaded certificates. PEM is sealed per slot; no read
// path returns the private key. ownerScope 0 is the admin portal. / §8.8, R-CERT-02
type CertificateRepo struct {
	packages *UserPackageRepo
	// Roots verifies uploaded chains; nil means the system pool.
	Roots *x509.CertPool
	// LookupCNAME resolves a domain's canonical name for the one-click
	// certificate; nil uses the system resolver. / R-CERT-04
	LookupCNAME func(ctx context.Context, host string) (string, error)
}

func NewCertificateRepo(packages *UserPackageRepo) *CertificateRepo {
	return &CertificateRepo{packages: packages}
}

func (r *CertificateRepo) nodes() *NodeRepo { return r.packages.dns.Nodes }

func (r *CertificateRepo) secrets() biz.SecretStore { return r.packages.dns.System.secrets }

func certificateRow(ctx context.Context, c *ent.Client, id uint64, ownerScope uint32, lock bool) (*ent.Certificate, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.CertificateError("NOT_FOUND")
	}
	q := c.Certificate.Query().Where(certificate.IDEQ(id))
	if ownerScope != 0 {
		q.Where(certificate.UserIDEQ(uint64(ownerScope)))
	}
	if lock {
		q.ForUpdate()
	}
	row, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.CertificateError("NOT_FOUND")
	}
	return row, err
}

func certificateStatus(row *ent.Certificate, now time.Time) pb.CertificateStatus {
	if row.NotAfter == nil {
		return pb.CertificateStatus(pb.CertificateStatus_value["CERTIFICATE_STATUS_"+string(row.Status)])
	}
	switch {
	case !now.Before(*row.NotAfter):
		return pb.CertificateStatus_CERTIFICATE_STATUS_EXPIRED
	case row.NotAfter.Sub(now) <= CertificateExpiringWindow:
		return pb.CertificateStatus_CERTIFICATE_STATUS_EXPIRING
	default:
		return pb.CertificateStatus(pb.CertificateStatus_value["CERTIFICATE_STATUS_"+string(row.Status)])
	}
}

func (r *CertificateRepo) dto(ctx context.Context, c *ent.Client, row *ent.Certificate) (*pb.Certificate, error) {
	count, err := c.Site.Query().Where(site.CertificateIDEQ(row.ID), site.DeletedAtIsNil()).Count(ctx)
	if err != nil {
		return nil, err
	}
	userID, name := row.UserID, row.Name
	out := &pb.Certificate{Id: row.ID, UserId: &userID, Name: &name,
		Type:    pb.CertificateType(pb.CertificateType_value["CERTIFICATE_TYPE_"+string(row.Type)]),
		Domains: append([]string{}, row.Domains...), Status: certificateStatus(row, r.nodes().Now()),
		Issuer: row.Issuer, Fingerprint: row.Fingerprint, AutoRenew: row.AutoRenew, SiteCount: uint32(count),
		Revision: row.Revision, LastError: row.LastError, DnsApiRef: optionalString(row.DNSAPIRef), CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
	if row.NotBefore != nil {
		out.NotBefore = timestamppb.New(*row.NotBefore)
	}
	if row.NotAfter != nil {
		out.NotAfter = timestamppb.New(*row.NotAfter)
	}
	return out, nil
}

func certificateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > biz.CertificateNameLimit {
		return "", biz.CertificateError("INVALID_NAME")
	}
	return name, nil
}

// sealActive replaces the ACTIVE slot. The old ACTIVE becomes PREVIOUS so a
// bad replacement can be rolled back by hand. / R-CERT-01
func (r *CertificateRepo) sealActive(ctx context.Context, tx *ent.Tx, id uint64, up biz.UploadedCertificate) error {
	certCT, err := r.secrets().Seal(biz.CertificateMaterialAAD(id, "ACTIVE", "cert"), []byte(up.CertificatePEM))
	if err != nil {
		return err
	}
	keyRaw := []byte(up.PrivateKeyPEM)
	keyCT, err := r.secrets().Seal(biz.CertificateMaterialAAD(id, "ACTIVE", "key"), keyRaw)
	clear(keyRaw)
	if err != nil {
		return err
	}
	old, err := tx.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(id),
		certificatematerial.SlotEQ(certificatematerial.SlotACTIVE)).ForUpdate().Only(ctx)
	generation := uint64(1)
	switch {
	case ent.IsNotFound(err):
	case err != nil:
		return err
	default:
		generation = old.Generation + 1
		if _, err = tx.CertificateMaterial.Delete().Where(certificatematerial.CertificateIDEQ(id),
			certificatematerial.SlotEQ(certificatematerial.SlotPREVIOUS)).Exec(ctx); err != nil {
			return err
		}
		// Re-seal under the PREVIOUS AAD so slots can never be swapped silently.
		cert, err := r.secrets().Open(biz.CertificateMaterialAAD(id, "ACTIVE", "cert"), old.CertPemCiphertext)
		if err != nil {
			return err
		}
		key, err := r.secrets().Open(biz.CertificateMaterialAAD(id, "ACTIVE", "key"), old.KeyPemCiphertext)
		if err != nil {
			return err
		}
		prevCert, err := r.secrets().Seal(biz.CertificateMaterialAAD(id, "PREVIOUS", "cert"), cert)
		if err != nil {
			clear(key)
			return err
		}
		prevKey, err := r.secrets().Seal(biz.CertificateMaterialAAD(id, "PREVIOUS", "key"), key)
		clear(key)
		if err != nil {
			return err
		}
		if err = tx.CertificateMaterial.UpdateOneID(old.ID).SetSlot(certificatematerial.SlotPREVIOUS).
			SetCertPemCiphertext(prevCert).SetKeyPemCiphertext(prevKey).Exec(ctx); err != nil {
			return err
		}
	}
	return tx.CertificateMaterial.Create().SetCertificateID(id).SetSlot(certificatematerial.SlotACTIVE).
		SetCertPemCiphertext(certCT).SetKeyPemCiphertext(keyCT).SetGeneration(generation).Exec(ctx)
}

// ServingMaterial opens the PEM that configuration snapshots publish: a
// renewed CANDIDATE while it rolls out, otherwise ACTIVE. / R-CERT-05
func (r *CertificateRepo) ServingMaterial(ctx context.Context, c *ent.Client, id uint64) (certPEM, keyPEM string, err error) {
	rows, err := c.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(id),
		certificatematerial.SlotIn(certificatematerial.SlotACTIVE, certificatematerial.SlotCANDIDATE)).All(ctx)
	if err != nil {
		return "", "", err
	}
	var row *ent.CertificateMaterial
	for _, m := range rows {
		if row == nil || m.Slot == certificatematerial.SlotCANDIDATE {
			row = m
		}
	}
	if row == nil {
		return "", "", biz.CertificateError("NOT_FOUND")
	}
	return r.openMaterial(id, row)
}

func (r *CertificateRepo) openMaterial(id uint64, row *ent.CertificateMaterial) (certPEM, keyPEM string, err error) {
	slot := string(row.Slot)
	cert, err := r.secrets().Open(biz.CertificateMaterialAAD(id, slot, "cert"), row.CertPemCiphertext)
	if err != nil {
		return "", "", err
	}
	key, err := r.secrets().Open(biz.CertificateMaterialAAD(id, slot, "key"), row.KeyPemCiphertext)
	if err != nil {
		return "", "", err
	}
	keyPEM = string(key)
	clear(key)
	return string(cert), keyPEM, nil
}

// republishSites records a configuration change for every live site using
// the certificate, on the nodes of each site's package. / R-SITE-08
func (r *CertificateRepo) republishSites(ctx context.Context, tx *ent.Tx, id uint64, now time.Time) error {
	_, err := r.republishSiteTargets(ctx, tx, id, "CERTIFICATE_REPLACED", now)
	return err
}

// republishSiteTargets also returns, per node, the change generation that
// carries the new material. / R-CERT-05
func (r *CertificateRepo) republishSiteTargets(ctx context.Context, tx *ent.Tx, id uint64, reason string, now time.Time) (map[uint64]uint64, error) {
	rows, err := tx.Site.Query().Where(site.CertificateIDEQ(id), site.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return nil, err
	}
	targets := map[uint64]uint64{}
	for _, row := range rows {
		pkg, err := tx.UserPackage.Get(ctx, row.UserPackageID)
		if err != nil {
			return nil, err
		}
		placement, err := readPackageConfigPlacement(ctx, tx.Client(), pkg, now)
		if err != nil {
			return nil, err
		}
		nodes, err := placement.deliveryNodes(ctx, tx.Client(), pkg.ID)
		if err != nil {
			return nil, err
		}
		generation, err := recordConfigChangeGenerationTx(ctx, tx, "site", row.ID, reason, nodes, now)
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			targets[n] = max(targets[n], generation)
		}
	}
	return targets, nil
}

// Create uploads a certificate. Admin callers must name a customer owner.
func (r *CertificateRepo) Create(ctx context.Context, ownerScope uint32, d *pb.Certificate) (*pb.Certificate, error) {
	if d == nil || d.GetId() != 0 || d.GetRevision() != 0 {
		return nil, biz.CertificateError("INVALID_REQUEST")
	}
	owner := uint64(ownerScope)
	if ownerScope == 0 {
		owner = d.GetUserId()
	}
	if kind, ok := acmeTypeFromPB(d.GetType()); ok {
		return r.createACME(ctx, owner, ownerScope == 0, kind, d)
	}
	if d.GetType() != pb.CertificateType_CERTIFICATE_TYPE_UNSPECIFIED && d.GetType() != pb.CertificateType_CERTIFICATE_TYPE_UPLOAD {
		return nil, biz.CertificateError("UNSUPPORTED_TYPE")
	}
	now := r.nodes().Now()
	up, err := biz.VerifyUploadedCertificate(d.GetCertificatePem(), d.GetPrivateKeyPem(), now, r.Roots)
	if err != nil {
		return nil, err
	}
	name, err := certificateName(biz.CertificateName(d.GetName(), up.Domains))
	if err != nil {
		return nil, err
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	var result *pb.Certificate
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		ok, err := tx.CustomerProfile.Query().Where(customerprofile.UserIDEQ(owner)).Exist(ctx)
		if err != nil {
			return err
		}
		if owner == 0 || !ok {
			return biz.CertificateError("INVALID_OWNER")
		}
		if err = checkCertificateLimitTx(ctx, tx, owner, now); err != nil {
			return err
		}
		row, err := tx.Certificate.Create().SetUserID(owner).SetName(name).SetType(certificate.TypeUPLOAD).
			SetDomains(up.Domains).SetStatus(certificate.StatusVALID).SetNotBefore(up.NotBefore).SetNotAfter(up.NotAfter).
			SetIssuer(up.Issuer).SetFingerprint(up.Fingerprint).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		if err = r.sealActive(ctx, tx, row.ID, up); err != nil {
			return err
		}
		result, err = r.dto(ctx, tx.Client(), row)
		return err
	})
	return result, err
}

// Update renames or replaces the material; a replacement republishes every
// site using it and must still cover their domains. / R-CERT-02
func (r *CertificateRepo) Update(ctx context.Context, ownerScope uint32, req *pb.UpdateCertificateRequest) (*pb.Certificate, error) {
	if req == nil || req.Data == nil || len(req.GetUpdateMask().GetPaths()) == 0 {
		return nil, biz.CertificateError("INVALID_REQUEST")
	}
	now := r.nodes().Now()
	ctx = appViewer.NewSystemViewerContext(ctx)
	var result *pb.Certificate
	err := r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := certificateRow(ctx, tx.Client(), req.GetId(), ownerScope, true)
		if err != nil {
			return err
		}
		if row.Revision != req.GetRevision() {
			return biz.CertificateError("CONFLICT_REVISION")
		}
		update := tx.Certificate.UpdateOneID(row.ID)
		replaced := false
		for _, path := range req.GetUpdateMask().GetPaths() {
			switch path {
			case "name":
				name, err := certificateName(req.Data.GetName())
				if err != nil {
					return err
				}
				update.SetName(name)
			case "material":
				up, err := biz.VerifyUploadedCertificate(req.Data.GetCertificatePem(), req.Data.GetPrivateKeyPem(), now, r.Roots)
				if err != nil {
					return err
				}
				if err = certificateCoversSites(ctx, tx.Client(), row.ID, up.Domains); err != nil {
					return err
				}
				if err = r.sealActive(ctx, tx, row.ID, up); err != nil {
					return err
				}
				update.SetDomains(up.Domains).SetStatus(certificate.StatusVALID).SetNotBefore(up.NotBefore).
					SetNotAfter(up.NotAfter).SetIssuer(up.Issuer).SetFingerprint(up.Fingerprint).SetLastError("")
				replaced = true
			default:
				return biz.CertificateError("UNSUPPORTED_FIELD")
			}
		}
		row, err = update.SetRevision(row.Revision + 1).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		if replaced {
			if err = r.republishSites(ctx, tx, row.ID, now); err != nil {
				return err
			}
		}
		result, err = r.dto(ctx, tx.Client(), row)
		return err
	})
	return result, err
}

// certificateCoversSites refuses a replacement that would drop a bound
// site's domain from the SAN list.
func certificateCoversSites(ctx context.Context, c *ent.Client, id uint64, sans []string) error {
	ids, err := c.Site.Query().Where(site.CertificateIDEQ(id), site.DeletedAtIsNil()).IDs(ctx)
	if err != nil {
		return err
	}
	for _, siteID := range ids {
		domains, err := siteDomains(ctx, c, siteID)
		if err != nil {
			return err
		}
		for _, d := range domains {
			if !biz.CertificateCovers(sans, d) {
				return biz.CertificateError("SAN_MISMATCH")
			}
		}
	}
	return nil
}

// Delete removes an unused certificate and its material. / §9.10
func (r *CertificateRepo) Delete(ctx context.Context, ownerScope uint32, id, revision uint64) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	return r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := certificateRow(ctx, tx.Client(), id, ownerScope, true)
		if err != nil {
			return err
		}
		if row.Revision != revision {
			return biz.CertificateError("CONFLICT_REVISION")
		}
		used, err := tx.Site.Query().Where(site.CertificateIDEQ(id), site.DeletedAtIsNil()).Exist(ctx)
		if err != nil {
			return err
		}
		if used {
			return biz.CertificateError("IN_USE")
		}
		if _, err = tx.CertificateMaterial.Delete().Where(certificatematerial.CertificateIDEQ(id)).Exec(ctx); err != nil {
			return err
		}
		return tx.Certificate.DeleteOneID(id).Exec(ctx)
	})
}

func (r *CertificateRepo) Get(ctx context.Context, ownerScope uint32, id uint64) (*pb.Certificate, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	row, err := certificateRow(ctx, c, id, ownerScope, false)
	if err != nil {
		return nil, err
	}
	return r.dto(ctx, c, row)
}

func (r *CertificateRepo) List(ctx context.Context, ownerScope uint32, req *paging.PagingRequest) (*pb.ListCertificatesResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "user_id", "name", "type", "status", "not_after", "created_at", "updated_at"}
	scope := listquery.Scope{Portal: "admin"}
	if ownerScope != 0 {
		scope = listquery.Scope{Portal: "user", UserID: uint64(ownerScope)}
	}
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields,
		UnsignedFields: map[string]int{"id": 64, "user_id": 64}}, scope)
	if err != nil {
		return nil, err
	}
	c := r.nodes().client
	q := c.Certificate.Query()
	if ownerScope != 0 {
		q.Where(certificate.UserIDEQ(uint64(ownerScope)))
	}
	repo := crud.NewRepository[ent.CertificateQuery, ent.CertificateSelect, ent.CertificateCreate, ent.CertificateCreateBulk, ent.CertificateUpdate, ent.CertificateUpdateOne, ent.CertificateDelete, predicate.Certificate, pb.Certificate, ent.Certificate](mapper.NewCopierMapper[pb.Certificate, ent.Certificate]())
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	out := &pb.ListCertificatesResponse{Total: ret.Total, Items: []*pb.Certificate{}}
	for _, item := range ret.Items {
		row, err := certificateRow(ctx, c, item.GetId(), ownerScope, false)
		if err != nil {
			return nil, err
		}
		d, err := r.dto(ctx, c, row)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, d)
	}
	return out, nil
}
