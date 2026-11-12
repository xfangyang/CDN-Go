package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
)

const (
	packageCNAMEPrefix = "package-cname:"
	packageDNSPublish  = "PUBLISH"
	packageDNSCleanup  = "CLEANUP"
)

type packageDNSIntent struct {
	ID     uint64 `json:"package_id"`
	Epoch  uint64 `json:"epoch"`
	Action string `json:"action"`
}

func packageCNAMEKey(id uint64) string {
	return packageCNAMEPrefix + strconv.FormatUint(id, 10)
}

func packageDNSKey(id, epoch uint64, action string) string {
	return fmt.Sprintf("package-dns:%d:%d:%s", id, epoch, action)
}

func packageDNSRetryKey(intent packageDNSIntent, previous uint64) string {
	return packageDNSKey(intent.ID, intent.Epoch, intent.Action) + ":retry:" + strconv.FormatUint(previous, 10)
}

func parsePackageDNSKey(key string) (packageDNSIntent, bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 4 && len(parts) != 6 || parts[0] != "package-dns" {
		return packageDNSIntent{}, false
	}
	id, idErr := strconv.ParseUint(parts[1], 10, 64)
	epoch, epochErr := strconv.ParseUint(parts[2], 10, 64)
	action := parts[3]
	intent := packageDNSIntent{ID: id, Epoch: epoch, Action: action}
	if idErr != nil || epochErr != nil || !biz.ValidNodeID(id) || !biz.ValidNodeID(epoch) ||
		action != packageDNSPublish && action != packageDNSCleanup {
		return packageDNSIntent{}, false
	}
	if len(parts) == 4 {
		return intent, key == packageDNSKey(id, epoch, action)
	}
	previous, err := strconv.ParseUint(parts[5], 10, 64)
	return intent, err == nil && biz.ValidNodeID(previous) && key == packageDNSRetryKey(intent, previous)
}

func (r *UserPackageRepo) queueDNS(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, action string, at time.Time) error {
	_, err := r.queueDNSAttempt(ctx, tx, packageDNSIntent{ID: p.ID, Epoch: p.DNSEpoch, Action: action}, at, 0)
	return err
}

func (r *UserPackageRepo) queueDNSAttempt(ctx context.Context, tx *ent.Tx, intent packageDNSIntent, at time.Time, previous uint64) (uint64, error) {
	key := packageDNSKey(intent.ID, intent.Epoch, intent.Action)
	if previous != 0 {
		key = packageDNSRetryKey(intent, previous)
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return 0, err
	}
	sealed, err := r.dns.Secrets.Seal(biz.NotificationAAD(key), raw)
	if err != nil {
		return 0, err
	}
	job, err := tx.Outbox.Create().SetType(biz.PackageDNSJob).SetEventKey(key).SetNextAttemptAt(at).SetPayloadCiphertext(sealed).Save(ctx)
	if err != nil {
		return 0, err
	}
	name := "套餐解析发布"
	if intent.Action == packageDNSCleanup {
		name = "套餐解析清理"
	}
	return job.ID, RecordSystemTaskTx(ctx, tx, job, biz.TaskOptions{Name: name, ResourceType: "user_package", ResourceID: strconv.FormatUint(intent.ID, 10)})
}

// SweepExpiry processes a bounded batch per minute. Expiry and config intent
// commit independently of the service provider (R-PKG-06).
func (r *UserPackageRepo) SweepExpiry(ctx context.Context) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	ids, err := r.dns.Nodes.client.UserPackage.Query().
		Where(userpackage.StatusIn(userpackage.StatusACTIVE, userpackage.StatusDISABLED), userpackage.ExpiresAtLTE(r.dns.Nodes.Now())).
		Order(userpackage.ByExpiresAt(), userpackage.ByID()).Limit(500).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	return r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		now := r.dns.Nodes.Now()
		due, err := tx.UserPackage.Query().Where(userpackage.IDIn(ids...),
			userpackage.StatusIn(userpackage.StatusACTIVE, userpackage.StatusDISABLED), userpackage.ExpiresAtLTE(now)).All(ctx)
		if err != nil {
			return err
		}
		for _, p := range due {
			if err = nextUserPackageRevision(p); err != nil {
				return err
			}
			reasons := biz.PackageReasons(p.DisableReasons, "EXPIRED", true)
			if err = tx.UserPackage.UpdateOne(p).SetStatus(userpackage.StatusEXPIRED).SetDisableReasons(reasons).AddRevision(1).Exec(ctx); err != nil {
				return err
			}
			if err = r.pausePackageSwitchTx(ctx, tx, p); err != nil {
				return err
			}
			if err = r.recordConfig(ctx, tx, p, "PACKAGE_EXPIRED"); err != nil {
				return err
			}
			if err = r.queueDNS(ctx, tx, p, packageDNSCleanup, p.CnameDeleteAfter); err != nil {
				return err
			}
		}
		return nil
	})
}

