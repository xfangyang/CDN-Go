package data

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/ccfilter"
	"cdn-go/app/admin/service/internal/data/ent/ccmatcher"
	"cdn-go/app/admin/service/internal/data/ent/ccrule"
	"cdn-go/app/admin/service/internal/data/ent/ccrulegroup"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/pkg/ccseed"
	"cdn-go/pkg/crypto"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/resourcelimit"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// CcRepo stores CC matchers, filters and rule groups (§8.10, §9.12).
//
// Ownership: a NULL user_id is a system object that only administrators change
// and every customer may reference while it is enabled; a customer owns and
// changes only their own. The admin portal lists system objects, or one user's
// when asked. ownerScope 0 is the admin portal. / R-CC-01, R-CC-05
type CcRepo struct {
	sites *SiteRepo
	keys  *crypto.Keyring
}

// NewCcRepo needs the keyring to seal URL authentication secrets. / M7-03
func NewCcRepo(sites *SiteRepo, keys *crypto.Keyring) *CcRepo {
	return &CcRepo{sites: sites, keys: keys}
}

func (r *CcRepo) nodes() *NodeRepo { return r.sites.nodes() }

const ccListLimit = 2000

// ccLimits are the per-user caps from 资源配置. / §14
type ccLimits struct {
	matchers, filters, rules, groupRules uint64
}

func ccReadLimits(ctx context.Context, c *ent.Client, owner uint64) (ccLimits, error) {
	layers, _, _, err := scopedLayers(ctx, c, "RESOURCE", "GLOBAL", 0)
	if err != nil {
		return ccLimits{}, err
	}
	values, _, err := resourcelimit.Fields.Resolve(layers...)
	if err != nil {
		return ccLimits{}, err
	}
	flat, err := resourcelimit.Fields.Flatten(values)
	if err != nil {
		return ccLimits{}, err
	}
	num := func(key string, def uint64) (uint64, error) {
		raw, ok := flat[key]
		if !ok {
			return def, nil
		}
		var n uint64
		if err := json.Unmarshal(raw, &n); err != nil {
			return 0, err
		}
		return n, nil
	}
	out := ccLimits{}
	if out.groupRules, err = num("site.cc_group_rules", biz.DefaultCCGroupRules); err != nil {
		return out, err
	}
	if owner == 0 {
		return out, nil
	}
	sites, err := c.Site.Query().Where(site.UserIDEQ(owner), site.DeletedAtIsNil()).Count(ctx)
	if err != nil {
		return out, err
	}
	for _, kind := range []struct {
		name string
		dst  *uint64
	}{{"cc_matcher", &out.matchers}, {"cc_filter", &out.filters}, {"cc_rule", &out.rules}} {
		minimum, err := num("site.related."+kind.name+".minimum", biz.DefaultRelatedMinimum)
		if err != nil {
			return out, err
		}
		factor, err := num("site.related."+kind.name+".multiplier", biz.DefaultRelatedFactor)
		if err != nil {
			return out, err
		}
		*kind.dst = biz.CCRelatedCap(minimum, factor, uint64(sites))
	}
	return out, nil
}

func ccConstraint(err error) error {
	if err != nil && ent.IsConstraintError(err) {
		return biz.CCError("NAME_TAKEN")
	}
	return err
}

// ccWritable checks that the caller may change a row: the admin portal changes
// system rows; a customer changes their own and may only read system rows.
func ccWritable(ownerScope uint32, rowOwner *uint64) error {
	switch {
	case ownerScope == 0 && rowOwner == nil:
		return nil
	case ownerScope != 0 && rowOwner != nil && *rowOwner == uint64(ownerScope):
		return nil
	case ownerScope != 0 && rowOwner == nil:
		return biz.CCError("SYSTEM_READONLY")
	}
	return biz.CCError("NOT_FOUND")
}

// ccOwnerFor is the owner of a new row: nil (system) for the admin portal, the
// caller for a customer.
func ccOwnerFor(ownerScope uint32, requested *uint64) (*uint64, error) {
	if ownerScope == 0 {
		if requested != nil {
			return nil, biz.CCError("INVALID_REQUEST")
		}
		return nil, nil
	}
	owner := uint64(ownerScope)
	if requested != nil && *requested != owner {
		return nil, biz.CCError("INVALID_REQUEST")
	}
	return &owner, nil
}

// ccListUser resolves which owner a list is for: the caller's own plus system
// rows for a customer; system rows, or one user's own, for the admin portal.
func ccListUser(ownerScope uint32, requested *uint64) (owner uint64, withSystem bool) {
	if ownerScope != 0 {
		return uint64(ownerScope), true
	}
	if requested != nil && *requested != 0 {
		return *requested, false
	}
	return 0, true
}

func ccMatcherScope(owner uint64, withSystem bool, customer bool) predicate.CcMatcher {
	switch {
	case owner == 0:
		return ccmatcher.UserIDIsNil()
	case withSystem && customer:
		return ccmatcher.Or(ccmatcher.UserIDEQ(owner), ccmatcher.And(ccmatcher.UserIDIsNil(), ccmatcher.EnabledEQ(true)))
	}
	return ccmatcher.UserIDEQ(owner)
}

