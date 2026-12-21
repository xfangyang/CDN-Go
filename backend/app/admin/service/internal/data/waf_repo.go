package data

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/sitewaflibrary"
	"cdn-go/app/admin/service/internal/data/ent/waflibrary"
	"cdn-go/app/admin/service/internal/data/ent/wafrule"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/netutil"
	"cdn-go/pkg/wafseed"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// WafRepo stores WAF rule libraries (§8.10, §9.14).
//
// Ownership follows CC and ACL: a NULL user_id is a global library that only administrators change
// and every customer may select; a customer owns and changes only their own. Only global libraries
// subscribe to an address. The preset library "已知漏洞防护" is global and read-only: the release
// ships its rules. ownerScope 0 is the admin portal. / R-WAF-01, R-WAF-03
type WafRepo struct {
	node *NodeRepo
	// Fetch reads a subscription document; nil uses the SSRF-safe fetcher.
	Fetch func(ctx context.Context, url string, max int64) ([]byte, error)
}

func NewWafRepo(node *NodeRepo) *WafRepo { return &WafRepo{node: node} }

const (
	wafListLimit = 2000
	wafBulk      = 500
	// A failed subscription is tried again after this long at the latest; a claim holds the library this long.
	wafRetryMax   = 30 * time.Minute
	wafClaimHold  = 10 * time.Minute
	wafSweepBatch = 20
	wafErrorMax   = 500
)

func (r *WafRepo) fetch(ctx context.Context, url string) ([]byte, error) {
	if r.Fetch != nil {
		return r.Fetch(ctx, url, biz.WAFSubscriptionMaxBytes)
	}
	return netutil.SafeFetcher{}.Get(ctx, url, biz.WAFSubscriptionMaxBytes)
}

func wafWritable(ownerScope uint32, row *ent.WafLibrary) error {
	if row.BuiltinCode != "" {
		return biz.WAFError("BUILTIN_READONLY")
	}
	switch {
	case ownerScope == 0 && row.UserID == nil:
		return nil
	case ownerScope != 0 && row.UserID != nil && *row.UserID == uint64(ownerScope):
		return nil
	case ownerScope != 0 && row.UserID == nil:
		return biz.WAFError("SYSTEM_READONLY")
	}
	return biz.WAFError("NOT_FOUND")
}

// wafVisible: the admin portal sees global libraries (and, with user_id, one customer's); a customer
// sees their own and the global ones.
func wafVisible(ownerScope uint32, row *ent.WafLibrary) bool {
	if ownerScope == 0 {
		return true
	}
	return row.UserID == nil || *row.UserID == uint64(ownerScope)
}

func wafScope(owner uint64, withSystem, customer bool) predicate.WafLibrary {
	switch {
	case owner == 0:
		return waflibrary.UserIDIsNil()
	case withSystem && customer:
		return waflibrary.Or(waflibrary.UserIDEQ(owner), waflibrary.UserIDIsNil())
	}
	return waflibrary.UserIDEQ(owner)
}

func wafConstraint(err error) error {
	if err != nil && ent.IsConstraintError(err) {
		return biz.WAFError("NAME_TAKEN")
	}
	return err
}

func wafRuleFromRow(row *ent.WafRule) biz.WAFRule {
	enabled := row.Enabled
	return biz.WAFRule{ID: row.ExternalID, Name: row.Name, Enable: &enabled, Action: biz.WAFActionWire(string(row.Action)),
		ActionConfig: row.ActionConfig, MatcherGroups: row.MatcherGroups}
}

func wafRulesToPB(rows []*ent.WafRule) []*pb.WafRule {
	out := make([]*pb.WafRule, 0, len(rows))
	for _, row := range rows {
		rule := wafRuleFromRow(row)
		item := &pb.WafRule{Id: rule.ID, Name: rule.Name, Enable: row.Enabled, Action: rule.Action, Source: string(row.Source),
			ActionConfig: &pb.WafActionConfig{Status: uint32(rule.ActionConfig.Status), Location: rule.ActionConfig.Location}}
		for _, g := range rule.MatcherGroups {
			group := &pb.WafGroup{}
			for _, c := range g.Matcher {
				group.Matcher = append(group.Matcher, &pb.WafCondition{Field: c.Field, Key: c.Key, Op: c.Op, Value: slices.Clone(c.Value),
					Transform: slices.Clone(c.Transform)})
			}
			item.MatcherGroups = append(item.MatcherGroups, group)
		}
		out = append(out, item)
	}
	return out
}

