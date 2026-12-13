package data

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/certificate"
	"cdn-go/app/admin/service/internal/data/ent/predicate"
	"cdn-go/app/admin/service/internal/data/ent/userdnsapi"
	"cdn-go/pkg/dnsprovider"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/go-utils/mapper"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// UserDNSAPIRepo owns customers' own DNS APIs used for certificate DNS-01.
// Credentials are verified with the provider, sealed per row and never
// returned. Every call is scoped to one owner. / §8.4, §9.10, decision 0008
type UserDNSAPIRepo struct {
	dns *DNSRepo
}

func NewUserDNSAPIRepo(dns *DNSRepo) *UserDNSAPIRepo { return &UserDNSAPIRepo{dns: dns} }

func userDNSAPIAAD(id uint64) string {
	return "master:user-dns-api:" + strconv.FormatUint(id, 10) + ":credentials"
}

func userDNSAPIRow(ctx context.Context, c *ent.Client, id, owner uint64) (*ent.UserDNSAPI, error) {
	if !biz.ValidNodeID(id) || owner == 0 {
		return nil, biz.DNSError("NOT_FOUND")
	}
	row, err := c.UserDNSAPI.Query().Where(userdnsapi.IDEQ(id), userdnsapi.UserIDEQ(owner)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.DNSError("NOT_FOUND")
	}
	return row, err
}

func (r *UserDNSAPIRepo) credentials(row *ent.UserDNSAPI) (biz.DNSCredentials, error) {
	return openUserDNSAPI(r.dns, row)
}

func openUserDNSAPI(dns *DNSRepo, row *ent.UserDNSAPI) (biz.DNSCredentials, error) {
	if dns.Secrets == nil {
		return biz.DNSCredentials{}, biz.DNSError("KEYRING_REQUIRED")
	}
	raw, err := dns.Secrets.Open(userDNSAPIAAD(row.ID), row.CredentialsCiphertext)
	defer clear(raw)
	if err != nil {
		return biz.DNSCredentials{}, dnsProviderFailure(err)
	}
	return biz.ParseDNSCredentials(row.Provider, string(raw))
}

func (r *UserDNSAPIRepo) seal(id uint64, d biz.DNSCredentials) (string, error) {
	if r.dns.Secrets == nil {
		return "", biz.DNSError("KEYRING_REQUIRED")
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	defer clear(raw)
	return r.dns.Secrets.Seal(userDNSAPIAAD(id), raw)
}

// verify parses and checks credentials with the provider before storing.
func (r *UserDNSAPIRepo) verify(ctx context.Context, provider, raw string) (biz.DNSCredentials, error) {
	cred, err := biz.ParseDNSCredentials(provider, raw)
	if err != nil {
		return biz.DNSCredentials{}, err
	}
	p, err := r.dns.BuildProvider(cred.Config(provider))
	if err != nil {
		return biz.DNSCredentials{}, dnsProviderFailure(err)
	}
	if err = p.VerifyCredentials(ctx); err != nil {
		return biz.DNSCredentials{}, dnsProviderFailure(err)
	}
	return cred, nil
}

func (r *UserDNSAPIRepo) dto(row *ent.UserDNSAPI) (*pb.UserDNSAPI, error) {
	cred, err := r.credentials(row)
	if err != nil {
		return nil, err
	}
	suffix := map[string]string{}
	for k, v := range cred.Credentials {
		suffix[k] = secretLastFour(v)
	}
	return &pb.UserDNSAPI{Id: row.ID, Name: &row.Name, Provider: &row.Provider, CredentialsSet: true,
		CredentialsLastFour: suffix, Revision: row.Revision,
		CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}, nil
}

func userDNSAPIName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len([]rune(name)) > 100 {
		return "", biz.DNSError("INVALID_ACCOUNT")
	}
	return name, nil
}

func validUserDNSAPIInput(d *pb.UserDNSAPI) bool {
	return d != nil && d.Id == 0 && d.Revision == 0 && !d.CredentialsSet && len(d.CredentialsLastFour) == 0 &&
		d.CreatedAt == nil && d.UpdatedAt == nil
}

func (r *UserDNSAPIRepo) Create(ctx context.Context, owner uint64, d *pb.UserDNSAPI) (*pb.UserDNSAPI, error) {
	if owner == 0 || !validUserDNSAPIInput(d) {
		return nil, biz.DNSError("INVALID_ACCOUNT")
	}
	name, err := userDNSAPIName(d.GetName())
	if err != nil {
		return nil, err
	}
	cred, err := r.verify(ctx, d.GetProvider(), d.GetCredentialsJson())
	if err != nil {
		return nil, err
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	now := r.dns.Nodes.Now()
	var result *pb.UserDNSAPI
	err = r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.UserDNSAPI.Create().SetUserID(owner).SetName(name).SetProvider(d.GetProvider()).
			SetCredentialsCiphertext("").SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		sealed, err := r.seal(row.ID, cred)
		if err != nil {
			return err
		}
		if row, err = tx.UserDNSAPI.UpdateOne(row).SetCredentialsCiphertext(sealed).Save(ctx); err != nil {
			return err
		}
		result, err = r.dto(row)
		return err
	})
	return result, err
}

