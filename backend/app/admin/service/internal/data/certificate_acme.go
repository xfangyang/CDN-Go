package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/certificate"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/sitedomain"
	"cdn-go/pkg/acmeclient"
	appViewer "cdn-go/pkg/entgo/viewer"
	klog "github.com/go-kratos/kratos/v2/log"
)

// certificateIssuePayload is the CERT_ISSUE outbox payload.
type certificateIssuePayload struct {
	CertificateID uint64 `json:"certificate_id"`
	// BindSite binds a one-click certificate to its site after issuance;
	// automatic renewals never rebind. / R-CERT-04
	BindSite bool `json:"bind_site,omitempty"`
}

// acmeTokenPayload is the ACME_HTTP_TOKEN node task payload; the Agent's
// acmetoken package reads the same fields.
type acmeTokenPayload struct {
	Token            string `json:"token"`
	KeyAuthorization string `json:"key_authorization,omitempty"`
	Remove           bool   `json:"remove,omitempty"`
}

const acmeSettingSecretAAD = "master:settings:acme:secret"

// The startup secret maintenance (secret_rotation_repo.go) opens every cdn_setting
// secret with the section-level AAD, so account rows must use it too; the row key
// already separates the CAs.
func acmeAccountAAD(string) string { return acmeSettingSecretAAD }

func isACMEType(t certificate.Type) bool {
	return t == certificate.TypeLETSENCRYPT || t == certificate.TypeZEROSSL
}

// acmeSettings is the "acme" system section: the account contact and, for
// ZeroSSL, the EAB key pair. / §13
type acmeSettings struct {
	Email   string
	EABKid  string
	EABHMAC string
}

func (r *CertificateRepo) readACMESettings(ctx context.Context, c *ent.Client) (acmeSettings, error) {
	row, err := c.CDNSetting.Query().Where(cdnsetting.SectionEQ("acme"), cdnsetting.KeyEQ("default")).Only(ctx)
	if ent.IsNotFound(err) {
		return acmeSettings{}, nil
	}
	if err != nil {
		return acmeSettings{}, err
	}
	out := acmeSettings{}
	out.Email, _ = row.ValueJSON["email"].(string)
	out.EABKid, _ = row.ValueJSON["zerosslEabKid"].(string)
	if row.SecretCiphertext != nil {
		raw, err := r.secrets().Open(acmeSettingSecretAAD, *row.SecretCiphertext)
		if err != nil {
			return acmeSettings{}, err
		}
		out.EABHMAC = string(raw)
		clear(raw)
	}
	return out, nil
}

func (s acmeSettings) ready(kind certificate.Type) bool {
	if s.Email == "" {
		return false
	}
	return kind != certificate.TypeZEROSSL || (s.EABKid != "" && s.EABHMAC != "")
}

func acmeTypeFromPB(t pb.CertificateType) (certificate.Type, bool) {
	switch t {
	case pb.CertificateType_CERTIFICATE_TYPE_LETSENCRYPT:
		return certificate.TypeLETSENCRYPT, true
	case pb.CertificateType_CERTIFICATE_TYPE_ZEROSSL:
		return certificate.TypeZEROSSL, true
	default:
		return "", false
	}
}

// acmeDomainsServed requires every HTTP-01 name to belong to one of the
// owner's live sites, since only their nodes can answer. / R-CERT-03
func acmeDomainsServed(ctx context.Context, c *ent.Client, owner uint64, domains []string) error {
	ids, err := c.Site.Query().Where(site.UserIDEQ(owner), site.DeletedAtIsNil()).IDs(ctx)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return biz.ACMEError("DOMAIN_NOT_SERVED")
	}
	rows, err := c.SiteDomain.Query().Where(sitedomain.SiteIDIn(ids...), sitedomain.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return err
	}
	for _, d := range domains {
		if acmeDomainSite(rows, d) == 0 {
			return biz.ACMEError("DOMAIN_NOT_SERVED")
		}
	}
	return nil
}

