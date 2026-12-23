package data

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/crypto"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// SiteSnapshotSource projects live websites into the node's signed bundle.
// It runs inside the configuration snapshot fence and only reads. / M6-slice S3, R-SITE-08.
type SiteSnapshotSource struct {
	Packages *UserPackageRepo
	// Certificates opens bound certificate material; nil serves HTTP only.
	Certificates *CertificateRepo
	// TrustedCAPEM verifies HTTPS origins. Empty means sites that need it are
	// skipped rather than invalidating the whole node bundle.
	TrustedCAPEM string
	// Keys opens each site's CC cookie key and the URL_AUTH secrets of its rules; without it
	// sites run with ACL only. / M7-05
	Keys *crypto.Keyring
}

// siteBundlePolicy maps a stored site to the runtime policy. ok=false means the
// site has nothing to listen on yet (for example HTTPS only, no certificate).
// Default (spec silent until S6): HTTPS ports only once a certificate is bound.
func siteBundlePolicy(row *ent.Site, hosts []string, settings biz.SiteSettings) (configbundle.HTTPSitePolicy, bool) {
	httpPorts, httpsPorts := []int{}, []int{}
	if row.HTTPEnabled {
		httpPorts = slices.Clone(row.HTTPPorts)
	}
	certificate := ""
	if row.HTTPSEnabled && row.CertificateID != 0 {
		httpsPorts = slices.Clone(row.HTTPSPorts)
		certificate = strconv.FormatUint(row.CertificateID, 10)
	}
	if len(hosts) == 0 || len(httpPorts)+len(httpsPorts) == 0 {
		return configbundle.HTTPSitePolicy{}, false
	}
	// OFFLINE servers are kept in settings but never reach the node. / M6-slice S4
	address, servers := "", []configbundle.OriginServer{}
	for _, server := range settings.Origin.Servers {
		if server.Role == "OFFLINE" {
			continue
		}
		if server.Role == "ONLINE" && address == "" {
			address = server.Address
		}
		servers = append(servers, configbundle.OriginServer{Address: server.Address, Weight: int(server.Weight), Backup: server.Role == "BACKUP"})
	}
	if address == "" {
		return configbundle.HTTPSitePolicy{}, false
	}
	// Primary first, then backups, in stored order; Address names the first primary.
	slices.SortStableFunc(servers, func(a, b configbundle.OriginServer) int {
		if a.Backup == b.Backup {
			return 0
		}
		if a.Backup {
			return 1
		}
		return -1
	})
	reasons := slices.Clone(row.DisableReasons)
	if reasons == nil {
		reasons = []string{}
	}
	if row.Status == site.StatusDISABLED && len(reasons) == 0 {
		reasons = []string{"USER"}
	}
	// Stored rules already passed the bundle validator; copy so callers own them. / M6-slice S5
	rules := []configbundle.CacheRule{}
	for _, r := range settings.Cache {
		r.Bypass = append([]configbundle.CacheBypass{}, r.Bypass...)
		rules = append(rules, r)
	}
	l2 := ""
	if row.L2ConfigID != 0 {
		l2 = strconv.FormatUint(row.L2ConfigID, 10)
	}
	o := settings.Origin
	return configbundle.HTTPSitePolicy{
		SitePolicy: configbundle.SitePolicy{
			ID: strconv.FormatUint(row.ID, 10), UserID: strconv.FormatUint(row.UserID, 10),
			UserPackageID: strconv.FormatUint(row.UserPackageID, 10), Hosts: slices.Clone(hosts),
			HTTPPorts: httpPorts, HTTPSPorts: httpsPorts, DisableReasons: reasons,
			LogOptions: siteLogOptions(settings),
		},
		Origin: configbundle.OriginPolicy{Address: address, Protocol: o.Protocol, HTTPPort: o.HTTPPort,
			HTTPSPort: o.HTTPSPort, HostMode: o.HostMode, FixedHost: o.FixedHost,
			Servers: servers, LoadMethod: o.LoadMethod, HealthCheck: o.HealthCheck,
			ConnectTimeout: o.ConnectTimeout, ReadTimeout: o.ReadTimeout, Keepalive: o.Keepalive, SSLProtocols: o.SSLProtocols},
		Cache:         configbundle.CachePolicy{Rules: rules},
		L2ConfigID:    l2,
		CertificateID: certificate,
		HTTPS:         siteHTTPSOptions(settings, certificate != ""),
		Advanced:      siteAdvancedOptions(settings),
	}, true
}

