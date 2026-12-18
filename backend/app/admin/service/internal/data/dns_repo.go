package data

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsreconcileaction"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordstate"
	"cdn-go/app/admin/service/internal/data/ent/dnsrecordtask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/rootdomain"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	klog "github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// DNSReferenceChecks is extended by real M4-03/M5 tables, under the inventory fence.
type DNSReferenceChecks interface {
	KnownTables() []string
	AccountReferenced(context.Context, *ent.Client, uint64) (bool, error)
	RootReferenced(context.Context, *ent.Client, uint64) (bool, error)
}

type DNSRepo struct {
	Nodes           *NodeRepo
	System          *SystemRepo
	Secrets         biz.SecretStore
	BuildProvider   func(dnsprovider.Config) (dnsprovider.Provider, error)
	References      []DNSReferenceChecks
	LineGuard       func(context.Context, *ent.Client, *ent.DNSRecordTask) error
	MonitorGuard    func(context.Context, *ent.Client, *ent.DNSRecordTask) error
	MonitorReadback func(context.Context, *ent.Tx, *ent.DNSRecordTask) error
	PackageDNS      *UserPackageRepo
}

func NewDNSRepo(nodes *NodeRepo, system *SystemRepo, secrets biz.SecretStore) *DNSRepo {
	return &DNSRepo{Nodes: nodes, System: system, Secrets: secrets, BuildProvider: dnsprovider.New}
}

func dnsCredentialAAD(id uint64) string {
	return "master:dns-account:" + strconv.FormatUint(id, 10) + ":credentials"
}

// Retain the cause without exposing a provider response or credential parser text.
// The provider Error type carries only a classified kind and a sanitized code,
// so logging it is safe and makes provider failures diagnosable on a real node.
func dnsProviderFailure(err error) error {
	klog.Warnf("dns provider failure: %v", err)
	return errors.Join(biz.DNSError(dnsFailureReason(err)), &biz.TaskExecutionError{Cause: err})
}

