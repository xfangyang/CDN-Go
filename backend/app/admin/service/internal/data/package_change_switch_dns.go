package data

import (
	"context"
	"encoding/json"
	"slices"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
	"cdn-go/pkg/dnsprovider"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

func packageSwitchOwnsCNAME(change *ent.PackageChange, state packageSwitchState) bool {
	return change.Mode == packagechange.ModePRIMARY || state.RestoreCNAME
}

// U-090: prove every value of every actual A object, including default
// fallback and native recordsets. The expected set itself is never reduced.
func packageSwitchExposedIPs(records []dnsprovider.Record, members []biz.LineMember, evidence map[uint64]packageSwitchNodeEvidence) ([]string, bool, error) {
	selected, err := biz.SelectedLineIPs(members)
	if err != nil {
		return nil, false, err
	}
	owners := make(map[string]map[string]uint64, len(selected))
	for line, rows := range selected {
		owners[line] = make(map[string]uint64, len(rows))
		for _, member := range rows {
			if prior, found := owners[line][member.IP]; found && prior != member.NodeID {
				return nil, false, nil
			}
			owners[line][member.IP] = member.NodeID
		}
	}
	var ips []string
	for _, record := range records {
		if record.Type != "A" || len(record.Values) == 0 {
			return nil, false, nil
		}
		for _, ip := range record.Values {
			nodeID := owners[record.Line][ip]
			result := evidence[nodeID]
			if nodeID == 0 || !result.Applied || !result.Online {
				return nil, false, nil
			}
			ips = append(ips, ip)
		}
	}
	slices.Sort(ips)
	return slices.Compact(ips), len(ips) > 0, nil
}

func readVerifiedPackageLine(ctx context.Context, native dnsprovider.Provider, zone dnsprovider.Zone, name string, ready []dnsprovider.Record) ([]dnsprovider.Record, error) {
	if len(ready) == 0 {
		return nil, nil
	}
	observed, err := native.ListRecords(ctx, zone, dnsprovider.RecordFilter{Name: name, Type: "A"})
	if err != nil {
		return nil, dnsProviderFailure(err)
	}
	byID := make(map[string]dnsprovider.Record, len(ready))
	for _, record := range ready {
		if _, duplicate := byID[record.ID]; duplicate || record.ID == "" {
			return nil, biz.DNSError("FOREIGN_RECORD")
		}
		byID[record.ID] = record
	}
	for _, record := range observed {
		prior, owned := byID[record.ID]
		if !owned || record.ZoneID != zone.ID || !biz.DNSIntentMatches(record, prior) {
			return nil, nil
		}
		delete(byID, record.ID)
	}
	if len(byID) != 0 {
		return nil, nil
	}
	return observed, nil
}

func packageSwitchCNAMEState(ctx context.Context, c *ent.Client, packageID uint64) (*ent.DNSRecordState, error) {
	row, err := c.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyEQ(packageCNAMEKey(packageID))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

func packageSwitchPriorCNAME(ctx context.Context, native dnsprovider.Provider, zone dnsprovider.Zone, p *ent.UserPackage, change *ent.PackageChange, row *ent.DNSRecordState) (*dnsprovider.Record, error) {
	records, err := native.ListRecords(ctx, zone, dnsprovider.RecordFilter{Name: p.CnameFqdn})
	if err != nil {
		return nil, dnsProviderFailure(err)
	}
	if len(records) == 0 {
		if row != nil && row.ProviderRecordID != "" {
			owned, err := exactDNSRecord(ctx, native, zone, row.ProviderRecordID)
			if err != nil {
				return nil, err
			}
			if owned != nil {
				return nil, biz.DNSError("FOREIGN_RECORD")
			}
		}
		return nil, nil
	}
	if row == nil || row.ProviderRecordID == "" {
		return nil, biz.DNSError("FOREIGN_RECORD")
	}
	var applied dnsprovider.Record
	if len(records) != 1 || records[0].ID != row.ProviderRecordID || !biz.DNSRecordReady(records[0]) ||
		json.Unmarshal(row.AppliedJSON, &applied) != nil || !biz.DNSRecordEqual(records[0], applied) {
		return nil, biz.DNSError("FOREIGN_RECORD")
	}
	actual := &records[0]
	if err = checkPackageCNAMEIdentity(p, row, *actual, change.OldLineFqdn); err != nil {
		return nil, err
	}
	return actual, nil
}

func packageSwitchNativeFailure(ctx context.Context, c *ent.Client, record *ent.DNSRecordState) error {
	if record.TaskID == 0 {
		return nil
	}
	job, err := c.Outbox.Get(ctx, record.TaskID)
	if err != nil {
		return err
	}
	if job.FirstFailedAt != nil || job.Status == outbox.StatusFAILED || job.Status == outbox.StatusCANCELLED {
		return kerrors.Conflict("PACKAGE_SWITCH_DNS_NATIVE_PENDING", "套餐切换的原生 DNS 操作等待恢复")
	}
	return nil
}

// Retry the exact latest managed intent. EnqueueTx preserves any unresolved
// native effect, which the new DNS task must read back before attempting a write.
func (r *UserPackageRepo) retryPackageSwitchNativeTx(ctx context.Context, tx *ent.Tx, row *ent.DNSRecordState) (bool, error) {
	if row.TaskID == 0 || row.ReadbackGeneration == row.DesiredGeneration {
		return false, nil
	}
	job, err := tx.Outbox.Get(ctx, row.TaskID)
	if err != nil {
		return false, err
	}
	if job.Status != outbox.StatusFAILED && job.Status != outbox.StatusCANCELLED {
		return false, nil
	}
	task, err := tx.DNSRecordTask.Query().Where(dnsrecordtask.OutboxIDEQ(job.ID)).Only(ctx)
	if err != nil {
		return false, err
	}
	if task.StateID != row.ID || task.Generation != row.DesiredGeneration {
		return false, biz.DNSError("TARGET_CHANGED")
	}
	meta, err := tx.SystemTask.Get(ctx, job.ID)
	if err != nil {
		return false, err
	}
	var record dnsprovider.Record
	if err = json.Unmarshal(row.DesiredJSON, &record); err != nil {
		return false, err
	}
	_, err = r.dns.EnqueueTx(ctx, tx, biz.DNSDesired{
		Key: row.RecordKey, Kind: string(row.Kind), Operation: string(row.Operation), RootDomainID: row.RootDomainID,
		Record: record, NodeIDs: task.NodeIds, NodeIPIDs: task.NodeIPIds, DependsOn: meta.DependsOn, Force: true,
	})
	return err == nil, err
}

// R-PKG-20/U-090: the worker queues only owned CNAME work after verifying the
// normal shared A publication. Native tasks own the actual write and readback.
func (r *UserPackageRepo) switchPackageDNS(ctx context.Context, tx *ent.Tx, p *ent.UserPackage, change *ent.PackageChange, state *packageSwitchState) (bool, error) {
	c := tx.Client()
	row, err := packageSwitchCNAMEState(ctx, c, p.ID)
	if err != nil {
		return false, err
	}
	root, err := dnsRootRow(ctx, c, p.RootDomainID)
	if err != nil {
		return false, err
	}
	account, err := dnsAccountRow(ctx, c, p.DNSAccountID)
	if err != nil {
		return false, err
	}
	if root.DNSAccountID != account.ID || root.Domain != p.RootDomain || p.LineFqdn != change.NewLineFqdn || !root.Enabled || !account.Enabled {
		return false, biz.DNSError("TARGET_CHANGED")
	}
	if !r.dns.Nodes.Now().Before(p.ExpiresAt) {
		return false, kerrors.Conflict("PACKAGE_SWITCH_EXPIRED", "套餐到期，线路切换暂停")
	}
	native, err := r.dns.provider(account)
	if err != nil {
		return false, err
	}
	zone := dnsprovider.Zone{Provider: account.Provider, ID: root.ZoneID, Name: root.Domain}
	if state.DNS.Generation != 0 {
		if row == nil || row.Operation != dnsrecordstate.OperationUPSERT ||
			row.DesiredGeneration < state.DNS.Generation || p.CnameEpoch != p.DNSEpoch {
			return false, biz.DNSError("TARGET_CHANGED")
		}
		var wanted dnsprovider.Record
		if err = json.Unmarshal(row.DesiredJSON, &wanted); err != nil {
			return false, err
		}
		if err = checkPackageCNAMEIdentity(p, row, wanted, ""); err != nil {
			return false, err
		}
		state.DNS.Generation = row.DesiredGeneration
		if row.ReadbackGeneration != row.DesiredGeneration || row.IntentGeneration != 0 {
			return false, packageSwitchNativeFailure(ctx, c, row)
		}
		actual, err := packageSwitchPriorCNAME(ctx, native, zone, p, change, row)
		if err != nil {
			return false, err
		}
		if actual == nil || !slices.Equal(actual.Values, []string{p.LineFqdn}) {
			return false, biz.DNSError("TARGET_CHANGED")
		}
		state.DNS.ReadbackAt = r.dns.Nodes.Now()
		return true, nil
	}

	state.DNS.NewTargetExposed = true
	group, members, targets, err := r.packageLine(ctx, c, p)
	if err != nil {
		return false, err
	}
	desired, err := biz.LineDNSDesired(group.ID, group.ResolveLabel, members, targets)
	if err != nil {
		return false, err
	}
	if len(desired) == 0 {
		return false, kerrors.Conflict("PACKAGE_SWITCH_A_NOT_READY", "目标线路无可核实的 A 记录")
	}
	ready, err := packageLineConfirmed(ctx, c, p, desired)
	if err != nil {
		return false, err
	}
	if len(ready) == 0 {
		queued, err := r.lines.reconcilePublishingTx(ctx, tx, group, members, targets, p.RootDomainID)
		if err != nil {
			return false, err
		}
		for _, line := range queued {
			if state.DNS.RetryFailedNative {
				requeued, err := r.retryPackageSwitchNativeTx(ctx, tx, line)
				if err != nil {
					return false, err
				}
				if requeued {
					continue
				}
			}
			if err = packageSwitchNativeFailure(ctx, c, line); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	observed, err := readVerifiedPackageLine(ctx, native, zone, p.LineFqdn, ready)
	if err != nil {
		return false, err
	}
	evidence, err := packageSwitchResults(ctx, c, state.Config.Required, r.dns.Nodes.Now())
	if err != nil {
		return false, err
	}
	ips, covered, err := packageSwitchExposedIPs(observed, members, evidence)
	if err != nil {
		return false, err
	}
	if !covered {
		return false, kerrors.Conflict("PACKAGE_SWITCH_A_NOT_READY", "目标线路的共享 A 尚未具备应用证据")
	}
	if row != nil && row.IntentGeneration != 0 {
		if state.DNS.RetryFailedNative {
			requeued, err := r.retryPackageSwitchNativeTx(ctx, tx, row)
			if err != nil {
				return false, err
			}
			if requeued {
				state.DNS.RetryFailedNative = false
				return false, nil
			}
		}
		if err := packageSwitchNativeFailure(ctx, c, row); err != nil {
			return false, err
		}
		return false, nil
	}
	prior, err := packageSwitchPriorCNAME(ctx, native, zone, p, change, row)
	if err != nil {
		return false, err
	}
	if prior != nil && change.Mode == packagechange.ModePRIMARY && slices.Equal(prior.Values, []string{change.OldLineFqdn}) {
		// A provider's symbolic TTL is no substitute for a proven duration.
		if prior.TTL <= 0 || prior.TTL == 1 && zone.Provider == "cloudflare" {
			return false, kerrors.Conflict("PACKAGE_SWITCH_OLD_TTL_UNKNOWN", "无法确认旧 CNAME 缓存时长")
		}
		state.DNS.PriorTTLSeconds = max(state.DNS.PriorTTLSeconds, prior.TTL)
	}
	state.DNS.PriorChecked = true
	state.DNS.RetryFailedNative = false
	if prior != nil && row.Operation == dnsrecordstate.OperationUPSERT && row.ReadbackGeneration == row.DesiredGeneration &&
		slices.Equal(prior.Values, []string{p.LineFqdn}) {
		// A resumed switch may already have the right confirmed native alias.
		// Keep its ownership and start a fresh conservative drain if needed.
		state.DNS.ReadbackAt = r.dns.Nodes.Now()
		state.DNS.ExposedIPs = ips
		return true, tx.UserPackage.UpdateOneID(p.ID).SetCnameEpoch(p.DNSEpoch).Exec(ctx)
	}
	if prior == nil && row != nil && row.ProviderRecordID != "" {
		// Both name and native-ID reads proved absence, with no unresolved effect.
		if err := tx.DNSRecordState.UpdateOne(row).SetProviderRecordID("").ClearAppliedJSON().Exec(ctx); err != nil {
			return false, err
		}
	}
	wanted := dnsprovider.Record{ZoneID: root.ZoneID, Name: p.CnameFqdn, Type: "CNAME", Line: "DEFAULT",
		Values: []string{p.LineFqdn}, TTL: int64(account.TTL)}
	next, err := r.dns.EnqueueTx(ctx, tx, biz.DNSDesired{
		Key: packageCNAMEKey(p.ID), Kind: "PACKAGE_CNAME", Operation: "UPSERT",
		RootDomainID: p.RootDomainID, Record: wanted, Force: true,
	})
	if err != nil {
		return false, err
	}
	state.DNS.Generation = next.DesiredGeneration
	return false, tx.UserPackage.UpdateOneID(p.ID).SetCnameEpoch(p.DNSEpoch).Exec(ctx)
}

func (r *UserPackageRepo) packageSwitchDNSCleaned(ctx context.Context, c *ent.Client, p *ent.UserPackage) (bool, error) {
	row, err := packageSwitchCNAMEState(ctx, c, p.ID)
	if err != nil || row == nil {
		return row == nil, err
	}
	if row.IntentGeneration != 0 || row.ProviderRecordID != "" {
		return false, packageSwitchNativeFailure(ctx, c, row)
	}
	// With neither a known native ID nor an uncertain effect, the system has
	// no remaining owned object. A foreign same-name object stays untouched.
	return true, nil
}
