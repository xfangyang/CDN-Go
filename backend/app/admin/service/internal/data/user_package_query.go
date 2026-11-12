package data

import (
	"context"
	"strconv"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/systemtask"
	"cdn-go/app/admin/service/internal/data/ent/userpackage"
	"cdn-go/pkg/listquery"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var userPackageProjection = []string{"id", "plan_id", "name", "snapshot", "cname_fqdn", "started_at", "expires_at",
	"cname_delete_after", "status", "disable_reasons", "stop_on_exhausted", "used_bytes", "dns_status", "current_month_start"}

type packageDNSView struct {
	status    pb.UserPackageDNSStatus
	lastError string
}

func packageCleanupDue(p *ent.UserPackage, now time.Time) bool {
	return p.Status == userpackage.StatusDELETED && p.DeletedAt != nil || !now.Before(p.CnameDeleteAfter)
}

func packageDNSSummary(p *ent.UserPackage, s *ent.DNSRecordState, now time.Time) pb.UserPackageDNSStatus {
	switch {
	case packageCleanupDue(p, now):
		if s == nil || s.ProviderRecordID == "" && s.IntentGeneration == 0 {
			return pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_REMOVED
		}
		return pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_CLEANUP_PENDING
	case !now.Before(p.ExpiresAt):
		return pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_RETAINED
	case p.CnameEpoch == p.DNSEpoch && s != nil && s.Operation == dnsrecordstate.OperationUPSERT &&
		s.ProviderRecordID != "" && s.ReadbackGeneration == s.DesiredGeneration && s.IntentGeneration == 0:
		return pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_READY
	default:
		return pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_PENDING
	}
}

func (r *UserPackageRepo) packageDNSViews(ctx context.Context, c *ent.Client, rows []*ent.UserPackage, now time.Time, admin bool) (map[uint64]packageDNSView, error) {
	result := make(map[uint64]packageDNSView, len(rows))
	if len(rows) == 0 {
		return result, nil
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, packageCNAMEKey(row.ID))
	}
	states, err := c.DNSRecordState.Query().Where(dnsrecordstate.RecordKeyIn(keys...)).All(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]*ent.DNSRecordState, len(states))
	for _, s := range states {
		byKey[s.RecordKey] = s
	}
	taskIDs := []uint64{}
	wantedEvents := map[string]bool{}
	resourceIDs := []string{}
	fqdns := []string{}
	for _, row := range rows {
		s := byKey[packageCNAMEKey(row.ID)]
		view := packageDNSView{status: packageDNSSummary(row, s, now)}
		result[row.ID] = view
		if !admin || view.status == pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_READY || view.status == pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_REMOVED {
			continue
		}
		if s != nil {
			taskIDs = append(taskIDs, s.TaskID)
		}
		action := packageDNSPublish
		if packageCleanupDue(row, now) {
			action = packageDNSCleanup
		} else if row.CnameEpoch != row.DNSEpoch {
			fqdns = append(fqdns, row.LineFqdn)
		}
		wantedEvents[packageDNSKey(row.ID, row.DNSEpoch, action)] = true
		resourceIDs = append(resourceIDs, strconv.FormatUint(row.ID, 10))
	}
	if len(resourceIDs) == 0 {
		return result, nil
	}
	lines, err := c.DNSRecordState.Query().Where(dnsrecordstate.KindEQ(dnsrecordstate.KindLINE_A), dnsrecordstate.FqdnIn(fqdns...), dnsrecordstate.LastErrorNEQ("")).Order(dnsrecordstate.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	lineErrors := make(map[string]string, len(lines))
	for _, s := range lines {
		lineErrors[s.Fqdn+"#"+strconv.FormatUint(s.RootDomainID, 10)] = s.LastError
	}
	jobs, err := c.Outbox.Query().Where(outbox.IDIn(taskIDs...)).All(ctx)
	if err != nil {
		return nil, err
	}
	realError := func(job *ent.Outbox) string {
		if job.Status == outbox.StatusFAILED || job.Status == outbox.StatusRETRY && job.FirstFailedAt != nil {
			return job.LastError
		}
		return ""
	}
	jobErrors := make(map[uint64]string, len(jobs))
	for _, job := range jobs {
		jobErrors[job.ID] = realError(job)
	}
	preparations, err := c.SystemTask.Query().Where(systemtask.ResourceTypeEQ("user_package"),
		systemtask.ResourceIDIn(resourceIDs...), systemtask.TypeEQ(biz.PackageDNSJob)).WithOutbox().
		Order(systemtask.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	eventErrors := map[string]string{}
	for _, task := range preparations {
		intent, ok := parsePackageDNSKey(task.IdempotencyKey)
		if !ok {
			return nil, biz.DNSError("TARGET_CHANGED")
		}
		key := packageDNSKey(intent.ID, intent.Epoch, intent.Action)
		if wantedEvents[key] {
			job, err := task.Edges.OutboxOrErr()
			if err != nil {
				return nil, err
			}
			eventErrors[key] = realError(job) // latest retry supersedes the old failure
		}
	}
	for _, row := range rows {
		view := result[row.ID]
		switch view.status {
		case pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_READY, pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_REMOVED:
			continue
		}
		s := byKey[packageCNAMEKey(row.ID)]
		if s != nil && (row.CnameEpoch == row.DNSEpoch || s.IntentGeneration != 0) {
			view.lastError = s.LastError
			if view.lastError == "" {
				view.lastError = jobErrors[s.TaskID]
			}
		}
		action := packageDNSPublish
		if packageCleanupDue(row, now) {
			action = packageDNSCleanup
		}
		if view.lastError == "" {
			view.lastError = eventErrors[packageDNSKey(row.ID, row.DNSEpoch, action)]
		}
		if view.lastError == "" && view.status == pb.UserPackageDNSStatus_USER_PACKAGE_DNS_STATUS_PENDING {
			view.lastError = lineErrors[row.LineFqdn+"#"+strconv.FormatUint(row.RootDomainID, 10)]
		}
		result[row.ID] = view
	}
	return result, nil
}

func userPackageDTO(p *ent.UserPackage, now time.Time, view packageDNSView) (*pb.UserPackage, error) {
	snapshot := &pb.UserPackageSnapshot{}
	if err := protojson.Unmarshal(p.PlanSnapshotJSON, snapshot); err != nil {
		return nil, err
	}
	reasons := packageEffectiveReasons(p, now)
	d := &pb.UserPackage{
		Id: p.ID, PlanId: p.PlanID, Name: p.Name, Snapshot: snapshot,
		CnameFqdn: p.CnameFqdn, StartedAt: timestamppb.New(p.StartedAt), ExpiresAt: timestamppb.New(p.ExpiresAt),
		CnameDeleteAfter: timestamppb.New(p.CnameDeleteAfter), Status: biz.PackageStatus(reasons),
		StopOnExhausted: p.StopOnExhausted, UsedBytes: p.UsedBytes, CurrentMonthStart: timestamppb.New(p.CurrentMonthStart),
		DnsStatus: view.status,
	}
	if p.Status == userpackage.StatusDELETED {
		d.Status = pb.UserPackageStatus_USER_PACKAGE_STATUS_DELETED
	}
	for _, reason := range reasons {
		d.DisableReasons = append(d.DisableReasons, pb.UserPackageDisableReason(pb.UserPackageDisableReason_value["USER_PACKAGE_DISABLE_REASON_"+reason]))
	}
	return d, nil
}

func adminUserPackageDTO(p *ent.UserPackage, now time.Time, view packageDNSView) (*pb.AdminUserPackage, error) {
	sold, err := userPackageDTO(p, now, view)
	if err != nil {
		return nil, err
	}
	return &pb.AdminUserPackage{
		Package: sold, UserId: p.UserID, LineGroupId: p.LineGroupID, BackupLineGroupId: p.BackupLineGroupID,
		RootDomainId: p.RootDomainID, RootDomain: p.RootDomain, DnsAccountId: p.DNSAccountID, LineFqdn: p.LineFqdn,
		Revision: p.Revision, AdminStopNote: p.AdminStopNote, LastDnsError: view.lastError,
	}, nil
}

func (r *UserPackageRepo) adminPackageDTO(ctx context.Context, c *ent.Client, p *ent.UserPackage) (*pb.AdminUserPackage, error) {
	now := r.dns.Nodes.Now()
	views, err := r.packageDNSViews(ctx, c, []*ent.UserPackage{p}, now, true)
	if err != nil {
		return nil, err
	}
	return adminUserPackageDTO(p, now, views[p.ID])
}

func (r *UserPackageRepo) Get(ctx context.Context, id uint64) (*pb.AdminUserPackage, error) {
	c := r.dns.Nodes.client
	p, err := readUserPackage(ctx, c, id, 0)
	if err != nil {
		return nil, err
	}
	return r.adminPackageDTO(ctx, c, p)
}

func (r *UserPackageRepo) GetOwned(ctx context.Context, customer uint32, id uint64) (*pb.UserPackage, error) {
	if customer == 0 {
		return nil, biz.UserPackageError("NOT_FOUND")
	}
	c := r.dns.Nodes.client
	p, err := readUserPackage(ctx, c, id, customer)
	if err != nil {
		return nil, err
	}
	return r.ownedPackageDTO(ctx, c, p)
}

func (r *UserPackageRepo) ownedPackageDTO(ctx context.Context, c *ent.Client, p *ent.UserPackage) (*pb.UserPackage, error) {
	now := r.dns.Nodes.Now()
	views, err := r.packageDNSViews(ctx, c, []*ent.UserPackage{p}, now, false)
	if err != nil {
		return nil, err
	}
	return userPackageDTO(p, now, views[p.ID])
}

func (r *UserPackageRepo) readList(ctx context.Context, checked *paging.PagingRequest, customer uint32) ([]*ent.UserPackage, uint64, error) {
	query := r.dns.Nodes.client.UserPackage.Query()
	if customer != 0 {
		query.Where(userpackage.UserIDEQ(uint64(customer)), userpackage.StatusNEQ(userpackage.StatusDELETED))
	}
	counter := query.Clone()
	if packageDefaultOrder(checked) {
		query.Order(userpackage.ByID())
	}
	repo := crud.NewRepository[ent.UserPackageQuery, ent.UserPackageSelect, ent.UserPackageCreate, ent.UserPackageCreateBulk,
		ent.UserPackageUpdate, ent.UserPackageUpdateOne, ent.UserPackageDelete, predicate.UserPackage, pb.UserPackage, ent.UserPackage](nil)
	filters, _, err := repo.BuildListSelectorWithPaging(query, checked)
	if err != nil {
		return nil, 0, err
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := counter.Modify(filters...).Count(ctx)
	return rows, uint64(total), err
}

func (r *UserPackageRepo) List(ctx context.Context, req *paging.PagingRequest) (*pb.ListAdminUserPackagesResponse, error) {
	q, err := preparePackageList(req, []string{"id", "name", "user_id", "plan_id", "cname_fqdn", "expires_at"},
		[]string{"package", "user_id", "line_group_id", "backup_line_group_id", "root_domain_id", "root_domain",
			"dns_account_id", "line_fqdn", "revision", "admin_stop_note", "last_dns_error"})
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	rows, total, err := r.readList(ctx, q, 0)
	if err != nil {
		return nil, err
	}
	now := r.dns.Nodes.Now()
	views, err := r.packageDNSViews(ctx, r.dns.Nodes.client, rows, now, true)
	if err != nil {
		return nil, err
	}
	result := &pb.ListAdminUserPackagesResponse{Total: total, Items: make([]*pb.AdminUserPackage, 0, len(rows))}
	for _, row := range rows {
		item, err := adminUserPackageDTO(row, now, views[row.ID])
		if err != nil {
			return nil, err
		}
		applyDTOFieldMask(item, mask)
		result.Items = append(result.Items, item)
	}
	return result, nil
}

func (r *UserPackageRepo) ListOwned(ctx context.Context, customer uint32, req *paging.PagingRequest) (*pb.ListUserPackagesResponse, error) {
	fields := []string{"id", "name", "plan_id", "cname_fqdn", "expires_at"}
	q, err := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields,
		ProjectFields: userPackageProjection, UnsignedFields: packageIDFields}, listquery.Scope{Portal: "user", UserID: uint64(customer)})
	if err != nil {
		return nil, err
	}
	mask := q.FieldMask
	q.FieldMask = nil
	rows, total, err := r.readList(ctx, q, customer)
	if err != nil {
		return nil, err
	}
	now := r.dns.Nodes.Now()
	views, err := r.packageDNSViews(ctx, r.dns.Nodes.client, rows, now, false)
	if err != nil {
		return nil, err
	}
	result := &pb.ListUserPackagesResponse{Total: total, Items: make([]*pb.UserPackage, 0, len(rows))}
	for _, row := range rows {
		item, err := userPackageDTO(row, now, views[row.ID])
		if err != nil {
			return nil, err
		}
		applyDTOFieldMask(item, mask)
		result.Items = append(result.Items, item)
	}
	return result, nil
}