// Update changes the name or replaces the credentials; a new provider needs
// new credentials.
func (r *UserDNSAPIRepo) Update(ctx context.Context, owner uint64, q *pb.UpdateUserDNSAPIRequest) (*pb.UserDNSAPI, error) {
	if owner == 0 || q == nil || !validUserDNSAPIInput(q.GetData()) {
		return nil, biz.DNSError("INVALID_ACCOUNT")
	}
	fields, err := biz.NodeUpdateFields(q.GetUpdateMask().GetPaths(), "name", "provider", "credentials_json")
	if err != nil {
		return nil, err
	}
	if fields["provider"] != fields["credentials_json"] && fields["provider"] {
		return nil, biz.DNSError("INVALID_CREDENTIALS")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	current, err := userDNSAPIRow(ctx, r.dns.Nodes.client, q.GetId(), owner)
	if err != nil {
		return nil, err
	}
	if current.Revision != q.GetRevision() {
		return nil, biz.DNSError("CONFLICT_REVISION")
	}
	name, provider := current.Name, current.Provider
	if fields["name"] {
		if name, err = userDNSAPIName(q.GetData().GetName()); err != nil {
			return nil, err
		}
	}
	if fields["provider"] {
		provider = q.GetData().GetProvider()
	}
	var cred *biz.DNSCredentials
	if fields["credentials_json"] {
		c, err := r.verify(ctx, provider, q.GetData().GetCredentialsJson())
		if err != nil {
			return nil, err
		}
		cred = &c
	}
	now := r.dns.Nodes.Now()
	var result *pb.UserDNSAPI
	err = r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := tx.UserDNSAPI.Query().Where(userdnsapi.IDEQ(current.ID), userdnsapi.UserIDEQ(owner)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		if row.Revision != q.GetRevision() {
			return biz.DNSError("CONFLICT_REVISION")
		}
		u := tx.UserDNSAPI.UpdateOne(row).SetName(name).SetProvider(provider).AddRevision(1).SetUpdatedAt(now)
		if cred != nil {
			sealed, err := r.seal(row.ID, *cred)
			if err != nil {
				return err
			}
			u.SetCredentialsCiphertext(sealed)
		}
		if row, err = u.Save(ctx); err != nil {
			return err
		}
		result, err = r.dto(row)
		return err
	})
	return result, err
}

// Delete refuses while any certificate still validates through this API.
func (r *UserDNSAPIRepo) Delete(ctx context.Context, owner, id, revision uint64) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	return r.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := userDNSAPIRow(ctx, tx.Client(), id, owner)
		if err != nil {
			return err
		}
		if row.Revision != revision {
			return biz.DNSError("CONFLICT_REVISION")
		}
		ref := dnsAPIRef{kind: dnsRefUserAPI, id: row.ID}.String()
		used, err := tx.Certificate.Query().Where(certificate.UserIDEQ(owner), certificate.DNSAPIRefEQ(ref)).Exist(ctx)
		if err != nil {
			return err
		}
		if used {
			return biz.DNSError("IN_USE")
		}
		return tx.UserDNSAPI.DeleteOne(row).Exec(ctx)
	})
}

func (r *UserDNSAPIRepo) Get(ctx context.Context, owner, id uint64) (*pb.UserDNSAPI, error) {
	row, err := userDNSAPIRow(appViewer.NewSystemViewerContext(ctx), r.dns.Nodes.client, id, owner)
	if err != nil {
		return nil, err
	}
	return r.dto(row)
}

func (r *UserDNSAPIRepo) List(ctx context.Context, owner uint64, req *paging.PagingRequest) (*pb.ListUserDNSAPIsResponse, error) {
	if owner == 0 {
		return nil, biz.DNSError("NOT_FOUND")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "name", "provider", "created_at", "updated_at"}
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields,
		UnsignedFields: map[string]int{"id": 64}}, listquery.Scope{Portal: "user", UserID: owner})
	if err != nil {
		return nil, err
	}
	c := r.dns.Nodes.client
	q := c.UserDNSAPI.Query().Where(userdnsapi.UserIDEQ(owner))
	repo := crud.NewRepository[ent.UserDNSAPIQuery, ent.UserDNSAPISelect, ent.UserDNSAPICreate, ent.UserDNSAPICreateBulk, ent.UserDNSAPIUpdate, ent.UserDNSAPIUpdateOne, ent.UserDNSAPIDelete, predicate.UserDNSAPI, pb.UserDNSAPI, ent.UserDNSAPI](mapper.NewCopierMapper[pb.UserDNSAPI, ent.UserDNSAPI]())
	ret, err := repo.ListWithPaging(ctx, q, q.Clone(), checked)
	if err != nil {
		return nil, err
	}
	out := &pb.ListUserDNSAPIsResponse{Total: ret.Total, Items: []*pb.UserDNSAPI{}}
	for _, item := range ret.Items {
		row, err := userDNSAPIRow(ctx, c, item.GetId(), owner)
		if err != nil {
			return nil, err
		}
		d, err := r.dto(row)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, d)
	}
	return out, nil
}

// userDNSAPIConfig opens an owner's DNS API for DNS-01.
func userDNSAPIConfig(ctx context.Context, dns *DNSRepo, c *ent.Client, id, owner uint64) (dnsprovider.Config, error) {
	row, err := userDNSAPIRow(ctx, c, id, owner)
	if err != nil {
		return dnsprovider.Config{}, err
	}
	cred, err := openUserDNSAPI(dns, row)
	if err != nil {
		return dnsprovider.Config{}, err
	}
	return cred.Config(row.Provider), nil
}