// acmeDomainSite prefers an exact domain over a covering wildcard.
func acmeDomainSite(rows []*ent.SiteDomain, domain string) uint64 {
	var match uint64
	for _, d := range rows {
		if d.Domain == domain {
			return d.SiteID
		}
		if match == 0 && biz.MatchSiteDomain(d.Domain, domain) {
			match = d.SiteID
		}
	}
	return match
}

// enqueueCertificateIssueTx records one CERT_ISSUE job per issuance
// generation; the certificate revision makes a retry a new job.
func (r *CertificateRepo) enqueueCertificateIssueTx(ctx context.Context, tx *ent.Tx, row *ent.Certificate, now time.Time) error {
	return r.enqueueIssueTx(ctx, tx, row, false, now)
}

func (r *CertificateRepo) enqueueIssueTx(ctx context.Context, tx *ent.Tx, row *ent.Certificate, bind bool, now time.Time) error {
	key := fmt.Sprintf("cert-issue:%d:%d", row.ID, row.Revision)
	raw, err := json.Marshal(certificateIssuePayload{CertificateID: row.ID, BindSite: bind})
	if err != nil {
		return err
	}
	sealed, err := r.secrets().Seal(biz.NotificationAAD(key), raw)
	if err != nil {
		return err
	}
	job, err := tx.Outbox.Create().SetType(biz.CertificateIssueTask).SetEventKey(key).SetPayloadCiphertext(sealed).
		SetNextAttemptAt(now).Save(ctx)
	if err != nil {
		return err
	}
	return RecordSystemTaskTx(ctx, tx, job, biz.TaskOptions{Name: "证书签发", ResourceType: "certificate",
		ResourceID: strconv.FormatUint(row.ID, 10)})
}

// createACME stores a PENDING certificate and queues its issuance. / §13
func (r *CertificateRepo) createACME(ctx context.Context, owner uint64, admin bool, kind certificate.Type, d *pb.Certificate) (*pb.Certificate, error) {
	if d.GetCertificatePem() != "" || d.GetPrivateKeyPem() != "" {
		return nil, biz.CertificateError("INVALID_REQUEST")
	}
	// DNS-01 proves control in DNS, so it allows wildcards and names that no
	// site serves yet. / §13, decision 0008
	viaDNS := d.GetDnsApiRef() != ""
	domains, err := biz.ParseACMEDomains(d.GetDomains(), viaDNS)
	if err != nil {
		return nil, err
	}
	name, err := certificateName(biz.CertificateName(d.GetName(), domains))
	if err != nil {
		return nil, err
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	now := r.nodes().Now()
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
		settings, err := r.readACMESettings(ctx, tx.Client())
		if err != nil {
			return err
		}
		if !settings.ready(kind) {
			return biz.ACMEError("ACME_NOT_CONFIGURED")
		}
		ref := ""
		if viaDNS {
			if ref, err = r.checkDNSAPIRef(ctx, tx.Client(), owner, admin, d.GetDnsApiRef()); err != nil {
				return err
			}
		} else if err = acmeDomainsServed(ctx, tx.Client(), owner, domains); err != nil {
			return err
		}
		row, err := tx.Certificate.Create().SetUserID(owner).SetName(name).SetType(kind).SetDomains(domains).SetDNSAPIRef(ref).
			SetAutoRenew(d.GetAutoRenew()).SetStatus(certificate.StatusPENDING).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		if err = r.enqueueCertificateIssueTx(ctx, tx, row, now); err != nil {
			return err
		}
		result, err = r.dto(ctx, tx.Client(), row)
		return err
	})
	return result, err
}

