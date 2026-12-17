//go:build integration

package data

import (
	"fmt"
	"testing"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"

	"github.com/stretchr/testify/require"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// M6-06 / §8.4, §9.10, R-CERT-03, decision 0008: a customer's own DNS API is
// verified, sealed, owner-scoped, usable for DNS-01 and kept while in use.
func TestM606PostgresUserDNSAPI(t *testing.T) {
	f := newM506(t)
	repo := NewUserDNSAPIRepo(f.dns.repo)
	certs := NewCertificateRepo(f.repo)
	token := "FAKE_M606_USER_TOKEN_0001"

	_, err := repo.Create(f.ctx, uint64(m506Customer), &pb.UserDNSAPI{Name: trans.Ptr("  "), Provider: trans.Ptr("cloudflare"), CredentialsJson: trans.Ptr(m402Credentials(token))})
	require.Equal(t, "DNS_INVALID_ACCOUNT", s2Reason(t, err))
	created, err := repo.Create(f.ctx, uint64(m506Customer), &pb.UserDNSAPI{Name: trans.Ptr(" my dns "), Provider: trans.Ptr("cloudflare"), CredentialsJson: trans.Ptr(m402Credentials(token))})
	require.NoError(t, err)
	require.Equal(t, "my dns", created.GetName())
	require.True(t, created.CredentialsSet)
	require.Nil(t, created.CredentialsJson, "credentials are write-only")
	require.Equal(t, map[string]string{"api_token": "0001"}, created.CredentialsLastFour)
	row := f.c.UserDNSAPI.GetX(f.ctx, created.Id)
	require.NotContains(t, row.CredentialsCiphertext, token)

	// Owner scope: another customer neither sees nor uses it.
	_, err = repo.Get(f.ctx, uint64(m506Other), created.Id)
	require.Equal(t, "DNS_NOT_FOUND", s2Reason(t, err))
	list, err := repo.List(f.ctx, uint64(m506Other), &paginationV1.PagingRequest{})
	require.NoError(t, err)
	require.Zero(t, list.Total)
	list, err = repo.List(f.ctx, uint64(m506Customer), &paginationV1.PagingRequest{})
	require.NoError(t, err)
	require.Equal(t, uint64(1), list.Total)

	require.NoError(t, f.c.CDNSetting.Create().SetSection("acme").SetKey("default").
		SetValueJSON(map[string]any{"email": "acme-test@example.test", "zerosslEabKid": ""}).
		OnConflictColumns(cdnsetting.FieldSection, cdnsetting.FieldKey).UpdateNewValues().Exec(f.ctx))
	ref := fmt.Sprintf("user_dns_api:%d", created.Id)
	cert := func(domains ...string) *pb.Certificate {
		return &pb.Certificate{Name: trans.Ptr("dns"), Type: pb.CertificateType_CERTIFICATE_TYPE_LETSENCRYPT, Domains: domains, DnsApiRef: trans.Ptr(ref)}
	}
	_, err = certs.Create(f.ctx, m506Other, cert("*.other.example.test"))
	require.Equal(t, "CERTIFICATE_INVALID_DNS_API", s2Reason(t, err))
	issued, err := certs.Create(f.ctx, m506Customer, cert("*.mine.example.test"))
	require.NoError(t, err)
	require.Equal(t, ref, issued.GetDnsApiRef())
	provider, ttl, err := certs.dnsProvider(f.ctx, f.c, uint64(m506Customer), ref)
	require.NoError(t, err)
	require.Equal(t, int64(600), ttl)
	require.Equal(t, "cloudflare", provider.Capabilities().Provider)
	_, _, err = certs.dnsProvider(f.ctx, f.c, uint64(m506Other), ref)
	require.Equal(t, "DNS_NOT_FOUND", s2Reason(t, err))

	// Update: revision guard, a provider change needs new credentials.
	_, err = repo.Update(f.ctx, uint64(m506Customer), &pb.UpdateUserDNSAPIRequest{Id: created.Id, Revision: created.Revision + 1,
		Data: &pb.UserDNSAPI{Name: trans.Ptr("renamed")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}})
	require.Equal(t, "DNS_CONFLICT_REVISION", s2Reason(t, err))
	_, err = repo.Update(f.ctx, uint64(m506Customer), &pb.UpdateUserDNSAPIRequest{Id: created.Id, Revision: created.Revision,
		Data: &pb.UserDNSAPI{Provider: trans.Ptr("huaweicloud")}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"provider"}}})
	require.Equal(t, "DNS_INVALID_CREDENTIALS", s2Reason(t, err))
	updated, err := repo.Update(f.ctx, uint64(m506Customer), &pb.UpdateUserDNSAPIRequest{Id: created.Id, Revision: created.Revision,
		Data:       &pb.UserDNSAPI{Name: trans.Ptr("renamed"), CredentialsJson: trans.Ptr(m402Credentials("FAKE_M606_USER_TOKEN_0002"))},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name", "credentials_json"}}})
	require.NoError(t, err)
	require.Equal(t, "renamed", updated.GetName())
	require.Equal(t, "0002", updated.CredentialsLastFour["api_token"])
	require.Equal(t, created.Revision+1, updated.Revision)

	// Delete: refused while a certificate validates through it.
	require.Equal(t, "DNS_IN_USE", s2Reason(t, repo.Delete(f.ctx, uint64(m506Customer), created.Id, updated.Revision)))
	require.NoError(t, f.c.Certificate.DeleteOneID(issued.Id).Exec(f.ctx))
	require.Equal(t, "DNS_NOT_FOUND", s2Reason(t, repo.Delete(f.ctx, uint64(m506Other), created.Id, updated.Revision)))
	require.NoError(t, repo.Delete(f.ctx, uint64(m506Customer), created.Id, updated.Revision))
	require.Zero(t, f.c.UserDNSAPI.Query().CountX(f.ctx))
}
