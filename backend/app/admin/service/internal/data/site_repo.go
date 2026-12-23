package data

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/certificate"
	"cdn-go/app/admin/service/internal/data/ent/certificatematerial"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/sitedomain"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/crypto"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	"cdn-go/pkg/resourcelimit"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// SiteRepo owns websites. Every write joins the inventory fence and records a
// configuration change for the package's nodes in the same transaction. / R-SITE-08.
// ownerScope 0 is the admin portal; otherwise it is the customer's own user ID.
type SiteRepo struct {
	packages     *UserPackageRepo
	entitlements *PackageEntitlementsRepo
	// LookupCNAME resolves a name for 解析检测; nil uses the system resolver.
	LookupCNAME func(ctx context.Context, host string) (string, error)
	// Keys seals each site's CC cookie key. Without it a site cannot save CC settings. / M7-05
	Keys *crypto.Keyring
}

func NewSiteRepo(packages *UserPackageRepo, entitlements *PackageEntitlementsRepo) *SiteRepo {
	return &SiteRepo{packages: packages, entitlements: entitlements}
}

// siteResourcePolicy is the global 资源配置 that applies to websites:
// allowed/forbidden ports (R-SITE-07), the per-site domain cap (R-SITE-09) and
// the default HTTP ports. / M6-04
type siteResourcePolicy struct {
	allowed      func(int) bool
	domainLimit  int
	defaultPorts []int
}

func readSiteResourcePolicy(ctx context.Context, c *ent.Client) (siteResourcePolicy, error) {
	layers, _, _, err := scopedLayers(ctx, c, "RESOURCE", "GLOBAL", 0)
	if err != nil {
		return siteResourcePolicy{}, err
	}
	values, _, err := resourcelimit.Fields.Resolve(layers...)
	if err != nil {
		return siteResourcePolicy{}, err
	}
	flat, err := resourcelimit.Fields.Flatten(values)
	if err != nil {
		return siteResourcePolicy{}, err
	}
	out := siteResourcePolicy{domainLimit: biz.DefaultSiteDomainLimit, defaultPorts: []int{80}}
	if raw, ok := flat["site.max_domains"]; ok {
		if err = json.Unmarshal(raw, &out.domainLimit); err != nil {
			return siteResourcePolicy{}, err
		}
	}
	if raw, ok := flat["site.default_ports"]; ok {
		if err = json.Unmarshal(raw, &out.defaultPorts); err != nil {
			return siteResourcePolicy{}, err
		}
	}
	out.allowed = func(port int) bool {
		ok, e := resourcelimit.PortAllowed(port, false, values)
		return e == nil && ok
	}
	return out, nil
}

var siteKnownTables = []string{"cdn_site", "cdn_site_domain", "cdn_site_group"}

func (r *SiteRepo) nodes() *NodeRepo { return r.packages.dns.Nodes }

func siteRow(ctx context.Context, c *ent.Client, id uint64, ownerScope uint32, lock bool) (*ent.Site, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.SiteError("NOT_FOUND")
	}
	q := c.Site.Query().Where(site.IDEQ(id), site.DeletedAtIsNil())
	if ownerScope != 0 {
		q.Where(site.UserIDEQ(uint64(ownerScope)))
	}
	if lock {
		q.ForUpdate()
	}
	row, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.SiteError("NOT_FOUND")
	}
	return row, err
}

func siteDomains(ctx context.Context, c *ent.Client, id uint64) ([]string, error) {
	var out []string
	err := c.SiteDomain.Query().Where(sitedomain.SiteIDEQ(id), sitedomain.DeletedAtIsNil()).Order(sitedomain.ByID()).
		Select(sitedomain.FieldDomain).Scan(ctx, &out)
	return out, err
}

func siteSettings(row *ent.Site) (biz.SiteSettings, error) {
	var s biz.SiteSettings
	if err := json.Unmarshal(row.Settings, &s); err != nil {
		return s, err
	}
	return s, nil
}

func httpsSettings(s biz.SiteSettings) biz.SiteHTTPSSettings {
	if s.HTTPS == nil {
		return biz.DefaultSiteHTTPS()
	}
	return *s.HTTPS
}

func toUint32s(in []int) []uint32 {
	out := make([]uint32, 0, len(in))
	for _, v := range in {
		out = append(out, uint32(v))
	}
	return out
}
func toInts(in []uint32) []int {
	out := make([]int, 0, len(in))
	for _, v := range in {
		out = append(out, int(v))
	}
	return out
}

var siteReasonEnum = map[string]pb.SiteDisableReason{
	"ADMIN_LOCK": pb.SiteDisableReason_SITE_DISABLE_REASON_ADMIN_LOCK, "USER": pb.SiteDisableReason_SITE_DISABLE_REASON_USER,
	"PACKAGE_EXPIRED": pb.SiteDisableReason_SITE_DISABLE_REASON_PACKAGE_EXPIRED, "TRAFFIC_EXHAUSTED": pb.SiteDisableReason_SITE_DISABLE_REASON_TRAFFIC_EXHAUSTED,
	"ARREARS": pb.SiteDisableReason_SITE_DISABLE_REASON_ARREARS,
}

