package data

import (
	"context"
	"encoding/json"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/sitedefault"
	appViewer "cdn-go/pkg/entgo/viewer"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// 默认设置: templates copied into new sites. USER beats the package's AREA,
// which beats GLOBAL; without any stored template the built-in values apply.
// Editing a template never changes existing sites. / R-SITE-02, §9.9 默认设置

type siteDefaultKey struct {
	scope string
	id    uint64
}

// siteDefaultKeyFor checks the requested scope. Customers (ownerScope != 0)
// only ever reach their own USER template.
func siteDefaultKeyFor(ownerScope uint32, scope pb.SiteDefaultScope, scopeID uint64) (siteDefaultKey, error) {
	if ownerScope != 0 {
		if scope != pb.SiteDefaultScope_SITE_DEFAULT_SCOPE_UNSPECIFIED && scope != pb.SiteDefaultScope_SITE_DEFAULT_SCOPE_USER {
			return siteDefaultKey{}, biz.SiteError("INVALID_REQUEST")
		}
		return siteDefaultKey{"USER", uint64(ownerScope)}, nil
	}
	name, ok := biz.SiteDefaultScopeName(scope)
	if !ok {
		return siteDefaultKey{}, biz.SiteError("INVALID_REQUEST")
	}
	if name == "GLOBAL" {
		return siteDefaultKey{name, 0}, nil
	}
	if scopeID == 0 {
		return siteDefaultKey{}, biz.SiteError("INVALID_REQUEST")
	}
	return siteDefaultKey{name, scopeID}, nil
}

func readSiteDefaultRow(ctx context.Context, c *ent.Client, k siteDefaultKey) (*ent.SiteDefault, error) {
	row, err := c.SiteDefault.Query().Where(sitedefault.ScopeEQ(sitedefault.Scope(k.scope)), sitedefault.ScopeIDEQ(k.id)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

func decodeSiteDefault(row *ent.SiteDefault) (*pb.Site, error) {
	out := &pb.Site{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(row.Settings, out); err != nil {
		return nil, err
	}
	return out, nil
}

// resolveSiteDefaults walks USER, AREA and GLOBAL and returns the first
// stored template, its scope, and the row (nil for the built-in values).
func resolveSiteDefaults(ctx context.Context, c *ent.Client, userID, areaID uint64) (*pb.Site, siteDefaultKey, *ent.SiteDefault, error) {
	keys := []siteDefaultKey{{"USER", userID}}
	if areaID != 0 {
		keys = append(keys, siteDefaultKey{"AREA", areaID})
	}
	keys = append(keys, siteDefaultKey{"GLOBAL", 0})
	for _, k := range keys {
		if k.scope != "GLOBAL" && k.id == 0 {
			continue
		}
		row, err := readSiteDefaultRow(ctx, c, k)
		if err != nil {
			return nil, siteDefaultKey{}, nil, err
		}
		if row != nil {
			tpl, err := decodeSiteDefault(row)
			return tpl, k, row, err
		}
	}
	tpl, err := builtinSiteDefaults(ctx, c)
	return tpl, siteDefaultKey{}, nil, err
}

// builtinSiteDefaults is what a new site gets without any template; its HTTP
// ports come from the resource configuration, as in Create.
func builtinSiteDefaults(ctx context.Context, c *ent.Client) (*pb.Site, error) {
	tpl := biz.BuiltinSiteDefaults()
	policy, err := readSiteResourcePolicy(ctx, c)
	if err != nil {
		return nil, err
	}
	tpl.HttpPorts = tpl.HttpPorts[:0]
	for _, p := range policy.defaultPorts {
		tpl.HttpPorts = append(tpl.HttpPorts, uint32(p))
	}
	return tpl, nil
}

func siteDefaultsDTO(k siteDefaultKey, tpl *pb.Site, row *ent.SiteDefault, stored bool) *pb.SiteDefaults {
	out := &pb.SiteDefaults{Scope: biz.SiteDefaultScopeValue(k.scope), ScopeId: k.id, Template: tpl, Stored: stored}
	if row != nil {
		out.UpdatedAt = timestamppb.New(row.UpdatedAt)
	}
	return out
}

// packageArea is the area of the package plan behind a user package.
func packageArea(ctx context.Context, c *ent.Client, pkg *ent.UserPackage) (uint64, error) {
	plan, err := c.PackagePlan.Get(ctx, pkg.PlanID)
	if err != nil {
		return 0, err
	}
	return plan.AreaID, nil
}

// GetDefaults returns the template stored at one scope. When none is stored
// it returns what that scope currently inherits, with stored=false.
func (r *SiteRepo) GetDefaults(ctx context.Context, ownerScope uint32, q *pb.GetSiteDefaultsRequest) (*pb.SiteDefaults, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	k, err := siteDefaultKeyFor(ownerScope, q.GetScope(), q.GetScopeId())
	if err != nil {
		return nil, err
	}
	c := r.nodes().client
	row, err := readSiteDefaultRow(ctx, c, k)
	if err != nil {
		return nil, err
	}
	if row != nil {
		tpl, err := decodeSiteDefault(row)
		if err != nil {
			return nil, err
		}
		return siteDefaultsDTO(k, tpl, row, true), nil
	}
	var tpl *pb.Site
	// A scope without a template shows what it inherits: GLOBAL the built-in
	// values, AREA and USER the global fallback (a user may hold packages in
	// several areas).
	if k.scope == "GLOBAL" {
		tpl, err = builtinSiteDefaults(ctx, c)
	} else {
		tpl, _, _, err = resolveSiteDefaults(ctx, c, 0, 0)
	}
	if err != nil {
		return nil, err
	}
	return siteDefaultsDTO(k, tpl, nil, false), nil
}

// UpdateDefaults validates and stores a template at one scope.
func (r *SiteRepo) UpdateDefaults(ctx context.Context, ownerScope uint32, q *pb.UpdateSiteDefaultsRequest) (*pb.SiteDefaults, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	in := q.GetDefaults()
	if in == nil {
		return nil, biz.SiteError("INVALID_REQUEST")
	}
	k, err := siteDefaultKeyFor(ownerScope, in.GetScope(), in.GetScopeId())
	if err != nil {
		return nil, err
	}
	c := r.nodes().client
	if err = checkSiteDefaultTarget(ctx, c, k); err != nil {
		return nil, err
	}
	policy, err := readSiteResourcePolicy(ctx, c)
	if err != nil {
		return nil, err
	}
	tpl, err := biz.NormalizeSiteDefaults(in.GetTemplate(), policy.allowed)
	if err != nil {
		return nil, err
	}
	raw, err := protojson.Marshal(tpl)
	if err != nil {
		return nil, err
	}
	now := r.nodes().Now()
	err = c.SiteDefault.Create().SetScope(sitedefault.Scope(k.scope)).SetScopeID(k.id).SetSettings(json.RawMessage(raw)).
		SetCreatedAt(now).SetUpdatedAt(now).
		OnConflictColumns(sitedefault.FieldScope, sitedefault.FieldScopeID).
		Update(func(u *ent.SiteDefaultUpsert) { u.SetSettings(json.RawMessage(raw)).SetUpdatedAt(now) }).Exec(ctx)
	if err != nil {
		return nil, err
	}
	return r.GetDefaults(ctx, ownerScope, &pb.GetSiteDefaultsRequest{Scope: in.GetScope(), ScopeId: in.GetScopeId()})
}

// DeleteDefaults removes the template at one scope; new sites then inherit
// the next wider scope.
func (r *SiteRepo) DeleteDefaults(ctx context.Context, ownerScope uint32, q *pb.GetSiteDefaultsRequest) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	k, err := siteDefaultKeyFor(ownerScope, q.GetScope(), q.GetScopeId())
	if err != nil {
		return err
	}
	_, err = r.nodes().client.SiteDefault.Delete().Where(sitedefault.ScopeEQ(sitedefault.Scope(k.scope)), sitedefault.ScopeIDEQ(k.id)).Exec(ctx)
	return err
}

// ResolveDefaults returns the template a new site in this user package would
// copy; the site editor pre-fills a new site with it.
func (r *SiteRepo) ResolveDefaults(ctx context.Context, ownerScope uint32, userPackageID uint64) (*pb.SiteDefaults, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	pkg, err := readUserPackage(ctx, c, userPackageID, ownerScope)
	if err != nil {
		return nil, err
	}
	if ownerScope != 0 && pkg.UserID != uint64(ownerScope) {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	area, err := packageArea(ctx, c, pkg)
	if err != nil {
		return nil, err
	}
	tpl, k, row, err := resolveSiteDefaults(ctx, c, pkg.UserID, area)
	if err != nil {
		return nil, err
	}
	if snapshot, e := soldPackageBaseSnapshot(pkg); e == nil && !snapshot.GetWebsocket() && tpl.GetAdvanced() != nil {
		tpl.Advanced.Websocket = false
	}
	return siteDefaultsDTO(k, tpl, row, row != nil), nil
}

// withSiteDefaults fills the fields a create request leaves unset from the
// resolved template. An unreadable package is left for Create to report.
func (r *SiteRepo) withSiteDefaults(ctx context.Context, owner uint32, d *pb.Site) (*pb.Site, error) {
	c := r.nodes().client
	pkg, err := readUserPackage(ctx, c, d.GetUserPackageId(), owner)
	if err != nil || pkg.UserID != uint64(owner) {
		return d, nil //nolint:nilerr // Create reports the package error in order.
	}
	area, err := packageArea(ctx, c, pkg)
	if err != nil {
		return nil, err
	}
	tpl, _, row, err := resolveSiteDefaults(ctx, c, pkg.UserID, area)
	if err != nil || row == nil {
		// Without a stored template Create keeps its own defaults, including
		// the resource configuration's default ports.
		return d, err
	}
	websocket := false
	if snapshot, e := soldPackageBaseSnapshot(pkg); e == nil {
		websocket = snapshot.GetWebsocket()
	}
	return biz.ApplySiteDefaults(d, tpl, websocket), nil
}

// checkSiteDefaultTarget requires the area or user behind a scope to exist.
func checkSiteDefaultTarget(ctx context.Context, c *ent.Client, k siteDefaultKey) error {
	var exists bool
	var err error
	switch k.scope {
	case "GLOBAL":
		return nil
	case "AREA":
		_, err = c.Area.Get(ctx, k.id)
		exists = err == nil
		if ent.IsNotFound(err) {
			err = nil
		}
	case "USER":
		exists, err = c.CustomerProfile.Query().Where(customerprofile.UserIDEQ(k.id)).Exist(ctx)
	}
	if err != nil {
		return err
	}
	if !exists {
		return biz.SiteError("INVALID_REQUEST")
	}
	return nil
}
