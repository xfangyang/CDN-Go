package data

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/customerprofile"
	"cdn-go/app/admin/service/internal/data/ent/linegroup"
	"cdn-go/app/admin/service/internal/data/ent/packageplan"
	"cdn-go/app/admin/service/internal/data/ent/packageplanassignment"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type UserPackageRepo struct {
	dns   *DNSRepo
	lines *LineGroupRepo
	zone  *time.Location
}

func NewUserPackageRepo(dns *DNSRepo, lines *LineGroupRepo) *UserPackageRepo {
	return &UserPackageRepo{dns: dns, lines: lines, zone: time.Local}
}

// UserPackageOpening is an internal, transaction-only fulfillment input.
// Duration is used by OpenTx. Calendar purchases provide exact term boundaries.
type UserPackageOpening struct {
	UserID        uint32
	PlanID        uint64
	Name          string
	Duration      time.Duration
	AdminAssigned bool
}

func packageSnapshot(p *ent.PackagePlan) *pb.UserPackageSnapshot {
	return &pb.UserPackageSnapshot{
		TrafficQuotaBytes: p.TrafficQuotaBytes, BandwidthLimitBps: p.BandwidthLimitBps,
		ConnectionLimit: p.ConnectionLimit, WebsiteLimit: p.WebsiteLimit,
		DomainLimit: p.DomainLimit, RootDomainLimit: p.RootDomainLimit,
		NonstdPortLimit: p.NonstdPortLimit, StreamPortLimit: p.StreamPortLimit, CertLimit: p.CertLimit,
		CustomCcAllowed: p.CustomCcAllowed, Websocket: p.Websocket, Http3: p.Http3, Waf: p.Waf, L2: p.L2,
		PriceMonth: optionalPackagePrice(p.PriceMonth), PriceQuarter: optionalPackagePrice(p.PriceQuarter),
		PriceYear: optionalPackagePrice(p.PriceYear),
	}
}

func packageStatus(reasons []string) userpackage.Status {
	switch biz.PackageStatus(reasons) {
	case pb.UserPackageStatus_USER_PACKAGE_STATUS_EXPIRED:
		return userpackage.StatusEXPIRED
	case pb.UserPackageStatus_USER_PACKAGE_STATUS_DISABLED:
		return userpackage.StatusDISABLED
	default:
		return userpackage.StatusACTIVE
	}
}

func nextUserPackageRevision(p *ent.UserPackage) error {
	if p.Revision >= math.MaxInt64 || p.DNSEpoch >= math.MaxInt64 {
		return biz.UserPackageError("CONFLICT_REVISION")
	}
	return nil
}