func (r *SiteRepo) dto(ctx context.Context, c *ent.Client, row *ent.Site) (*pb.Site, error) {
	domains, err := siteDomains(ctx, c, row.ID)
	if err != nil {
		return nil, err
	}
	settings, err := siteSettings(row)
	if err != nil {
		return nil, err
	}
	pkg, err := c.UserPackage.Get(ctx, row.UserPackageID)
	if err != nil {
		return nil, err
	}
	status := pb.SiteStatus_SITE_STATUS_ENABLED
	if row.Status == site.StatusDISABLED {
		status = pb.SiteStatus_SITE_STATUS_DISABLED
	}
	// Site reasons first, then the package's effective reasons. / R-SITE-12
	reasons := []pb.SiteDisableReason{}
	for _, reason := range biz.PackageResourceReasons(row.DisableReasons, packageEffectiveReasons(pkg, r.nodes().Now())) {
		if v, ok := siteReasonEnum[reason]; ok && !slices.Contains(reasons, v) {
			reasons = append(reasons, v)
		}
	}
	certificate, remark := row.CertificateID, row.Remark
	userID, packageID := row.UserID, row.UserPackageID
	httpEnabled, httpsEnabled := row.HTTPEnabled, row.HTTPSEnabled
	advanced := biz.SiteAdvancedDTO(advancedSettings(settings))
	advanced.AccessLog = biz.SiteAccessLogDTO(settings.Log)
	wafIDs, err := siteWAFLibraryIDs(ctx, c, row.ID)
	if err != nil {
		return nil, err
	}
	return &pb.Site{Waf: biz.SiteWAFDTO(siteWAFSettings(settings), wafIDs),
		Id: row.ID, UserId: &userID, UserPackageId: &packageID, GroupId: row.GroupID, AclId: row.ACLID, Cc: biz.SiteCCDTO(siteCCSettings(settings), biz.SiteCCRefs{Group: ptrValue(row.CcGroupID), SwitchGroup: ptrValue(row.CcSwitchGroupID)}), Status: status,
		DisableReasons: reasons, Domains: domains, HttpEnabled: &httpEnabled, HttpPorts: toUint32s(row.HTTPPorts),
		HttpsEnabled: &httpsEnabled, HttpsPorts: toUint32s(row.HTTPSPorts), CertificateId: &certificate,
		Origin: biz.SiteOriginDTO(settings.Origin), CacheRules: biz.SiteCacheDTO(settings.Cache), Https: biz.SiteHTTPSDTO(httpsSettings(settings)), Advanced: advanced, Cname: pkg.CnameFqdn, Remark: &remark, Revision: row.Revision,
		CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}, nil
}

// recordSiteConfig publishes to every node the package is placed on. / R-SITE-08
func (r *SiteRepo) recordSiteConfig(ctx context.Context, tx *ent.Tx, pkg *ent.UserPackage, siteID uint64, reason string, now time.Time) error {
	return recordSiteConfigTx(ctx, tx, pkg, siteID, reason, now)
}

// recordSiteConfigTx is recordSiteConfig for callers that are not a SiteRepo (a rule library edit).
func recordSiteConfigTx(ctx context.Context, tx *ent.Tx, pkg *ent.UserPackage, siteID uint64, reason string, now time.Time) error {
	placement, err := readPackageConfigPlacement(ctx, tx.Client(), pkg, now)
	if err != nil {
		return err
	}
	nodes, err := placement.deliveryNodes(ctx, tx.Client(), pkg.ID)
	if err != nil {
		return err
	}
	return RecordConfigChangeTx(ctx, tx, "site", siteID, reason, nodes, now)
}

// packageLimits returns the effective package snapshot with upgrade grants. / U-085, R-PKG-12
func (r *SiteRepo) packageLimits(ctx context.Context, tx *ent.Tx, pkg *ent.UserPackage) (*pb.UserPackageSnapshot, error) {
	snapshot, err := soldPackageBaseSnapshot(pkg)
	if err != nil {
		return nil, err
	}
	if r.entitlements != nil {
		quota, err := r.entitlements.UpgradeQuotaTx(ctx, tx, uint32(pkg.UserID), pkg.ID)
		if err != nil {
			return nil, err
		}
		if snapshot, err = quota.ApplyTo(snapshot); err != nil {
			return nil, err
		}
	}
	return snapshot, nil
}

func siteDomainNames(domains []biz.SiteDomain) []string {
	out := make([]string, 0, len(domains))
	for _, d := range domains {
		out = append(out, d.Domain)
	}
	return out
}

func nonstdPorts(ports ...[]int) uint64 {
	var n uint64
	for _, list := range ports {
		for _, p := range list {
			if p != 80 && p != 443 {
				n++
			}
		}
	}
	return n
}

// checkQuota counts the package's other sites plus this one (domains and
// ports after the change) against the limits; 0 means unlimited. Each limit
// has its own reason so the page can say which one. / R-PKG-12
func (r *SiteRepo) checkQuota(ctx context.Context, tx *ent.Tx, pkg *ent.UserPackage, exceptSite uint64, domains []string, ports biz.SitePorts) error {
	limits, err := r.packageLimits(ctx, tx, pkg)
	if err != nil {
		return err
	}
	usage, roots, err := siteUsageRoots(ctx, tx.Client(), pkg.UserID, pkg.ID, exceptSite)
	if err != nil {
		return err
	}
	for _, d := range domains {
		roots[biz.SiteRootDomain(d)] = true
	}
	over := func(used uint64, limit uint32) bool { return limit > 0 && used > uint64(limit) }
	switch {
	case over(usage.Websites+1, limits.GetWebsiteLimit()):
		return biz.SiteError("QUOTA_EXCEEDED")
	case over(usage.Domains+uint64(len(domains)), limits.GetDomainLimit()):
		return biz.SiteError("DOMAIN_QUOTA_EXCEEDED")
	case over(uint64(len(roots)), limits.GetRootDomainLimit()):
		return biz.SiteError("ROOT_DOMAIN_QUOTA_EXCEEDED")
	case over(usage.NonstdPorts+nonstdPorts(ports.HTTPPorts, ports.HTTPSPorts), limits.GetNonstdPortLimit()):
		return biz.SiteError("NONSTD_PORT_QUOTA_EXCEEDED")
	}
	return nil
}