// Issue re-runs issuance for an ACME certificate that is not already queued.
func (r *CertificateRepo) Issue(ctx context.Context, ownerScope uint32, id, revision uint64) (*pb.Certificate, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	now := r.nodes().Now()
	var result *pb.Certificate
	err := r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := certificateRow(ctx, tx.Client(), id, ownerScope, true)
		if err != nil {
			return err
		}
		if !isACMEType(row.Type) {
			return biz.ACMEError("NOT_ACME")
		}
		if row.Revision != revision {
			return biz.CertificateError("CONFLICT_REVISION")
		}
		// A renewed CANDIDATE still rolling out counts as issuing. / R-CERT-05
		if row.Status == certificate.StatusPENDING || row.Status == certificate.StatusISSUING || row.CandidateSince != nil {
			return biz.ACMEError("ISSUING")
		}
		settings, err := r.readACMESettings(ctx, tx.Client())
		if err != nil {
			return err
		}
		if !settings.ready(row.Type) {
			return biz.ACMEError("ACME_NOT_CONFIGURED")
		}
		row, err = tx.Certificate.UpdateOne(row).SetStatus(certificate.StatusPENDING).SetLastError("").
			AddRevision(1).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		if err = r.enqueueCertificateIssueTx(ctx, tx, row, now); err != nil {
			return err
		}
		result, err = r.dto(ctx, tx.Client(), row)
		return err
	})
	return result, err
}

// ACMEObtain is acmeclient.Obtain; tests replace it.
type ACMEObtain func(context.Context, acmeclient.Request) (acmeclient.Result, error)

// CertificateACME runs CERT_ISSUE jobs in the task process. / §13
type CertificateACME struct {
	Certs  *CertificateRepo
	System *SystemRepo
	Tasks  NodeTaskQueue
	Obtain ACMEObtain
	// Directories maps LETSENCRYPT/ZEROSSL to directory URLs.
	Directories map[certificate.Type]string
	HTTPClient  *http.Client
	// TokenWait bounds waiting for every node to store an HTTP-01 token.
	TokenWait, PollInterval, CheckpointInterval time.Duration
	// Evidence reports which nodes applied a configuration generation;
	// tests replace it. / R-CERT-05
	Evidence func(context.Context, *ent.Client, map[uint64]uint64, time.Time) (map[uint64]packageSwitchNodeEvidence, error)
	sweep    certificateSweepState
}

// NewCertificateACME reads optional directory overrides, for staging CAs,
// from CDN_ACME_DIRECTORY_LETSENCRYPT and CDN_ACME_DIRECTORY_ZEROSSL.
func NewCertificateACME(certs *CertificateRepo, system *SystemRepo, tasks NodeTaskQueue) *CertificateACME {
	dirs := map[certificate.Type]string{certificate.TypeLETSENCRYPT: acmeclient.LetsEncrypt, certificate.TypeZEROSSL: acmeclient.ZeroSSL}
	for kind, env := range map[certificate.Type]string{certificate.TypeLETSENCRYPT: "CDN_ACME_DIRECTORY_LETSENCRYPT",
		certificate.TypeZEROSSL: "CDN_ACME_DIRECTORY_ZEROSSL"} {
		if v := strings.TrimSpace(os.Getenv(env)); strings.HasPrefix(v, "https://") {
			dirs[kind] = v
		}
	}
	return &CertificateACME{Certs: certs, System: system, Tasks: tasks, Obtain: acmeclient.Obtain, Directories: dirs}
}

func (a *CertificateACME) client() *ent.Client { return a.Certs.nodes().client }
func (a *CertificateACME) now() time.Time      { return a.Certs.nodes().Now() }

func (a *CertificateACME) readAccount(ctx context.Context, kind certificate.Type, email string) (acmeclient.Account, error) {
	row, err := a.client().CDNSetting.Query().Where(cdnsetting.SectionEQ("acme"), cdnsetting.KeyEQ("account:"+string(kind))).Only(ctx)
	if ent.IsNotFound(err) {
		return acmeclient.Account{Email: email}, nil
	}
	if err != nil {
		return acmeclient.Account{}, err
	}
	if row.SecretCiphertext == nil {
		return acmeclient.Account{Email: email}, nil
	}
	raw, err := a.Certs.secrets().Open(acmeAccountAAD(string(kind)), *row.SecretCiphertext)
	if err != nil {
		return acmeclient.Account{}, err
	}
	defer clear(raw)
	var account acmeclient.Account
	if err = json.Unmarshal(raw, &account); err != nil {
		return acmeclient.Account{}, err
	}
	// A changed contact registers a new account rather than reusing another.
	if account.Email != email {
		return acmeclient.Account{Email: email}, nil
	}
	return account, nil
}