// OpenTx atomically persists the sold snapshot and its durable DNS intent (R-PKG-02/03).
// The caller holds the inventory/license fence shared by catalog, DNS and config writes.
func (r *UserPackageRepo) OpenTx(ctx context.Context, tx *ent.Tx, input UserPackageOpening) (*ent.UserPackage, error) {
	if input.Duration < time.Second {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	plan, err := r.eligiblePackagePlan(ctx, tx.Client(), input)
	if err != nil {
		return nil, err
	}
	now := r.dns.Nodes.Now().UTC()
	return r.openTermTx(ctx, tx, input, plan, now, now.Add(input.Duration))
}

// eligiblePackagePlan validates the customer and the plan's current bindings
// before a new instance is opened.
func (r *UserPackageRepo) eligiblePackagePlan(ctx context.Context, c *ent.Client, input UserPackageOpening) (*ent.PackagePlan, error) {
	if input.UserID == 0 || !biz.ValidNodeID(input.PlanID) {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	customer, err := c.CustomerProfile.Query().Where(customerprofile.UserIDEQ(uint64(input.UserID))).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !customer {
		return nil, biz.PackageCatalogError("INVALID_CUSTOMER")
	}
	plan, err := packagePlanRow(ctx, c, input.PlanID)
	if err != nil {
		return nil, err
	}
	if !plan.Enabled {
		return nil, biz.UserPackageError("NOT_AVAILABLE")
	}
	if plan.SaleScope == packageplan.SaleScopeASSIGNED && !input.AdminAssigned {
		ok, err := c.PackagePlanAssignment.Query().Where(packageplanassignment.PlanIDEQ(plan.ID), packageplanassignment.UserIDEQ(uint64(input.UserID))).Exist(ctx)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, biz.UserPackageError("NOT_AVAILABLE")
		}
	}
	catalog := &PackageRepo{nodes: r.dns.Nodes, lines: r.lines}
	if err = catalog.validatePlanBindings(ctx, c, packagePlanDTO(plan)); err != nil {
		return nil, err
	}
	return plan, nil
}

func validUserPackageTerm(start, end time.Time) bool {
	return !end.Before(start.Add(time.Second)) &&
		timestamppb.New(start).IsValid() && timestamppb.New(end.Add(biz.PackageCNAMEGrace)).IsValid()
}

// openTermTx uses a plan validated within this transaction and the exact UTC
// boundaries used by the order and the billing term.
func (r *UserPackageRepo) openTermTx(ctx context.Context, tx *ent.Tx, input UserPackageOpening, plan *ent.PackagePlan, start, end time.Time) (*ent.UserPackage, error) {
	if !validUserPackageTerm(start, end) {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	c := tx.Client()
	root, err := c.RootDomain.Get(ctx, plan.RootDomainID)
	if err != nil {
		return nil, err
	}
	line, err := c.LineGroup.Get(ctx, plan.LineGroupID)
	if err != nil {
		return nil, err
	}
	name := input.Name
	if name == "" {
		name = plan.Name
	}
	name, err = biz.PackageName(name)
	if err != nil {
		return nil, err
	}
	raw, err := protojson.Marshal(packageSnapshot(plan))
	if err != nil {
		return nil, err
	}
	label, err := newUserPackageLabel(ctx, c)
	if err != nil {
		return nil, err
	}
	lineFQDN := line.ResolveLabel + "." + root.Domain
	cname := label + "." + root.Domain
	if len(cname) > 253 || len(lineFQDN) > 253 {
		return nil, biz.PackageCatalogError("INVALID_ROOT")
	}
	start, end = start.UTC(), end.UTC()
	arrears, err := userHasActiveArrears(ctx, c, uint64(input.UserID), start)
	if err != nil {
		return nil, err
	}
	reasons := biz.PackageReasons(nil, packageArrearsReason, arrears)
	p, err := tx.UserPackage.Create().SetUserID(uint64(input.UserID)).SetPlanID(plan.ID).SetName(name).
		SetPlanSnapshotJSON(raw).SetLineGroupID(line.ID).SetNillableBackupLineGroupID(plan.BackupLineGroupID).
		SetRootDomainID(root.ID).SetRootDomain(root.Domain).SetDNSAccountID(root.DNSAccountID).
		SetCnameLabel(label).SetCnameFqdn(cname).SetLineFqdn(lineFQDN).
		SetStartedAt(start).SetExpiresAt(end).SetCnameDeleteAfter(end.Add(biz.PackageCNAMEGrace)).
		SetDisableReasons(reasons).SetStatus(packageStatus(reasons)).
		SetCurrentMonthStart(biz.PackageMonthStart(start, r.zone)).SetUsageReviewAt(biz.PackageNextMonthStart(start, r.zone)).Save(ctx)
	if err != nil {
		return nil, err
	}
	if err = recordPackageUsageQuotaTx(ctx, tx, p.ID, start, plan.TrafficQuotaBytes); err != nil {
		return nil, err
	}
	if err = r.queueDNS(ctx, tx, p, packageDNSPublish, start); err != nil {
		return nil, err
	}
	return p, nil
}

func newUserPackageLabel(ctx context.Context, c *ent.Client) (string, error) {
	for range 8 {
		label, err := biz.ResolveLabel("")
		if err != nil {
			return "", err
		}
		exists, err := c.UserPackage.Query().Where(userpackage.CnameLabelEQ(label)).Exist(ctx)
		if err != nil {
			return "", err
		}
		if !exists {
			exists, err = c.LineGroup.Query().Where(linegroup.ResolveLabelEQ(label)).Exist(ctx)
			if err != nil {
				return "", err
			}
			if !exists {
				return label, nil
			}
		}
	}
	return "", biz.UserPackageError("NOT_AVAILABLE")
}

func readUserPackage(ctx context.Context, c *ent.Client, id uint64, owner uint32) (*ent.UserPackage, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	q := c.UserPackage.Query().Where(userpackage.IDEQ(id))
	if owner != 0 {
		q.Where(userpackage.UserIDEQ(uint64(owner)), userpackage.StatusNEQ(userpackage.StatusDELETED))
	}
	p, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	return p, err
}

func writableUserPackage(p *ent.UserPackage, revision uint64) error {
	if p.Status == userpackage.StatusDELETED {
		return biz.UserPackageError("NOT_FOUND")
	}
	if p.Revision != revision {
		return biz.UserPackageError("CONFLICT_REVISION")
	}
	return nextUserPackageRevision(p)
}

// RenameOwned changes the display name and preserves the stable package CNAME (R-PKG-02).
func (r *UserPackageRepo) RenameOwned(ctx context.Context, owner uint32, req *pb.RenameUserPackageRequest) (*pb.UserPackage, error) {
	if owner == 0 {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	var result *pb.UserPackage
	err := r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		p, err := readUserPackage(ctx, tx.Client(), req.GetId(), owner)
		if err != nil {
			return err
		}
		name, err := biz.PackageName(req.GetName())
		if err != nil {
			return biz.UserPackageError("INVALID_REQUEST")
		}
		if p.Name != name {
			if p.Revision >= math.MaxInt64 {
				return biz.UserPackageError("CONFLICT_REVISION")
			}
			p, err = tx.UserPackage.UpdateOne(p).SetName(name).AddRevision(1).Save(ctx)
			if err != nil {
				return err
			}
		}
		result, err = r.ownedPackageDTO(ctx, tx.Client(), p)
		return err
	})
	return result, err
}

// ExtendTx is the fulfillment hook for a confirmed renewal. It preserves usage,
// the snapshot, names and every reason except expiry (R-PKG-05/06, U-068).
func (r *UserPackageRepo) ExtendTx(ctx context.Context, tx *ent.Tx, id uint64, duration time.Duration) (*ent.UserPackage, error) {
	if duration < time.Second {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	p, err := readUserPackage(ctx, tx.Client(), id, 0)
	if err != nil {
		return nil, err
	}
	now := r.dns.Nodes.Now().UTC()
	return r.extendTermTx(ctx, tx, p, now, packageRenewalStart(p, now).Add(duration))
}

func packageRenewalStart(p *ent.UserPackage, now time.Time) time.Time {
	if p.ExpiresAt.After(now) {
		return p.ExpiresAt.UTC()
	}
	return now.UTC()
}

// extendTermTx preserves the purchased snapshot and restores the same CNAME
// through the existing generation fence when the term had expired.
func (r *UserPackageRepo) extendTermTx(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, now, end time.Time) (*ent.UserPackage, error) {
	if err := writableUserPackage(p, p.Revision); err != nil {
		return nil, err
	}
	if !validUserPackageTerm(packageRenewalStart(p, now), end) {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	now, end = now.UTC(), end.UTC()
	expired := !now.Before(p.ExpiresAt)
	if expired {
		if err := r.pausePackageSwitchTx(ctx, tx, p); err != nil {
			return nil, err
		}
	}
	reasons := biz.PackageReasons(p.DisableReasons, "EXPIRED", false)
	u := tx.UserPackage.UpdateOne(p).SetExpiresAt(end).
		SetCnameDeleteAfter(end.Add(biz.PackageCNAMEGrace)).SetDisableReasons(reasons).
		SetStatus(packageStatus(reasons)).AddRevision(1)
	if expired {
		u.AddDNSEpoch(1).SetUsageReviewAt(now)
	}
	next, err := u.Save(ctx)
	if err != nil {
		return nil, err
	}
	if expired {
		switchOwnsPublish, err := r.resumePackageSwitchTx(ctx, tx, next, now)
		if err != nil {
			return nil, err
		}
		if !switchOwnsPublish {
			if err = r.queueDNS(ctx, tx, next, packageDNSPublish, now); err != nil {
				return nil, err
			}
			if err = r.recordConfig(ctx, tx, next, "PACKAGE_RENEWED"); err != nil {
				return nil, err
			}
		}
	}
	return next, nil
}

type packageAdminAction struct {
	ActorID  uint32    `json:"actor_id"`
	At       time.Time `json:"at"`
	Disabled bool      `json:"disabled"`
	Note     string    `json:"note,omitempty"`
}

func (r *UserPackageRepo) SetAdminDisabled(ctx context.Context, req *pb.ChangeUserPackageStatusRequest, disabled bool, actor uint32) (*pb.AdminUserPackage, error) {
	if req == nil || !biz.ValidNodeID(req.Revision) || actor == 0 {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	note := strings.TrimSpace(req.Note)
	if !disabled {
		note = ""
	}
	if disabled && (note == "" || len(note) > 512 || strings.ContainsRune(note, 0)) {
		return nil, biz.UserPackageError("STOP_NOTE_REQUIRED")
	}
	var result *pb.AdminUserPackage
	err := r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		p, err := readUserPackage(ctx, tx.Client(), req.Id, 0)
		if err != nil {
			return err
		}
		if err = writableUserPackage(p, req.Revision); err != nil {
			return err
		}
		if slices.Contains(p.DisableReasons, "ADMIN") != disabled || disabled && p.AdminStopNote != note {
			reasons := biz.PackageReasons(p.DisableReasons, "ADMIN", disabled)
			actions := []packageAdminAction{}
			if err = json.Unmarshal(p.AdminActionsJSON, &actions); err != nil {
				return err
			}
			audit, err := json.Marshal(append(actions, packageAdminAction{ActorID: actor, At: r.dns.Nodes.Now().UTC(), Disabled: disabled, Note: note}))
			if err != nil {
				return err
			}
			u := tx.UserPackage.UpdateOne(p).SetDisableReasons(reasons).SetStatus(packageStatus(reasons)).
				SetAdminActionsJSON(audit).AddRevision(1)
			if disabled {
				u.SetAdminStopNote(note)
			}
			p, err = u.Save(ctx)
			if err != nil {
				return err
			}
			if err = r.recordConfig(ctx, tx, p, "PACKAGE_ADMIN"); err != nil {
				return err
			}
		}
		result, err = r.adminPackageDTO(ctx, tx.Client(), p)
		return err
	})
	return result, err
}

func (r *UserPackageRepo) Sync(ctx context.Context, req *pb.SyncUserPackageRequest) (*pb.AdminUserPackage, error) {
	if req == nil || !biz.ValidNodeID(req.Revision) {
		return nil, biz.UserPackageError("INVALID_REQUEST")
	}
	fields, err := biz.PackageSnapshotFields(req.GetUpdateMask().GetPaths())
	if err != nil {
		return nil, err
	}
	if !biz.ValidNodeID(req.Id) {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	var result *pb.AdminUserPackage
	err = r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		p, err := r.lockPackageUsageRow(ctx, tx, req.Id)
		if ent.IsNotFound(err) {
			return biz.UserPackageError("NOT_FOUND")
		}
		if err != nil {
			return err
		}
		if err = writableUserPackage(p, req.Revision); err != nil {
			return err
		}
		plan, err := tx.PackagePlan.Get(ctx, p.PlanID)
		if err != nil {
			return err
		}
		snapshot := &pb.UserPackageSnapshot{}
		if err = protojson.Unmarshal(p.PlanSnapshotJSON, snapshot); err != nil {
			return err
		}
		previousQuota, hadWAF := snapshot.TrafficQuotaBytes, snapshot.GetWaf()
		mergeNodeFields(snapshot, packageSnapshot(plan), fields)
		raw, err := protojson.Marshal(snapshot)
		if err != nil {
			return err
		}
		p, err = tx.UserPackage.UpdateOne(p).SetPlanSnapshotJSON(raw).AddRevision(1).Save(ctx)
		if err != nil {
			return err
		}
		if snapshot.TrafficQuotaBytes != previousQuota {
			now := r.packageUsageTime()
			if err = recordPackageUsageQuotaTx(ctx, tx, p.ID, now, snapshot.TrafficQuotaBytes); err != nil {
				return err
			}
			p, err = r.refreshPackageUsageTx(ctx, tx, p, now)
			if err != nil {
				return err
			}
		}
		// The package lost the WAF permission: its sites' WAF switches go off in the same step. / R-WAF-02
		if hadWAF && !snapshot.GetWaf() {
			if _, err = turnOffPackageSiteWAF(ctx, tx, p.ID, r.dns.Nodes.Now()); err != nil {
				return err
			}
		}
		if err = r.recordConfig(ctx, tx, p, "PACKAGE_SNAPSHOT_SYNC"); err != nil {
			return err
		}
		result, err = r.adminPackageDTO(ctx, tx.Client(), p)
		return err
	})
	return result, err
}
