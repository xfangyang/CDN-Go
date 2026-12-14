package data

import (
	"context"
	"net"
	"slices"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/certificate"
	"cdn-go/app/admin/service/internal/data/ent/site"
	appViewer "cdn-go/pkg/entgo/viewer"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// lookupCNAME resolves a domain's canonical name; tests replace it.
func (r *CertificateRepo) lookupCNAME(ctx context.Context, host string) (string, error) {
	if r.LookupCNAME != nil {
		return r.LookupCNAME(ctx, host)
	}
	return net.DefaultResolver.LookupCNAME(ctx, host)
}

// ApplySiteCertificate is the one-click certificate: after checking that the
// site's domains point at its package, it creates or reuses the site's own
// certificate covering every non-wildcard domain and queues issuance. Once
// issued, the certificate is bound to the site with HTTPS on 443. / R-CERT-04
func (r *CertificateRepo) ApplySiteCertificate(ctx context.Context, ownerScope uint32, req *pb.ApplySiteCertificateRequest) (*pb.Certificate, error) {
	if req == nil {
		return nil, biz.CertificateError("INVALID_REQUEST")
	}
	kind := certificate.TypeLETSENCRYPT
	if req.GetType() != pb.CertificateType_CERTIFICATE_TYPE_UNSPECIFIED {
		k, ok := acmeTypeFromPB(req.GetType())
		if !ok {
			return nil, biz.CertificateError("UNSUPPORTED_TYPE")
		}
		kind = k
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	row, err := siteRow(ctx, c, req.GetSiteId(), ownerScope, false)
	if err != nil {
		return nil, err
	}
	pkg, err := c.UserPackage.Get(ctx, row.UserPackageID)
	if err != nil {
		return nil, err
	}
	names, err := siteDomains(ctx, c, row.ID)
	if err != nil {
		return nil, err
	}
	// HTTPS must cover every site name, and a wildcard cannot be issued over
	// HTTP-01, so such sites use a DNS-01 certificate instead.
	if slices.ContainsFunc(names, func(d string) bool { return strings.HasPrefix(d, "*.") }) {
		return nil, biz.ACMEError("WILDCARD_NEEDS_DNS")
	}
	domains := biz.SiteCertificateDomains(names)
	if len(domains) == 0 {
		return nil, biz.ACMEError("NO_DOMAINS")
	}
	if len(domains) > biz.MaxACMEDomains {
		return nil, biz.ACMEError("INVALID_DOMAINS")
	}
	// The CA reaches the nodes only once every name resolves to this package.
	for _, d := range domains {
		canonical, err := r.lookupCNAME(ctx, d)
		if err != nil || !biz.CNAMEReady(canonical, pkg.CnameFqdn, pkg.LineFqdn) {
			return nil, kerrors.FromError(biz.ACMEError("CNAME_NOT_READY")).WithMetadata(map[string]string{"domain": d})
		}
	}
	now := r.nodes().Now()
	var result *pb.Certificate
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		s, err := siteRow(ctx, tx.Client(), row.ID, ownerScope, true)
		if err != nil {
			return err
		}
		settings, err := r.readACMESettings(ctx, tx.Client())
		if err != nil {
			return err
		}
		cert, err := tx.Certificate.Query().Where(certificate.AutoSiteIDEQ(s.ID), certificate.UserIDEQ(s.UserID)).
			ForUpdate().First(ctx)
		switch {
		case ent.IsNotFound(err):
			if !settings.ready(kind) {
				return biz.ACMEError("ACME_NOT_CONFIGURED")
			}
			if err = checkCertificateLimitTx(ctx, tx, s.UserID, now); err != nil {
				return err
			}
			cert, err = tx.Certificate.Create().SetUserID(s.UserID).SetName(certificateAutoName(domains)).SetType(kind).
				SetDomains(domains).SetAutoRenew(true).SetSiteBoundAuto(true).SetAutoSiteID(s.ID).
				SetStatus(certificate.StatusPENDING).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		case err != nil:
			return err
		default:
			// A repeat click reuses the site's certificate, refreshed to the
			// site's current domains; a running issuance is not repeated.
			if cert.Status == certificate.StatusPENDING || cert.Status == certificate.StatusISSUING || cert.CandidateSince != nil {
				return biz.ACMEError("ISSUING")
			}
			if !settings.ready(cert.Type) {
				return biz.ACMEError("ACME_NOT_CONFIGURED")
			}
			cert, err = tx.Certificate.UpdateOne(cert).SetDomains(domains).SetStatus(certificate.StatusPENDING).
				SetLastError("").SetDNSAPIRef("").AddRevision(1).SetUpdatedAt(now).Save(ctx)
		}
		if err != nil {
			return err
		}
		if err = r.enqueueIssueTx(ctx, tx, cert, true, now); err != nil {
			return err
		}
		result, err = r.dto(ctx, tx.Client(), cert)
		return err
	})
	return result, err
}