// dnsFailureReason tells the operator what kind of provider failure this is. / 区分拒绝、限流、线路为空与连接故障
func dnsFailureReason(err error) string {
	var native *dnsprovider.Error
	if !errors.As(err, &native) {
		return "PROVIDER_UNAVAILABLE"
	}
	switch native.Kind {
	case dnsprovider.RateLimited:
		return "PROVIDER_RATE_LIMITED"
	case dnsprovider.Precondition:
		if native.Code == "LINES_UNVERIFIED" {
			return "PROVIDER_LINES_EMPTY"
		}
		return "PROVIDER_REJECTED"
	case dnsprovider.Unauthorized, dnsprovider.Remote, dnsprovider.Invalid, dnsprovider.Conflict, dnsprovider.Unsupported, dnsprovider.NotFound:
		return "PROVIDER_REJECTED"
	default:
		return "PROVIDER_UNAVAILABLE"
	}
}
func dnsAccountRow(ctx context.Context, c *ent.Client, id uint64) (*ent.DNSAccount, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.DNSError("NOT_FOUND")
	}
	r, e := c.DNSAccount.Get(ctx, id)
	if ent.IsNotFound(e) {
		return nil, biz.DNSError("NOT_FOUND")
	}
	return r, e
}
func dnsRootRow(ctx context.Context, c *ent.Client, id uint64) (*ent.RootDomain, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.DNSError("NOT_FOUND")
	}
	r, e := c.RootDomain.Get(ctx, id)
	if ent.IsNotFound(e) {
		return nil, biz.DNSError("NOT_FOUND")
	}
	return r, e
}
func (r *DNSRepo) accountCredentials(row *ent.DNSAccount) (biz.DNSCredentials, error) {
	if r.Secrets == nil {
		return biz.DNSCredentials{}, biz.DNSError("KEYRING_REQUIRED")
	}
	raw, e := r.Secrets.Open(dnsCredentialAAD(row.ID), row.CredentialsCiphertext)
	defer clear(raw)
	if e != nil {
		return biz.DNSCredentials{}, dnsProviderFailure(e)
	}
	return biz.ParseDNSCredentials(row.Provider, string(raw))
}
func (r *DNSRepo) provider(row *ent.DNSAccount) (dnsprovider.Provider, error) {
	d, e := r.accountCredentials(row)
	if e != nil {
		return nil, e
	}
	p, e := r.BuildProvider(d.Config(row.Provider))
	if e != nil {
		return nil, dnsProviderFailure(e)
	}
	return p, nil
}
func (r *DNSRepo) accountDTO(row *ent.DNSAccount) (*pb.DNSAccount, error) {
	d, e := r.accountCredentials(row)
	if e != nil {
		return nil, e
	}
	suffix := map[string]string{}
	for k, v := range d.Credentials {
		suffix[k] = secretLastFour(v)
	}
	return &pb.DNSAccount{Id: row.ID, Name: trans.Ptr(row.Name), Provider: trans.Ptr(row.Provider), Ttl: trans.Ptr(row.TTL), Enabled: trans.Ptr(row.Enabled), Remark: trans.Ptr(row.Remark), CredentialsSet: true, CredentialsLastFour: suffix, Revision: row.Revision, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}, nil
}
func rootDomainDTO(row *ent.RootDomain) *pb.RootDomain {
	return &pb.RootDomain{Id: row.ID, Domain: trans.Ptr(row.Domain), DnsAccountId: trans.Ptr(row.DNSAccountID), ZoneId: row.ZoneID, Enabled: trans.Ptr(row.Enabled), Remark: trans.Ptr(row.Remark), Revision: row.Revision, CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
}
func (r *DNSRepo) GetAccount(ctx context.Context, id uint64) (*pb.DNSAccount, error) {
	row, e := dnsAccountRow(appViewer.NewSystemViewerContext(ctx), r.Nodes.client, id)
	if e != nil {
		return nil, e
	}
	return r.accountDTO(row)
}
func (r *DNSRepo) GetRoot(ctx context.Context, id uint64) (*pb.RootDomain, error) {
	row, e := dnsRootRow(appViewer.NewSystemViewerContext(ctx), r.Nodes.client, id)
	if e != nil {
		return nil, e
	}
	return rootDomainDTO(row), nil
}
func validDNSAccountInput(d *pb.DNSAccount) bool {
	return d != nil && d.Id == 0 && d.Revision == 0 && !d.CredentialsSet && len(d.CredentialsLastFour) == 0 && d.CreatedAt == nil && d.UpdatedAt == nil
}
func validateDNSAccount(d *pb.DNSAccount) error {
	if strings.TrimSpace(d.GetName()) == "" || len(d.GetName()) > 100 || d.GetTtl() == 0 || len(d.GetRemark()) > 2000 {
		return biz.DNSError("INVALID_ACCOUNT")
	}
	name := strings.TrimSpace(d.GetName())
	d.Name = &name
	return nil
}
func (r *DNSRepo) sealAccount(id uint64, d biz.DNSCredentials) (string, error) {
	if r.Secrets == nil {
		return "", biz.DNSError("KEYRING_REQUIRED")
	}
	raw, e := json.Marshal(d)
	if e != nil {
		return "", e
	}
	defer clear(raw)
	return r.Secrets.Seal(dnsCredentialAAD(id), raw)
}
func (r *DNSRepo) CreateAccount(ctx context.Context, q *pb.CreateDNSAccountRequest) (result *pb.DNSAccount, err error) {
	if q == nil || !validDNSAccountInput(q.Data) {
		return nil, biz.DNSError("INVALID_ACCOUNT")
	}
	d := q.Data
	if err = validateDNSAccount(d); err != nil {
		return nil, err
	}
	cred, e := biz.ParseDNSCredentials(d.GetProvider(), d.GetCredentialsJson())
	if e != nil {
		return nil, e
	}
	if r.Nodes.License != nil {
		if e = biz.GuardBusiness(ctx, r.Nodes.License); e != nil {
			return nil, e
		}
	}
	p, e := r.BuildProvider(cred.Config(d.GetProvider()))
	if e != nil {
		return nil, dnsProviderFailure(e)
	}
	if e = p.VerifyCredentials(ctx); e != nil {
		return nil, dnsProviderFailure(e)
	}
	enabled := true
	if d.Enabled != nil {
		enabled = *d.Enabled
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := tx.DNSAccount.Create().SetName(d.GetName()).SetProvider(d.GetProvider()).SetCredentialsCiphertext("").SetTTL(d.GetTtl()).SetEnabled(enabled).SetRemark(d.GetRemark()).Save(ctx)
		if e != nil {
			return e
		}
		sealed, e := r.sealAccount(row.ID, cred)
		if e != nil {
			return e
		}
		row, e = tx.DNSAccount.UpdateOne(row).SetCredentialsCiphertext(sealed).Save(ctx)
		if e != nil {
			return e
		}
		result, e = r.accountDTO(row)
		return e
	})
	return result, err
}