func ccFilterScope(owner uint64, withSystem bool, customer bool) predicate.CcFilter {
	switch {
	case owner == 0:
		return ccfilter.UserIDIsNil()
	case withSystem && customer:
		return ccfilter.Or(ccfilter.UserIDEQ(owner), ccfilter.And(ccfilter.UserIDIsNil(), ccfilter.EnabledEQ(true)))
	}
	return ccfilter.UserIDEQ(owner)
}

func ccGroupScope(owner uint64, withSystem bool, customer bool) predicate.CcRuleGroup {
	switch {
	case owner == 0:
		return ccrulegroup.UserIDIsNil()
	case withSystem && customer:
		return ccrulegroup.Or(ccrulegroup.UserIDEQ(owner), ccrulegroup.And(ccrulegroup.UserIDIsNil(), ccrulegroup.EnabledEQ(true), ccrulegroup.VisibleEQ(true)))
	}
	return ccrulegroup.UserIDEQ(owner)
}

// ccUsage counts how many rules use each matcher and filter. A customer sees
// only their own rules' use; the admin portal sees every rule's.
func ccUsage(ctx context.Context, c *ent.Client, customer uint64) (matchers, filters map[uint64]uint64, err error) {
	q := c.CcRule.Query()
	if customer != 0 {
		q.Where(ccrule.HasGroupWith(ccrulegroup.UserIDEQ(customer)))
	}
	rows, err := q.Select(ccrule.FieldMatcherID, ccrule.FieldFilter1ID, ccrule.FieldFilter2ID).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	matchers, filters = map[uint64]uint64{}, map[uint64]uint64{}
	for _, row := range rows {
		matchers[row.MatcherID]++
		filters[row.Filter1ID]++
		if row.Filter2ID != nil {
			filters[*row.Filter2ID]++
		}
	}
	return matchers, filters, nil
}

// ---- matchers ----

func ccConditionsToPB(in []biz.CCCondition) []*pb.CcCondition {
	out := make([]*pb.CcCondition, 0, len(in))
	for _, c := range in {
		out = append(out, &pb.CcCondition{Field: c.Field, Key: c.Key, Op: c.Op, Values: slices.Clone(c.Values)})
	}
	return out
}

func ccConditionsFromPB(in []*pb.CcCondition) []biz.CCCondition {
	out := make([]biz.CCCondition, 0, len(in))
	for _, c := range in {
		out = append(out, biz.CCCondition{Field: c.GetField(), Key: c.GetKey(), Op: c.GetOp(), Values: slices.Clone(c.GetValues())})
	}
	return out
}

func ccMatcherDTO(row *ent.CcMatcher, used uint64) *pb.CcMatcher {
	return &pb.CcMatcher{
		Id: row.ID, UserId: row.UserID, Name: row.Name, Conditions: ccConditionsToPB(row.Conditions),
		Enabled: row.Enabled, Remark: row.Remark, System: row.UserID == nil, UsedByRules: used,
		RequiredCapabilities: biz.CCRequiredCapabilities(row.Conditions),
		CreatedAt:            timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func (r *CcRepo) ListMatchers(ctx context.Context, ownerScope uint32, req *pb.ListCcMatchersRequest) (*pb.ListCcMatchersResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	owner, withSystem := ccListUser(ownerScope, req.UserId)
	rows, err := c.CcMatcher.Query().Where(ccMatcherScope(owner, withSystem, ownerScope != 0)).
		Order(ent.Asc(ccmatcher.FieldName), ent.Asc(ccmatcher.FieldID)).Limit(ccListLimit).All(ctx)
	if err != nil {
		return nil, err
	}
	used, _, err := ccUsage(ctx, c, owner)
	if err != nil {
		return nil, err
	}
	limits, err := ccReadLimits(ctx, c, owner)
	if err != nil {
		return nil, err
	}
	out := &pb.ListCcMatchersResponse{Items: make([]*pb.CcMatcher, 0, len(rows)), Limit: limits.matchers}
	for _, row := range rows {
		out.Items = append(out.Items, ccMatcherDTO(row, used[row.ID]))
	}
	return out, nil
}

func (r *CcRepo) matcherInput(d *pb.CcMatcher) (string, []biz.CCCondition, error) {
	if d == nil || len(d.GetRemark()) > 255 {
		return "", nil, biz.CCError("INVALID_REQUEST")
	}
	name, err := biz.ValidCCName(d.GetName())
	if err != nil {
		return "", nil, err
	}
	conds, err := biz.ValidateCCConditions(ccConditionsFromPB(d.GetConditions()))
	return name, conds, err
}

func (r *CcRepo) CreateMatcher(ctx context.Context, ownerScope uint32, d *pb.CcMatcher) (*pb.CcMatcher, error) {
	name, conds, err := r.matcherInput(d)
	if err != nil {
		return nil, err
	}
	owner, err := ccOwnerFor(ownerScope, d.UserId)
	if err != nil {
		return nil, err
	}
	var out *pb.CcMatcher
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if owner != nil {
			limits, err := ccReadLimits(ctx, tx.Client(), *owner)
			if err != nil {
				return err
			}
			have, err := tx.CcMatcher.Query().Where(ccmatcher.UserIDEQ(*owner)).Count(ctx)
			if err != nil {
				return err
			}
			if uint64(have) >= limits.matchers {
				return biz.CCError("QUOTA_EXCEEDED")
			}
		}
		create := tx.CcMatcher.Create().SetName(name).SetConditions(conds).SetEnabled(d.GetEnabled()).SetRemark(d.GetRemark())
		if owner != nil {
			create.SetUserID(*owner)
		}
		row, err := create.Save(ctx)
		if err != nil {
			return ccConstraint(err)
		}
		out = ccMatcherDTO(row, 0)
		return nil
	})
	return out, err
}