func siteUsage(ctx context.Context, c *ent.Client, owner, packageID, exceptSite uint64) (biz.PackageChangeResourceUsage, error) {
	usage, _, err := siteUsageRoots(ctx, c, owner, packageID, exceptSite)
	return usage, err
}

func siteUsageRoots(ctx context.Context, c *ent.Client, owner, packageID, exceptSite uint64) (biz.PackageChangeResourceUsage, map[string]bool, error) {
	roots := map[string]bool{}
	q := c.Site.Query().Where(site.UserPackageIDEQ(packageID), site.DeletedAtIsNil())
	if exceptSite != 0 {
		q.Where(site.IDNEQ(exceptSite))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return biz.PackageChangeResourceUsage{}, nil, err
	}
	var usage biz.PackageChangeResourceUsage
	for _, row := range rows {
		if row.UserID != owner {
			return usage, nil, biz.SiteError("INCONSISTENT_OWNER")
		}
		usage.Websites++
		names, err := siteDomains(ctx, c, row.ID)
		if err != nil {
			return usage, nil, err
		}
		usage.Domains += uint64(len(names))
		for _, d := range names {
			roots[biz.SiteRootDomain(d)] = true
		}
		usage.NonstdPorts += nonstdPorts(row.HTTPPorts, row.HTTPSPorts)
		if settings, err := siteSettings(row); err == nil {
			usage.WebSocket = usage.WebSocket || advancedSettings(settings).WebSocket
			usage.HTTP3 = usage.HTTP3 || httpsSettings(settings).HTTP3
			usage.WAF = usage.WAF || siteWAFSettings(settings).Enabled
		}
	}
	usage.RootDomains = uint64(len(roots))
	return usage, roots, nil
}

// checkSitePortsFree keeps site listeners off TCP 四层转发 ports. / R-STREAM-01
func checkSitePortsFree(ctx context.Context, c *ent.Client, ports biz.SitePorts) error {
	taken, err := streamTCPPortTaken(ctx, c, slices.Concat(ports.HTTPPorts, ports.HTTPSPorts))
	if err != nil {
		return err
	}
	if taken {
		return biz.SiteError("PORT_USED_BY_STREAM")
	}
	return nil
}