func wafRulesFromPB(in []*pb.WafRule) []biz.WAFRule {
	out := make([]biz.WAFRule, 0, len(in))
	for _, item := range in {
		enable := item.GetEnable()
		rule := biz.WAFRule{ID: item.GetId(), Name: item.GetName(), Enable: &enable, Action: item.GetAction(),
			ActionConfig: biz.WAFActionConfig{Status: int(item.GetActionConfig().GetStatus()), Location: item.GetActionConfig().GetLocation()}}
		for _, g := range item.GetMatcherGroups() {
			group := biz.WAFGroup{}
			for _, c := range g.GetMatcher() {
				group.Matcher = append(group.Matcher, biz.WAFCondition{Field: c.GetField(), Key: c.GetKey(), Op: c.GetOp(),
					Value: slices.Clone(c.GetValue()), Transform: slices.Clone(c.GetTransform())})
			}
			rule.MatcherGroups = append(rule.MatcherGroups, group)
		}
		out = append(out, rule)
	}
	return out
}

func wafDTO(row *ent.WafLibrary, rules []*ent.WafRule, count int, ownerScope uint32) *pb.WafLibrary {
	out := &pb.WafLibrary{
		Id: row.ID, UserId: row.UserID, Name: row.Name, Remark: row.Remark, Scope: string(row.Scope),
		SubscriptionUrl: row.SubscriptionURL, SubscriptionIntervalMinutes: row.SubscriptionIntervalMinutes,
		LastSyncError: row.LastSyncError, BuiltinCode: row.BuiltinCode, Revision: row.Revision, RuleCount: uint32(count),
		System: row.UserID == nil, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt),
	}
	if rules != nil {
		out.Rules = wafRulesToPB(rules)
		out.RuleCount = uint32(len(rules))
	}
	if row.LastSyncedAt != nil {
		out.LastSyncedAt = timestamppb.New(*row.LastSyncedAt)
	}
	if ownerScope != 0 {
		// An address may carry a key: a customer sees that a library subscribes, not where.
		if out.SubscriptionUrl != "" {
			out.SubscriptionUrl = "(已订阅)"
		}
		out.LastSyncError = ""
	}
	return out
}

func wafRowsOf(ctx context.Context, c *ent.Client, id uint64) ([]*ent.WafRule, error) {
	return c.WafRule.Query().Where(wafrule.LibraryIDEQ(id)).Order(ent.Asc(wafrule.FieldSort), ent.Asc(wafrule.FieldID)).All(ctx)
}

func wafCounts(ctx context.Context, c *ent.Client, ids []uint64) (map[uint64]int, error) {
	out := map[uint64]int{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		LibraryID uint64 `json:"library_id"`
		Count     int    `json:"count"`
	}
	err := c.WafRule.Query().Where(wafrule.LibraryIDIn(ids...)).GroupBy(wafrule.FieldLibraryID).
		Aggregate(ent.Count()).Scan(ctx, &rows)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.LibraryID] = row.Count
	}
	return out, nil
}