func packageLinePrefix(p *ent.UserPackage) string {
	return fmt.Sprintf("line:%d:%d:", p.LineGroupID, p.RootDomainID)
}

func (r *UserPackageRepo) packageLine(ctx context.Context, c *ent.Client, p *ent.UserPackage) (*ent.LineGroup, []biz.LineMember, []biz.LineTarget, error) {
	g, err := c.LineGroup.Get(ctx, p.LineGroupID)
	if err != nil {
		return nil, nil, nil, err
	}
	if g.ResolveLabel+"."+p.RootDomain != p.LineFqdn {
		return nil, nil, nil, biz.DNSError("TARGET_CHANGED")
	}
	members, err := r.lines.Members(ctx, c, g.ID, 0)
	if err != nil {
		return nil, nil, nil, err
	}
	targets, err := r.lines.Targets(ctx, c, []uint64{p.RootDomainID})
	if err != nil {
		return nil, nil, nil, err
	}
	if targets[0].Zone.Name != p.RootDomain {
		return nil, nil, nil, biz.DNSError("TARGET_CHANGED")
	}
	return g, members, targets, biz.ValidateLineTarget(members, targets[0])
}

// packageLineConfirmed requires this exact primary/root's currently expected
// A objects and withdrawals to be read back, including after a generation change.
func packageLineConfirmed(ctx context.Context, c *ent.Client, p *ent.UserPackage, desired []biz.DNSDesired) ([]dnsprovider.Record, error) {
	if len(desired) == 0 {
		return nil, nil
	}
	rows, err := c.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyHasPrefix(packageLinePrefix(p)), dnsrecordstate.RootDomainIDEQ(p.RootDomainID)).All(ctx)
	if err != nil {
		return nil, err
	}
	want := make(map[string]dnsprovider.Record, len(desired))
	for _, d := range desired {
		want[d.Key] = d.Record
	}
	confirmed := make([]dnsprovider.Record, 0, len(desired))
	for _, s := range rows {
		if s.Kind != dnsrecordstate.KindLINE_A || s.Fqdn != p.LineFqdn || s.DNSAccountID != p.DNSAccountID {
			return nil, biz.DNSError("TARGET_CHANGED")
		}
		if s.IntentGeneration != 0 || s.ReadbackGeneration != s.DesiredGeneration {
			return nil, nil
		}
		record, expected := want[s.RecordKey]
		if !expected {
			if s.Operation != dnsrecordstate.OperationDELETE || s.ProviderRecordID != "" {
				return nil, nil
			}
			continue
		}
		if s.Operation != dnsrecordstate.OperationUPSERT || s.ProviderRecordID == "" {
			return nil, nil
		}
		var actual dnsprovider.Record
		if err = json.Unmarshal(s.AppliedJSON, &actual); err != nil {
			return nil, err
		}
		if actual.ID != s.ProviderRecordID || !biz.DNSIntentMatches(actual, record) {
			return nil, nil
		}
		confirmed = append(confirmed, actual)
		delete(want, s.RecordKey)
	}
	if len(want) != 0 {
		return nil, nil
	}
	return confirmed, nil
}

