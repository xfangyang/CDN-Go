package listquery

import (
	"context"
	stdsql "database/sql"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entFilter "github.com/tx7do/go-crud/entgo/filter"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	_ "modernc.org/sqlite"
)

var testPolicy = Policy{
	FilterFields:   []string{"id", "name", "age", "user_id", "owner_id", "created_at"},
	SortFields:     []string{"id", "name", "age", "created_at"},
	ProjectFields:  []string{"id", "name", "age", "created_at"},
	UnsignedFields: map[string]int{"id": 64, "age": 32, "user_id": 64, "owner_id": 64},
}

func queryRequest(value string) *paginationV1.PagingRequest {
	return &paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_Query{Query: value}}
}

// M0-04 / §6.2：所有非法列表参数均拒绝，不退化成无条件查询。 / Reject invalid input instead of falling back to an unfiltered query.
func TestPrepareRejectsInvalidParameters(t *testing.T) {
	requests := map[string]*paginationV1.PagingRequest{
		"nil":                         nil,
		"malformed":                   queryRequest(`{"name":`),
		"unknown field":               queryRequest(`{"unknown":"x"}`),
		"duplicate key":               queryRequest(`{"name":"x","name":"y"}`),
		"unknown operator":            queryRequest(`{"name__surprise":"x"}`),
		"triple segment":              queryRequest(`{"name__ignored__contains":"x"}`),
		"logical siblings":            queryRequest(`{"$or":[{"name":"x"},{"name":"y"}],"id":"1"}`),
		"empty logic":                 queryRequest(`{"$or":[]}`),
		"null value":                  queryRequest(`{"name":null}`),
		"unimplemented":               queryRequest(`{"name__like":"%x%"}`),
		"bad set":                     queryRequest(`{"id__in":"garbage"}`),
		"trailing set":                queryRequest(`{"id__in":"[1] garbage"}`),
		"bad range":                   queryRequest(`{"age__between":[1]}`),
		"scalar empty array":          queryRequest(`{"id":"[]"}`),
		"less than empty array":       queryRequest(`{"id__lt":"[]"}`),
		"integer exact":               queryRequest(`{"id__exact":"1"}`),
		"integer iexact":              queryRequest(`{"id__iexact":"1"}`),
		"bad integer":                 queryRequest(`{"id":"abc"}`),
		"overflow integer":            queryRequest(`{"age":"4294967296"}`),
		"fuzzy id":                    queryRequest(`{"id__contains":"1"}`),
		"unknown order":               {OrderBy: trans.Ptr(`["-unknown"]`)},
		"empty order":                 {OrderBy: trans.Ptr(`["-"]`)},
		"invalid order":               {OrderBy: trans.Ptr(`["name",]`)},
		"unknown structured sort":     {Sorting: []*paginationV1.Sorting{{Field: "unknown"}}},
		"unknown projection":          {FieldMask: &fieldmaskpb.FieldMask{Paths: []string{"unknown"}}},
		"too many":                    {PageSize: trans.Ptr(uint32(101))},
		"limit bypass":                {Limit: trans.Ptr(uint32(101))},
		"empty child":                 {FilteringType: &paginationV1.PagingRequest_FilterExpr{FilterExpr: &paginationV1.FilterExpr{Type: paginationV1.ExprType_AND, Groups: []*paginationV1.FilterExpr{{Type: paginationV1.ExprType_AND}}}}},
		"invalid structured operator": {FilteringType: &paginationV1.PagingRequest_FilterExpr{FilterExpr: &paginationV1.FilterExpr{Type: paginationV1.ExprType_AND, Conditions: []*paginationV1.FilterCondition{{Field: "name", Op: paginationV1.Operator(999)}}}}},
		"json path":                   {FilteringType: &paginationV1.PagingRequest_FilterExpr{FilterExpr: &paginationV1.FilterExpr{Type: paginationV1.ExprType_AND, Conditions: []*paginationV1.FilterCondition{{Field: "name", Op: paginationV1.Operator_EQ, JsonPath: trans.Ptr("$.x"), ValueOneof: &paginationV1.FilterCondition_Value{Value: "x"}}}}}},
	}
	for name, req := range requests {
		t.Run(name, func(t *testing.T) {
			got, err := Prepare(req, testPolicy, Scope{Portal: "admin"})
			require.Nil(t, got)
			require.Error(t, err)
			require.Equal(t, int32(400), errors.FromError(err).Code)
			require.Equal(t, "BAD_REQUEST", errors.Reason(err))
		})
	}
}