func (r *WafRepo) List(ctx context.Context, ownerScope uint32, req *pb.ListWafLibrariesRequest) (*pb.ListWafLibrariesResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.node.client
	owner, withSystem := ccListUser(ownerScope, req.UserId)
	rows, err := c.WafLibrary.Query().Where(wafScope(owner, withSystem, ownerScope != 0)).
		Order(ent.Asc(waflibrary.FieldName), ent.Asc(waflibrary.FieldID)).Limit(wafListLimit).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	counts, err := wafCounts(ctx, c, ids)
	if err != nil {
		return nil, err
	}
	out := &pb.ListWafLibrariesResponse{Items: make([]*pb.WafLibrary, 0, len(rows)), ManualRuleLimit: biz.WAFManualRuleLimit,
		SubscriptionRuleLimit: biz.WAFSubscriptionRuleLimit}
	if owner != 0 {
		out.Limit = biz.WAFMaxLibraries
	}
	used, err := r.usedCounts(ctx, c, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		item := wafDTO(row, nil, counts[row.ID], ownerScope)
		item.UsedBySites = used[row.ID]
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (r *WafRepo) Get(ctx context.Context, ownerScope uint32, id uint64) (*pb.WafLibrary, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	row, err := r.node.client.WafLibrary.Get(ctx, id)
	if ent.IsNotFound(err) || (err == nil && !wafVisible(ownerScope, row)) {
		return nil, biz.WAFError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	rules, err := wafRowsOf(ctx, r.node.client, id)
	if err != nil {
		return nil, err
	}
	out := wafDTO(row, rules, len(rules), ownerScope)
	used, err := r.usedBySites(ctx, r.node.client, id)
	if err != nil {
		return nil, err
	}
	out.UsedBySites = uint64(used)
	return out, nil
}

type wafInput struct {
	name, remark, url string
	interval          uint32
	rules             []biz.WAFRule
}

// wafInputOf validates what a request sets. Subscription fields belong to global libraries only; a
// customer's request that carries them is refused rather than ignored. The rules are checked only
// when they are to be stored (subscribed rules are not edited).
func wafInputOf(ownerScope uint32, d *pb.WafLibrary, keepRules bool) (wafInput, error) {
	var in wafInput
	if d == nil || len(d.GetRemark()) > 255 {
		return in, biz.WAFError("INVALID_REQUEST")
	}
	name, err := biz.ValidCCName(d.GetName())
	if err != nil {
		return in, biz.WAFError("INVALID_NAME")
	}
	in.name, in.remark = name, d.GetRemark()
	in.url, in.interval = strings.TrimSpace(d.GetSubscriptionUrl()), d.GetSubscriptionIntervalMinutes()
	if in.interval == 0 {
		in.interval = biz.WAFSubscriptionDefaultEvery
	}
	if in.url != "" {
		if ownerScope != 0 {
			return in, biz.WAFError("USER_SUBSCRIPTION")
		}
		if _, err = netutil.ValidateURL(in.url); err != nil || len(in.url) > 2048 || !biz.ValidWAFInterval(in.interval) {
			return in, biz.WAFError("INVALID_SUBSCRIPTION")
		}
	}
	if !keepRules && in.url == "" {
		if in.rules, err = biz.ValidateWAFRules(wafRulesFromPB(d.GetRules()), biz.WAFManualRuleLimit, true); err != nil {
			return in, err
		}
	}
	return in, nil
}

func wafWriteRules(ctx context.Context, tx *ent.Tx, libraryID uint64, rules []biz.WAFRule, source string) error {
	for start := 0; start < len(rules); start += wafBulk {
		end := min(start+wafBulk, len(rules))
		creates := make([]*ent.WafRuleCreate, 0, end-start)
		for i, rule := range rules[start:end] {
			cfg := rule.ActionConfig
			creates = append(creates, tx.WafRule.Create().SetLibraryID(libraryID).SetExternalID(rule.ID).SetName(rule.Name).
				SetEnabled(rule.Enabled()).SetAction(wafrule.Action(strings.ToUpper(rule.Action))).SetActionConfig(cfg).
				SetMatcherGroups(rule.MatcherGroups).SetSort(start+i+1).SetSource(wafrule.Source(source)))
		}
		if err := tx.WafRule.CreateBulk(creates...).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (r *WafRepo) Create(ctx context.Context, ownerScope uint32, d *pb.WafLibrary) (*pb.WafLibrary, error) {
	if d != nil && d.UserId != nil && (ownerScope == 0 || *d.UserId != uint64(ownerScope)) {
		return nil, biz.WAFError("INVALID_REQUEST")
	}
	var out *pb.WafLibrary
	err := r.node.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		in, err := wafInputOf(ownerScope, d, false)
		if err != nil {
			return err
		}
		create := tx.WafLibrary.Create().SetName(in.name).SetRemark(in.remark).SetSubscriptionURL(in.url).
			SetSubscriptionIntervalMinutes(in.interval)
		if ownerScope != 0 {
			have, err := tx.WafLibrary.Query().Where(waflibrary.UserIDEQ(uint64(ownerScope))).Count(ctx)
			if err != nil {
				return err
			}
			if have >= biz.WAFMaxLibraries {
				return biz.WAFError("QUOTA_EXCEEDED")
			}
			create.SetUserID(uint64(ownerScope)).SetScope(waflibrary.ScopeUSER)
		} else {
			create.SetScope(waflibrary.ScopeGLOBAL)
		}
		if in.url != "" {
			create.SetNextSyncAt(r.node.Now())
		}
		row, err := create.Save(ctx)
		if err != nil {
			return wafConstraint(err)
		}
		if err = wafWriteRules(ctx, tx, row.ID, in.rules, biz.WAFSourceManual); err != nil {
			return err
		}
		rules, err := wafRowsOf(ctx, tx.Client(), row.ID)
		if err != nil {
			return err
		}
		out = wafDTO(row, rules, len(rules), ownerScope)
		return nil
	})
	return out, err
}

func (r *WafRepo) Update(ctx context.Context, ownerScope uint32, req *pb.UpdateWafLibraryRequest) (*pb.WafLibrary, error) {
	var out *pb.WafLibrary
	err := r.node.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.WafLibrary.Query().Where(waflibrary.IDEQ(req.GetId())).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return biz.WAFError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if !wafVisible(ownerScope, row) {
			return biz.WAFError("NOT_FOUND")
		}
		if err = wafWritable(ownerScope, row); err != nil {
			return err
		}
		if req.GetData().GetRevision() != row.Revision {
			return biz.WAFError("CONFLICT_REVISION")
		}
		d := req.GetData()
		in, err := wafInputOf(ownerScope, d, false)
		if err != nil {
			return err
		}
		update := row.Update().SetName(in.name).SetRemark(in.remark).SetRevision(row.Revision + 1)
		if ownerScope == 0 {
			update.SetSubscriptionURL(in.url).SetSubscriptionIntervalMinutes(in.interval)
		}
		subscribed := ownerScope == 0 && in.url != ""
		switch {
		case subscribed && in.url != row.SubscriptionURL:
			// A new address: forget the old state and fetch it soon. The rules stay until the fetch replaces them.
			update.ClearLastSyncedAt().SetLastSyncError("").SetNextSyncAt(r.node.Now())
		case !subscribed && row.SubscriptionURL != "":
			// The subscription is cancelled: the library starts again as a manual one.
			update.ClearLastSyncedAt().SetLastSyncError("").ClearNextSyncAt()
		}
		if !subscribed {
			// A manual library is edited as a whole; the rules of a cancelled subscription go too.
			if _, err = tx.WafRule.Delete().Where(wafrule.LibraryIDEQ(row.ID)).Exec(ctx); err != nil {
				return err
			}
			if row.SubscriptionURL == "" {
				// Cancelling a subscription leaves the library empty; the rules sent with the request are the old synced ones.
				if err = wafWriteRules(ctx, tx, row.ID, in.rules, biz.WAFSourceManual); err != nil {
					return err
				}
			}
		}
		if row, err = update.Save(ctx); err != nil {
			return wafConstraint(err)
		}
		if err = r.publishUsers(ctx, tx, row.ID); err != nil {
			return err
		}
		rules, err := wafRowsOf(ctx, tx.Client(), row.ID)
		if err != nil {
			return err
		}
		out = wafDTO(row, rules, len(rules), ownerScope)
		return nil
	})
	return out, err
}

// publishUsers records a configuration change for every live site selecting the library, so an
// edit reaches the nodes the way a site edit does. / R-SITE-08, R-WAF-01
func (r *WafRepo) publishUsers(ctx context.Context, tx *ent.Tx, libraryID uint64) error {
	ids, err := selectingSiteIDs(ctx, tx.Client(), libraryID)
	if err != nil {
		return err
	}
	sites, err := tx.Site.Query().Where(site.DeletedAtIsNil(), site.IDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	now := r.node.Now()
	for _, row := range sites {
		pkg, err := tx.UserPackage.Get(ctx, row.UserPackageID)
		if err != nil {
			return err
		}
		if err = recordSiteConfigTx(ctx, tx, pkg, row.ID, "WAF_LIBRARY_UPDATED", now); err != nil {
			return err
		}
	}
	return nil
}

// selectingSiteIDs lists the sites that selected a library, removed sites included.
func selectingSiteIDs(ctx context.Context, c *ent.Client, libraryID uint64) ([]uint64, error) {
	rows, err := c.SiteWafLibrary.Query().Where(sitewaflibrary.LibraryIDEQ(libraryID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]uint64, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.SiteID)
	}
	return out, nil
}

// usedBySites counts the live sites selecting a library; a removed site keeps no claim on it.
func (r *WafRepo) usedBySites(ctx context.Context, c *ent.Client, id uint64) (int, error) {
	return c.SiteWafLibrary.Query().Where(sitewaflibrary.LibraryIDEQ(id), sitewaflibrary.HasSiteWith(site.DeletedAtIsNil())).Count(ctx)
}

// usedCounts counts the live sites selecting each library in one query. / R-WAF-01
func (r *WafRepo) usedCounts(ctx context.Context, c *ent.Client, ids []uint64) (map[uint64]uint64, error) {
	out := map[uint64]uint64{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := c.SiteWafLibrary.Query().Where(sitewaflibrary.LibraryIDIn(ids...), sitewaflibrary.HasSiteWith(site.DeletedAtIsNil())).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.LibraryID]++
	}
	return out, nil
}

