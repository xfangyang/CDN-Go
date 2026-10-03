// Package listquery 校验通用列表契约。 / Package listquery validates shared list contracts.
package listquery

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-kratos/kratos/v2/errors"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-crud/pagination"
	"github.com/tx7do/go-crud/pagination/sorting"
	"github.com/tx7do/go-utils/stringcase"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/proto"
)

const MaxPageSize = 100

// Policy 按入口显式声明字段，不从数据库自动放行。 / Declare fields per endpoint without automatic schema allowance.
type Policy struct {
	FilterFields   []string
	SortFields     []string
	ProjectFields  []string
	UnsignedFields map[string]int
	// JSONFields 只放行固定的容器.键，不接受任意 JSON 路径。 / Allow fixed column.key pairs, never arbitrary JSON paths.
	JSONFields []string
}

// Scope 只接受调用方已验证的身份。 / Scope carries identity already verified by the caller.
type Scope struct {
	Portal string
	UserID uint64
}

var fieldName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func invalid(message string) error { return errors.BadRequest("BAD_REQUEST", message) }

// CheckPageSize 拒绝超限分页，不静默截断。 / Reject oversized pages instead of truncating silently.
func CheckPageSize(size uint32) error {
	if size > MaxPageSize {
		return invalid("每页数量不能超过100")
	}
	return nil
}

// Prepare 在通用仓储前校验并克隆请求。 / Validate and clone the request before generic repositories consume it.
func Prepare(req *paginationV1.PagingRequest, policy Policy, scope Scope) (*paginationV1.PagingRequest, error) {
	if req == nil {
		return nil, invalid("列表请求不能为空")
	}
	if err := CheckPageSize(req.GetPageSize()); err != nil {
		return nil, err
	}
	if err := CheckPageSize(req.GetLimit()); err != nil {
		return nil, err
	}
	owned := scope.Portal == "user" || scope.Portal == "open"
	if scope.Portal != "admin" && !owned {
		return nil, invalid("列表门户范围无效")
	}
	if owned && (scope.UserID == 0 || req.GetNoPaging()) {
		return nil, invalid("用户列表必须指定已验证身份并分页")
	}
	result := proto.Clone(req).(*paginationV1.PagingRequest)
	if err := preparePagination(result, owned); err != nil {
		return nil, err
	}
	expr, err := parseRequest(result)
	if err != nil {
		return nil, err
	}
	if err = validateExpr(expr, policy, owned, 0); err != nil {
		return nil, err
	}
	clauses, err := toCNF(expr)
	if err != nil {
		return nil, err
	}
	if owned {
		clauses = append(clauses, []*paginationV1.FilterCondition{{Field: "user_id", Op: paginationV1.Operator_EQ,
			ValueOneof: &paginationV1.FilterCondition_Value{Value: strconv.FormatUint(scope.UserID, 10)}}})
	}
	result.FilteringType = &paginationV1.PagingRequest_FilterExpr{FilterExpr: fromCNF(clauses)}
	if err = prepareOrdering(result, policy); err != nil {
		return nil, err
	}
	if result.FieldMask != nil {
		for index, path := range result.FieldMask.Paths {
			name, ok := allowedField(path, policy.ProjectFields)
			if !ok {
				return nil, invalid("投影字段不在允许列表中")
			}
			result.FieldMask.Paths[index] = name
		}
	}
	return result, nil
}

func allowedField(value string, allowed []string) (string, bool) {
	value = strings.TrimSpace(value)
	if !fieldName.MatchString(value) {
		return "", false
	}
	name := stringcase.ToSnakeCase(value)
	for _, candidate := range allowed {
		if name == candidate {
			return name, true
		}
	}
	return "", false
}

func prepareOrdering(req *paginationV1.PagingRequest, policy Policy) error {
	for _, item := range req.Sorting {
		if item == nil || (item.Direction != paginationV1.Sorting_ASC && item.Direction != paginationV1.Sorting_DESC) {
			return invalid("结构化排序参数无效")
		}
		name, ok := allowedField(item.Field, policy.SortFields)
		if !ok {
			return invalid("排序字段不在允许列表中")
		}
		item.Field = name
	}
	raw := strings.TrimSpace(req.GetOrderBy())
	if raw == "" {
		return nil
	}
	if strings.HasPrefix(raw, "[") {
		var values []string
		if err := json.Unmarshal([]byte(raw), &values); err != nil {
			return invalid("排序参数格式无效")
		}
		for _, value := range values {
			if strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), "-")) == "" {
				return invalid("排序字段不能为空")
			}
		}
	}
	items, err := sorting.NewOrderByStringConverter().Convert(raw)
	if err != nil {
		return invalid("排序参数格式无效")
	}
	fields := make([]string, 0, len(items))
	for _, item := range items {
		name, ok := allowedField(item.Field, policy.SortFields)
		if !ok {
			return invalid("排序字段不在允许列表中")
		}
		if item.Direction == paginationV1.Sorting_DESC {
			name = "-" + name
		}
		fields = append(fields, name)
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return invalid("排序参数无法编码")
	}
	req.OrderBy = trans.Ptr(string(encoded))
	return nil
}

// 缺省分页沿用 GoWind 的第 1 页、每页 10 条；只有显式 noPaging 才取消分页。 / Default to GoWind page 1 and size 10; only explicit noPaging disables pagination.
func preparePagination(req *paginationV1.PagingRequest, owned bool) error {
	if owned && (req.Offset != nil || req.Limit != nil || req.Token != nil) {
		return invalid("用户列表只允许 page 与 pageSize 分页")
	}
	if req.GetOffset() > uint64(^uint(0)>>1) {
		return invalid("分页偏移量超出范围")
	}
	if req.Token != nil {
		if req.Page != nil || req.PageSize != nil || req.Limit != nil || req.Offset == nil || req.GetOffset() > MaxPageSize {
			return invalid("游标分页参数无效")
		}
		if req.GetToken() != "" {
			if lastID, valid := pagination.VerifyAndDecode(req.GetToken(), pagination.TokenSecret()); !valid || lastID < 0 {
				return invalid("分页游标无效")
			}
		}
		return nil
	}
	if req.Offset != nil || req.Limit != nil {
		if req.Offset == nil || req.Limit == nil || req.Page != nil || req.PageSize != nil {
			return invalid("偏移分页必须完整提供且不能混用页码")
		}
		return nil
	}
	if req.GetNoPaging() {
		return nil
	}
	if req.GetPage() == 0 {
		req.Page = trans.Ptr(uint32(1))
	}
	if req.GetPageSize() == 0 {
		req.PageSize = trans.Ptr(uint32(10))
	}
	if uint64(req.GetPage()-1)*uint64(req.GetPageSize()) > uint64(^uint(0)>>1) {
		return invalid("分页偏移量超出范围")
	}
	return nil
}