func (r *CcRepo) UpdateMatcher(ctx context.Context, ownerScope uint32, req *pb.UpdateCcMatcherRequest) (*pb.CcMatcher, error) {
	name, conds, err := r.matcherInput(req.GetData())
	if err != nil {
		return nil, err
	}
	var out *pb.CcMatcher
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.CcMatcher.Query().Where(ccmatcher.IDEQ(req.GetId())).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return biz.CCError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = ccWritable(ownerScope, row.UserID); err != nil {
			return err
		}
		row, err = row.Update().SetName(name).SetConditions(conds).SetEnabled(req.GetData().GetEnabled()).SetRemark(req.GetData().GetRemark()).Save(ctx)
		if err != nil {
			return ccConstraint(err)
		}
		used, err := tx.CcRule.Query().Where(ccrule.MatcherIDEQ(row.ID)).Count(ctx)
		if err != nil {
			return err
		}
		if err = r.publishRuleUsers(ctx, tx, ccrule.MatcherIDEQ(row.ID)); err != nil {
			return err
		}
		out = ccMatcherDTO(row, uint64(used))
		return nil
	})
	return out, err
}

// DeleteMatcher deletes a disabled matcher no rule uses. / R-CC-05
func (r *CcRepo) DeleteMatcher(ctx context.Context, ownerScope uint32, id uint64) error {
	return r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.CcMatcher.Query().Where(ccmatcher.IDEQ(id)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return biz.CCError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = ccWritable(ownerScope, row.UserID); err != nil {
			return err
		}
		if row.Enabled {
			return biz.CCError("MUST_DISABLE_FIRST")
		}
		used, err := tx.CcRule.Query().Where(ccrule.MatcherIDEQ(id)).Exist(ctx)
		if err != nil {
			return err
		}
		if used {
			return biz.CCError("IN_USE")
		}
		return tx.CcMatcher.DeleteOneID(id).Exec(ctx)
	})
}

// ---- filters ----

func ccParamsToPB(p biz.CCFilterParams) *pb.CcFilterParams {
	return &pb.CcFilterParams{
		WindowSeconds: uint32(p.WindowSeconds), TotalThreshold: uint32(p.TotalThreshold), UrlThreshold: uint32(p.URLThreshold),
		AllowedFailures: uint32(p.AllowedFailures), Mode: p.Mode, SignParam: p.SignParam, TimeParam: p.TimeParam,
		MaxSkewSeconds: uint32(p.MaxSkewSeconds), MaxUses: uint32(p.MaxUses), IpAuth: p.IPAuth,
	}
}

func ccParamsRaw(p *pb.CcFilterParams) json.RawMessage {
	raw, _ := json.Marshal(biz.CCFilterParams{
		WindowSeconds: int(p.GetWindowSeconds()), TotalThreshold: int(p.GetTotalThreshold()), URLThreshold: int(p.GetUrlThreshold()),
		AllowedFailures: int(p.GetAllowedFailures()), Mode: p.GetMode(), SignParam: p.GetSignParam(), TimeParam: p.GetTimeParam(),
		MaxSkewSeconds: int(p.GetMaxSkewSeconds()), MaxUses: int(p.GetMaxUses()), IPAuth: p.GetIpAuth(),
	})
	return raw
}