// siteLogOptions projects the 访问日志 switches. / M6-03 A3, §9.9 访问日志
func siteLogOptions(settings biz.SiteSettings) configbundle.LogOptions {
	if settings.Log == nil {
		return configbundle.LogOptions{RequestBodyLimitKiB: 4}
	}
	return *settings.Log
}

// siteAdvancedOptions omits the 高级设置 block when nothing is set, so sites
// without it keep S6 bytes and capabilities. / M6-03 R2
func siteAdvancedOptions(settings biz.SiteSettings) *configbundle.AdvancedOptions {
	a := advancedSettings(settings)
	if biz.SiteAdvancedIsEmpty(a) {
		return nil
	}
	return &a
}

func siteHTTPSOptions(settings biz.SiteSettings, https bool) *configbundle.HTTPSOptions {
	if !https {
		return nil
	}
	h := httpsSettings(settings)
	protocols, ciphers := h.SiteTLSOptions()
	return &configbundle.HTTPSOptions{ForceHTTPS: h.ForceHTTPS, RedirectPort: h.RedirectPort, HSTS: h.HSTS, HTTP2: h.HTTP2, HTTP3: h.HTTP3,
		SSLProtocols: protocols, SSLCiphers: ciphers, OCSPStapling: h.OCSPStapling}
}

// dropHTTPS serves a site over HTTP only when its certificate cannot be sent.
func dropHTTPS(p *configbundle.HTTPSitePolicy) bool {
	p.HTTPSPorts, p.CertificateID, p.HTTPS = []int{}, "", nil
	return len(p.HTTPPorts) > 0
}

// needsTrustedCA mirrors the bundle's TLS_TRUST_REQUIRED rule.
func needsTrustedCA(p configbundle.HTTPSitePolicy) bool {
	follow := p.Origin.Protocol == "FOLLOW_SCHEME" || p.Origin.Protocol == "FOLLOW_SCHEME_PORT"
	return p.Origin.Protocol == "HTTPS" || len(p.HTTPSPorts) > 0 && (p.L2ConfigID != "" || follow)
}