func (r *WafRepo) Delete(ctx context.Context, ownerScope uint32, id uint64) error {
	return r.node.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.WafLibrary.Query().Where(waflibrary.IDEQ(id)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return biz.WAFError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if !wafVisible(ownerScope, row) {
			return biz.WAFError("NOT_FOUND")
		}
		if err = wafWritable(ownerScope, row); err != nil {
			return err
		}
		// A removed site's selection would block the delete through the foreign key. / R-WAF-01
		if _, err = tx.SiteWafLibrary.Delete().Where(sitewaflibrary.LibraryIDEQ(id), sitewaflibrary.HasSiteWith(site.DeletedAtNotNil())).Exec(ctx); err != nil {
			return err
		}
		used, err := r.usedBySites(ctx, tx.Client(), id)
		if err != nil {
			return err
		}
		if used > 0 {
			return biz.WAFError("IN_USE")
		}
		return tx.WafLibrary.DeleteOneID(id).Exec(ctx)
	})
}

// ---- subscriptions ----

func wafRetryAfter(interval uint32) time.Duration {
	return min(time.Duration(interval)*time.Minute, wafRetryMax)
}

func wafShort(text string) string {
	text = strings.Map(func(r rune) rune {
		if r < 0x20 {
			return ' '
		}
		return r
	}, text)
	if len(text) > wafErrorMax {
		text = strings.ToValidUTF8(text[:wafErrorMax], "")
	}
	return text
}