// targetZones includes actual roots and unfinished task snapshots; sorted identity is a CAS input.
func (r *DNSRepo) targetZones(ctx context.Context, c *ent.Client, id uint64) ([]dnsprovider.Zone, error) {
	account, e := dnsAccountRow(ctx, c, id)
	if e != nil {
		return nil, e
	}
	roots, e := c.RootDomain.Query().Where(rootdomain.DNSAccountIDEQ(id)).All(ctx)
	if e != nil {
		return nil, e
	}
	byKey := map[string]dnsprovider.Zone{}
	add := func(z dnsprovider.Zone) { byKey[z.Provider+"\x00"+z.Name+"\x00"+z.ID] = z }
	for _, root := range roots {
		add(dnsprovider.Zone{Provider: account.Provider, Name: root.Domain, ID: root.ZoneID})
	}
	tasks, e := c.DNSRecordTask.Query().Where(dnsrecordtask.DNSAccountIDSnapshotEQ(id), dnsUnfinishedTask()).All(ctx)
	if e != nil {
		return nil, e
	}
	for _, task := range tasks {
		add(dnsprovider.Zone{Provider: task.ProviderSnapshot, Name: task.ZoneNameSnapshot, ID: task.ZoneIDSnapshot})
	}
	actions, e := c.DNSReconcileAction.Query().Where(dnsreconcileaction.DNSAccountIDEQ(id), dnsreconcileaction.Or(dnsreconcileaction.HasOutboxWith(outbox.StatusNotIn(outbox.StatusSUCCEEDED, outbox.StatusFAILED, outbox.StatusCANCELLED)), dnsreconcileaction.And(dnsreconcileaction.IntentStartedEQ(true), dnsreconcileaction.ReadbackConfirmedEQ(false)))).All(ctx)
	if e != nil {
		return nil, e
	}
	for _, action := range actions {
		var snapshot biz.DNSReconcileSnapshot
		if e = json.Unmarshal(action.ApprovalJSON, &snapshot); e != nil {
			return nil, e
		}
		add(snapshot.Target.Zone)
	}
	result := make([]dnsprovider.Zone, 0, len(byKey))
	for _, z := range byKey {
		result = append(result, z)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		return a.Provider+"\x00"+a.Name+"\x00"+a.ID < b.Provider+"\x00"+b.Name+"\x00"+b.ID
	})
	return result, nil
}
func verifyDNSTargets(ctx context.Context, p dnsprovider.Provider, zones []dnsprovider.Zone) error {
	if e := p.VerifyCredentials(ctx); e != nil {
		return dnsProviderFailure(e)
	}
	for _, want := range zones {
		if p.Capabilities().Provider != want.Provider {
			return biz.DNSError("TARGET_CHANGED")
		}
		got, e := p.FindZone(ctx, want.Name)
		if e != nil {
			return dnsProviderFailure(e)
		}
		if got != want {
			return biz.DNSError("TARGET_CHANGED")
		}
	}
	return nil
}
func (r *DNSRepo) accountUsed(ctx context.Context, c *ent.Client, id uint64) (bool, error) {
	z, e := r.targetZones(ctx, c, id)
	if e != nil || len(z) > 0 {
		return len(z) > 0, e
	}
	for _, refs := range r.References {
		used, e := refs.AccountReferenced(ctx, c, id)
		if used || e != nil {
			return used, e
		}
	}
	return false, checkDNSFutureReferences(ctx, c, r.Nodes.driver, r.knownReferenceTables())
}
func (r *DNSRepo) UpdateAccount(ctx context.Context, q *pb.UpdateDNSAccountRequest) (result *pb.DNSAccount, err error) {
	if q == nil || !validDNSAccountInput(q.Data) || !biz.ValidNodeID(q.Id) {
		return nil, biz.DNSError("INVALID_ACCOUNT")
	}
	fields, e := biz.NodeUpdateFields(q.GetUpdateMask().GetPaths(), "name", "provider", "credentials_json", "ttl", "enabled", "remark")
	if e != nil {
		return nil, e
	}
	if q.Data.CredentialsJson != nil && !fields["credentials_json"] {
		return nil, biz.DNSError("INVALID_MASK")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	current, e := dnsAccountRow(ctx, r.Nodes.client, q.Id)
	if e != nil {
		return nil, e
	}
	if current.Revision != q.Revision {
		return nil, biz.DNSError("CONFLICT_REVISION")
	}
	d, e := r.accountDTO(current)
	if e != nil {
		return nil, e
	}
	mergeNodeFields(d, q.Data, fields)
	if e = validateDNSAccount(d); e != nil {
		return nil, e
	}
	providerChanged := d.GetProvider() != current.Provider
	if providerChanged && !fields["credentials_json"] {
		return nil, biz.DNSError("INVALID_CREDENTIALS")
	}
	if r.Nodes.License != nil {
		if e = biz.GuardBusiness(ctx, r.Nodes.License); e != nil {
			return nil, e
		}
	}
	var credential biz.DNSCredentials
	var validated []dnsprovider.Zone
	if fields["credentials_json"] {
		credential, e = biz.ParseDNSCredentials(d.GetProvider(), d.GetCredentialsJson())
		if e != nil {
			return nil, e
		}
		validated, e = r.targetZones(ctx, r.Nodes.client, q.Id)
		if e != nil {
			return nil, e
		}
		if providerChanged {
			used, e := r.accountUsed(ctx, r.Nodes.client, q.Id)
			if e != nil {
				return nil, e
			}
			if used {
				return nil, biz.DNSError("IN_USE")
			}
		}
		p, e := r.BuildProvider(credential.Config(d.GetProvider()))
		if e != nil {
			return nil, dnsProviderFailure(e)
		}
		if e = verifyDNSTargets(ctx, p, validated); e != nil {
			return nil, e
		}
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, e := dnsAccountRow(ctx, tx.Client(), q.Id)
		if e != nil {
			return e
		}
		if row.Revision != q.Revision {
			return biz.DNSError("CONFLICT_REVISION")
		}
		if providerChanged {
			used, e := r.accountUsed(ctx, tx.Client(), q.Id)
			if e != nil {
				return e
			}
			if used {
				return biz.DNSError("IN_USE")
			}
		}
		update := tx.DNSAccount.UpdateOne(row).SetName(d.GetName()).SetProvider(d.GetProvider()).SetTTL(d.GetTtl()).SetEnabled(d.GetEnabled()).SetRemark(d.GetRemark()).AddRevision(1)
		if fields["credentials_json"] {
			now, e := r.targetZones(ctx, tx.Client(), q.Id)
			if e != nil {
				return e
			}
			if !slices.Equal(now, validated) {
				return biz.DNSError("TARGET_CHANGED")
			}
			sealed, e := r.sealAccount(row.ID, credential)
			if e != nil {
				return e
			}
			update.SetCredentialsCiphertext(sealed).AddCredentialRevision(1)
		}
		row, e = update.Save(ctx)
		if e != nil {
			return e
		}
		result, e = r.accountDTO(row)
		return e
	})
	return result, err
}
func (r *DNSRepo) DeleteAccount(ctx context.Context, id uint64) error {
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := dnsAccountRow(ctx, tx.Client(), id); e != nil {
			return e
		}
		used, e := r.accountUsed(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if used {
			return biz.DNSError("IN_USE")
		}
		return tx.DNSAccount.DeleteOneID(id).Exec(ctx)
	})
}
func (r *DNSRepo) TestConnection(ctx context.Context, id uint64) error {
	a, e := dnsAccountRow(appViewer.NewSystemViewerContext(ctx), r.Nodes.client, id)
	if e != nil {
		return e
	}
	p, e := r.provider(a)
	if e != nil {
		return e
	}
	if e = p.VerifyCredentials(ctx); e != nil {
		return dnsProviderFailure(e)
	}
	return nil
}

