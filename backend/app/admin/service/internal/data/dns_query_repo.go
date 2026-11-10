package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
	"context"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func applyDTOFieldMask(value proto.Message, mask *fieldmaskpb.FieldMask) {
	if mask == nil || len(mask.Paths) == 0 {
		return
	}
	keep := map[string]bool{}
	for _, p := range mask.Paths {
		keep[p] = true
	}
	message := value.ProtoReflect()
	fields := message.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		if !keep[string(f.Name())] {
			message.Clear(f)
		}
	}
}
func (r *DNSRepo) GetRecord(ctx context.Context, id uint64) (*pb.DNSRecordState, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.DNSError("NOT_FOUND")
	}
	row, e := r.Nodes.client.DNSRecordState.Get(appViewer.NewSystemViewerContext(ctx), id)
	if ent.IsNotFound(e) {
		return nil, biz.DNSError("NOT_FOUND")
	}
	if e != nil {
		return nil, e
	}
	return r.recordDTO(ctx, row)
}
func (r *DNSRepo) recordDTO(ctx context.Context, row *ent.DNSRecordState) (*pb.DNSRecordState, error) {
	result := &pb.DNSRecordState{Id: row.ID, RootDomainId: row.RootDomainID, DnsAccountId: row.DNSAccountID, Provider: row.Provider, ZoneId: row.ZoneID, Fqdn: row.Fqdn, Kind: string(row.Kind), Operation: string(row.Operation), DesiredGeneration: row.DesiredGeneration, WrittenGeneration: row.WrittenGeneration, ReadbackGeneration: row.ReadbackGeneration, ProviderRecordId: row.ProviderRecordID, LastError: row.LastError, TaskId: row.TaskID, IntentGeneration: row.IntentGeneration, IntentOperation: row.IntentOperation, UpdatedAt: timestamppb.New(row.UpdatedAt)}
	if row.TaskID != 0 {
		task, e := r.Nodes.client.Outbox.Get(appViewer.NewSystemViewerContext(ctx), row.TaskID)
		if e != nil {
			return nil, e
		}
		result.TaskStatus = string(task.Status)
		if result.LastError == "" {
			result.LastError = task.LastError
		}
	}
	return result, nil
}
func (r *DNSRepo) ListAccounts(ctx context.Context, req *paging.PagingRequest) (*pb.ListDNSAccountsResponse, error) {
	fields := []string{"id", "name", "provider", "ttl", "enabled", "remark", "created_at", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, ProjectFields: fields, UnsignedFields: map[string]int{"id": 64, "ttl": 32}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	mask := checked.FieldMask
	checked.FieldMask = nil
	repo := crud.NewRepository[ent.DNSAccountQuery, ent.DNSAccountSelect, ent.DNSAccountCreate, ent.DNSAccountCreateBulk, ent.DNSAccountUpdate, ent.DNSAccountUpdateOne, ent.DNSAccountDelete, predicate.DNSAccount, pb.DNSAccount, ent.DNSAccount](mapper.NewCopierMapper[pb.DNSAccount, ent.DNSAccount]())
	q := r.Nodes.client.DNSAccount.Query()
	result, e := repo.ListWithPaging(appViewer.NewSystemViewerContext(ctx), q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	out := &pb.ListDNSAccountsResponse{Total: result.Total, Items: []*pb.DNSAccount{}}
	for _, item := range result.Items {
		row, e := r.GetAccount(ctx, item.Id)
		if e != nil {
			return nil, e
		}
		applyDTOFieldMask(row, mask)
		out.Items = append(out.Items, row)
	}
	return out, nil
}
func (r *DNSRepo) ListRoots(ctx context.Context, req *paging.PagingRequest) (*pb.ListRootDomainsResponse, error) {
	fields := []string{"id", "domain", "dns_account_id", "zone_id", "enabled", "remark", "created_at", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, ProjectFields: fields, UnsignedFields: map[string]int{"id": 64, "dns_account_id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	mask := checked.FieldMask
	checked.FieldMask = nil
	repo := crud.NewRepository[ent.RootDomainQuery, ent.RootDomainSelect, ent.RootDomainCreate, ent.RootDomainCreateBulk, ent.RootDomainUpdate, ent.RootDomainUpdateOne, ent.RootDomainDelete, predicate.RootDomain, pb.RootDomain, ent.RootDomain](mapper.NewCopierMapper[pb.RootDomain, ent.RootDomain]())
	q := r.Nodes.client.RootDomain.Query()
	result, e := repo.ListWithPaging(appViewer.NewSystemViewerContext(ctx), q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	out := &pb.ListRootDomainsResponse{Total: result.Total, Items: []*pb.RootDomain{}}
	for _, item := range result.Items {
		row, e := r.GetRoot(ctx, item.Id)
		if e != nil {
			return nil, e
		}
		applyDTOFieldMask(row, mask)
		out.Items = append(out.Items, row)
	}
	return out, nil
}
func (r *DNSRepo) ListRecords(ctx context.Context, req *paging.PagingRequest) (*pb.ListDNSRecordsResponse, error) {
	fields := []string{"id", "root_domain_id", "dns_account_id", "provider", "zone_id", "fqdn", "kind", "operation", "desired_generation", "written_generation", "readback_generation", "task_id", "last_error", "updated_at"}
	checked, e := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields, ProjectFields: fields, UnsignedFields: map[string]int{"id": 64, "root_domain_id": 64, "dns_account_id": 64, "desired_generation": 64, "written_generation": 64, "readback_generation": 64, "task_id": 64}}, listquery.Scope{Portal: "admin"})
	if e != nil {
		return nil, e
	}
	if e = validateNodeIDFilters(checked); e != nil {
		return nil, e
	}
	mask := checked.FieldMask
	checked.FieldMask = nil
	repo := crud.NewRepository[ent.DNSRecordStateQuery, ent.DNSRecordStateSelect, ent.DNSRecordStateCreate, ent.DNSRecordStateCreateBulk, ent.DNSRecordStateUpdate, ent.DNSRecordStateUpdateOne, ent.DNSRecordStateDelete, predicate.DNSRecordState, pb.DNSRecordState, ent.DNSRecordState](mapper.NewCopierMapper[pb.DNSRecordState, ent.DNSRecordState]())
	q := r.Nodes.client.DNSRecordState.Query()
	result, e := repo.ListWithPaging(appViewer.NewSystemViewerContext(ctx), q, q.Clone(), checked)
	if e != nil {
		return nil, e
	}
	out := &pb.ListDNSRecordsResponse{Total: result.Total, Items: []*pb.DNSRecordState{}}
	for _, item := range result.Items {
		row, e := r.GetRecord(ctx, item.Id)
		if e != nil {
			return nil, e
		}
		applyDTOFieldMask(row, mask)
		out.Items = append(out.Items, row)
	}
	return out, nil
}