// M0-04 / §6.2、§6.4：客户端不能替代强制身份条件，原请求不被修改。 / Clients cannot replace mandatory ownership; input is not mutated.
func TestPrepareOwnedScope(t *testing.T) {
	for _, portal := range []string{"user", "open"} {
		for _, req := range []*paginationV1.PagingRequest{queryRequest(`{"userId":"9"}`), queryRequest(`{"$or":[{"name":"x"},{"owner_id":"9"}]}`), {FilteringType: &paginationV1.PagingRequest_Filter{Filter: `user_id = 9`}}, {NoPaging: trans.Ptr(true)}} {
			_, err := Prepare(req, testPolicy, Scope{Portal: portal, UserID: 7})
			require.Error(t, err)
		}
		req := queryRequest(`{"$or":[{"name":"alpha"},{"name":"beta"}]}`)
		before := proto.Clone(req)
		prepared, err := Prepare(req, testPolicy, Scope{Portal: portal, UserID: 7})
		require.NoError(t, err)
		require.True(t, proto.Equal(before, req))
		require.Equal(t, []int{1, 2}, runQuery(t, prepared))
	}
	_, err := Prepare(&paginationV1.PagingRequest{}, testPolicy, Scope{Portal: "user"})
	require.Error(t, err)
}

// M0-04 / §6.2：JSON、AIP 和结构化输入经真实 Ent SQL 执行保持布尔语义。 / JSON, AIP and structured filters preserve Boolean semantics through real Ent SQL.
func TestPrepareSQLSemantics(t *testing.T) {
	tests := []struct {
		name string
		req  *paginationV1.PagingRequest
		want []int
	}{
		{"nested query", queryRequest(`{"$or":[{"$and":[{"name":"alpha"},{"age__gte":20}]},{"name":"beta"}]}`), []int{1, 2, 4}},
		{"nested AIP", &paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_Filter{Filter: `(name = "alpha" AND age >= 20) OR name = "beta"`}}, []int{1, 2, 4}},
		{"negation AIP", &paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_Filter{Filter: `NOT (name = "alpha" OR age < 20)`}}, []int{2, 4}},
		{"contains", queryRequest(`{"name__contains":"ph"}`), []int{1, 3}},
		{"empty in", queryRequest(`{"id__in":[]}`), []int{}},
		{"integer precision", queryRequest(`{"id":9007199254740993}`), []int{}},
		{"structured OR", &paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_FilterExpr{FilterExpr: &paginationV1.FilterExpr{Type: paginationV1.ExprType_OR, Conditions: []*paginationV1.FilterCondition{{Field: "name", Op: paginationV1.Operator_EQ, ValueOneof: &paginationV1.FilterCondition_Value{Value: "beta"}}}, Groups: []*paginationV1.FilterExpr{{Type: paginationV1.ExprType_AND, Conditions: []*paginationV1.FilterCondition{{Field: "age", Op: paginationV1.Operator_LT, ValueOneof: &paginationV1.FilterCondition_Value{Value: "20"}}}}}}}}, []int{2, 3, 4}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			prepared, err := Prepare(test.req, testPolicy, Scope{Portal: "admin"})
			require.NoError(t, err)
			require.Equal(t, test.want, runQuery(t, prepared))
		})
	}
	request := queryRequest(`{"createdAt__gte":"2026-01-01T00:00:00Z"}`)
	request.OrderBy = trans.Ptr(`["-createdAt","name"]`)
	request.FieldMask = &fieldmaskpb.FieldMask{Paths: []string{"id", "createdAt"}}
	request.PageSize = trans.Ptr(uint32(100))
	prepared, err := Prepare(request, testPolicy, Scope{Portal: "admin"})
	require.NoError(t, err)
	require.Equal(t, `["-created_at","name"]`, prepared.GetOrderBy())
	require.Equal(t, []string{"id", "created_at"}, prepared.FieldMask.Paths)
	precise, err := Prepare(queryRequest(`{"id":9007199254740993}`), testPolicy, Scope{Portal: "admin"})
	require.NoError(t, err)
	require.Equal(t, "9007199254740993", precise.GetFilterExpr().Conditions[0].GetValue())
}