func validDNSRootInput(d *pb.RootDomain) bool {
	return d != nil && d.Id == 0 && d.Revision == 0 && d.ZoneId == "" && d.CreatedAt == nil && d.UpdatedAt == nil
}
func (r *DNSRepo) resolveRoot(ctx context.Context, d *pb.RootDomain) (*ent.DNSAccount, dnsprovider.Zone, error) {
	name, e := biz.DNSName(d.GetDomain())
	if e != nil {
		return nil, dnsprovider.Zone{}, e
	}
	d.Domain = &name
	if len(d.GetRemark()) > 2000 {
		return nil, dnsprovider.Zone{}, biz.DNSError("INVALID_ROOT")
	}
	a, e := dnsAccountRow(ctx, r.Nodes.client, d.GetDnsAccountId())
	if e != nil {
		return nil, dnsprovider.Zone{}, e
	}
	p, e := r.provider(a)
	if e != nil {
		return nil, dnsprovider.Zone{}, e
	}
	z, e := p.FindZone(ctx, name)
	if e != nil {
		return nil, z, dnsProviderFailure(e)
	}
	if z.Name != name || z.Provider != a.Provider || z.ID == "" {
		return nil, z, biz.DNSError("TARGET_CHANGED")
	}
	return a, z, nil
}
func (r *DNSRepo) CreateRoot(ctx context.Context, q *pb.CreateRootDomainRequest) (result *pb.RootDomain, err error) {
	if q == nil || !validDNSRootInput(q.Data) {
		return nil, biz.DNSError("INVALID_ROOT")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	if r.Nodes.License != nil {
		if e := biz.GuardBusiness(ctx, r.Nodes.License); e != nil {
			return nil, e
		}
	}
	a, z, e := r.resolveRoot(ctx, q.Data)
	if e != nil {
		return nil, e
	}
	enabled := true
	if q.Data.Enabled != nil {
		enabled = *q.Data.Enabled
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		current, e := dnsAccountRow(ctx, tx.Client(), a.ID)
		if e != nil {
			return e
		}
		if current.Revision != a.Revision {
			return biz.DNSError("CONFLICT_REVISION")
		}
		row, e := tx.RootDomain.Create().SetDomain(z.Name).SetDNSAccountID(a.ID).SetZoneID(z.ID).SetEnabled(enabled).SetRemark(q.Data.GetRemark()).Save(ctx)
		if ent.IsConstraintError(e) {
			return biz.DNSError("DOMAIN_DUPLICATE")
		}
		if e == nil {
			result = rootDomainDTO(row)
		}
		return e
	})
	return result, err
}
func (r *DNSRepo) rootUsed(ctx context.Context, c *ent.Client, id uint64) (bool, error) {
	busy, e := c.DNSReconcileAction.Query().Where(dnsreconcileaction.RootDomainIDEQ(id), dnsreconcileaction.Or(dnsreconcileaction.HasOutboxWith(outbox.StatusNotIn(outbox.StatusSUCCEEDED, outbox.StatusFAILED, outbox.StatusCANCELLED)), dnsreconcileaction.And(dnsreconcileaction.IntentStartedEQ(true), dnsreconcileaction.ReadbackConfirmedEQ(false)))).Exist(ctx)
	if e != nil || busy {
		return busy, e
	}
	states, e := c.DNSRecordState.Query().Where(dnsrecordstate.RootDomainIDEQ(id)).All(ctx)
	if e != nil {
		return false, e
	}
	for _, s := range states {
		if s.ProviderRecordID != "" || s.IntentGeneration != 0 || s.ReadbackGeneration != s.DesiredGeneration {
			return true, nil
		}
	}
	used, e := c.DNSRecordTask.Query().Where(dnsrecordtask.RootDomainIDSnapshotEQ(id), dnsUnfinishedTask()).Exist(ctx)
	if e != nil || used {
		return used, e
	}
	for _, refs := range r.References {
		used, e := refs.RootReferenced(ctx, c, id)
		if used || e != nil {
			return used, e
		}
	}
	return false, checkDNSFutureReferences(ctx, c, r.Nodes.driver, r.knownReferenceTables())
}
func (r *DNSRepo) UpdateRoot(ctx context.Context, q *pb.UpdateRootDomainRequest) (result *pb.RootDomain, err error) {
	if q == nil || !validDNSRootInput(q.Data) || !biz.ValidNodeID(q.Id) {
		return nil, biz.DNSError("INVALID_ROOT")
	}
	fields, e := biz.NodeUpdateFields(q.GetUpdateMask().GetPaths(), "domain", "dns_account_id", "enabled", "remark")
	if e != nil {
		return nil, e
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	row, e := dnsRootRow(ctx, r.Nodes.client, q.Id)
	if e != nil {
		return nil, e
	}
	if row.Revision != q.Revision {
		return nil, biz.DNSError("CONFLICT_REVISION")
	}
	d := rootDomainDTO(row)
	mergeNodeFields(d, q.Data, fields)
	if len(d.GetRemark()) > 2000 {
		return nil, biz.DNSError("INVALID_ROOT")
	}
	name, e := biz.DNSName(d.GetDomain())
	if e != nil {
		return nil, e
	}
	d.Domain = &name
	changed := name != row.Domain || d.GetDnsAccountId() != row.DNSAccountID
	var a *ent.DNSAccount
	z := dnsprovider.Zone{ID: row.ZoneID}
	if changed {
		used, e := r.rootUsed(ctx, r.Nodes.client, q.Id)
		if e != nil {
			return nil, e
		}
		if used {
			return nil, biz.DNSError("IN_USE")
		}
		if r.Nodes.License != nil {
			if e = biz.GuardBusiness(ctx, r.Nodes.License); e != nil {
				return nil, e
			}
		}
		a, z, e = r.resolveRoot(ctx, d)
		if e != nil {
			return nil, e
		}
	}
	err = r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		current, e := dnsRootRow(ctx, tx.Client(), q.Id)
		if e != nil {
			return e
		}
		if current.Revision != q.Revision {
			return biz.DNSError("CONFLICT_REVISION")
		}
		if changed {
			used, e := r.rootUsed(ctx, tx.Client(), q.Id)
			if e != nil {
				return e
			}
			if used {
				return biz.DNSError("IN_USE")
			}
			account, e := dnsAccountRow(ctx, tx.Client(), a.ID)
			if e != nil {
				return e
			}
			if account.Revision != a.Revision {
				return biz.DNSError("CONFLICT_REVISION")
			}
		}
		next, e := tx.RootDomain.UpdateOne(current).SetDomain(name).SetDNSAccountID(d.GetDnsAccountId()).SetZoneID(z.ID).SetEnabled(d.GetEnabled()).SetRemark(d.GetRemark()).AddRevision(1).Save(ctx)
		if ent.IsConstraintError(e) {
			return biz.DNSError("DOMAIN_DUPLICATE")
		}
		if e == nil {
			result = rootDomainDTO(next)
		}
		return e
	})
	return result, err
}
func (r *DNSRepo) DeleteRoot(ctx context.Context, id uint64) error {
	return r.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if _, e := dnsRootRow(ctx, tx.Client(), id); e != nil {
			return e
		}
		used, e := r.rootUsed(ctx, tx.Client(), id)
		if e != nil {
			return e
		}
		if used {
			return biz.DNSError("IN_USE")
		}
		return tx.RootDomain.DeleteOneID(id).Exec(ctx)
	})
}

