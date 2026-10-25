package data

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/dnsaccount"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	"github.com/stretchr/testify/require"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// An in-memory provider, not a live recording or production environment override.
type m402Provider struct {
	mu                                         sync.Mutex
	rows                                       map[string]dnsprovider.Record
	next, creates, updates, deletes            int
	loseCreate, loseUpdate, loseDelete, reject bool
	verifyHook                                 func()
}
type m402AccountProvider struct {
	store  *m402Provider
	config dnsprovider.Config
}

func (p *m402AccountProvider) Capabilities() dnsprovider.Capabilities {
	return dnsprovider.Capabilities{Provider: p.config.Provider, Lines: true, Weights: true, RecordSets: p.config.Provider == "huaweicloud", Pagination: true}
}
func (p *m402AccountProvider) VerifyCredentials(ctx context.Context) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if p.store.verifyHook != nil {
		hook := p.store.verifyHook
		p.store.verifyHook = nil
		hook()
	}
	if p.config.Credentials["api_token"] == "FAKE_M402_DENIED" {
		return &dnsprovider.Error{Kind: dnsprovider.Unauthorized}
	}
	return nil
}
func (p *m402AccountProvider) FindZone(ctx context.Context, name string) (dnsprovider.Zone, error) {
	if e := p.VerifyCredentials(ctx); e != nil {
		return dnsprovider.Zone{}, e
	}
	z := dnsprovider.Zone{Provider: p.config.Provider, ID: "zone-1", Name: name}
	if p.config.Credentials["api_token"] == "FAKE_M402_WRONG_ZONE" {
		z.ID = "zone-elsewhere"
	}
	return z, nil
}
func (p *m402AccountProvider) Lines(ctx context.Context, z dnsprovider.Zone) ([]dnsprovider.Line, error) {
	got, e := p.FindZone(ctx, z.Name)
	if e != nil {
		return nil, e
	}
	if got != z {
		return nil, &dnsprovider.Error{Kind: dnsprovider.Conflict}
	}
	return []dnsprovider.Line{{Code: "DEFAULT", ProviderID: "default"}}, nil
}
func (p *m402AccountProvider) ListRecords(ctx context.Context, z dnsprovider.Zone, f dnsprovider.RecordFilter) ([]dnsprovider.Record, error) {
	if _, e := p.Lines(ctx, z); e != nil {
		return nil, e
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	result := []dnsprovider.Record{}
	for _, r := range p.store.rows {
		if (f.ID == "" || f.ID == r.ID) && (f.Name == "" || f.Name == r.Name) && (f.Type == "" || f.Type == r.Type) && (f.Line == "" || f.Line == r.Line) {
			r.Values = slices.Clone(r.Values)
			result = append(result, r)
		}
	}
	return result, nil
}
func (p *m402AccountProvider) UpsertRecord(ctx context.Context, z dnsprovider.Zone, r dnsprovider.Record) (dnsprovider.Record, error) {
	if _, e := p.Lines(ctx, z); e != nil {
		return dnsprovider.Record{}, e
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if p.store.reject {
		return dnsprovider.Record{}, &dnsprovider.Error{Kind: dnsprovider.Unauthorized}
	}
	create := r.ID == ""
	if create {
		p.store.next++
		r.ID = fmt.Sprintf("native-%d", p.store.next)
		p.store.creates++
	} else {
		p.store.updates++
	}
	r.ZoneID = z.ID
	r.Enabled = true
	r.State = "ACTIVE"
	r.NativeLineID = "default"
	r.Values = slices.Clone(r.Values)
	p.store.rows[r.ID] = r
	if create && p.store.loseCreate {
		p.store.loseCreate = false
		return dnsprovider.Record{}, &dnsprovider.Error{Kind: dnsprovider.Transport, Uncertain: true}
	}
	if !create && p.store.loseUpdate {
		p.store.loseUpdate = false
		return r, &dnsprovider.Error{Kind: dnsprovider.Transport, Uncertain: true, PartialRecordID: r.ID}
	}
	return r, nil
}
func (p *m402AccountProvider) DeleteRecord(ctx context.Context, z dnsprovider.Zone, id string) error {
	if _, e := p.Lines(ctx, z); e != nil {
		return e
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	delete(p.store.rows, id)
	p.store.deletes++
	if p.store.loseDelete {
		p.store.loseDelete = false
		return &dnsprovider.Error{Kind: dnsprovider.Transport, Uncertain: true, PartialRecordID: id}
	}
	return nil
}

type m402Fixture struct {
	repo     *DNSRepo
	provider *m402Provider
	now      time.Time
	ctx      context.Context
	account  *pb.DNSAccount
	root     *pb.RootDomain
}

func m402Credentials(token string) string {
	raw, _ := json.Marshal(biz.DNSCredentials{Credentials: map[string]string{"api_token": token}})
	return string(raw)
}
func newM402(t *testing.T, c *ent.Client, driver string) *m402Fixture {
	t.Helper()
	ctx := appViewer.NewSystemViewerContext(t.Context())
	keys, e := crypto.NewKeyring("m402-fake", map[string][]byte{"m402-fake": bytes.Repeat([]byte{42}, 32)})
	require.NoError(t, e)
	f := &m402Fixture{now: time.Now().UTC(), ctx: ctx, provider: &m402Provider{rows: map[string]dnsprovider.Record{}}}
	nodes := NewNodeRepo(c, driver, nil)
	nodes.Now = func() time.Time { return f.now }
	customers := &CustomerRepo{client: c, driver: driver, secrets: keys, Now: nodes.Now}
	f.repo = NewDNSRepo(nodes, NewSystemRepo(customers), keys)
	f.repo.BuildProvider = func(config dnsprovider.Config) (dnsprovider.Provider, error) {
		return &m402AccountProvider{store: f.provider, config: config}, nil
	}
	f.account, e = f.repo.CreateAccount(ctx, &pb.CreateDNSAccountRequest{Data: &pb.DNSAccount{Name: trans.Ptr("FAKE_M402 account"), Provider: trans.Ptr("cloudflare"), CredentialsJson: trans.Ptr(m402Credentials("FAKE_M402_TOKEN_0001")), Ttl: trans.Ptr(uint32(600))}})
	require.NoError(t, e)
	f.root, e = f.repo.CreateRoot(ctx, &pb.CreateRootDomainRequest{Data: &pb.RootDomain{Domain: trans.Ptr("EXAMPLE.CO.UK."), DnsAccountId: trans.Ptr(f.account.Id)}})
	require.NoError(t, e)
	return f
}
func (f *m402Fixture) desired(value string) biz.DNSDesired {
	return biz.DNSDesired{Key: "FAKE_M402_line_default", Kind: "LINE_A", Operation: "UPSERT", RootDomainID: f.root.Id, Record: dnsprovider.Record{Name: "m402.example.co.uk", Type: "A", Values: []string{value}, TTL: 600, Line: "DEFAULT"}}
}
func (f *m402Fixture) claim(t *testing.T) *biz.TaskJob {
	t.Helper()
	job, e := f.repo.System.ClaimTask(f.ctx, f.now, []string{biz.DNSRecordTaskType})
	require.NoError(t, e)
	require.NotNil(t, job)
	return job
}
func (f *m402Fixture) run(t *testing.T, job *biz.TaskJob) error {
	t.Helper()
	e := f.repo.Execute(f.ctx, job)
	reason := ""
	var cancellation *biz.TaskCancellation
	if errors.As(e, &cancellation) {
		reason = cancellation.Reason
	}
	require.NoError(t, f.repo.System.FinishTask(f.ctx, job, f.now, e, reason))
	return e
}
func (f *m402Fixture) advance() { f.now = f.now.Add(time.Minute + time.Second) }

// U-056 / R-DNS-01/05/06: current credentials are validated without rebinding a zone.
func TestM402AccountsTargetsAndCredentials(t *testing.T) {
	runM402Accounts(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM402Accounts(t *testing.T, c *ent.Client, driver string) {
	f := newM402(t, c, driver)
	r := f.repo
	ctx := f.ctx
	require.Equal(t, "example.co.uk", f.root.GetDomain())
	require.Equal(t, "zone-1", f.root.ZoneId)
	roots, e := r.ListRoots(ctx, &paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"zone_id":"zone-1"}`}})
	require.NoError(t, e)
	require.Len(t, roots.Items, 1)
	raw, e := protojson.Marshal(f.account)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "FAKE_M402_TOKEN")
	require.Equal(t, "0001", f.account.CredentialsLastFour["api_token"])
	row, e := c.DNSAccount.Get(ctx, f.account.Id)
	require.NoError(t, e)
	require.NotContains(t, row.CredentialsCiphertext, "FAKE_M402")
	_, e = r.Secrets.Open(dnsCredentialAAD(row.ID+1), row.CredentialsCiphertext)
	require.Error(t, e, "AAD prevents cross-account substitution")
	require.Error(t, r.DeleteAccount(ctx, row.ID))
	_, e = r.UpdateAccount(ctx, &pb.UpdateDNSAccountRequest{Id: row.ID, Revision: row.Revision, Data: &pb.DNSAccount{Provider: trans.Ptr("aliyun")}, UpdateMask: m301Mask("provider")})
	require.Error(t, e)
	for _, token := range []string{"FAKE_M402_WRONG_ZONE", "FAKE_M402_DENIED"} {
		_, e = r.UpdateAccount(ctx, &pb.UpdateDNSAccountRequest{Id: row.ID, Revision: row.Revision, Data: &pb.DNSAccount{CredentialsJson: trans.Ptr(m402Credentials(token))}, UpdateMask: m301Mask("credentials_json")})
		require.Error(t, e)
		after, e := c.DNSAccount.Get(ctx, row.ID)
		require.NoError(t, e)
		require.Equal(t, row.CredentialsCiphertext, after.CredentialsCiphertext)
	}
	updated, e := r.UpdateAccount(ctx, &pb.UpdateDNSAccountRequest{Id: row.ID, Revision: row.Revision, Data: &pb.DNSAccount{CredentialsJson: trans.Ptr(m402Credentials("FAKE_M402_TOKEN_0002"))}, UpdateMask: m301Mask("credentials_json")})
	require.NoError(t, e)
	require.Equal(t, "0002", updated.CredentialsLastFour["api_token"])
	_, e = r.UpdateAccount(ctx, &pb.UpdateDNSAccountRequest{Id: row.ID, Revision: row.Revision, Data: &pb.DNSAccount{Name: trans.Ptr("stale")}, UpdateMask: m301Mask("name")})
	require.Error(t, e)
	_, e = r.CreateRoot(ctx, &pb.CreateRootDomainRequest{Data: &pb.RootDomain{Domain: trans.Ptr("example.co.uk"), DnsAccountId: trans.Ptr(row.ID)}})
	require.Error(t, e)
	_, e = r.CreateRoot(ctx, &pb.CreateRootDomainRequest{Data: &pb.RootDomain{Domain: trans.Ptr("example.test"), DnsAccountId: trans.Ptr(row.ID), ZoneId: "client-controlled"}})
	require.Error(t, e)
	_, e = r.ListAccounts(ctx, &pagingRequestSecret)
	require.Error(t, e)
	list, e := r.ListAccounts(ctx, &paging.PagingRequest{})
	require.NoError(t, e)
	require.Len(t, list.Items, 1)
	_, e = r.UpdateAccount(ctx, &pb.UpdateDNSAccountRequest{Id: row.ID, Revision: updated.Revision, Data: &pb.DNSAccount{CredentialsJson: trans.Ptr(m402Credentials("FAKE_M402_TOKEN_0003"))}, UpdateMask: m301Mask("name")})
	require.Error(t, e)
	// A new binding installed between external validation and CAS rejects the replacement.
	f.provider.verifyHook = func() {
		_, err := c.RootDomain.Create().SetDomain("race.example.test").SetDNSAccountID(row.ID).SetZoneID("zone-1").Save(ctx)
		require.NoError(t, err)
	}
	_, e = r.UpdateAccount(ctx, &pb.UpdateDNSAccountRequest{Id: row.ID, Revision: updated.Revision, Data: &pb.DNSAccount{CredentialsJson: trans.Ptr(m402Credentials("FAKE_M402_TOKEN_0004"))}, UpdateMask: m301Mask("credentials_json")})
	require.Error(t, e)
	current, e := c.DNSAccount.Query().Where(dnsaccount.IDEQ(row.ID)).Only(ctx)
	require.NoError(t, e)
	require.Equal(t, updated.Revision, current.Revision)
	masked, e := r.ListRoots(ctx, &pagingMaskDomain)
	require.NoError(t, e)
	require.NotEmpty(t, masked.Items)
	require.Zero(t, masked.Items[0].Id)
	require.NotEmpty(t, masked.Items[0].GetDomain())
}

// R-DNS-07 / R-TASK-01: known native IDs recover update/delete without repeating effects.
func TestM402DurableWritesAndKnownIDRecovery(t *testing.T) {
	runM402KnownRecovery(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM402KnownRecovery(t *testing.T, c *ent.Client, driver string) {
	f := newM402(t, c, driver)
	r := f.repo
	d := f.desired("192.0.2.10")
	state, e := r.Enqueue(f.ctx, d)
	require.NoError(t, e)
	duplicate, e := r.Enqueue(f.ctx, d)
	require.NoError(t, e)
	require.Equal(t, state.TaskID, duplicate.TaskID)
	require.NoError(t, f.run(t, f.claim(t)))
	require.Equal(t, 1, f.provider.creates)
	duplicate, e = r.Enqueue(f.ctx, d)
	require.NoError(t, e)
	require.Equal(t, state.TaskID, duplicate.TaskID, "acknowledged ID does not change idempotency")
	state, e = r.Enqueue(f.ctx, f.desired("192.0.2.20"))
	require.NoError(t, e)
	f.provider.loseUpdate = true
	require.Error(t, f.run(t, f.claim(t)))
	f.advance()
	require.NoError(t, f.run(t, f.claim(t)))
	require.Equal(t, 1, f.provider.updates)
	ready, e := r.GetRecord(f.ctx, state.ID)
	require.NoError(t, e)
	require.Equal(t, ready.DesiredGeneration, ready.ReadbackGeneration)
	d = f.desired("192.0.2.20")
	d.Operation = "DELETE"
	state, e = r.Enqueue(f.ctx, d)
	require.NoError(t, e)
	f.provider.loseDelete = true
	require.Error(t, f.run(t, f.claim(t)))
	f.advance()
	require.NoError(t, f.run(t, f.claim(t)))
	require.Equal(t, 1, f.provider.deletes)
	ready, e = r.GetRecord(f.ctx, state.ID)
	require.NoError(t, e)
	require.Empty(t, ready.ProviderRecordId)
	require.Equal(t, ready.DesiredGeneration, ready.ReadbackGeneration)
}

// U-054/U-057: same-name equality alone never establishes ownership, across generations.
func TestM402UnknownCreationOwnershipConfirmation(t *testing.T) {
	runM402Ownership(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
}
func runM402Ownership(t *testing.T, c *ent.Client, driver string) {
	f := newM402(t, c, driver)
	r := f.repo
	f.provider.loseCreate = true
	state, e := r.Enqueue(f.ctx, f.desired("192.0.2.10"))
	require.NoError(t, e)
	require.Error(t, f.run(t, f.claim(t)))
	first, e := r.PreviewOwnership(f.ctx, &pb.PreviewDNSOwnershipRequest{Id: state.ID, ProviderRecordId: "native-1"})
	require.NoError(t, e)
	f.advance()
	require.Error(t, f.run(t, f.claim(t)))
	require.Equal(t, 1, f.provider.creates)
	state, e = r.Enqueue(f.ctx, f.desired("192.0.2.20"))
	require.NoError(t, e)
	require.Error(t, f.run(t, f.claim(t)))
	require.Equal(t, 1, f.provider.creates)
	confirm := func(p *pb.DNSOwnershipPreview) *pb.ConfirmDNSOwnershipRequest {
		return &pb.ConfirmDNSOwnershipRequest{Id: p.Id, ExpectedGeneration: p.ExpectedGeneration, IntentGeneration: p.IntentGeneration, ProviderRecordId: p.ProviderRecordId, ObjectDigest: p.ObjectDigest, Confirmed: true}
	}
	_, e = r.ConfirmOwnership(f.ctx, confirm(first), 17)
	require.Error(t, e, "old preview cannot confirm a new generation")
	preview, e := r.PreviewOwnership(f.ctx, &pb.PreviewDNSOwnershipRequest{Id: state.ID, ProviderRecordId: "native-1"})
	require.NoError(t, e)
	q := confirm(preview)
	_, e = r.ConfirmOwnership(f.ctx, q, 0)
	require.Error(t, e)
	q.Confirmed = false
	_, e = r.ConfirmOwnership(f.ctx, q, 17)
	require.Error(t, e)
	q.Confirmed = true
	bound, e := r.ConfirmOwnership(f.ctx, q, 17)
	require.NoError(t, e)
	require.Equal(t, "native-1", bound.ProviderRecordId)
	require.NotEqual(t, bound.DesiredGeneration, bound.ReadbackGeneration, "prior effect never confirms current generation")
	_, e = r.ConfirmOwnership(f.ctx, q, 17)
	require.Error(t, e, "single confirmation wins")
	require.Equal(t, 1, f.provider.creates)
	require.Zero(t, f.provider.updates)
	require.Zero(t, f.provider.deletes, "confirmation is read-only")
	f.advance()
	for attempts := 0; attempts < 4; attempts++ {
		current, e := r.GetRecord(f.ctx, state.ID)
		require.NoError(t, e)
		if current.ReadbackGeneration == current.DesiredGeneration {
			break
		}
		_ = f.run(t, f.claim(t))
		f.advance()
	}
	bound, e = r.GetRecord(f.ctx, state.ID)
	require.NoError(t, e)
	require.Equal(t, bound.DesiredGeneration, bound.ReadbackGeneration)
	require.Equal(t, 1, f.provider.creates)
	require.Equal(t, 1, f.provider.updates)
	stored, e := c.DNSRecordState.Get(f.ctx, state.ID)
	require.NoError(t, e)
	var receipts []dnsOwnershipReceipt
	require.NoError(t, json.Unmarshal(stored.OwnershipConfirmations, &receipts))
	require.Len(t, receipts, 1)
	require.Equal(t, uint32(17), receipts[0].ActorID)
}

// R-DNS-03/04 and U-054: no foreign values, ambiguous IDs or whole-set deletions are adopted.
func TestM402ForeignRecordAndAtomicOutbox(t *testing.T) {
	f := newM402(t, enttest.NewEntClientForTest(t).Client(), "sqlite3")
	r := f.repo
	d := f.desired("192.0.2.10")
	f.provider.rows["foreign"] = dnsprovider.Record{ID: "foreign", ZoneID: "zone-1", Name: d.Record.Name, Type: "A", Line: "DEFAULT", Values: []string{"192.0.2.99"}, TTL: 600, Enabled: true}
	s, e := r.Enqueue(f.ctx, d)
	require.NoError(t, e)
	require.Error(t, f.run(t, f.claim(t)))
	require.Zero(t, f.provider.creates)
	status, e := r.GetRecord(f.ctx, s.ID)
	require.NoError(t, e)
	require.Equal(t, "DNS_RECORD_FAILED", status.LastError)
	_, e = r.UpdateRoot(f.ctx, &pb.UpdateRootDomainRequest{Id: f.root.Id, Revision: f.root.Revision, Data: &pb.RootDomain{Domain: trans.Ptr("other.example.test")}, UpdateMask: m301Mask("domain")})
	require.Error(t, e)
	require.Error(t, r.DeleteRoot(f.ctx, f.root.Id))
	before := r.Nodes.client.DNSRecordState.Query().CountX(f.ctx)
	r.Nodes.client.Outbox.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if m.Op().Is(ent.OpCreate) {
				return nil, errors.New("FAKE_M402 rollback")
			}
			return next.Mutate(ctx, m)
		})
	})
	d.Key = "FAKE_M402_rollback"
	d.Record.Name = "rollback.example.co.uk"
	_, e = r.Enqueue(f.ctx, d)
	require.Error(t, e)
	require.Equal(t, before, r.Nodes.client.DNSRecordState.Query().CountX(f.ctx))
	require.NotZero(t, s.TaskID)
}

var pagingRequestSecret = paging.PagingRequest{FilteringType: &paging.PagingRequest_Query{Query: `{"credentials_ciphertext":"x"}`}}
var pagingMaskDomain = paging.PagingRequest{FieldMask: &fieldmaskpb.FieldMask{Paths: []string{"domain"}}}