func (r *UserPackageRepo) executePackagePublish(ctx context.Context, tx *ent.Tx, p *ent.UserPackage) error {
	change, err := activePackageSwitch(ctx, tx.Client(), p.ID)
	if err != nil {
		return err
	}
	if change != nil {
		state, err := readPackageSwitchState(change)
		if err != nil {
			return err
		}
		if packageSwitchOwnsCNAME(change, state) {
			return &biz.TaskCancellation{Reason: "PACKAGE_SWITCH_OWNS_CNAME"}
		}
	}
	if p.CnameEpoch == p.DNSEpoch {
		return nil // A prior attempt already committed the current native task.
	}
	root, err := tx.RootDomain.Get(ctx, p.RootDomainID)
	if err != nil {
		return err
	}
	account, err := tx.DNSAccount.Get(ctx, p.DNSAccountID)
	if err != nil {
		return err
	}
	if root.DNSAccountID != account.ID || root.Domain != p.RootDomain {
		return biz.DNSError("TARGET_CHANGED")
	}
	if !root.Enabled || !account.Enabled {
		return &biz.TaskDeferred{Reason: "DNS_TARGET_DISABLED", Delay: time.Minute}
	}
	g, members, targets, err := r.packageLine(ctx, tx.Client(), p)
	if err != nil {
		return err
	}
	desired, err := biz.LineDNSDesired(g.ID, g.ResolveLabel, members, targets)
	if err != nil {
		return err
	}
	ready, err := packageLineConfirmed(ctx, tx.Client(), p, desired)
	if err != nil {
		return err
	}
	if len(ready) == 0 {
		if _, err = r.lines.reconcilePublishingTx(ctx, tx, g, members, targets, p.RootDomainID); err != nil {
			return err
		}
		return &biz.TaskDeferred{Reason: "PACKAGE_LINE_READBACK_WAIT", Delay: 5 * time.Second}
	}
	if !r.dns.Nodes.Now().Before(p.ExpiresAt) {
		return &biz.TaskCancellation{Reason: "PACKAGE_CNAME_EXPIRED"}
	}
	_, err = r.dns.EnqueueTx(ctx, tx, biz.DNSDesired{
		Key: packageCNAMEKey(p.ID), Kind: "PACKAGE_CNAME", Operation: "UPSERT",
		RootDomainID: p.RootDomainID, Force: true,
		Record: dnsprovider.Record{ZoneID: root.ZoneID, Name: p.CnameFqdn, Type: "CNAME",
			Line: "DEFAULT", Values: []string{p.LineFqdn}, TTL: int64(account.TTL)},
	})
	if err != nil {
		return err
	}
	return tx.UserPackage.UpdateOneID(p.ID).SetCnameEpoch(p.DNSEpoch).Exec(ctx)
}

func (r *UserPackageRepo) executePackageCleanup(ctx context.Context, tx *ent.Tx, p *ent.UserPackage) error {
	return r.enqueuePackageCleanup(ctx, tx, p, false)
}

func (r *UserPackageRepo) retryPackageSwitchDNSCleanupTx(ctx context.Context, tx *ent.Tx, p *ent.UserPackage) error {
	return r.enqueuePackageCleanup(ctx, tx, p, true)
}

func (r *UserPackageRepo) enqueuePackageCleanup(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, retry bool) error {
	s, err := tx.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyEQ(packageCNAMEKey(p.ID))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if s.ProviderRecordID == "" && s.IntentGeneration == 0 {
		// No physical effect is possible. Leave any unrelated same-name object alone.
		return nil
	}
	change, err := activePackageSwitch(ctx, tx.Client(), p.ID)
	if err != nil {
		return err
	}
	previous := ""
	recordJSON := s.DesiredJSON
	if change != nil {
		previous = change.OldLineFqdn
		// Clean up the actual owned object, or the only prior effect that
		// may still be confirmed. The new financial snapshot is insufficient.
		switch {
		case s.IntentGeneration != 0:
			recordJSON = s.IntentJSON
		case s.ProviderRecordID != "":
			recordJSON = s.AppliedJSON
		}
	}
	var record dnsprovider.Record
	if err = json.Unmarshal(recordJSON, &record); err != nil {
		return err
	}
	if err = checkPackageCNAMEIdentity(p, s, record, previous); err != nil {
		return err
	}
	// A deletion supersedes any native work prepared under the old package
	// epoch. Force one new generation before opening its exact-delete gate.
	newDeletionEpoch := (p.Status == userpackage.StatusDELETED || change != nil) && p.CnameEpoch != p.DNSEpoch
	force := newDeletionEpoch
	if retry && !force && s.Operation == dnsrecordstate.OperationDELETE {
		job, err := tx.Outbox.Get(ctx, s.TaskID)
		if err != nil {
			return err
		}
		force = job.Status == outbox.StatusFAILED || job.Status == outbox.StatusCANCELLED
	}
	_, err = r.dns.EnqueueTx(ctx, tx, biz.DNSDesired{
		Key: s.RecordKey, Kind: string(s.Kind), Operation: "DELETE",
		RootDomainID: s.RootDomainID, Record: record, Force: force,
	})
	if err != nil || !newDeletionEpoch {
		return err
	}
	return tx.UserPackage.UpdateOneID(p.ID).SetCnameEpoch(p.DNSEpoch).Exec(ctx)
}