func (r *SiteRepo) writablePackage(ctx context.Context, c *ent.Client, id uint64, owner uint32) (*ent.UserPackage, error) {
	pkg, err := readUserPackage(ctx, c, id, owner)
	if err != nil {
		return nil, err
	}
	if pkg.Status == userpackage.StatusDELETED || pkg.UserID != uint64(owner) {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	return pkg, nil
}

func (r *SiteRepo) insertDomains(ctx context.Context, tx *ent.Tx, siteID uint64, domains []biz.SiteDomain) error {
	for _, d := range domains {
		taken, err := tx.SiteDomain.Query().Where(sitedomain.DomainEQ(d.Domain), sitedomain.DeletedAtIsNil()).Exist(ctx)
		if err != nil {
			return err
		}
		if taken {
			return biz.SiteError("DOMAIN_TAKEN")
		}
		err = tx.SiteDomain.Create().SetSiteID(siteID).SetDomain(d.Domain).SetIsWildcard(d.IsWildcard).Exec(ctx)
		if ent.IsConstraintError(err) {
			return biz.SiteError("DOMAIN_TAKEN")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// checkSiteCertificate enforces that a bound certificate belongs to the site
// owner and covers every site domain. / R-CERT-02 binding, M6-slice S6
func checkSiteCertificate(ctx context.Context, c *ent.Client, certID, owner uint64, domains []string) error {
	if certID == 0 {
		return nil
	}
	cert, err := certificateRow(ctx, c, certID, uint32(owner), true)
	if err != nil {
		return biz.SiteError("CERTIFICATE_NOT_FOUND")
	}
	for _, d := range domains {
		if !biz.CertificateCovers(cert.Domains, d) {
			return biz.SiteError("CERTIFICATE_MISMATCH")
		}
	}
	// An ACME certificate is usable once its first issuance stored material.
	ready, err := c.CertificateMaterial.Query().Where(certificatematerial.CertificateIDEQ(certID),
		certificatematerial.SlotEQ(certificatematerial.SlotACTIVE)).Exist(ctx)
	if err != nil {
		return err
	}
	if !ready {
		return biz.SiteError("CERTIFICATE_NOT_READY")
	}
	return nil
}

// checkSiteWebSocket requires the package's WebSocket feature. / §9.9 高级设置
func checkSiteWebSocket(pkg *ent.UserPackage, a configbundle.AdvancedOptions) error {
	if !a.WebSocket {
		return nil
	}
	snapshot, err := soldPackageBaseSnapshot(pkg)
	if err != nil {
		return err
	}
	if !snapshot.GetWebsocket() {
		return biz.SiteError("WEBSOCKET_NOT_ALLOWED")
	}
	return nil
}

// checkSiteHTTP3 requires the package's HTTP/3 feature. / §9.9 HTTPS 设置, M6-03 A3
func checkSiteHTTP3(pkg *ent.UserPackage, h biz.SiteHTTPSSettings) error {
	if !h.HTTP3 {
		return nil
	}
	snapshot, err := soldPackageBaseSnapshot(pkg)
	if err != nil {
		return err
	}
	if !snapshot.GetHttp3() {
		return biz.SiteError("HTTP3_NOT_ALLOWED")
	}
	return nil
}

func advancedSettings(s biz.SiteSettings) configbundle.AdvancedOptions {
	if s.Advanced == nil {
		return biz.EmptySiteAdvanced()
	}
	return *s.Advanced
}

func encodeSettings(s biz.SiteSettings) (json.RawMessage, error) { return json.Marshal(s) }

// Create adds one website. Validation order: domains, then origin. / R-SITE-03
func (r *SiteRepo) Create(ctx context.Context, ownerScope uint32, d *pb.Site) (*pb.Site, error) {
	if d == nil || d.Id != 0 || d.Revision != 0 || len(d.GetRemark()) > 255 {
		return nil, biz.SiteError("INVALID_REQUEST")
	}
	owner := ownerScope
	if owner == 0 {
		if d.GetUserId() == 0 || d.GetUserId() > uint64(^uint32(0)) {
			return nil, biz.SiteError("INVALID_REQUEST")
		}
		owner = uint32(d.GetUserId())
	}
	d, err := r.withSiteDefaults(ctx, owner, d)
	if err != nil {
		return nil, err
	}
	policy, err := readSiteResourcePolicy(ctx, r.nodes().client)
	if err != nil {
		return nil, err
	}
	domains, err := biz.ParseSiteDomains(d.Domains, policy.domainLimit)
	if err != nil {
		return nil, err
	}
	origin, err := biz.NormalizeSiteOrigin(d.Origin, false)
	if err != nil {
		return nil, err
	}
	httpPorts := toInts(d.HttpPorts)
	if len(httpPorts) == 0 {
		httpPorts = slices.Clone(policy.defaultPorts)
	}
	ports, err := biz.ValidateSitePorts(biz.SitePorts{
		HTTPEnabled: d.HttpEnabled == nil || d.GetHttpEnabled(), HTTPPorts: httpPorts,
		HTTPSEnabled: d.GetHttpsEnabled(), HTTPSPorts: toInts(d.HttpsPorts),
	}, policy.allowed)
	if err != nil {
		return nil, err
	}
	https, err := biz.NormalizeSiteHTTPS(d.Https, ports)
	if err != nil {
		return nil, err
	}
	cache, err := biz.NormalizeSiteCache(d.CacheRules)
	if err != nil {
		return nil, err
	}
	advanced, err := biz.NormalizeSiteAdvanced(d.Advanced, true)
	if err != nil {
		return nil, err
	}
	accessLog, err := biz.NormalizeSiteAccessLog(d.Advanced)
	if err != nil {
		return nil, err
	}
	ccSettings, ccRefs, err := biz.NormalizeSiteCC(d.Cc)
	if err != nil {
		return nil, err
	}
	var storedCC *biz.SiteCCSettings
	if ccRefs.Group != 0 {
		storedCC = &ccSettings
	}
	wafSettings, wafIDs, err := biz.NormalizeSiteWAF(d.Waf)
	if err != nil {
		return nil, err
	}
	var storedWAF *biz.SiteWAFSettings
	if !wafSettings.Zero() {
		storedWAF = &wafSettings
	}
	settings, err := encodeSettings(biz.SiteSettings{Origin: origin, Cache: cache, HTTPS: &https, Advanced: &advanced, Log: accessLog, CC: storedCC, WAF: storedWAF})
	if err != nil {
		return nil, err
	}
	var result *pb.Site
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		pkg, err := r.writablePackage(ctx, tx.Client(), d.GetUserPackageId(), owner)
		if err != nil {
			return err
		}
		if err = checkSiteWebSocket(pkg, advanced); err != nil {
			return err
		}
		if err = checkSiteHTTP3(pkg, https); err != nil {
			return err
		}
		if err = checkSiteGroup(ctx, tx.Client(), d.GetGroupId(), uint64(owner)); err != nil {
			return err
		}
		if err = checkSiteACL(ctx, tx.Client(), d.GetAclId(), uint64(owner)); err != nil {
			return err
		}
		if err = r.checkSiteCC(ctx, tx, ccRefs, pkg, uint64(owner)); err != nil {
			return err
		}
		if err = checkSiteWAF(ctx, tx.Client(), pkg, wafSettings, wafIDs, uint64(owner)); err != nil {
			return err
		}
		if err = r.checkQuota(ctx, tx, pkg, 0, siteDomainNames(domains), ports); err != nil {
			return err
		}
		if err = checkSitePortsFree(ctx, tx.Client(), ports); err != nil {
			return err
		}
		names := make([]string, 0, len(domains))
		for _, d := range domains {
			names = append(names, d.Domain)
		}
		if err = checkSiteCertificate(ctx, tx.Client(), d.GetCertificateId(), uint64(owner), names); err != nil {
			return err
		}
		now := r.nodes().Now()
		row, err := tx.Site.Create().SetUserID(uint64(owner)).SetUserPackageID(pkg.ID).
			SetHTTPEnabled(ports.HTTPEnabled).SetHTTPPorts(ports.HTTPPorts).SetHTTPSEnabled(ports.HTTPSEnabled).SetHTTPSPorts(ports.HTTPSPorts).
			SetCertificateID(d.GetCertificateId()).SetNillableGroupID(siteGroupID(d.GetGroupId())).SetNillableACLID(siteGroupID(d.GetAclId())).SetNillableCcGroupID(siteGroupID(ccRefs.Group)).SetNillableCcSwitchGroupID(siteGroupID(ccRefs.SwitchGroup)).SetSettings(settings).SetSettingsSchemaVersion(biz.SiteSettingsVersion).SetRemark(d.GetRemark()).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		if ccRefs.Group != 0 {
			if row, err = r.ensureCCKey(ctx, tx.Client(), row); err != nil {
				return err
			}
		}
		if err = writeSiteWAFLibraries(ctx, tx, row.ID, wafIDs); err != nil {
			return err
		}
		if err = r.insertDomains(ctx, tx, row.ID, domains); err != nil {
			return err
		}
		if err = r.recordSiteConfig(ctx, tx, pkg, row.ID, "SITE_CREATED", now); err != nil {
			return err
		}
		result, err = r.dto(ctx, tx.Client(), row)
		return err
	})
	return result, err
}

// Update replaces the fields named by the mask. The package cannot be changed here.
func (r *SiteRepo) Update(ctx context.Context, ownerScope uint32, req *pb.UpdateSiteRequest) (*pb.Site, error) {
	if req == nil || req.Data == nil || req.GetUpdateMask() == nil || len(req.GetUpdateMask().GetPaths()) == 0 {
		return nil, biz.SiteError("INVALID_REQUEST")
	}
	var result *pb.Site
	err := r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := siteRow(ctx, tx.Client(), req.Id, ownerScope, true)
		if err != nil {
			return err
		}
		if row.Revision != req.Revision {
			return biz.SiteError("CONFLICT_REVISION")
		}
		pkg, err := tx.Client().UserPackage.Get(ctx, row.UserPackageID)
		if err != nil {
			return err
		}
		policy, err := readSiteResourcePolicy(ctx, tx.Client())
		if err != nil {
			return err
		}
		settings, err := siteSettings(row)
		if err != nil {
			return err
		}
		ports := biz.SitePorts{HTTPEnabled: row.HTTPEnabled, HTTPPorts: row.HTTPPorts, HTTPSEnabled: row.HTTPSEnabled, HTTPSPorts: row.HTTPSPorts}
		var newDomains []biz.SiteDomain
		certID := row.CertificateID
		httpsIn := biz.SiteHTTPSDTO(biz.DefaultSiteHTTPS())
		if settings.HTTPS != nil {
			httpsIn = biz.SiteHTTPSDTO(*settings.HTTPS)
		}
		update := tx.Site.UpdateOneID(row.ID)
		var wafIDs []uint64
		wafChanged := false
		oldPkg := pkg
		for _, path := range req.GetUpdateMask().GetPaths() {
			switch path {
			case "user_package_id", "userPackageId":
				// 切换套餐: the site moves to another package of the same owner;
				// its CNAME follows the new package and its quota usage moves
				// with it. / R-SITE-04
				if pkg, err = r.writablePackage(ctx, tx.Client(), req.Data.GetUserPackageId(), uint32(row.UserID)); err != nil {
					return err
				}
				update.SetUserPackageID(pkg.ID)
			case "domains":
				if newDomains, err = biz.ParseSiteDomains(req.Data.Domains, policy.domainLimit); err != nil {
					return err
				}
			case "origin":
				if settings.Origin, err = biz.NormalizeSiteOrigin(req.Data.Origin, false); err != nil {
					return err
				}
			case "cache_rules", "cacheRules":
				if settings.Cache, err = biz.NormalizeSiteCache(req.Data.CacheRules); err != nil {
					return err
				}
			case "http_enabled", "httpEnabled":
				ports.HTTPEnabled = req.Data.GetHttpEnabled()
			case "http_ports", "httpPorts":
				ports.HTTPPorts = toInts(req.Data.HttpPorts)
			case "https_enabled", "httpsEnabled":
				ports.HTTPSEnabled = req.Data.GetHttpsEnabled()
			case "https_ports", "httpsPorts":
				ports.HTTPSPorts = toInts(req.Data.HttpsPorts)
			case "certificate_id", "certificateId":
				certID = req.Data.GetCertificateId()
			case "https":
				httpsIn = req.Data.GetHttps()
			case "advanced":
				advanced, err := biz.NormalizeSiteAdvanced(req.Data.GetAdvanced(), true)
				if err != nil {
					return err
				}
				// Only a change to the tab is gated; package changes enforce R-PKG-17.
				if err = checkSiteWebSocket(pkg, advanced); err != nil {
					return err
				}
				settings.Advanced = &advanced
				if settings.Log, err = biz.NormalizeSiteAccessLog(req.Data.GetAdvanced()); err != nil {
					return err
				}
			case "group_id", "groupId":
				if err = checkSiteGroup(ctx, tx.Client(), req.Data.GetGroupId(), row.UserID); err != nil {
					return err
				}
				if req.Data.GetGroupId() == 0 {
					update.ClearGroupID()
				} else {
					update.SetGroupID(req.Data.GetGroupId())
				}
			case "acl_id", "aclId":
				if err = checkSiteACL(ctx, tx.Client(), req.Data.GetAclId(), row.UserID); err != nil {
					return err
				}
				if req.Data.GetAclId() == 0 {
					update.ClearACLID()
				} else {
					update.SetACLID(req.Data.GetAclId())
				}
			case "cc":
				cc, refs, err := biz.NormalizeSiteCC(req.Data.GetCc())
				if err != nil {
					return err
				}
				if err = r.checkSiteCC(ctx, tx, refs, pkg, row.UserID); err != nil {
					return err
				}
				if refs.Group == 0 {
					settings.CC = nil
					update.ClearCcGroupID().ClearCcSwitchGroupID()
					break
				}
				settings.CC = &cc
				update.SetCcGroupID(refs.Group)
				if refs.SwitchGroup == 0 {
					update.ClearCcSwitchGroupID()
				} else {
					update.SetCcSwitchGroupID(refs.SwitchGroup)
				}
				if row.CcKeyCiphertext == nil {
					sealed, err := r.newCCKey(row.ID)
					if err != nil {
						return err
					}
					update.SetCcKeyCiphertext(sealed)
				}
			case "waf":
				waf, ids, err := biz.NormalizeSiteWAF(req.Data.GetWaf())
				if err != nil {
					return err
				}
				if err = checkSiteWAF(ctx, tx.Client(), pkg, waf, ids, row.UserID); err != nil {
					return err
				}
				if waf.Zero() {
					settings.WAF = nil
				} else {
					settings.WAF = &waf
				}
				wafIDs, wafChanged = ids, true
			case "remark":
				if len(req.Data.GetRemark()) > 255 {
					return biz.SiteError("INVALID_REQUEST")
				}
				update.SetRemark(req.Data.GetRemark())
			default:
				return biz.SiteError("UNSUPPORTED_FIELD")
			}
		}
		if ports, err = biz.ValidateSitePorts(ports, policy.allowed); err != nil {
			return err
		}
		https, err := biz.NormalizeSiteHTTPS(httpsIn, ports)
		if err != nil {
			return err
		}
		http3Added := https.HTTP3 && !httpsSettings(settings).HTTP3
		settings.HTTPS = &https
		names, err := siteDomains(ctx, tx.Client(), row.ID)
		if err != nil {
			return err
		}
		if newDomains != nil {
			names = names[:0]
			for _, d := range newDomains {
				names = append(names, d.Domain)
			}
		}
		if err = checkSiteCertificate(ctx, tx.Client(), certID, row.UserID, names); err != nil {
			return err
		}
		update.SetCertificateID(certID)
		raw, err := encodeSettings(settings)
		if err != nil {
			return err
		}
		now := r.nodes().Now()
		// Domain and port changes count against the package; other edits stay
		// possible after a downgrade left the package over its limits. / R-PKG-12
		moved := pkg.ID != oldPkg.ID
		changed := moved || newDomains != nil || !slices.Equal(ports.HTTPPorts, row.HTTPPorts) || !slices.Equal(ports.HTTPSPorts, row.HTTPSPorts)
		if moved {
			advanced := biz.EmptySiteAdvanced()
			if settings.Advanced != nil {
				advanced = *settings.Advanced
			}
			// The new package must allow what the site already uses. / R-PKG-17
			if err = checkSiteWebSocket(pkg, advanced); err != nil {
				return err
			}
			if err = r.checkSiteCC(ctx, tx, siteCCRefs(row), pkg, row.UserID); err != nil {
				return err
			}
			if err = checkSiteWAF(ctx, tx.Client(), pkg, siteWAFSettings(settings), nil, row.UserID); err != nil {
				return err
			}
		}
		if moved || http3Added {
			if err = checkSiteHTTP3(pkg, https); err != nil {
				return err
			}
		}
		if changed {
			if err = r.checkQuota(ctx, tx, pkg, row.ID, names, ports); err != nil {
				return err
			}
			if err = checkSitePortsFree(ctx, tx.Client(), ports); err != nil {
				return err
			}
		}
		if newDomains != nil {
			if _, err = tx.SiteDomain.Update().Where(sitedomain.SiteIDEQ(row.ID), sitedomain.DeletedAtIsNil()).SetDeletedAt(now).Save(ctx); err != nil {
				return err
			}
			if err = r.insertDomains(ctx, tx, row.ID, newDomains); err != nil {
				return err
			}
		}
		row, err = update.SetHTTPEnabled(ports.HTTPEnabled).SetHTTPPorts(ports.HTTPPorts).SetHTTPSEnabled(ports.HTTPSEnabled).
			SetHTTPSPorts(ports.HTTPSPorts).SetSettings(raw).SetRevision(row.Revision + 1).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		if wafChanged {
			if err = writeSiteWAFLibraries(ctx, tx, row.ID, wafIDs); err != nil {
				return err
			}
		}
		if err = r.recordSiteConfig(ctx, tx, pkg, row.ID, "SITE_UPDATED", now); err != nil {
			return err
		}
		// The old package's nodes drop the site. / R-SITE-04
		if moved {
			if err = r.recordSiteConfig(ctx, tx, oldPkg, row.ID, "SITE_UPDATED", now); err != nil {
				return err
			}
		}
		result, err = r.dto(ctx, tx.Client(), row)
		return err
	})
	return result, err
}