func runQuery(t *testing.T, req *paginationV1.PagingRequest) []int {
	t.Helper()
	db, err := stdsql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.ExecContext(context.Background(), `CREATE TABLE sys_listquery_test (id INTEGER, name TEXT, age INTEGER, user_id INTEGER); INSERT INTO sys_listquery_test VALUES (1,'alpha',25,7),(2,'beta',30,7),(3,'alpha',15,8),(4,'beta',40,8)`)
	require.NoError(t, err)
	selectors, err := entFilter.NewStructuredFilter().BuildSelectors(req.GetFilterExpr())
	require.NoError(t, err)
	selector := sql.Dialect(dialect.SQLite).Select("id").From(sql.Table("sys_listquery_test")).OrderBy("id")
	for _, apply := range selectors {
		apply(selector)
	}
	query, args := selector.Query()
	rows, err := db.QueryContext(context.Background(), query, args...)
	require.NoError(t, err)
	defer rows.Close()
	ids := []int{}
	for rows.Next() {
		var id int
		require.NoError(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, rows.Err())
	return ids
}

// M0-04：解析前限制不能被带引号的括号误触发，也不能遗漏深层括号。 / Preflight bounds ignore quoted parentheses and reject excessive nesting.
func TestAIPPreflightBounds(t *testing.T) {
	for _, value := range []string{strings.Repeat("(", 33) + `name = "x"` + strings.Repeat(")", 33), strings.Repeat("NOT ", 1100) + `name = "x"`, `name = "` + strings.Repeat("x", 64*1024) + `"`} {
		_, err := Prepare(&paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_Filter{Filter: value}}, testPolicy, Scope{Portal: "admin"})
		require.Error(t, err)
	}
	_, err := Prepare(&paginationV1.PagingRequest{FilteringType: &paginationV1.PagingRequest_Filter{Filter: `name = "` + strings.Repeat("(", 40) + `"`}}, testPolicy, Scope{Portal: "admin"})
	require.NoError(t, err)
}

// M0-04 / §6.2：省略分页不等于 noPaging，备用分页模式也不能绕过上限。 / Missing pagination is not noPaging; alternate modes cannot bypass limits.
func TestPaginationDefaultsAndBoundaries(t *testing.T) {
	for _, portal := range []string{"admin", "user", "open"} {
		req, err := Prepare(&paginationV1.PagingRequest{}, testPolicy, Scope{Portal: portal, UserID: 7})
		require.NoError(t, err)
		require.Equal(t, uint32(1), req.GetPage())
		require.Equal(t, uint32(10), req.GetPageSize())
	}
	req, err := Prepare(&paginationV1.PagingRequest{NoPaging: trans.Ptr(true)}, testPolicy, Scope{Portal: "admin"})
	require.NoError(t, err)
	require.Nil(t, req.Page)
	require.Nil(t, req.PageSize)
	req, err = Prepare(&paginationV1.PagingRequest{Offset: trans.Ptr(uint64(10)), Limit: trans.Ptr(uint32(20))}, testPolicy, Scope{Portal: "admin"})
	require.NoError(t, err)
	require.Nil(t, req.Page)
	require.Equal(t, uint32(20), req.GetLimit())
	for _, input := range []*paginationV1.PagingRequest{
		{Offset: trans.Ptr(^uint64(0)), Limit: trans.Ptr(uint32(20))},
		{Offset: trans.Ptr(uint64(10))},
		{Token: trans.Ptr("malformed-cursor"), Offset: trans.Ptr(uint64(10))},
		{Token: trans.Ptr(""), Offset: trans.Ptr(uint64(101))},
		{Page: trans.Ptr(uint32(1)), Offset: trans.Ptr(uint64(10)), Limit: trans.Ptr(uint32(10))},
	} {
		_, err = Prepare(input, testPolicy, Scope{Portal: "admin"})
		require.Error(t, err)
	}
	_, err = Prepare(&paginationV1.PagingRequest{Offset: trans.Ptr(uint64(0)), Limit: trans.Ptr(uint32(10))}, testPolicy, Scope{Portal: "user", UserID: 7})
	require.Error(t, err)
}