func ccFilterDTO(row *ent.CcFilter, used uint64) *pb.CcFilter {
	return &pb.CcFilter{
		HasSecret: row.SecretCiphertext != nil && *row.SecretCiphertext != "",
		Id:        row.ID, UserId: row.UserID, Name: row.Name, Type: row.Type.String(), Params: ccParamsToPB(row.Params),
		Enabled: row.Enabled, Remark: row.Remark, System: row.UserID == nil, UsedByRules: used,
		CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func (r *CcRepo) filterInput(d *pb.CcFilter) (string, biz.CCFilterParams, error) {
	var zero biz.CCFilterParams
	if d == nil || len(d.GetRemark()) > 255 {
		return "", zero, biz.CCError("INVALID_REQUEST")
	}
	name, err := biz.ValidCCName(d.GetName())
	if err != nil {
		return "", zero, err
	}
	checked, err := biz.ValidateCCFilter(d.GetType(), ccParamsRaw(d.GetParams()))
	if err != nil {
		return "", zero, err
	}
	var params biz.CCFilterParams
	if err = json.Unmarshal(checked, &params); err != nil {
		return "", zero, err
	}
	switch secret := d.GetSecret(); {
	case d.GetType() != biz.CCFilterURLAuth && secret != "":
		return "", zero, biz.CCError("SECRET_NOT_ALLOWED")
	case secret != "":
		if err = biz.ValidCCSecret(secret); err != nil {
			return "", zero, err
		}
	}
	return name, params, nil
}

// sealSecret seals a URL authentication secret for one filter row.
func (r *CcRepo) sealSecret(id uint64, secret string) (string, error) {
	if r.keys == nil {
		return "", errors.New("CC_SECRET_KEYS_UNAVAILABLE")
	}
	return r.keys.Seal(biz.CCFilterSecretAAD(id), []byte(secret))
}

func (r *CcRepo) ListFilters(ctx context.Context, ownerScope uint32, req *pb.ListCcFiltersRequest) (*pb.ListCcFiltersResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	owner, withSystem := ccListUser(ownerScope, req.UserId)
	rows, err := c.CcFilter.Query().Where(ccFilterScope(owner, withSystem, ownerScope != 0)).
		Order(ent.Asc(ccfilter.FieldName), ent.Asc(ccfilter.FieldID)).Limit(ccListLimit).All(ctx)
	if err != nil {
		return nil, err
	}
	_, used, err := ccUsage(ctx, c, owner)
	if err != nil {
		return nil, err
	}
	limits, err := ccReadLimits(ctx, c, owner)
	if err != nil {
		return nil, err
	}
	out := &pb.ListCcFiltersResponse{Items: make([]*pb.CcFilter, 0, len(rows)), Limit: limits.filters}
	for _, row := range rows {
		out.Items = append(out.Items, ccFilterDTO(row, used[row.ID]))
	}
	return out, nil
}

func (r *CcRepo) CreateFilter(ctx context.Context, ownerScope uint32, d *pb.CcFilter) (*pb.CcFilter, error) {
	name, params, err := r.filterInput(d)
	if err != nil {
		return nil, err
	}
	if d.GetType() == biz.CCFilterURLAuth && d.GetSecret() == "" {
		return nil, biz.CCError("SECRET_REQUIRED")
	}
	owner, err := ccOwnerFor(ownerScope, d.UserId)
	if err != nil {
		return nil, err
	}
	var out *pb.CcFilter
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if owner != nil {
			limits, err := ccReadLimits(ctx, tx.Client(), *owner)
			if err != nil {
				return err
			}
			have, err := tx.CcFilter.Query().Where(ccfilter.UserIDEQ(*owner)).Count(ctx)
			if err != nil {
				return err
			}
			if uint64(have) >= limits.filters {
				return biz.CCError("QUOTA_EXCEEDED")
			}
		}
		create := tx.CcFilter.Create().SetName(name).SetType(ccfilter.Type(d.GetType())).SetParams(params).SetEnabled(d.GetEnabled()).SetRemark(d.GetRemark())
		if owner != nil {
			create.SetUserID(*owner)
		}
		row, err := create.Save(ctx)
		if err != nil {
			return ccConstraint(err)
		}
		if d.GetSecret() != "" {
			// The AAD names the row, so the secret is sealed once the row has its id.
			sealed, err := r.sealSecret(row.ID, d.GetSecret())
			if err != nil {
				return err
			}
			if row, err = row.Update().SetSecretCiphertext(sealed).Save(ctx); err != nil {
				return err
			}
		}
		out = ccFilterDTO(row, 0)
		return nil
	})
	return out, err
}

func (r *CcRepo) UpdateFilter(ctx context.Context, ownerScope uint32, req *pb.UpdateCcFilterRequest) (*pb.CcFilter, error) {
	name, params, err := r.filterInput(req.GetData())
	if err != nil {
		return nil, err
	}
	var out *pb.CcFilter
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.CcFilter.Query().Where(ccfilter.IDEQ(req.GetId())).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return biz.CCError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = ccWritable(ownerScope, row.UserID); err != nil {
			return err
		}
		if row.Type.String() != req.GetData().GetType() {
			return biz.CCError("FILTER_TYPE_FIXED")
		}
		update := row.Update().SetName(name).SetParams(params).SetEnabled(req.GetData().GetEnabled()).SetRemark(req.GetData().GetRemark())
		if secret := req.GetData().GetSecret(); secret != "" {
			sealed, err := r.sealSecret(row.ID, secret)
			if err != nil {
				return err
			}
			update.SetSecretCiphertext(sealed)
		}
		row, err = update.Save(ctx)
		if err != nil {
			return ccConstraint(err)
		}
		uses := ccrule.Or(ccrule.Filter1IDEQ(row.ID), ccrule.Filter2IDEQ(row.ID))
		used, err := tx.CcRule.Query().Where(uses).Count(ctx)
		if err != nil {
			return err
		}
		if err = r.publishRuleUsers(ctx, tx, uses); err != nil {
			return err
		}
		out = ccFilterDTO(row, uint64(used))
		return nil
	})
	return out, err
}