func certificateAutoName(domains []string) string {
	name := domains[0]
	if len(domains) > 1 {
		name += " 等"
	}
	if len([]rune(name)) > 120 {
		name = string([]rune(name)[:120])
	}
	return name
}

// bindAutoSite binds an issued one-click certificate to its site and turns
// HTTPS on: port 443 when no HTTPS port is set, HTTP/2 on, no forced HTTPS
// and no HSTS unless the site already chose them. A site that changed in a
// way the certificate no longer fits keeps its setup; the reason is kept on
// the certificate. / R-CERT-04
func (r *CertificateRepo) bindAutoSite(ctx context.Context, tx *ent.Tx, cert *ent.Certificate, now time.Time) error {
	row, err := tx.Site.Query().Where(site.IDEQ(cert.AutoSiteID), site.UserIDEQ(cert.UserID), site.DeletedAtIsNil()).
		ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return tx.Certificate.UpdateOneID(cert.ID).SetLastError("AUTO_BIND_FAILED: SITE_NOT_FOUND").Exec(ctx)
	}
	if err != nil {
		return err
	}
	bindErr := r.bindSiteTx(ctx, tx, row, cert.ID, now)
	if reason := kerrors.Reason(bindErr); bindErr != nil && reason != "" {
		return tx.Certificate.UpdateOneID(cert.ID).SetLastError(truncateError("AUTO_BIND_FAILED: " + reason)).Exec(ctx)
	}
	return bindErr
}

func (r *CertificateRepo) bindSiteTx(ctx context.Context, tx *ent.Tx, row *ent.Site, certID uint64, now time.Time) error {
	names, err := siteDomains(ctx, tx.Client(), row.ID)
	if err != nil {
		return err
	}
	if err = checkSiteCertificate(ctx, tx.Client(), certID, row.UserID, names); err != nil {
		return err
	}
	settings, err := siteSettings(row)
	if err != nil {
		return err
	}
	policy, err := readSiteResourcePolicy(ctx, tx.Client())
	if err != nil {
		return err
	}
	ports := biz.SitePorts{HTTPEnabled: row.HTTPEnabled, HTTPPorts: row.HTTPPorts, HTTPSEnabled: true, HTTPSPorts: slices.Clone(row.HTTPSPorts)}
	if len(ports.HTTPSPorts) == 0 {
		ports.HTTPSPorts = []int{443}
	}
	if ports, err = biz.ValidateSitePorts(ports, policy.allowed); err != nil {
		return err
	}
	if err = checkSitePortsFree(ctx, tx.Client(), ports); err != nil {
		return err
	}
	httpsIn := biz.SiteHTTPSDTO(biz.DefaultSiteHTTPS())
	if settings.HTTPS != nil {
		httpsIn = biz.SiteHTTPSDTO(*settings.HTTPS)
	}
	https, err := biz.NormalizeSiteHTTPS(httpsIn, ports)
	if err != nil {
		return err
	}
	settings.HTTPS = &https
	raw, err := encodeSettings(settings)
	if err != nil {
		return err
	}
	return tx.Site.UpdateOne(row).SetCertificateID(certID).SetHTTPSEnabled(true).SetHTTPSPorts(ports.HTTPSPorts).
		SetSettings(raw).SetRevision(row.Revision + 1).SetUpdatedAt(now).Exec(ctx)
}