// SetEnabled toggles the actor's own reason: USER for a customer, ADMIN_LOCK
// for an administrator. A customer cannot lift an admin lock. / R-SITE-12
func (r *SiteRepo) SetEnabled(ctx context.Context, ownerScope uint32, id, revision uint64, enable bool) (*pb.Site, error) {
	reason := "USER"
	if ownerScope == 0 {
		reason = "ADMIN_LOCK"
	}
	var result *pb.Site
	err := r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := siteRow(ctx, tx.Client(), id, ownerScope, true)
		if err != nil {
			return err
		}
		if row.Revision != revision {
			return biz.SiteError("CONFLICT_REVISION")
		}
		reasons := slices.DeleteFunc(slices.Clone(row.DisableReasons), func(s string) bool { return s == reason })
		if !enable {
			reasons = append(reasons, reason)
		}
		status := site.StatusENABLED
		if len(reasons) > 0 {
			status = site.StatusDISABLED
		}
		now := r.nodes().Now()
		row, err = tx.Site.UpdateOneID(row.ID).SetDisableReasons(reasons).SetStatus(status).
			SetRevision(row.Revision + 1).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		pkg, err := tx.Client().UserPackage.Get(ctx, row.UserPackageID)
		if err != nil {
			return err
		}
		if err = r.recordSiteConfig(ctx, tx, pkg, row.ID, "SITE_STATUS", now); err != nil {
			return err
		}
		result, err = r.dto(ctx, tx.Client(), row)
		return err
	})
	return result, err
}

