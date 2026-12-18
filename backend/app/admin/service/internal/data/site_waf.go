package data

import (
	"context"
	"slices"
	"strconv"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/sitewaflibrary"
	"cdn-go/app/admin/service/internal/data/ent/waflibrary"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/wafcore"
)

// siteWAFSettings is the stored WAF tab, empty when the site has none.
func siteWAFSettings(s biz.SiteSettings) biz.SiteWAFSettings {
	if s.WAF == nil {
		return biz.SiteWAFSettings{}
	}
	return *s.WAF
}

// siteWAFLibraryIDs returns the libraries a site selects, in the order they run.
func siteWAFLibraryIDs(ctx context.Context, c *ent.Client, siteID uint64) ([]uint64, error) {
	rows, err := c.SiteWafLibrary.Query().Where(sitewaflibrary.SiteIDEQ(siteID)).Order(ent.Asc(sitewaflibrary.FieldSort), ent.Asc(sitewaflibrary.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.LibraryID)
	}
	return ids, nil
}

// checkSiteWAF requires the package's WAF permission before the switch is turned on, and refuses
// a library that does not exist or belongs to someone else. A switch that is off needs neither,
// so a site keeps its settings across a package that lost the permission. / R-WAF-02, §9.14
func checkSiteWAF(ctx context.Context, c *ent.Client, pkg *ent.UserPackage, s biz.SiteWAFSettings, ids []uint64, owner uint64) error {
	if s.Enabled {
		snapshot, err := soldPackageBaseSnapshot(pkg)
		if err != nil {
			return err
		}
		if !snapshot.GetWaf() {
			return biz.SiteError(biz.SiteWAFNotAllowed)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := c.WafLibrary.Query().Where(waflibrary.IDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return biz.SiteError("WAF_LIBRARY_UNAVAILABLE")
	}
	for _, row := range rows {
		if row.UserID != nil && *row.UserID != owner {
			return biz.SiteError("WAF_LIBRARY_UNAVAILABLE")
		}
	}
	return nil
}

// writeSiteWAFLibraries replaces the site's library selection.
func writeSiteWAFLibraries(ctx context.Context, tx *ent.Tx, siteID uint64, ids []uint64) error {
	current, err := siteWAFLibraryIDs(ctx, tx.Client(), siteID)
	if err != nil {
		return err
	}
	if slices.Equal(current, ids) {
		return nil
	}
	if _, err = tx.SiteWafLibrary.Delete().Where(sitewaflibrary.SiteIDEQ(siteID)).Exec(ctx); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	builders := make([]*ent.SiteWafLibraryCreate, 0, len(ids))
	for i, id := range ids {
		builders = append(builders, tx.SiteWafLibrary.Create().SetSiteID(siteID).SetLibraryID(id).SetSort(i+1))
	}
	return tx.SiteWafLibrary.CreateBulk(builders...).Exec(ctx)
}

// turnOffPackageSiteWAF switches the WAF off on every site of a package that no longer has the WAF
// permission. Only the master switch goes: the rest of the tab is kept, and giving the permission
// back does not turn the switch on again. / R-WAF-02
func turnOffPackageSiteWAF(ctx context.Context, tx *ent.Tx, packageID uint64, now time.Time) (int, error) {
	rows, err := tx.Site.Query().Where(site.UserPackageIDEQ(packageID), site.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, row := range rows {
		settings, err := siteSettings(row)
		if err != nil {
			return changed, err
		}
		if settings.WAF == nil || !settings.WAF.Enabled {
			continue
		}
		waf := *settings.WAF
		waf.Enabled = false
		settings.WAF = &waf
		raw, err := encodeSettings(settings)
		if err != nil {
			return changed, err
		}
		if err = tx.Site.UpdateOne(row).SetSettings(raw).AddRevision(1).SetUpdatedAt(now).Exec(ctx); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}

// siteWAFPolicy projects a site's WAF tab for the node: nil unless the switch is on and the package
// still allows the WAF. The libraries it selects are read once per snapshot (cache) and returned
// by id for the bundle's `waf_libraries`. / R-WAF-02, §10.5
func siteWAFPolicy(ctx context.Context, c *ent.Client, row *ent.Site, settings biz.SiteSettings, cache map[uint64]*configbundle.WAFLibrary) (*configbundle.WAFPolicy, error) {
	tab := siteWAFSettings(settings)
	if !tab.Enabled {
		return nil, nil
	}
	pkg, err := c.UserPackage.Get(ctx, row.UserPackageID)
	if err != nil {
		return nil, err
	}
	snapshot, err := soldPackageBaseSnapshot(pkg)
	if err != nil {
		return nil, err
	}
	ids, err := siteWAFLibraryIDs(ctx, c, row.ID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, ok := cache[id]; ok {
			continue
		}
		library, err := c.WafLibrary.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		rows, err := wafRowsOf(ctx, c, id)
		if err != nil {
			return nil, err
		}
		out := &configbundle.WAFLibrary{ID: strconv.FormatUint(id, 10), Name: library.Name, Rules: []wafcore.Rule{}}
		for _, rule := range rows {
			if !rule.Enabled {
				continue
			}
			item := wafRuleFromRow(rule)
			item.Enable = nil
			out.Rules = append(out.Rules, item)
		}
		cache[id] = out
	}
	return biz.SiteWAFPolicy(tab, ids, snapshot.GetWaf()), nil
}