// SyncLibrary fetches a subscribed library now and replaces its rules with the ones it serves. A
// document that cannot be read or is not valid changes nothing but the error shown beside the
// library. / §9.14
func (r *WafRepo) SyncLibrary(ctx context.Context, id uint64) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	row, err := r.node.client.WafLibrary.Get(ctx, id)
	if ent.IsNotFound(err) {
		return biz.WAFError("NOT_FOUND")
	}
	if err != nil {
		return err
	}
	if row.SubscriptionURL == "" {
		return biz.WAFError("NO_SUBSCRIPTION")
	}
	url, fetchCtx := row.SubscriptionURL, ctx
	var rules []biz.WAFRule
	body, ferr := r.fetch(fetchCtx, url)
	if ferr == nil {
		rules, ferr = biz.ParseWAFSubscription(body)
	}
	return r.node.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		current, err := tx.WafLibrary.Query().Where(waflibrary.IDEQ(id)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if current.SubscriptionURL != url {
			// The address changed while it was being fetched: this answer belongs to the old one.
			return nil
		}
		now := r.node.Now()
		if ferr != nil {
			return current.Update().SetLastSyncError(wafShort(ferr.Error())).
				SetNextSyncAt(now.Add(wafRetryAfter(current.SubscriptionIntervalMinutes))).Exec(ctx)
		}
		if _, err = tx.WafRule.Delete().Where(wafrule.LibraryIDEQ(id)).Exec(ctx); err != nil {
			return err
		}
		if err = wafWriteRules(ctx, tx, id, rules, biz.WAFSourceSubscription); err != nil {
			return err
		}
		if err = current.Update().SetLastSyncedAt(now).SetLastSyncError("").SetRevision(current.Revision + 1).
			SetNextSyncAt(now.Add(time.Duration(current.SubscriptionIntervalMinutes) * time.Minute)).Exec(ctx); err != nil {
			return err
		}
		return r.publishUsers(ctx, tx, id)
	})
}

// SyncNow is the 立即更新 button: it fetches at once and returns the library with the outcome.
func (r *WafRepo) SyncNow(ctx context.Context, ownerScope uint32, id uint64) (*pb.WafLibrary, error) {
	if ownerScope != 0 {
		return nil, biz.WAFError("SYSTEM_READONLY")
	}
	if err := r.SyncLibrary(ctx, id); err != nil {
		return nil, err
	}
	return r.Get(ctx, ownerScope, id)
}