// Delete writes the config outbox and soft-deletes in one transaction; nodes
// drop the site on their next apply. / R-SITE-10
func (r *SiteRepo) Delete(ctx context.Context, ownerScope uint32, id, revision uint64) error {
	return r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := siteRow(ctx, tx.Client(), id, ownerScope, true)
		if err != nil {
			return err
		}
		if row.Revision != revision {
			return biz.SiteError("CONFLICT_REVISION")
		}
		return r.deleteTx(ctx, tx, row)
	})
}

func (r *SiteRepo) deleteTx(ctx context.Context, tx *ent.Tx, row *ent.Site) error {
	now := r.nodes().Now()
	pkg, err := tx.Client().UserPackage.Get(ctx, row.UserPackageID)
	if err != nil {
		return err
	}
	if err = r.recordSiteConfig(ctx, tx, pkg, row.ID, "SITE_DELETED", now); err != nil {
		return err
	}
	if _, err = tx.SiteDomain.Update().Where(sitedomain.SiteIDEQ(row.ID), sitedomain.DeletedAtIsNil()).SetDeletedAt(now).Save(ctx); err != nil {
		return err
	}
	return tx.Site.UpdateOneID(row.ID).SetStatus(site.StatusDISABLED).SetDeletedAt(now).
		SetRevision(row.Revision + 1).SetUpdatedAt(now).Exec(ctx)
}