// DeleteFilter deletes a disabled filter no rule uses. / R-CC-05
func (r *CcRepo) DeleteFilter(ctx context.Context, ownerScope uint32, id uint64) error {
	return r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.CcFilter.Query().Where(ccfilter.IDEQ(id)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return biz.CCError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = ccWritable(ownerScope, row.UserID); err != nil {
			return err
		}
		if row.Enabled {
			return biz.CCError("MUST_DISABLE_FIRST")
		}
		used, err := tx.CcRule.Query().Where(ccrule.Or(ccrule.Filter1IDEQ(id), ccrule.Filter2IDEQ(id))).Exist(ctx)
		if err != nil {
			return err
		}
		if used {
			return biz.CCError("IN_USE")
		}
		return tx.CcFilter.DeleteOneID(id).Exec(ctx)
	})
}

// ---- rule groups ----

func ccRulesDTO(rows []*ent.CcRule) []*pb.CcRule {
	out := make([]*pb.CcRule, 0, len(rows))
	for _, row := range rows {
		rule := &pb.CcRule{Id: row.ID, MatcherId: row.MatcherID, Filter1Id: row.Filter1ID, Action: row.Action.String(), MatchMode: row.MatchMode.String(), Enabled: row.Enabled}
		if row.Filter2ID != nil {
			rule.Filter2Id = *row.Filter2ID
		}
		out = append(out, rule)
	}
	return out
}

// ccGroupSiteUsage counts the live sites that run each group; a customer sees only their own.
func ccGroupSiteUsage(ctx context.Context, c *ent.Client, customer uint64) (map[uint64]uint64, error) {
	q := c.Site.Query().Where(site.DeletedAtIsNil(), site.Or(site.CcGroupIDNotNil(), site.CcSwitchGroupIDNotNil()))
	if customer != 0 {
		q.Where(site.UserIDEQ(customer))
	}
	rows, err := q.Select(site.FieldCcGroupID, site.FieldCcSwitchGroupID).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uint64]uint64{}
	for _, row := range rows {
		if row.CcGroupID != nil {
			out[*row.CcGroupID]++
		}
		if row.CcSwitchGroupID != nil && (row.CcGroupID == nil || *row.CcSwitchGroupID != *row.CcGroupID) {
			out[*row.CcSwitchGroupID]++
		}
	}
	return out, nil
}