// SweepSubscriptions fetches the libraries that are due. A library is claimed by moving its due time
// forward, so two workers never fetch the same one. One failing library does not stop the others.
func (r *WafRepo) SweepSubscriptions(ctx context.Context) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	now := r.node.Now()
	due, err := r.node.client.WafLibrary.Query().Where(waflibrary.SubscriptionURLNEQ(""),
		waflibrary.Or(waflibrary.NextSyncAtIsNil(), waflibrary.NextSyncAtLTE(now))).
		Order(ent.Asc(waflibrary.FieldNextSyncAt)).Limit(wafSweepBatch).All(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, row := range due {
		claimed, err := r.node.client.WafLibrary.Update().Where(waflibrary.IDEQ(row.ID),
			waflibrary.Or(waflibrary.NextSyncAtIsNil(), waflibrary.NextSyncAtLTE(now))).SetNextSyncAt(now.Add(wafClaimHold)).Save(ctx)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if claimed == 0 {
			continue
		}
		if err = r.SyncLibrary(ctx, row.ID); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// ---- the preset library ----

// EnsureBuiltin creates the preset library "已知漏洞防护" and keeps its rules the ones this release
// ships. It runs at start-up, also before the license is activated, like the other built-in data.
func (r *WafRepo) EnsureBuiltin(ctx context.Context) error {
	rules, err := biz.ParseWAFSubscription(wafseed.BuiltinJSON())
	if err != nil {
		return err
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	tx, err := r.node.client.Tx(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if r.node.driver == "postgres" {
		if _, err = tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(493921436752903)); err != nil {
			return err
		}
	}
	row, err := tx.WafLibrary.Query().Where(waflibrary.BuiltinCodeEQ(wafseed.BuiltinCode)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		row, err = tx.WafLibrary.Create().SetName(wafseed.BuiltinName).SetScope(waflibrary.ScopeGLOBAL).SetBuiltinCode(wafseed.BuiltinCode).
			SetRemark("随发行包更新的已知漏洞防护示例规则").Save(ctx)
		if ent.IsConstraintError(err) {
			// An administrator already named a library like this: the preset takes a suffixed name.
			row, err = tx.WafLibrary.Create().SetName(wafseed.BuiltinName + "（预置）").SetScope(waflibrary.ScopeGLOBAL).
				SetBuiltinCode(wafseed.BuiltinCode).SetRemark("随发行包更新的已知漏洞防护示例规则").Save(ctx)
		}
	}
	if err != nil {
		return err
	}
	stored, err := wafRowsOf(ctx, tx.Client(), row.ID)
	if err != nil {
		return err
	}
	if !wafSameRules(stored, rules) {
		if _, err = tx.WafRule.Delete().Where(wafrule.LibraryIDEQ(row.ID)).Exec(ctx); err != nil {
			return err
		}
		if err = wafWriteRules(ctx, tx, row.ID, rules, biz.WAFSourceSubscription); err != nil {
			return err
		}
		if err = row.Update().SetRevision(row.Revision + 1).Exec(ctx); err != nil {
			return err
		}
		if err = r.publishUsers(ctx, tx, row.ID); err != nil {
			return err
		}
	}
	committed = true
	return tx.Commit()
}

func wafSameRules(stored []*ent.WafRule, want []biz.WAFRule) bool {
	if len(stored) != len(want) {
		return false
	}
	for i, row := range stored {
		a, b := wafRuleFromRow(row), want[i]
		if a.ID != b.ID || a.Name != b.Name || a.Action != b.Action || a.Enabled() != b.Enabled() || a.ActionConfig != b.ActionConfig ||
			!wafGroupsEqual(a.MatcherGroups, b.MatcherGroups) {
			return false
		}
	}
	return true
}

func wafGroupsEqual(a, b []biz.WAFGroup) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i].Matcher) != len(b[i].Matcher) {
			return false
		}
		for j, c := range a[i].Matcher {
			d := b[i].Matcher[j]
			if c.Field != d.Field || c.Key != d.Key || c.Op != d.Op || !slices.Equal(c.Value, d.Value) || !slices.Equal(c.Transform, d.Transform) {
				return false
			}
		}
	}
	return true
}