func (a *CertificateACME) saveAccount(ctx context.Context, kind certificate.Type, account acmeclient.Account) error {
	if account.KeyPEM == "" || account.Registration == "" {
		return nil
	}
	raw, err := json.Marshal(account)
	if err != nil {
		return err
	}
	defer clear(raw)
	sealed, err := a.Certs.secrets().Seal(acmeAccountAAD(string(kind)), raw)
	if err != nil {
		return err
	}
	return a.client().CDNSetting.Create().SetSection("acme").SetKey("account:"+string(kind)).
		SetValueJSON(map[string]any{"email": account.Email}).SetSecretCiphertext(sealed).
		OnConflictColumns(cdnsetting.FieldSection, cdnsetting.FieldKey).
		// UpdateValueJSON reuses the inserted JSON: a map set in an upsert is not marshalled and PostgreSQL rejects it.
		Update(func(u *ent.CDNSettingUpsert) { u.UpdateValueJSON().SetSecretCiphertext(sealed).AddRevision(1) }).
		Exec(ctx)
}

// ExecuteIssue performs one issuance attempt. Failures keep the error and
// retry on the §6.5 schedule, up to biz.MaxACMEAttempts. / §13, R-CERT-01
func (a *CertificateACME) ExecuteIssue(ctx context.Context, job *biz.TaskJob) error {
	err := a.executeIssue(ctx, job)
	if err != nil {
		var cancel *biz.TaskCancellation
		if !errors.As(err, &cancel) {
			// Operators otherwise only see "persistent retry scheduled"; no key material is in these errors.
			msg := err.Error()
			if len(msg) > 240 {
				msg = msg[:240]
			}
			klog.Warnf("certificate issue attempt failed (%T): %s", err, msg)
		}
	}
	return err
}

func (a *CertificateACME) executeIssue(ctx context.Context, job *biz.TaskJob) error {
	if job == nil || job.Kind != biz.CertificateIssueTask || a.System == nil {
		return fmt.Errorf("CERT_ISSUE_TASK_INVALID")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	raw, err := a.System.LoadTaskPayload(ctx, job)
	if err != nil {
		return err
	}
	var payload certificateIssuePayload
	err = json.Unmarshal(raw, &payload)
	clear(raw)
	if err != nil || payload.CertificateID == 0 {
		return &biz.TaskCancellation{Reason: "CERT_ISSUE_PAYLOAD_INVALID"}
	}
	row, err := a.client().Certificate.Get(ctx, payload.CertificateID)
	if ent.IsNotFound(err) {
		return &biz.TaskCancellation{Reason: "CERTIFICATE_DELETED"}
	}
	if err != nil {
		return err
	}
	if !isACMEType(row.Type) || (row.Status != certificate.StatusPENDING && row.Status != certificate.StatusISSUING) {
		return nil
	}
	settings, err := a.Certs.readACMESettings(ctx, a.client())
	if err != nil {
		return err
	}
	if !settings.ready(row.Type) {
		return a.fail(ctx, job, row, biz.ACMEError("ACME_NOT_CONFIGURED"))
	}
	if row, err = a.client().Certificate.UpdateOne(row).SetStatus(certificate.StatusISSUING).SetUpdatedAt(a.now()).Save(ctx); err != nil {
		return err
	}
	account, err := a.readAccount(ctx, row.Type, settings.Email)
	if err != nil {
		return err
	}
	req := acmeclient.Request{DirectoryURL: a.Directories[row.Type], Account: account, Domains: row.Domains,
		HTTPClient: a.HTTPClient, UserAgent: "cdn-go"}
	if row.DNSAPIRef != "" {
		provider, ttl, err := a.Certs.dnsProvider(ctx, a.client(), row.UserID, row.DNSAPIRef)
		if err != nil {
			return a.fail(ctx, job, row, err)
		}
		req.DNS01 = newDNSTXT01(provider, ttl)
	} else {
		req.HTTP01 = &nodeHTTP01{acme: a, cert: row}
	}
	if row.Type == certificate.TypeZEROSSL {
		req.EAB = &acmeclient.EAB{KeyID: settings.EABKid, HMAC: settings.EABHMAC}
	}
	runCtx, stop := a.keepLease(ctx, job)
	result, obtainErr := a.Obtain(runCtx, req)
	stopped := stop()
	if err = a.saveAccount(ctx, row.Type, result.Account); err != nil {
		return err
	}
	if stopped != nil {
		return stopped
	}
	if obtainErr != nil {
		return a.fail(ctx, job, row, obtainErr)
	}
	return a.store(ctx, job, row, result, payload.BindSite)
}

// keepLease renews the task lease while lego waits on the CA and nodes.
// stop returns the reason the run must end, if the lease was lost.
func (a *CertificateACME) keepLease(ctx context.Context, job *biz.TaskJob) (context.Context, func() error) {
	interval := a.CheckpointInterval
	if interval <= 0 {
		interval = biz.TaskLease / 3
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	var reason error
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				cancelled, err := a.System.CheckpointTask(ctx, job, a.now())
				if err == nil && cancelled {
					err = &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
				}
				if err != nil {
					reason = err
					cancel()
					return
				}
			}
		}
	}()
	return runCtx, func() error {
		cancel()
		<-done
		return reason
	}
}

