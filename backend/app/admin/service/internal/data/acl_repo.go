package data

import (
	"context"
	"encoding/json"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/acl"
	"cdn-go/app/admin/service/internal/data/ent/aclrule"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/stream"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/resourcelimit"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// AclRepo stores ACLs: a default action and ordered rules (§8.10, §9.13).
//
// Ownership follows CC: a NULL user_id is a system ACL that only administrators
// change and every customer may pick while it is enabled; a customer owns and
// changes only their own. ownerScope 0 is the admin portal. / R-ACL-01, R-ACL-02
type AclRepo struct{ sites *SiteRepo }

func NewAclRepo(sites *SiteRepo) *AclRepo { return &AclRepo{sites: sites} }

func (r *AclRepo) nodes() *NodeRepo { return r.sites.nodes() }

const aclListLimit = 2000

// aclLimits are the caps from 资源配置: ACLs per owner and rules per ACL. / §14
type aclLimits struct{ acls, rules uint64 }

// aclReadLimits reads the ACL caps. The count cap follows the 转发相关数量 rule
// max(minimum, multiplier × base) with the user's live sites or streams,
// whichever is more, as the base (U-093); the rule cap is the single ACL group
// rule cap shared with 四层转发. / R-ACL-03
func aclReadLimits(ctx context.Context, c *ent.Client, owner uint64) (aclLimits, error) {
	layers, _, _, err := scopedLayers(ctx, c, "RESOURCE", "GLOBAL", 0)
	if err != nil {
		return aclLimits{}, err
	}
	values, _, err := resourcelimit.Fields.Resolve(layers...)
	if err != nil {
		return aclLimits{}, err
	}
	flat, err := resourcelimit.Fields.Flatten(values)
	if err != nil {
		return aclLimits{}, err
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
	out := aclLimits{}
	if out.rules, err = num("stream.acl_group_rules", biz.DefaultACLRules); err != nil {
		return out, err
	}
	if owner == 0 {
		return out, nil
	}
	sites, err := c.Site.Query().Where(site.UserIDEQ(owner), site.DeletedAtIsNil()).Count(ctx)
	if err != nil {
		return out, err
	}
	streams, err := c.Stream.Query().Where(stream.UserIDEQ(owner), stream.DeletedAtIsNil()).Count(ctx)
	if err != nil {
		return out, err
	}
	base := uint64(max(sites, streams))
	minimum, err := num("stream.acl_groups.minimum", biz.DefaultRelatedMinimum)
	if err != nil {
		return out, err
	}
	factor, err := num("stream.acl_groups.multiplier", biz.DefaultRelatedFactor)
	if err != nil {
		return out, err
	}
	out.acls = biz.CCRelatedCap(minimum, factor, base)
	return out, nil
}

func aclConstraint(err error) error {
	if err != nil && ent.IsConstraintError(err) {
		return biz.ACLError("NAME_TAKEN")
	}
	return err
}

// aclWritable: the admin portal changes system ACLs; a customer changes their
// own and may only read system ones.
func aclWritable(ownerScope uint32, rowOwner *uint64) error {
	switch {
	case ownerScope == 0 && rowOwner == nil:
		return nil
	case ownerScope != 0 && rowOwner != nil && *rowOwner == uint64(ownerScope):
		return nil
	case ownerScope != 0 && rowOwner == nil:
		return biz.ACLError("SYSTEM_READONLY")
	}
	return biz.ACLError("NOT_FOUND")
}

func aclOwnerFor(ownerScope uint32, requested *uint64) (*uint64, error) {
	if ownerScope == 0 {
		if requested != nil {
			return nil, biz.ACLError("INVALID_REQUEST")
		}
		return nil, nil
	}
	owner := uint64(ownerScope)
	if requested != nil && *requested != owner {
		return nil, biz.ACLError("INVALID_REQUEST")
	}
	return &owner, nil
}

func aclScope(owner uint64, withSystem, customer bool) predicate.Acl {
	switch {
	case owner == 0:
		return acl.UserIDIsNil()
	case withSystem && customer:
		return acl.Or(acl.UserIDEQ(owner), acl.And(acl.UserIDIsNil(), acl.EnabledEQ(true)))
	}
	return acl.UserIDEQ(owner)
}

func aclRulesToPB(rows []*ent.AclRule) []*pb.AclRule {
	out := make([]*pb.AclRule, 0, len(rows))
	for _, row := range rows {
		out = append(out, &pb.AclRule{Conditions: ccConditionsToPB(row.Conditions), Action: string(row.Action)})
	}
	return out
}

func aclDTO(row *ent.Acl, rules []*ent.AclRule, usedBySites uint64) *pb.Acl {
	return &pb.Acl{
		Id: row.ID, UserId: row.UserID, Name: row.Name, DefaultAction: string(row.DefaultAction), Enabled: row.Enabled,
		Remark: row.Remark, Revision: row.Revision, Rules: aclRulesToPB(rules), System: row.UserID == nil, UsedBySites: usedBySites,
		CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
}

func aclRulesOf(ctx context.Context, c *ent.Client, ids ...uint64) (map[uint64][]*ent.AclRule, error) {
	out := map[uint64][]*ent.AclRule{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := c.AclRule.Query().Where(aclrule.ACLIDIn(ids...)).Order(ent.Asc(aclrule.FieldSort), ent.Asc(aclrule.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ACLID] = append(out[row.ACLID], row)
	}
	return out, nil
}

// aclUsage counts the live sites using each ACL. A customer sees only their own
// sites; the admin portal sees all. / R-ACL-02
func aclUsage(ctx context.Context, c *ent.Client, customer uint64) (map[uint64]uint64, error) {
	q := c.Site.Query().Where(site.ACLIDNotNil(), site.DeletedAtIsNil())
	if customer != 0 {
		q.Where(site.UserIDEQ(customer))
	}
	rows, err := q.Select(site.FieldACLID).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uint64]uint64{}
	for _, row := range rows {
		if row.ACLID != nil {
			out[*row.ACLID]++
		}
	}
	return out, nil
}

func (r *AclRepo) List(ctx context.Context, ownerScope uint32, req *pb.ListAclsRequest) (*pb.ListAclsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	owner, withSystem := ccListUser(ownerScope, req.UserId)
	rows, err := c.Acl.Query().Where(aclScope(owner, withSystem, ownerScope != 0)).
		Order(ent.Asc(acl.FieldName), ent.Asc(acl.FieldID)).Limit(aclListLimit).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	rules, err := aclRulesOf(ctx, c, ids...)
	if err != nil {
		return nil, err
	}
	used, err := aclUsage(ctx, c, owner)
	if err != nil {
		return nil, err
	}
	limits, err := aclReadLimits(ctx, c, owner)
	if err != nil {
		return nil, err
	}
	out := &pb.ListAclsResponse{Items: make([]*pb.Acl, 0, len(rows)), Limit: limits.acls, RuleLimit: limits.rules}
	for _, row := range rows {
		out.Items = append(out.Items, aclDTO(row, rules[row.ID], used[row.ID]))
	}
	return out, nil
}

type aclInput struct {
	name, defaultAction, remark string
	enabled                     bool
	rules                       []biz.ACLRuleItem
}

func aclInputOf(d *pb.Acl, ruleLimit uint64) (aclInput, error) {
	var in aclInput
	if d == nil || len(d.GetRemark()) > 255 {
		return in, biz.ACLError("INVALID_REQUEST")
	}
	name, err := biz.ValidCCName(d.GetName())
	if err != nil {
		return in, biz.ACLError("INVALID_NAME")
	}
	if !biz.ValidACLAction(d.GetDefaultAction()) {
		return in, biz.ACLError("INVALID_ACTION")
	}
	items := make([]biz.ACLRuleItem, 0, len(d.GetRules()))
	for _, rule := range d.GetRules() {
		items = append(items, biz.ACLRuleItem{Conditions: ccConditionsFromPB(rule.GetConditions()), Action: rule.GetAction()})
	}
	if in.rules, err = biz.ValidateACLRules(items, ruleLimit); err != nil {
		return in, err
	}
	in.name, in.defaultAction, in.enabled, in.remark = name, d.GetDefaultAction(), d.GetEnabled(), d.GetRemark()
	return in, nil
}

func aclWriteRules(ctx context.Context, tx *ent.Tx, aclID uint64, rules []biz.ACLRuleItem) error {
	creates := make([]*ent.AclRuleCreate, 0, len(rules))
	for i, rule := range rules {
		creates = append(creates, tx.AclRule.Create().SetACLID(aclID).SetConditions(rule.Conditions).
			SetAction(aclrule.Action(rule.Action)).SetSort(i+1))
	}
	return tx.AclRule.CreateBulk(creates...).Exec(ctx)
}

func (r *AclRepo) Create(ctx context.Context, ownerScope uint32, d *pb.Acl) (*pb.Acl, error) {
	var requested *uint64
	if d != nil {
		requested = d.UserId
	}
	owner, err := aclOwnerFor(ownerScope, requested)
	if err != nil {
		return nil, err
	}
	var out *pb.Acl
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		limits, err := aclReadLimits(ctx, tx.Client(), ownerID(owner))
		if err != nil {
			return err
		}
		in, err := aclInputOf(d, limits.rules)
		if err != nil {
			return err
		}
		if owner != nil {
			have, err := tx.Acl.Query().Where(acl.UserIDEQ(*owner)).Count(ctx)
			if err != nil {
				return err
			}
			if uint64(have) >= limits.acls {
				return biz.ACLError("QUOTA_EXCEEDED")
			}
		}
		create := tx.Acl.Create().SetName(in.name).SetDefaultAction(acl.DefaultAction(in.defaultAction)).SetEnabled(in.enabled).SetRemark(in.remark)
		if owner != nil {
			create.SetUserID(*owner)
		}
		row, err := create.Save(ctx)
		if err != nil {
			return aclConstraint(err)
		}
		if err = aclWriteRules(ctx, tx, row.ID, in.rules); err != nil {
			return err
		}
		rules, err := aclRulesOf(ctx, tx.Client(), row.ID)
		if err != nil {
			return err
		}
		out = aclDTO(row, rules[row.ID], 0)
		return nil
	})
	return out, err
}

func (r *AclRepo) Update(ctx context.Context, ownerScope uint32, req *pb.UpdateAclRequest) (*pb.Acl, error) {
	var out *pb.Acl
	err := r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.Acl.Query().Where(acl.IDEQ(req.GetId())).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return biz.ACLError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = aclWritable(ownerScope, row.UserID); err != nil {
			return err
		}
		if req.GetData().GetRevision() != row.Revision {
			return biz.ACLError("CONFLICT_REVISION")
		}
		limits, err := aclReadLimits(ctx, tx.Client(), ownerID(row.UserID))
		if err != nil {
			return err
		}
		in, err := aclInputOf(req.GetData(), limits.rules)
		if err != nil {
			return err
		}
		row, err = row.Update().SetName(in.name).SetDefaultAction(acl.DefaultAction(in.defaultAction)).SetEnabled(in.enabled).
			SetRemark(in.remark).SetRevision(row.Revision + 1).Save(ctx)
		if err != nil {
			return aclConstraint(err)
		}
		if _, err = tx.AclRule.Delete().Where(aclrule.ACLIDEQ(row.ID)).Exec(ctx); err != nil {
			return err
		}
		if err = aclWriteRules(ctx, tx, row.ID, in.rules); err != nil {
			return err
		}
		rules, err := aclRulesOf(ctx, tx.Client(), row.ID)
		if err != nil {
			return err
		}
		users, err := tx.Site.Query().Where(site.ACLIDEQ(row.ID), site.DeletedAtIsNil()).All(ctx)
		if err != nil {
			return err
		}
		if err = r.publishUsers(ctx, tx, users); err != nil {
			return err
		}
		out = aclDTO(row, rules[row.ID], uint64(len(users)))
		return nil
	})
	return out, err
}

