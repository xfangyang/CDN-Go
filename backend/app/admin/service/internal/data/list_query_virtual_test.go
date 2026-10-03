package data

import (
	"context"
	"fmt"
	"testing"

	"github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crudViewer "github.com/tx7do/go-crud/viewer"
	"github.com/tx7do/go-utils/trans"

	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	internalMessageV1 "cdn-go/api/gen/go/internal_message/service/v1"
	"cdn-go/app/admin/service/internal/data/enttest"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/listquery"
)

// M0-04 / §6.2：关联筛选保留 OR，非法 ID 不再忽略并退化全量。 / Relation filters retain OR and invalid IDs never degrade into unfiltered reads.
func TestUserListRelationFilters(t *testing.T) {
	repo := newUserRepoSqlite(t)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	role, err := repo.entClient.Client().Role.Create().SetCode("test:list").SetName("test role").Save(ctx)
	require.NoError(t, err)
	var firstID uint32
	for _, name := range []string{"alpha", "beta", "gamma"} {
		user, createErr := repo.Create(ctx, &identityV1.CreateUserRequest{Data: &identityV1.User{Username: trans.Ptr(name)}})
		require.NoError(t, createErr)
		if name == "alpha" {
			firstID = user.GetId()
			_, createErr = repo.entClient.Client().UserRole.Create().SetUserID(user.GetId()).SetRoleID(role.ID).Save(ctx)
			require.NoError(t, createErr)
		}
	}
	policy := listquery.Policy{FilterFields: []string{"role_id", "role_ids", "username"}, UnsignedFields: map[string]int{"role_id": 32, "role_ids": 32}}
	for _, tc := range []struct {
		query string
		want  int
	}{
		{`{"$or":[{"role_id":1},{"username":"beta"}]}`, 2},
		{`{"role_ids__in":[1]}`, 1},
		{`{"role_ids__in":[]}`, 0},
		{`{"role_id":999}`, 0},
	} {
		req, prepareErr := listquery.Prepare(&paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_Query{Query: tc.query}}, policy, listquery.Scope{Portal: "admin"})
		require.NoError(t, prepareErr)
		response, listErr := repo.List(ctx, req)
		require.NoError(t, listErr)
		require.Len(t, response.Items, tc.want)
		require.Equal(t, uint64(tc.want), response.Total)
		if tc.want == 1 {
			require.Equal(t, firstID, response.Items[0].GetId())
		}
	}
	for _, query := range []string{`{"role_id":"bad"}`, `{"role_id":"4294967296"}`, `{"role_id__neq":1}`} {
		result, listErr := repo.List(ctx, &paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_Query{Query: query}})
		require.Nil(t, result)
		require.Error(t, listErr)
		require.Equal(t, int32(400), errors.FromError(listErr).Code)
	}
}

// M0-04 / §6.2：标题取自真实父消息，不能绕过现有收件人归属。 / Titles come from actual parent messages without bypassing recipient ownership.
func TestInboxListMessageFilters(t *testing.T) {
	repo := newInternalMessageRecipientRepoSqlite(t)
	sysCtx := enttest.NewSystemViewerCtx(context.Background())
	for _, title := range []string{"release notice", "other news"} {
		message, err := repo.entClient.Client().InternalMessage.Create().SetTitle(title).SetContent("body " + title).SetSenderID(1).SetTenantID(0).Save(sysCtx)
		require.NoError(t, err)
		for _, uid := range []uint32{201, 202} {
			_, err = repo.Create(sysCtx, &internalMessageV1.InternalMessageRecipient{TenantId: trans.Ptr(uint32(5)), MessageId: trans.Ptr(message.ID), RecipientUserId: trans.Ptr(uid)})
			require.NoError(t, err)
		}
	}
	ctx := crudViewer.WithContext(context.Background(), appViewer.NewUserViewer(201, 5, 0, "", nil))
	policy := listquery.Policy{FilterFields: []string{"title", "content", "recipient_user_id"}, UnsignedFields: map[string]int{"recipient_user_id": 32}}
	for _, tc := range []struct {
		query string
		want  int
	}{
		{`{"title__contains":"release"}`, 1},
		{`{"content__contains":"news"}`, 1},
		{`{"title__contains":"missing"}`, 0},
		{`{"$or":[{"title__contains":"release"},{"recipient_user_id":202}]}`, 1},
	} {
		req, err := listquery.Prepare(&paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_Query{Query: tc.query}}, policy, listquery.Scope{Portal: "admin"})
		require.NoError(t, err)
		response, err := repo.List(ctx, req)
		require.NoError(t, err)
		require.Len(t, response.Items, tc.want)
		require.Equal(t, uint64(tc.want), response.Total)
		for _, item := range response.Items {
			require.Equal(t, uint32(201), item.GetRecipientUserId())
		}
	}
}

// M0-04 / §6.2：默认分页和显式不分页在真实仓储上不同，total 始终是匹配总数。 / Real repository defaults to ten rows; explicit noPaging returns all with the same total.
func TestUserListDefaultPaging(t *testing.T) {
	repo := newUserRepoSqlite(t)
	ctx := enttest.NewSystemViewerCtx(context.Background())
	for index := range 12 {
		_, err := repo.entClient.Client().User.Create().SetUsername(fmt.Sprintf("paged-%02d", index)).Save(ctx)
		require.NoError(t, err)
	}
	for _, noPaging := range []bool{false, true} {
		req, err := listquery.Prepare(&paginationV1.PagingRequest{NoPaging: trans.Ptr(noPaging)}, listquery.Policy{}, listquery.Scope{Portal: "admin"})
		require.NoError(t, err)
		response, err := repo.List(ctx, req)
		require.NoError(t, err)
		require.Equal(t, uint64(12), response.Total)
		want := 10
		if noPaging {
			want = 12
		}
		require.Len(t, response.Items, want)
	}
}