// ExecuteDNS queues native record work using the durable lease and the same
// fence as renewal. Native tasks still perform the provider write and readback.
func (r *UserPackageRepo) ExecuteDNS(ctx context.Context, job *biz.TaskJob) error {
	raw, err := r.dns.System.LoadTaskPayload(ctx, job)
	if err != nil {
		return err
	}
	defer clear(raw)
	var intent packageDNSIntent
	if err = json.Unmarshal(raw, &intent); err != nil {
		return err
	}
	var afterCommit error
	err = r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		o, err := tx.Outbox.Get(ctx, job.ID)
		if err != nil {
			return err
		}
		now := r.dns.Nodes.Now()
		keyIntent, validKey := parsePackageDNSKey(o.EventKey)
		if o.Type != biz.PackageDNSJob || !validKey || keyIntent != intent ||
			o.Status != outbox.StatusRUNNING || o.Revision != job.Revision || o.LeaseUntil == nil || !now.Before(*o.LeaseUntil) {
			return biz.DNSError("TASK_LEASE_LOST")
		}
		meta, err := tx.SystemTask.Get(ctx, job.ID)
		if err != nil {
			return err
		}
		if meta.CancelRequestedAt != nil {
			return &biz.TaskCancellation{Reason: "TASK_CANCELLED"}
		}
		p, err := readUserPackage(ctx, tx.Client(), intent.ID, 0)
		if err != nil {
			return err
		}
		if p.DNSEpoch != intent.Epoch ||
			p.Status == userpackage.StatusDELETED && (intent.Action != packageDNSCleanup || p.DeletedAt == nil) {
			return &biz.TaskCancellation{Reason: "PACKAGE_DNS_SUPERSEDED"}
		}
		runCtx, cancel := context.WithDeadline(ctx, *o.LeaseUntil)
		defer cancel()
		switch intent.Action {
		case packageDNSPublish:
			if !now.Before(p.ExpiresAt) {
				return &biz.TaskCancellation{Reason: "PACKAGE_CNAME_EXPIRED"}
			}
			err = r.executePackagePublish(runCtx, tx, p)
			if wait, ok := err.(*biz.TaskDeferred); ok {
				// Commit A intents even while their native readback is pending.
				afterCommit = wait
				return nil
			}
			return err
		case packageDNSCleanup:
			if p.Status == userpackage.StatusDELETED {
				return r.executePackageCleanup(runCtx, tx, p)
			}
			if now.Before(p.ExpiresAt) {
				return &biz.TaskCancellation{Reason: "PACKAGE_DNS_SUPERSEDED"}
			}
			if now.Before(p.CnameDeleteAfter) {
				return &biz.TaskDeferred{Reason: "PACKAGE_CNAME_GRACE", Delay: time.Minute}
			}
			return r.executePackageCleanup(runCtx, tx, p)
		default:
			return biz.DNSError("INVALID_RECORD")
		}
	})
	if err != nil {
		return err
	}
	return afterCommit
}

func checkPackageCNAMEIdentity(p *ent.UserPackage, s *ent.DNSRecordState, want dnsprovider.Record, previous string) error {
	knownTarget := slices.Equal(want.Values, []string{p.LineFqdn}) ||
		previous != "" && slices.Equal(want.Values, []string{previous})
	if s.Kind != dnsrecordstate.KindPACKAGE_CNAME || s.Fqdn != p.CnameFqdn || s.RootDomainID != p.RootDomainID ||
		s.ZoneName != p.RootDomain || s.DNSAccountID != p.DNSAccountID ||
		want.Name != p.CnameFqdn || want.Type != "CNAME" || want.ZoneID != s.ZoneID || want.Line != "DEFAULT" ||
		!knownTarget {
		return biz.DNSError("TARGET_CHANGED")
	}
	return nil
}

