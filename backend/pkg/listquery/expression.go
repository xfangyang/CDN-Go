package listquery

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-utils/stringcase"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/structpb"
)

// 限制规范化的组合规模，避免指数展开。 / Bound normalization to avoid exponential expansion.
const maxClauses = 128
const maxConditions = 256

func validateExpr(expr *paginationV1.FilterExpr, policy Policy, owned bool, depth int) error {
	if expr == nil {
		if depth == 0 {
			return nil
		}
		return invalid("过滤子表达式不能为空")
	}
	if depth > maxDepth || len(expr.Groups)+len(expr.Conditions) > maxConditions {
		return invalid("过滤条件过于复杂")
	}
	if expr.Type != paginationV1.ExprType_AND && expr.Type != paginationV1.ExprType_OR {
		return invalid("过滤逻辑类型无效")
	}
	if len(expr.Groups)+len(expr.Conditions) == 0 && (depth != 0 || expr.Type == paginationV1.ExprType_OR) {
		return invalid("过滤子表达式不能为空")
	}
	for _, condition := range expr.Conditions {
		if err := validateCondition(condition, policy, owned); err != nil {
			return err
		}
	}
	for _, group := range expr.Groups {
		if err := validateExpr(group, policy, owned, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func validateCondition(condition *paginationV1.FilterCondition, policy Policy, owned bool) error {
	if condition == nil {
		return invalid("过滤条件不能为空")
	}
	name, err := prepareConditionField(condition, policy)
	if err != nil {
		return err
	}
	if owned && (name == "user_id" || name == "owner_id") {
		return invalid("不允许客户端指定用户归属条件")
	}
	switch condition.Op {
	case paginationV1.Operator_EQ, paginationV1.Operator_NEQ,
		paginationV1.Operator_GT, paginationV1.Operator_GTE, paginationV1.Operator_LT, paginationV1.Operator_LTE,
		paginationV1.Operator_EXACT, paginationV1.Operator_IEXACT,
		paginationV1.Operator_CONTAINS, paginationV1.Operator_ICONTAINS,
		paginationV1.Operator_STARTS_WITH, paginationV1.Operator_ISTARTS_WITH,
		paginationV1.Operator_ENDS_WITH, paginationV1.Operator_IENDS_WITH,
		paginationV1.Operator_REGEXP, paginationV1.Operator_IREGEXP, paginationV1.Operator_SEARCH:
		if condition.ValueOneof == nil || len(condition.Values) != 0 {
			return invalid("该过滤操作必须使用单值")
		}
		if _, ok := condition.ValueOneof.(*paginationV1.FilterCondition_Value); !ok {
			return invalid("过滤单值格式无效")
		}
	case paginationV1.Operator_IN, paginationV1.Operator_NIN, paginationV1.Operator_BETWEEN:
		if condition.ValueOneof != nil {
			if len(condition.Values) != 0 {
				return invalid("集合过滤值不能同时使用两种格式")
			}
			decoder := json.NewDecoder(strings.NewReader(condition.GetValue()))
			decoder.UseNumber()
			var values []any
			if err := decoder.Decode(&values); err != nil || values == nil {
				return invalid("集合过滤值必须是 JSON 数组")
			}
			if decoder.Decode(new(any)) != io.EOF {
				return invalid("集合过滤值后有多余内容")
			}
			for _, value := range values {
				scalar, err := scalarString(value)
				if err != nil {
					return err
				}
				condition.Values = append(condition.Values, scalar)
			}
			if len(values) > 0 {
				condition.ValueOneof = nil
			}
		}
		if len(condition.Values) > maxConditions {
			return invalid("集合过滤值过多")
		}
		if condition.Op == paginationV1.Operator_BETWEEN && len(condition.Values) != 2 {
			return invalid("范围筛选必须提供两个边界")
		}
		if len(condition.Values) == 0 {
			condition.ValueOneof = &paginationV1.FilterCondition_Value{Value: "[]"}
		}
	case paginationV1.Operator_IS_NULL, paginationV1.Operator_IS_NOT_NULL:
		if len(condition.Values) != 0 {
			return invalid("空值筛选不接受集合值")
		}
	default:
		return invalid("过滤操作符未知或当前仓储未实现")
	}
	if condition.Op == paginationV1.Operator_SEARCH && strings.TrimSpace(condition.GetValue()) == "" {
		return invalid("全文搜索条件不能为空")
	}
	if bits := policy.UnsignedFields[name]; bits != 0 {
		switch condition.Op {
		case paginationV1.Operator_EQ, paginationV1.Operator_NEQ,
			paginationV1.Operator_GT, paginationV1.Operator_GTE, paginationV1.Operator_LT, paginationV1.Operator_LTE,
			paginationV1.Operator_IN, paginationV1.Operator_NIN, paginationV1.Operator_BETWEEN:
			values := condition.Values
			emptySet := (condition.Op == paginationV1.Operator_IN || condition.Op == paginationV1.Operator_NIN) && condition.GetValue() == "[]"
			if len(values) == 0 && !emptySet {
				values = []string{condition.GetValue()}
			}
			for _, value := range values {
				if _, err := strconv.ParseUint(value, 10, bits); err != nil {
					return invalid("整数筛选值无效或超出范围")
				}
			}
		case paginationV1.Operator_IS_NULL, paginationV1.Operator_IS_NOT_NULL:
		default:
			return invalid("整数或 ID 字段不支持模糊筛选")
		}
	}
	return nil
}

type clause []*paginationV1.FilterCondition

// toCNF 将逻辑转换为 AND-of-OR，避免上游仓储把嵌套 OR 当作 AND。 / Normalize to AND-of-OR because upstream group application uses AND.
func toCNF(expr *paginationV1.FilterExpr) ([]clause, error) {
	if expr == nil {
		return nil, nil
	}
	parts := make([][]clause, 0, len(expr.Conditions)+len(expr.Groups))
	for _, condition := range expr.Conditions {
		parts = append(parts, []clause{{condition}})
	}
	for _, group := range expr.Groups {
		child, err := toCNF(group)
		if err != nil {
			return nil, err
		}
		parts = append(parts, child)
	}
	var result []clause
	for index, part := range parts {
		if expr.Type == paginationV1.ExprType_AND || index == 0 {
			result = append(result, part...)
		} else {
			if len(result)*len(part) > maxClauses {
				return nil, invalid("过滤逻辑展开过于复杂")
			}
			next := make([]clause, 0, len(result)*len(part))
			for _, left := range result {
				for _, right := range part {
					if len(left)+len(right) > maxConditions {
						return nil, invalid("过滤逻辑展开过于复杂")
					}
					next = append(next, append(append(clause(nil), left...), right...))
				}
			}
			result = next
		}
		if len(result) > maxClauses {
			return nil, invalid("过滤逻辑展开过于复杂")
		}
	}
	return result, nil
}

func fromCNF(clauses []clause) *paginationV1.FilterExpr {
	result := &paginationV1.FilterExpr{Type: paginationV1.ExprType_AND}
	for _, terms := range clauses {
		if len(terms) == 1 {
			result.Conditions = append(result.Conditions, terms[0])
			continue
		}
		result.Groups = append(result.Groups, &paginationV1.FilterExpr{Type: paginationV1.ExprType_OR, Conditions: terms})
	}
	return result
}

func prepareConditionField(condition *paginationV1.FilterCondition, policy Policy) (string, error) {
	if condition.DatePart != nil {
		return "", invalid("当前列表不支持日期部件筛选")
	}
	field := condition.Field
	if condition.JsonPath != nil {
		field += "." + condition.GetJsonPath()
	}
	if strings.Contains(field, ".") || condition.JsonPath != nil {
		parts := strings.Split(field, ".")
		if len(parts) != 2 || !fieldName.MatchString(parts[0]) || !fieldName.MatchString(parts[1]) {
			return "", invalid("JSON 筛选字段格式无效")
		}
		name := stringcase.ToSnakeCase(parts[0]) + "." + parts[1]
		allowed := false
		for _, candidate := range policy.JSONFields {
			if name == candidate {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", invalid("JSON 筛选字段不在允许列表中")
		}
		condition.Field = stringcase.ToSnakeCase(parts[0])
		condition.JsonPath = trans.Ptr(parts[1])
		if value := condition.GetJsonValue(); value != nil {
			text, ok := value.Kind.(*structpb.Value_StringValue)
			if !ok {
				return "", invalid("JSON 文本筛选值必须是字符串")
			}
			condition.ValueOneof = &paginationV1.FilterCondition_Value{Value: text.StringValue}
		}
		return name, nil
	}
	if condition.GetJsonValue() != nil {
		return "", invalid("普通字段不能使用 JSON 筛选值")
	}
	name, ok := allowedField(field, policy.FilterFields)
	if !ok {
		return "", invalid("筛选字段不在允许列表中")
	}
	condition.Field = name
	return name, nil
}