func (a *CertificateACME) fail(ctx context.Context, job *biz.TaskJob, row *ent.Certificate, cause error) error {
	summary := biz.ACMEErrorSummary(cause)
	final := job.Attempts >= biz.MaxACMEAttempts
	status := certificate.StatusPENDING
	u := a.client().Certificate.UpdateOneID(row.ID)
	if final {
		status = certificate.StatusFAILED
		// A failed renewal keeps the still-valid ACTIVE material serving and
		// pauses automatic renewal. / R-CERT-01, R-CERT-05
		renewal, err := hasActiveMaterial(ctx, a.client(), row.ID)
		if err != nil {
			return err
		}
		if renewal {
			status = certificate.StatusVALID
			u.SetRenewRetryAt(a.now().Add(CertificateRenewBackoff))
		}
	}
	if err := u.SetStatus(status).SetLastError(summary).SetUpdatedAt(a.now()).Exec(ctx); err != nil {
		return err
	}
	if final {
		return &biz.TaskCancellation{Reason: "ACME_RETRY_LIMIT"}
	}
	return &biz.TaskExecutionError{Cause: cause}
}

// store verifies the chain like an upload and makes it ACTIVE. Sites already
// using the certificate are republished. / R-CERT-01, R-CERT-02
func (a *CertificateACME) store(ctx context.Context, job *biz.TaskJob, row *ent.Certificate, result acmeclient.Result, bind bool) error {
	now := a.now()
	up, err := biz.VerifyUploadedCertificate(result.CertificatePEM, result.PrivateKeyPEM, now, a.Certs.Roots)
	if err != nil {
		return a.fail(ctx, job, row, err)
	}
	for _, d := range row.Domains {
		if !biz.CertificateCovers(up.Domains, d) {
			return a.fail(ctx, job, row, biz.CertificateError("SAN_MISMATCH"))
		}
	}
	return a.Certs.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		current, err := certificateRow(ctx, tx.Client(), row.ID, 0, true)
		if ent.IsNotFound(err) || (err == nil && current.Status != certificate.StatusISSUING) {
			return &biz.TaskCancellation{Reason: "CERTIFICATE_CHANGED"}
		}
		if err != nil {
			return err
		}
		renewal, err := hasActiveMaterial(ctx, tx.Client(), row.ID)
		if err != nil {
			return err
		}
		if renewal {
			if staged, err := a.storeRenewal(ctx, tx, current, up, now); err != nil || staged {
				return err
			}
		}
		if err = a.Certs.sealActive(ctx, tx, row.ID, up); err != nil {
			return err
		}
		if err = tx.Certificate.UpdateOne(current).SetStatus(certificate.StatusVALID).SetNotBefore(up.NotBefore).
			SetNotAfter(up.NotAfter).SetIssuer(up.Issuer).SetFingerprint(up.Fingerprint).SetLastError("").
			ClearRenewRetryAt().ClearExpiryNotifiedFor().AddRevision(1).SetUpdatedAt(now).Exec(ctx); err != nil {
			return err
		}
		if bind && current.AutoSiteID != 0 {
			if err = a.Certs.bindAutoSite(ctx, tx, current, now); err != nil {
				return err
			}
		}
		return a.Certs.republishSites(ctx, tx, row.ID, now)
	})
}