func (s SiteSnapshotSource) Snapshot(ctx context.Context, c *ent.Client, b *configbundle.Bundle) ([]string, error) {
	nodeID, err := agentproto.ParseID(b.Node.ID)
	if err != nil {
		return nil, err
	}
	rows, err := c.Site.Query().Where(site.DeletedAtIsNil()).Order(site.ByID()).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	now := s.Packages.dns.Nodes.Now()
	var placed [][]byte
	certs := map[uint64][]byte{}
	usedCerts := []uint64{}
	required := []string{}
	libraryCache, usedLibraries := map[uint64]*configbundle.WAFLibrary{}, map[uint64]bool{}
	for _, row := range rows {
		hosts, err := siteDomains(ctx, c, row.ID)
		if err != nil {
			return nil, err
		}
		settings, err := siteSettings(row)
		if err != nil {
			return nil, err
		}
		policy, ok := siteBundlePolicy(row, hosts, settings)
		// §9.4: entry nodes point at the site's pool; pool nodes serve the site and point nowhere.
		var pkg *ent.UserPackage
		inPool := false
		if ok {
			pkg, err = readUserPackage(ctx, c, row.UserPackageID, uint32(row.UserID))
			if kerrors.Reason(err) == "USER_PACKAGE_NOT_FOUND" {
				continue // A dangling package must not stop the node's other sites.
			}
			if err != nil {
				return nil, err
			}
			pool, members, err := siteL2(ctx, c, pkg, row.L2ConfigID)
			if err != nil {
				return nil, err
			}
			policy.L2ConfigID = ""
			if b.Node.Type == "L2" {
				inPool = slices.Contains(members, nodeID)
			} else if pool != 0 {
				policy.L2ConfigID = strconv.FormatUint(pool, 10)
			}
		}
		if ok && row.ACLID != nil {
			if policy.ACL, err = siteACLPolicy(ctx, c, *row.ACLID); err != nil {
				return nil, err
			}
		}
		if ok {
			if policy.WAF, err = siteWAFPolicy(ctx, c, row, settings, libraryCache); err != nil {
				return nil, err
			}
		}
		var siteRequired []string
		if ok && row.CcGroupID != nil {
			cc, caps, err := s.siteCCPolicy(ctx, c, row, settings)
			if err != nil {
				return nil, err
			}
			policy.CC = cc
			if cc != nil {
				siteRequired = caps
			}
		}
		if ok && policy.CertificateID != "" {
			id := row.CertificateID
			if _, seen := certs[id]; !seen && s.Certificates != nil {
				certPEM, keyPEM, err := s.Certificates.ServingMaterial(ctx, c, id)
				switch {
				case kerrors.Reason(err) == "CERTIFICATE_NOT_FOUND":
				case err != nil:
					return nil, err
				default:
					raw, err := json.Marshal(configbundle.CertificatePolicy{ID: policy.CertificateID, CertificatePEM: certPEM, PrivateKeyPEM: keyPEM})
					if err != nil {
						return nil, err
					}
					certs[id] = raw
				}
			}
			if _, have := certs[id]; !have {
				ok = dropHTTPS(&policy)
			}
		}
		if !ok || (s.TrustedCAPEM == "" && needsTrustedCA(policy)) {
			continue
		}
		if policy.L2ConfigID != "" && (b.Node.Type != "L1" || b.L2 == nil || !slices.ContainsFunc(b.L2.Configs,
			func(v configbundle.L2Config) bool { return v.ID == policy.L2ConfigID })) {
			continue
		}
		on := inPool
		if inPool {
			policy.DisableReasons = biz.PackageResourceReasons(policy.DisableReasons, packageEffectiveReasons(pkg, now))
		} else {
			on, err = s.Packages.ProjectPackageHTTPSite(ctx, c, nodeID, &policy, now)
			if kerrors.Reason(err) == "USER_PACKAGE_NOT_FOUND" {
				continue
			}
			if err != nil {
				return nil, err
			}
		}
		if !on {
			continue
		}
		if b.Node.Type == "L2" {
			policy.PackageConnectionLimit = 0 // Visitor connections are limited at the entry node.
		}
		raw, err := json.Marshal(policy)
		if err != nil {
			return nil, err
		}
		placed = append(placed, raw)
		required = append(required, siteRequired...)
		if policy.WAF != nil {
			for _, id := range policy.WAF.Libraries {
				n, _ := strconv.ParseUint(id, 10, 64)
				usedLibraries[n] = true
			}
		}
		if policy.CertificateID != "" && !slices.Contains(usedCerts, row.CertificateID) {
			usedCerts = append(usedCerts, row.CertificateID)
		}
	}
	if len(placed) == 0 {
		return nil, nil
	}
	if err = ensureL2NodePolicy(ctx, c, b); err != nil {
		return nil, err
	}
	if b.Node.L2Policy.TrustedCAPEM == "" {
		b.Node.L2Policy.TrustedCAPEM = s.TrustedCAPEM
	}
	for _, raw := range placed {
		b.Sites = append(b.Sites, raw)
	}
	libraryIDs := make([]uint64, 0, len(usedLibraries))
	for id := range usedLibraries {
		libraryIDs = append(libraryIDs, id)
	}
	slices.Sort(libraryIDs)
	for _, id := range libraryIDs {
		raw, err := json.Marshal(libraryCache[id])
		if err != nil {
			return nil, err
		}
		b.WAFLibraries = append(b.WAFLibraries, raw)
	}
	slices.Sort(usedCerts)
	for _, id := range usedCerts {
		b.Certificates = append(b.Certificates, certs[id])
	}
	return required, nil // The snapshot path adds the capabilities it derives itself.
}

var _ ConfigSnapshotSource = SiteSnapshotSource{}