func (r *SiteRepo) Get(ctx context.Context, ownerScope uint32, id uint64) (*pb.Site, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	row, err := siteRow(ctx, c, id, ownerScope, false)
	if err != nil {
		return nil, err
	}
	return r.dto(ctx, c, row)
}

func (r *SiteRepo) List(ctx context.Context, ownerScope uint32, req *paging.PagingRequest) (*pb.ListSitesResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "user_id", "user_package_id", "group_id", "status", "created_at", "updated_at"}
	scope := listquery.Scope{Portal: "admin"}
	if ownerScope != 0 {
		scope = listquery.Scope{Portal: "user", UserID: uint64(ownerScope)}
	}
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: append([]string{"domain"}, fields...), SortFields: fields,
		UnsignedFields: map[string]int{"id": 64, "user_id": 64, "user_package_id": 64, "group_id": 64}}, scope)
	if err != nil {
		return nil, err
	}
	if err = validateNodeIDFilters(checked); err != nil {
		return nil, err
	}
	c := r.nodes().client
	// 域名在单独的表里：换成命中的网站编号，再和归属、其他条件一起过滤。
	// Domains live in their own table, so the filter becomes a set of site ids.
	err = rewriteListConditions(checked.GetFilterExpr(), func(cond *paging.FilterCondition) error {
		if cond.Field != "domain" {
			return nil
		}
		if cond.Op != paging.Operator_EQ && cond.Op != paging.Operator_CONTAINS {
			return biz.SiteError("INVALID_REQUEST")
		}
		value := strings.ToLower(strings.TrimSpace(cond.GetValue()))
		match := sitedomain.DomainContains(value)
		if cond.Op == paging.Operator_EQ {
			match = sitedomain.DomainEQ(value)
		}
		rows, e := c.SiteDomain.Query().Where(match, sitedomain.DeletedAtIsNil()).All(ctx)
		if e != nil {
			return e
		}
		ids := make([]uint64, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.SiteID)
		}
		nodeIDSetCondition(cond, "id", ids)
		return nil
	})
	if err != nil {
		return nil, err
	}
	q := c.Site.Query().Where(site.DeletedAtIsNil())
	if ownerScope != 0 {
		q.Where(site.UserIDEQ(uint64(ownerScope)))
	}
	repo := crud.NewRepository[ent.SiteQuery, ent.SiteSelect, ent.SiteCreate, ent.SiteCreateBulk, ent.SiteUpdate, ent.SiteUpdateOne, ent.SiteDelete, predicate.Site, pb.Site, ent.Site](mapper.NewCopierMapper[pb.Site, ent.Site]())
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	out := &pb.ListSitesResponse{Total: ret.Total, Items: []*pb.Site{}}
	for _, item := range ret.Items {
		row, err := siteRow(ctx, c, item.GetId(), ownerScope, false)
		if err != nil {
			return nil, err
		}
		d, err := r.dto(ctx, c, row)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, d)
	}
	if err = attachSiteCertificates(ctx, c, out.Items, r.nodes().Now()); err != nil {
		return nil, err
	}
	return out, nil
}