// checkPackageCNAMEWrite never gates readback: U-057 remains available after
// the lifecycle changed. At the actual write fence it also verifies current A.
func (r *DNSRepo) checkPackageCNAMEWrite(ctx context.Context, c *ent.Client, s *ent.DNSRecordState, want dnsprovider.Record, operation string, native dnsprovider.Provider) error {
	owner, managed := strings.CutPrefix(s.RecordKey, packageCNAMEPrefix)
	if !managed {
		// Legacy fixture CNAMEs are unrelated. No alternate record key can
		// acquire ownership of an actual sold package's name.
		if s.Kind == dnsrecordstate.KindPACKAGE_CNAME {
			used, err := c.UserPackage.Query().Where(userpackage.CnameFqdnEQ(s.Fqdn)).Exist(ctx)
			if err != nil {
				return err
			}
			if used {
				return biz.DNSError("FOREIGN_RECORD")
			}
		}
		return nil
	}
	id, err := strconv.ParseUint(owner, 10, 64)
	if err != nil || packageCNAMEKey(id) != s.RecordKey || r.PackageDNS == nil {
		return biz.DNSError("TARGET_CHANGED")
	}
	p, err := readUserPackage(ctx, c, id, 0)
	if err != nil {
		return err
	}
	change, err := activePackageSwitch(ctx, c, p.ID)
	if err != nil {
		return err
	}
	previous := ""
	if change != nil && operation == "DELETE" {
		previous = change.OldLineFqdn
	}
	if err = checkPackageCNAMEIdentity(p, s, want, previous); err != nil {
		return err
	}
	if p.CnameEpoch != p.DNSEpoch {
		return &biz.TaskCancellation{Reason: "PACKAGE_DNS_SUPERSEDED"}
	}
	if p.Status == userpackage.StatusDELETED {
		if p.DeletedAt != nil && operation == "DELETE" && s.Operation == dnsrecordstate.OperationDELETE {
			return nil
		}
		return &biz.TaskCancellation{Reason: "PACKAGE_DNS_SUPERSEDED"}
	}
	now := r.Nodes.Now()
	if operation == "DELETE" {
		if now.Before(p.ExpiresAt) {
			return &biz.TaskCancellation{Reason: "PACKAGE_DNS_SUPERSEDED"}
		}
		if now.Before(p.CnameDeleteAfter) {
			return &biz.TaskDeferred{Reason: "PACKAGE_CNAME_GRACE", Delay: time.Minute}
		}
		return nil
	}
	if !now.Before(p.ExpiresAt) {
		return &biz.TaskCancellation{Reason: "PACKAGE_CNAME_EXPIRED"}
	}
	var switchState *packageSwitchState
	if change != nil {
		state, err := readPackageSwitchState(change)
		if err != nil {
			return err
		}
		if packageSwitchOwnsCNAME(change, state) {
			if change.Status != packagechange.StatusSWITCHING_DNS || change.SwitchPausedAt != nil ||
				state.Phase != packageSwitchDNS || !state.DNS.PriorChecked || state.DNS.Generation == 0 ||
				s.DesiredGeneration < state.DNS.Generation {
				return &biz.TaskCancellation{Reason: "PACKAGE_SWITCH_SUPERSEDED"}
			}
			switchState = &state
		}
	}
	if native != nil {
		g, members, targets, err := r.PackageDNS.packageLine(ctx, c, p)
		if err != nil {
			return err
		}
		desired, err := biz.LineDNSDesired(g.ID, g.ResolveLabel, members, targets)
		if err != nil {
			return err
		}
		ready, err := packageLineConfirmed(ctx, c, p, desired)
		if err != nil {
			return err
		}
		wait := &biz.TaskDeferred{Reason: "PACKAGE_LINE_READBACK_WAIT", Delay: 5 * time.Second}
		if len(ready) == 0 {
			return wait
		}
		// Re-read the current managed A objects immediately before the CNAME
		// effect. Prior confirmations alone cannot rule out out-of-band drift.
		observed, err := readVerifiedPackageLine(ctx, native, targets[0].Zone, p.LineFqdn, ready)
		if err != nil {
			return err
		}
		if len(observed) == 0 {
			return wait
		}
		if switchState != nil {
			if _, err = packageSwitchPriorCNAME(ctx, native, targets[0].Zone, p, change, s); err != nil {
				return err
			}
			evidence, err := packageSwitchResults(ctx, c, switchState.Config.Required, r.Nodes.Now())
			if err != nil {
				return err
			}
			ips, covered, err := packageSwitchExposedIPs(observed, members, evidence)
			if err != nil {
				return err
			}
			if !covered {
				return &biz.TaskDeferred{Reason: "PACKAGE_SWITCH_A_NOT_READY", Delay: 5 * time.Second}
			}
			switchState.DNS.Generation = s.DesiredGeneration
			switchState.DNS.ExposedIPs = ips
			raw, err := json.Marshal(switchState)
			if err != nil {
				return err
			}
			if err = c.PackageChange.UpdateOne(change).SetSwitchStateJSON(raw).Exec(ctx); err != nil {
				return err
			}
		}
		if !r.Nodes.Now().Before(p.ExpiresAt) {
			return &biz.TaskCancellation{Reason: "PACKAGE_CNAME_EXPIRED"}
		}
	}
	return nil
}

// Translate lifecycle decisions into a blocked manual action. Operational
// failures still propagate instead of masquerading as a policy decision.
func packageCNAMEAdmission(err error) (string, error) {
	var stop *biz.TaskCancellation
	var wait *biz.TaskDeferred
	switch {
	case errors.As(err, &stop):
		return stop.Reason, nil
	case errors.As(err, &wait):
		return wait.Reason, nil
	default:
		return "", err
	}
}