// Future resource shapes are not guessed. Their first real producer must install reference queries.
func checkDNSFutureReferences(ctx context.Context, c *ent.Client, driver string, known []string) error {
	query := "SELECT name FROM sqlite_master WHERE type='table'"
	if driver == "postgres" {
		query = "SELECT table_name FROM information_schema.tables WHERE table_schema=current_schema()"
	}
	rows, e := c.QueryContext(ctx, query)
	if e != nil {
		return e
	}
	var names []string
	for rows.Next() {
		var name string
		if e = rows.Scan(&name); e != nil {
			_ = rows.Close()
			return e
		}
		if slices.Contains(known, name) {
			continue
		}
		if strings.HasPrefix(name, "cdn_line_") || strings.HasPrefix(name, "cdn_package_") || strings.HasPrefix(name, "cdn_user_package") || strings.HasPrefix(name, "cdn_dns_") && !slices.Contains([]string{"cdn_dns_account", "cdn_dns_record_state", "cdn_dns_record_task"}, name) {
			names = append(names, name)
		}
	}
	e = rows.Err()
	_ = rows.Close()
	if e != nil {
		return e
	}
	for _, name := range names {
		rows, e = c.QueryContext(ctx, "SELECT COUNT(*) FROM \""+strings.ReplaceAll(name, "\"", "\"\"")+"\"")
		if e != nil {
			return e
		}
		var count int64
		if rows.Next() {
			e = rows.Scan(&count)
		}
		if e == nil {
			e = rows.Err()
		}
		_ = rows.Close()
		if e != nil {
			return e
		}
		if count > 0 {
			return biz.DNSError("REFERENCE_ADAPTER_REQUIRED")
		}
	}
	return nil
}

func (r *DNSRepo) knownReferenceTables() []string {
	tables := []string{"cdn_dns_reconcile_action"}
	for _, refs := range r.References {
		tables = append(tables, refs.KnownTables()...)
	}
	return tables
}

// DNS task references stay live only until their durable outbox reaches a terminal state.
func dnsUnfinishedTask() predicate.DNSRecordTask {
	return dnsrecordtask.HasOutboxWith(outbox.StatusNotIn(outbox.StatusSUCCEEDED, outbox.StatusFAILED, outbox.StatusCANCELLED))
}