// attachSiteCertificates tells the list what each site's certificate is doing: the bound one, or
// the one-click certificate that has not been bound yet. / R-CERT-04
func attachSiteCertificates(ctx context.Context, c *ent.Client, items []*pb.Site, now time.Time) error {
	if len(items) == 0 {
		return nil
	}
	siteIDs := make([]uint64, 0, len(items))
	certIDs := make([]uint64, 0, len(items))
	for _, item := range items {
		siteIDs = append(siteIDs, item.Id)
		if id := item.GetCertificateId(); id != 0 {
			certIDs = append(certIDs, id)
		}
	}
	rows, err := c.Certificate.Query().
		Where(certificate.Or(certificate.IDIn(certIDs...), certificate.AutoSiteIDIn(siteIDs...))).All(ctx)
	if err != nil {
		return err
	}
	byID := make(map[uint64]*ent.Certificate, len(rows))
	bySite := make(map[uint64]*ent.Certificate, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
		if row.AutoSiteID != 0 {
			bySite[row.AutoSiteID] = row
		}
	}
	for _, item := range items {
		row, bound := byID[item.GetCertificateId()], true
		if row == nil {
			if row, bound = bySite[item.Id], false; row == nil || row.UserID != item.GetUserId() {
				continue
			}
		}
		state := &pb.SiteCertificate{Id: row.ID, Status: certificateStatus(row, now), LastError: row.LastError, Bound: bound}
		if row.NotAfter != nil {
			state.NotAfter = timestamppb.New(*row.NotAfter)
		}
		item.Certificate = state
	}
	return nil
}

// --- Package change / deletion adapters (M5 extension points). / U-037, U-085, R-PKG-13

func (r *SiteRepo) ReferenceTables() []string { return slices.Clone(siteKnownTables) }

func (r *SiteRepo) Usage(ctx context.Context, client *ent.Client, owner, packageID uint64) (biz.PackageChangeResourceUsage, error) {
	return siteUsage(ctx, client, owner, packageID, 0)
}

func (r *SiteRepo) References(ctx context.Context, client *ent.Client, packageID uint64) ([]biz.PackageDeleteReference, error) {
	rows, err := client.Site.Query().Where(site.UserPackageIDEQ(packageID), site.DeletedAtIsNil()).Order(site.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := []biz.PackageDeleteReference{}
	for _, row := range rows {
		domains, err := siteDomains(ctx, client, row.ID)
		if err != nil {
			return nil, err
		}
		name := strconv.FormatUint(row.ID, 10)
		if len(domains) > 0 {
			name = domains[0]
		}
		out = append(out, biz.PackageDeleteReference{Kind: biz.PackageDeleteSite, ID: row.ID, UserID: row.UserID,
			PackageID: row.UserPackageID, Revision: row.Revision, Name: name})
	}
	return out, nil
}

func (r *SiteRepo) DeleteTx(ctx context.Context, tx *ent.Tx, ref biz.PackageDeleteReference, _ uint32) error {
	if ref.Kind != biz.PackageDeleteSite {
		return biz.SiteError("INVALID_REQUEST")
	}
	row, err := siteRow(ctx, tx.Client(), ref.ID, 0, true)
	if err != nil {
		return err
	}
	if row.Revision != ref.Revision || row.UserPackageID != ref.PackageID || row.UserID != ref.UserID {
		return biz.SiteError("CONFLICT_REVISION")
	}
	return r.deleteTx(ctx, tx, row)
}

func ptrValue(p *uint64) uint64 {
	if p == nil {
		return 0
	}
	return *p
}

// siteCCSettings is the stored CC tab, empty when the site has none.
func siteCCSettings(s biz.SiteSettings) biz.SiteCCSettings {
	if s.CC == nil {
		return biz.SiteCCSettings{}
	}
	return *s.CC
}

func siteCCRefs(row *ent.Site) biz.SiteCCRefs {
	return biz.SiteCCRefs{Group: ptrValue(row.CcGroupID), SwitchGroup: ptrValue(row.CcSwitchGroupID)}
}

// checkSiteCC validates the rule groups a site is about to use: each exists, is enabled and is
// the owner's own or a system group; a package without 自定义 CC may only use the built-in
// ones. / R-CC-05, §9.12
func (r *SiteRepo) checkSiteCC(ctx context.Context, tx *ent.Tx, refs biz.SiteCCRefs, pkg *ent.UserPackage, owner uint64) error {
	c := tx.Client()
	var custom *bool
	for _, id := range []uint64{refs.Group, refs.SwitchGroup} {
		if id == 0 {
			continue
		}
		row, err := c.CcRuleGroup.Get(ctx, id)
		if ent.IsNotFound(err) {
			return biz.CCError("GROUP_UNUSABLE")
		}
		if err != nil {
			return err
		}
		if !row.Enabled || (row.UserID != nil && *row.UserID != owner) {
			return biz.CCError("GROUP_UNUSABLE")
		}
		if row.BuiltinCode == nil {
			if custom == nil {
				limits, err := r.packageLimits(ctx, tx, pkg)
				if err != nil {
					return err
				}
				allowed := limits.GetCustomCcAllowed()
				custom = &allowed
			}
			if !*custom {
				return biz.CCError("CUSTOM_NOT_ALLOWED")
			}
		}
	}
	return nil
}

// newCCKey makes the key that signs the site's verification cookies and challenge tokens on
// every node, sealed with the master key. / R-CC-03
func (r *SiteRepo) newCCKey(siteID uint64) (string, error) {
	if r.Keys == nil {
		return "", biz.CCError("INVALID")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return r.Keys.Seal(biz.SiteCCKeyAAD(siteID), []byte(hex.EncodeToString(raw)))
}

// ensureCCKey gives a site that just got its first CC settings a key.
func (r *SiteRepo) ensureCCKey(ctx context.Context, c *ent.Client, row *ent.Site) (*ent.Site, error) {
	if row.CcKeyCiphertext != nil {
		return row, nil
	}
	sealed, err := r.newCCKey(row.ID)
	if err != nil {
		return nil, err
	}
	return c.Site.UpdateOneID(row.ID).SetCcKeyCiphertext(sealed).Save(ctx)
}