// nodeHTTP01 answers HTTP-01 through ACME_HTTP_TOKEN node tasks on every
// node carrying the site, then revokes the token. / §13, R-CERT-03
type nodeHTTP01 struct {
	acme *CertificateACME
	cert *ent.Certificate
}

func (p *nodeHTTP01) nodes(ctx context.Context, domain string) ([]uint64, error) {
	c := p.acme.client()
	ids, err := c.Site.Query().Where(site.UserIDEQ(p.cert.UserID), site.DeletedAtIsNil()).IDs(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, biz.ACMEError("DOMAIN_NOT_SERVED")
	}
	rows, err := c.SiteDomain.Query().Where(sitedomain.SiteIDIn(ids...), sitedomain.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return nil, err
	}
	siteID := acmeDomainSite(rows, domain)
	if siteID == 0 {
		return nil, biz.ACMEError("DOMAIN_NOT_SERVED")
	}
	row, err := c.Site.Get(ctx, siteID)
	if err != nil {
		return nil, err
	}
	nodes, err := siteServingNodes(ctx, c, row, p.acme.now())
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("ACME_NO_NODES: no enabled node serves %s", domain)
	}
	return nodes, nil
}

func (p *nodeHTTP01) queue(ctx context.Context, domain string, payload acmeTokenPayload) ([]uint64, error) {
	nodes, err := p.nodes(ctx, domain)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	action := "present"
	if payload.Remove {
		action = "remove"
	}
	tasks := make([]uint64, 0, len(nodes))
	for _, nodeID := range nodes {
		key := fmt.Sprintf("acme-token:%d:%d:%s:%d:%s", p.cert.ID, p.cert.Revision, payload.Token, nodeID, action)
		id, err := p.acme.Tasks.Queue(ctx, nodeID, key, biz.ACMEHTTPTokenTask, raw,
			biz.TaskOptions{Name: "acme-token:" + strconv.FormatUint(p.cert.ID, 10)})
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, id)
	}
	return tasks, nil
}

// Present returns once every node stored the token, so the CA can fetch it
// from whichever node DNS sends it to.
func (p *nodeHTTP01) Present(ctx context.Context, domain, token, keyAuth string) error {
	tasks, err := p.queue(ctx, domain, acmeTokenPayload{Token: token, KeyAuthorization: keyAuth})
	if err != nil {
		return err
	}
	wait, interval := p.acme.TokenWait, p.acme.PollInterval
	if wait <= 0 {
		wait = 90 * time.Second
	}
	if interval <= 0 {
		interval = 2 * time.Second
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		statuses, err := p.acme.client().Outbox.Query().Where(outbox.IDIn(tasks...)).Select(outbox.FieldStatus).Strings(ctx)
		if err != nil {
			return err
		}
		done := 0
		for _, s := range statuses {
			switch outbox.Status(s) {
			case outbox.StatusSUCCEEDED:
				done++
			case outbox.StatusFAILED, outbox.StatusCANCELLED:
				return fmt.Errorf("ACME_TOKEN_NODE_FAILED: a node could not store the HTTP-01 token for %s", domain)
			}
		}
		if done == len(tasks) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("ACME_TOKEN_TIMEOUT: %d of %d nodes stored the HTTP-01 token for %s", done, len(tasks), domain)
		case <-time.After(interval):
		}
	}
}

// CleanUp queues the revocation and does not wait; nodes also drop stale tokens.
func (p *nodeHTTP01) CleanUp(ctx context.Context, domain, token, _ string) error {
	_, err := p.queue(ctx, domain, acmeTokenPayload{Token: token, Remove: true})
	return err
}