func ccGroupDTO(row *ent.CcRuleGroup, rules []*ent.CcRule, usedBySites uint64) *pb.CcRuleGroup {
	return &pb.CcRuleGroup{UsedBySites: usedBySites,
		Id: row.ID, UserId: row.UserID, Name: row.Name, BuiltinCode: row.BuiltinCode, Visible: row.Visible, Enabled: row.Enabled,
		Sort: int32(row.Sort), Remark: row.Remark, Revision: row.Revision, Rules: ccRulesDTO(rules), System: row.UserID == nil,
		CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func ccGroupRules(ctx context.Context, c *ent.Client, groupIDs ...uint64) (map[uint64][]*ent.CcRule, error) {
	rows, err := c.CcRule.Query().Where(ccrule.RuleGroupIDIn(groupIDs...)).Order(ent.Asc(ccrule.FieldSort), ent.Asc(ccrule.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uint64][]*ent.CcRule{}
	for _, row := range rows {
		out[row.RuleGroupID] = append(out[row.RuleGroupID], row)
	}
	return out, nil
}

func (r *CcRepo) ListRuleGroups(ctx context.Context, ownerScope uint32, req *pb.ListCcRuleGroupsRequest) (*pb.ListCcRuleGroupsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	owner, withSystem := ccListUser(ownerScope, req.UserId)
	rows, err := c.CcRuleGroup.Query().Where(ccGroupScope(owner, withSystem, ownerScope != 0)).
		Order(ent.Asc(ccrulegroup.FieldSort), ent.Asc(ccrulegroup.FieldID)).Limit(ccListLimit).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	rules, err := ccGroupRules(ctx, c, ids...)
	if err != nil {
		return nil, err
	}
	limits, err := ccReadLimits(ctx, c, owner)
	if err != nil {
		return nil, err
	}
	usage, err := ccGroupSiteUsage(ctx, c, owner)
	if err != nil {
		return nil, err
	}
	out := &pb.ListCcRuleGroupsResponse{Items: make([]*pb.CcRuleGroup, 0, len(rows)), Limit: limits.rules, RuleLimit: limits.groupRules}
	for _, row := range rows {
		out.Items = append(out.Items, ccGroupDTO(row, rules[row.ID], usage[row.ID]))
	}
	return out, nil
}

type ccGroupInput struct {
	name    string
	rules   []biz.CCRuleItem
	enabled bool
	visible bool
	sort    int
	remark  string
}

func (r *CcRepo) groupInput(d *pb.CcRuleGroup, limit uint64) (ccGroupInput, error) {
	var in ccGroupInput
	if d == nil || len(d.GetRemark()) > 255 || d.GetSort() < -100000 || d.GetSort() > 100000 {
		return in, biz.CCError("INVALID_REQUEST")
	}
	name, err := biz.ValidCCName(d.GetName())
	if err != nil {
		return in, err
	}
	if len(d.GetRules()) == 0 {
		return in, biz.CCError("INVALID_RULE_COUNT")
	}
	if uint64(len(d.GetRules())) > limit {
		return in, biz.CCError("RULE_LIMIT")
	}
	for _, rule := range d.GetRules() {
		item := biz.CCRuleItem{MatcherID: rule.GetMatcherId(), Filter1ID: rule.GetFilter1Id(), Filter2ID: rule.GetFilter2Id(),
			Action: rule.GetAction(), MatchMode: rule.GetMatchMode(), Enabled: rule.GetEnabled()}
		if err = biz.ValidateCCRuleShape(item); err != nil {
			return in, err
		}
		in.rules = append(in.rules, item)
	}
	in.name, in.enabled, in.visible, in.sort, in.remark = name, d.GetEnabled(), d.GetVisible(), int(d.GetSort()), d.GetRemark()
	return in, nil
}

// ccCheckRefs requires every referenced matcher and filter to exist, be
// enabled (unless the group itself is being disabled, so it can be retired
// before its matchers and filters) and be usable by the group's owner: a system
// group uses system objects only; a customer group uses their own and system
// ones. / R-CC-01, R-CC-05
func ccCheckRefs(ctx context.Context, tx *ent.Tx, owner *uint64, rules []biz.CCRuleItem, requireEnabled bool) error {
	matcherIDs, filterIDs := map[uint64]bool{}, map[uint64]bool{}
	for _, rule := range rules {
		matcherIDs[rule.MatcherID] = true
		filterIDs[rule.Filter1ID] = true
		if rule.Filter2ID != 0 {
			filterIDs[rule.Filter2ID] = true
		}
	}
	usable := func(rowOwner *uint64) bool {
		if rowOwner == nil {
			return true
		}
		return owner != nil && *rowOwner == *owner
	}
	matchers, err := tx.CcMatcher.Query().Where(ccmatcher.IDIn(keysOf(matcherIDs)...)).All(ctx)
	if err != nil {
		return err
	}
	if len(matchers) != len(matcherIDs) {
		return biz.CCError("RULE_REFERENCE")
	}
	for _, row := range matchers {
		if (requireEnabled && !row.Enabled) || !usable(row.UserID) {
			return biz.CCError("RULE_REFERENCE")
		}
	}
	filters, err := tx.CcFilter.Query().Where(ccfilter.IDIn(keysOf(filterIDs)...)).All(ctx)
	if err != nil {
		return err
	}
	if len(filters) != len(filterIDs) {
		return biz.CCError("RULE_REFERENCE")
	}
	for _, row := range filters {
		if (requireEnabled && !row.Enabled) || !usable(row.UserID) {
			return biz.CCError("RULE_REFERENCE")
		}
	}
	return nil
}

func keysOf(m map[uint64]bool) []uint64 {
	out := make([]uint64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func ccWriteRules(ctx context.Context, tx *ent.Tx, groupID uint64, rules []biz.CCRuleItem) error {
	creates := make([]*ent.CcRuleCreate, 0, len(rules))
	for i, rule := range rules {
		create := tx.CcRule.Create().SetRuleGroupID(groupID).SetMatcherID(rule.MatcherID).SetFilter1ID(rule.Filter1ID).
			SetAction(ccrule.Action(rule.Action)).SetMatchMode(ccrule.MatchMode(rule.MatchMode)).SetEnabled(rule.Enabled).SetSort(i + 1)
		if rule.Filter2ID != 0 {
			create.SetFilter2ID(rule.Filter2ID)
		}
		creates = append(creates, create)
	}
	return tx.CcRule.CreateBulk(creates...).Exec(ctx)
}

// ccOwnerRuleCount counts the rules in the owner's groups, optionally leaving
// one group out (the one being replaced).
func ccOwnerRuleCount(ctx context.Context, tx *ent.Tx, owner uint64, exceptGroup uint64) (int, error) {
	q := tx.CcRule.Query().Where(ccrule.HasGroupWith(ccrulegroup.UserIDEQ(owner)))
	if exceptGroup != 0 {
		q.Where(ccrule.RuleGroupIDNEQ(exceptGroup))
	}
	return q.Count(ctx)
}

func (r *CcRepo) CreateRuleGroup(ctx context.Context, ownerScope uint32, d *pb.CcRuleGroup) (*pb.CcRuleGroup, error) {
	var requested *uint64
	if d != nil {
		requested = d.UserId
	}
	owner, err := ccOwnerFor(ownerScope, requested)
	if err != nil {
		return nil, err
	}
	var out *pb.CcRuleGroup
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		limits, err := ccReadLimits(ctx, tx.Client(), ownerID(owner))
		if err != nil {
			return err
		}
		in, err := r.groupInput(d, limits.groupRules)
		if err != nil {
			return err
		}
		if owner != nil {
			in.visible = true
			have, err := ccOwnerRuleCount(ctx, tx, *owner, 0)
			if err != nil {
				return err
			}
			if uint64(have+len(in.rules)) > limits.rules {
				return biz.CCError("QUOTA_EXCEEDED")
			}
		}
		if err = ccCheckRefs(ctx, tx, owner, in.rules, in.enabled); err != nil {
			return err
		}
		create := tx.CcRuleGroup.Create().SetName(in.name).SetEnabled(in.enabled).SetVisible(in.visible).SetSort(in.sort).SetRemark(in.remark)
		if owner != nil {
			create.SetUserID(*owner)
		}
		row, err := create.Save(ctx)
		if err != nil {
			return ccConstraint(err)
		}
		if err = ccWriteRules(ctx, tx, row.ID, in.rules); err != nil {
			return err
		}
		rules, err := ccGroupRules(ctx, tx.Client(), row.ID)
		if err != nil {
			return err
		}
		out = ccGroupDTO(row, rules[row.ID], 0)
		return nil
	})
	return out, err
}

func ownerID(owner *uint64) uint64 {
	if owner == nil {
		return 0
	}
	return *owner
}

func (r *CcRepo) UpdateRuleGroup(ctx context.Context, ownerScope uint32, req *pb.UpdateCcRuleGroupRequest) (*pb.CcRuleGroup, error) {
	var out *pb.CcRuleGroup
	err := r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.CcRuleGroup.Query().Where(ccrulegroup.IDEQ(req.GetId())).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return biz.CCError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = ccWritable(ownerScope, row.UserID); err != nil {
			return err
		}
		if req.GetData().GetRevision() != row.Revision {
			return biz.CCError("CONFLICT_REVISION")
		}
		limits, err := ccReadLimits(ctx, tx.Client(), ownerID(row.UserID))
		if err != nil {
			return err
		}
		in, err := r.groupInput(req.GetData(), limits.groupRules)
		if err != nil {
			return err
		}
		if row.UserID != nil {
			in.visible = true
			have, err := ccOwnerRuleCount(ctx, tx, *row.UserID, row.ID)
			if err != nil {
				return err
			}
			if uint64(have+len(in.rules)) > limits.rules {
				return biz.CCError("QUOTA_EXCEEDED")
			}
		}
		if err = ccCheckRefs(ctx, tx, row.UserID, in.rules, in.enabled); err != nil {
			return err
		}
		row, err = row.Update().SetName(in.name).SetEnabled(in.enabled).SetVisible(in.visible).SetSort(in.sort).SetRemark(in.remark).
			SetRevision(row.Revision + 1).Save(ctx)
		if err != nil {
			return ccConstraint(err)
		}
		if _, err = tx.CcRule.Delete().Where(ccrule.RuleGroupIDEQ(row.ID)).Exec(ctx); err != nil {
			return err
		}
		if err = ccWriteRules(ctx, tx, row.ID, in.rules); err != nil {
			return err
		}
		rules, err := ccGroupRules(ctx, tx.Client(), row.ID)
		if err != nil {
			return err
		}
		usage, err := ccGroupSiteUsage(ctx, tx.Client(), 0)
		if err != nil {
			return err
		}
		if err = r.publishGroupUsers(ctx, tx, row.ID); err != nil {
			return err
		}
		out = ccGroupDTO(row, rules[row.ID], usage[row.ID])
		return nil
	})
	return out, err
}

// ccGroupSiteRefs counts the live sites that run a rule group. A removed site keeps no claim
// on it: its reference is cleared first, as the database would refuse the delete otherwise. / R-CC-05
func ccGroupSiteRefs(ctx context.Context, tx *ent.Tx, id uint64) (int, error) {
	if _, err := tx.Site.Update().Where(site.CcGroupIDEQ(id), site.DeletedAtNotNil()).ClearCcGroupID().Save(ctx); err != nil {
		return 0, err
	}
	if _, err := tx.Site.Update().Where(site.CcSwitchGroupIDEQ(id), site.DeletedAtNotNil()).ClearCcSwitchGroupID().Save(ctx); err != nil {
		return 0, err
	}
	return tx.Site.Query().Where(site.Or(site.CcGroupIDEQ(id), site.CcSwitchGroupIDEQ(id))).Count(ctx)
}

// publishRuleUsers republishes the sites of every rule group holding a rule that uses
// the edited matcher or filter. / R-SITE-08, R-CC-05
func (r *CcRepo) publishRuleUsers(ctx context.Context, tx *ent.Tx, uses predicate.CcRule) error {
	rules, err := tx.CcRule.Query().Where(uses).All(ctx)
	if err != nil {
		return err
	}
	groups := make([]uint64, 0, len(rules))
	for _, rule := range rules {
		groups = append(groups, rule.RuleGroupID)
	}
	return r.publishGroupUsers(ctx, tx, groups...)
}

// publishGroupUsers records a configuration change for every site whose default or switch
// rule group is one of groups, so an edit reaches the nodes the way a site edit does.
// / R-SITE-08, R-CC-05
func (r *CcRepo) publishGroupUsers(ctx context.Context, tx *ent.Tx, groups ...uint64) error {
	if len(groups) == 0 {
		return nil
	}
	users, err := tx.Site.Query().Where(site.DeletedAtIsNil(), site.Or(site.CcGroupIDIn(groups...), site.CcSwitchGroupIDIn(groups...))).
		Order(ent.Asc(site.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	now := r.nodes().Now()
	for _, row := range users {
		pkg, err := tx.UserPackage.Get(ctx, row.UserPackageID)
		if err != nil {
			return err
		}
		if err = r.sites.recordSiteConfig(ctx, tx, pkg, row.ID, "CC_UPDATED", now); err != nil {
			return err
		}
	}
	return nil
}

// DeleteRuleGroup deletes a disabled, unused, non-built-in group. / R-CC-05
func (r *CcRepo) DeleteRuleGroup(ctx context.Context, ownerScope uint32, id uint64) error {
	return r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.CcRuleGroup.Query().Where(ccrulegroup.IDEQ(id)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return biz.CCError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = ccWritable(ownerScope, row.UserID); err != nil {
			return err
		}
		if row.BuiltinCode != nil {
			return biz.CCError("BUILTIN_PROTECTED")
		}
		if row.Enabled {
			return biz.CCError("MUST_DISABLE_FIRST")
		}
		refs, err := ccGroupSiteRefs(ctx, tx, id)
		if err != nil {
			return err
		}
		if refs != 0 {
			return biz.CCError("IN_USE")
		}
		return tx.CcRuleGroup.DeleteOneID(id).Exec(ctx)
	})
}

// ---- built-in groups ----

// EnsureBuiltin writes the nine built-in rule groups, with the system matcher
// and filters they use, when a group is missing. A group that exists is never
// touched, so thresholds an administrator changed survive restarts. / §9.12
func (r *CcRepo) EnsureBuiltin(ctx context.Context) (err error) {
	seed, err := ccseed.Builtin()
	if err != nil {
		return err
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	tx, err := r.nodes().client.Tx(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if r.nodes().driver == "postgres" {
		if _, err = tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(493921436752902)); err != nil {
			return err
		}
	}
	matchers, filters := map[string]uint64{}, map[string]uint64{}
	ensureMatcher := func(code string) (uint64, error) {
		if id, ok := matchers[code]; ok {
			return id, nil
		}
		for _, m := range seed.Matchers {
			if m.Code != code {
				continue
			}
			row, err := tx.CcMatcher.Query().Where(ccmatcher.UserIDIsNil(), ccmatcher.NameEQ(m.Name)).Only(ctx)
			if ent.IsNotFound(err) {
				conds := make([]biz.CCCondition, 0, len(m.Conditions))
				for _, c := range m.Conditions {
					conds = append(conds, biz.CCCondition{Field: c.Field, Key: c.Key, Op: c.Op, Values: c.Values})
				}
				if conds, err = biz.ValidateCCConditions(conds); err != nil {
					return 0, err
				}
				row, err = tx.CcMatcher.Create().SetName(m.Name).SetConditions(conds).Save(ctx)
			}
			if err != nil {
				return 0, err
			}
			matchers[code] = row.ID
			return row.ID, nil
		}
		return 0, biz.CCError("INVALID_REQUEST")
	}
	ensureFilter := func(code string) (uint64, error) {
		if id, ok := filters[code]; ok {
			return id, nil
		}
		for _, f := range seed.Filters {
			if f.Code != code {
				continue
			}
			row, err := tx.CcFilter.Query().Where(ccfilter.UserIDIsNil(), ccfilter.NameEQ(f.Name)).Only(ctx)
			if ent.IsNotFound(err) {
				checked, verr := biz.ValidateCCFilter(f.Type, f.Params)
				if verr != nil {
					return 0, verr
				}
				var params biz.CCFilterParams
				if verr = json.Unmarshal(checked, &params); verr != nil {
					return 0, verr
				}
				row, err = tx.CcFilter.Create().SetName(f.Name).SetType(ccfilter.Type(f.Type)).SetParams(params).Save(ctx)
			}
			if err != nil {
				return 0, err
			}
			filters[code] = row.ID
			return row.ID, nil
		}
		return 0, biz.CCError("INVALID_REQUEST")
	}
	for _, g := range seed.Groups {
		exists, err := tx.CcRuleGroup.Query().Where(ccrulegroup.BuiltinCodeEQ(g.Code)).Exist(ctx)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		items := make([]biz.CCRuleItem, 0, len(g.Rules))
		for _, rule := range g.Rules {
			item := biz.CCRuleItem{Action: rule.Action, MatchMode: rule.MatchMode, Enabled: true}
			if item.MatcherID, err = ensureMatcher(rule.Matcher); err != nil {
				return err
			}
			if item.Filter1ID, err = ensureFilter(rule.Filter1); err != nil {
				return err
			}
			if rule.Filter2 != "" {
				if item.Filter2ID, err = ensureFilter(rule.Filter2); err != nil {
					return err
				}
			}
			if err = biz.ValidateCCRuleShape(item); err != nil {
				return err
			}
			items = append(items, item)
		}
		row, err := tx.CcRuleGroup.Create().SetName(g.Name).SetBuiltinCode(g.Code).SetSort(g.Sort).Save(ctx)
		if err != nil {
			return err
		}
		if err = ccWriteRules(ctx, tx, row.ID, items); err != nil {
			return err
		}
	}
	err = tx.Commit()
	committed = err == nil
	return err
}