// publishUsers records a configuration change for every site using the ACL, so an
// edit reaches the nodes the way a site edit does. / R-SITE-08, R-ACL-01
func (r *AclRepo) publishUsers(ctx context.Context, tx *ent.Tx, users []*ent.Site) error {
	now := r.nodes().Now()
	for _, row := range users {
		pkg, err := tx.UserPackage.Get(ctx, row.UserPackageID)
		if err != nil {
			return err
		}
		if err = r.sites.recordSiteConfig(ctx, tx, pkg, row.ID, "ACL_UPDATED", now); err != nil {
			return err
		}
	}
	return nil
}

// Delete removes an ACL no live site uses. A removed site keeps no claim on it.
// / R-ACL-02
func (r *AclRepo) Delete(ctx context.Context, ownerScope uint32, id uint64) error {
	return r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.Acl.Query().Where(acl.IDEQ(id)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return biz.ACLError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = aclWritable(ownerScope, row.UserID); err != nil {
			return err
		}
		if _, err = tx.Site.Update().Where(site.ACLIDEQ(id), site.DeletedAtNotNil()).ClearACLID().Save(ctx); err != nil {
			return err
		}
		used, err := tx.Site.Query().Where(site.ACLIDEQ(id)).Exist(ctx)
		if err != nil {
			return err
		}
		if used {
			return biz.ACLError("IN_USE")
		}
		return tx.Acl.DeleteOneID(id).Exec(ctx)
	})
}

// checkSiteACL validates an ACL a site is about to use: it exists, is enabled and
// is the owner's own or a system one. 0 means no ACL. / R-ACL-02
func checkSiteACL(ctx context.Context, c *ent.Client, id, owner uint64) error {
	if id == 0 {
		return nil
	}
	row, err := c.Acl.Get(ctx, id)
	if ent.IsNotFound(err) {
		return biz.ACLError("UNUSABLE")
	}
	if err != nil {
		return err
	}
	if !row.Enabled || (row.UserID != nil && *row.UserID != owner) {
		return biz.ACLError("UNUSABLE")
	}
	return nil
}
