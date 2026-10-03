package listquery

import (
	"strconv"
	"strings"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"go.einride.tech/aip/filtering"
	exprV1 "google.golang.org/genproto/googleapis/api/expr/v1alpha1"
)

func parseAIP(value string) (*paginationV1.FilterExpr, error) {
	if err := checkAIPComplexity(value); err != nil {
		return nil, err
	}
	var parser filtering.Parser
	parser.Init(value)
	parsed, err := parser.Parse()
	if err != nil {
		return nil, invalid("AIP 过滤表达式格式无效")
	}
	return aipExpr(parsed.GetExpr(), false, 0)
}

// aipExpr 保留逻辑分组，并拒绝无法精确执行的取反。 / Preserve groups and reject negations without an exact supported inverse.
func aipExpr(expr *exprV1.Expr, negate bool, depth int) (*paginationV1.FilterExpr, error) {
	if expr == nil || depth > maxDepth {
		return nil, invalid("AIP 过滤表达式无效或嵌套过深")
	}
	call := expr.GetCallExpr()
	if call == nil || call.Target != nil {
		return nil, invalid("AIP 过滤条件必须是字段比较")
	}
	function := strings.ToLower(call.Function)
	if function == "not" {
		if len(call.Args) != 1 {
			return nil, invalid("NOT 必须只有一个条件")
		}
		return aipExpr(call.Args[0], !negate, depth+1)
	}
	result := &paginationV1.FilterExpr{Type: paginationV1.ExprType_AND}
	if function == "and" || function == "or" {
		if len(call.Args) < 2 {
			return nil, invalid("逻辑节点必须至少包含两个条件")
		}
		if (function == "or") != negate {
			result.Type = paginationV1.ExprType_OR
		}
		for _, arg := range call.Args {
			child, err := aipExpr(arg, negate, depth+1)
			if err != nil {
				return nil, err
			}
			result.Groups = append(result.Groups, child)
		}
		return result, nil
	}
	op, ok := aipOperators[function]
	if !ok {
		return nil, invalid("AIP 过滤操作符未知或不受支持")
	}
	if negate {
		var invertible bool
		op, invertible = inverseOperators[op]
		if !invertible {
			return nil, invalid("当前过滤操作不支持取反")
		}
	}
	nullary := op == paginationV1.Operator_IS_NULL || op == paginationV1.Operator_IS_NOT_NULL
	if len(call.Args) < 1 || (nullary && len(call.Args) != 1) || (!nullary && len(call.Args) != 2) {
		return nil, invalid("AIP 过滤操作参数数量无效")
	}
	field, err := aipField(call.Args[0])
	if err != nil {
		return nil, err
	}
	condition := &paginationV1.FilterCondition{Field: field, Op: op}
	if !nullary {
		if collection := call.Args[1].GetListExpr(); collection != nil {
			for _, item := range collection.Elements {
				value, err := aipValue(item)
				if err != nil {
					return nil, err
				}
				condition.Values = append(condition.Values, value)
			}
		} else {
			value, err := aipValue(call.Args[1])
			if err != nil {
				return nil, err
			}
			condition.ValueOneof = &paginationV1.FilterCondition_Value{Value: value}
		}
	}
	result.Conditions = []*paginationV1.FilterCondition{condition}
	return result, nil
}

func aipValue(expr *exprV1.Expr) (string, error) {
	constant := expr.GetConstExpr()
	if constant == nil {
		if identifier := expr.GetIdentExpr(); identifier != nil {
			return identifier.Name, nil
		}
		return "", invalid("AIP 过滤值必须是标量常量")
	}
	switch value := constant.ConstantKind.(type) {
	case *exprV1.Constant_StringValue:
		return value.StringValue, nil
	case *exprV1.Constant_BoolValue:
		return strconv.FormatBool(value.BoolValue), nil
	case *exprV1.Constant_Int64Value:
		return strconv.FormatInt(value.Int64Value, 10), nil
	case *exprV1.Constant_Uint64Value:
		return strconv.FormatUint(value.Uint64Value, 10), nil
	case *exprV1.Constant_DoubleValue:
		return strconv.FormatFloat(value.DoubleValue, 'g', -1, 64), nil
	default:
		return "", invalid("AIP 过滤值类型无效")
	}
}

var aipOperators = map[string]paginationV1.Operator{
	"=": paginationV1.Operator_EQ, "==": paginationV1.Operator_EQ, "!=": paginationV1.Operator_NEQ,
	"<": paginationV1.Operator_LT, "<=": paginationV1.Operator_LTE, ">": paginationV1.Operator_GT, ">=": paginationV1.Operator_GTE,
	"isnull": paginationV1.Operator_IS_NULL, "is_null": paginationV1.Operator_IS_NULL,
	"isnotnull": paginationV1.Operator_IS_NOT_NULL, "is_not_null": paginationV1.Operator_IS_NOT_NULL,
	"contains": paginationV1.Operator_CONTAINS, ":": paginationV1.Operator_STARTS_WITH,
	"startswith": paginationV1.Operator_STARTS_WITH, "starts_with": paginationV1.Operator_STARTS_WITH,
	"endswith": paginationV1.Operator_ENDS_WITH, "ends_with": paginationV1.Operator_ENDS_WITH,
	"in": paginationV1.Operator_IN, "notin": paginationV1.Operator_NIN,
}

var inverseOperators = map[paginationV1.Operator]paginationV1.Operator{
	paginationV1.Operator_EQ: paginationV1.Operator_NEQ, paginationV1.Operator_NEQ: paginationV1.Operator_EQ,
	paginationV1.Operator_GT: paginationV1.Operator_LTE, paginationV1.Operator_LTE: paginationV1.Operator_GT,
	paginationV1.Operator_LT: paginationV1.Operator_GTE, paginationV1.Operator_GTE: paginationV1.Operator_LT,
	paginationV1.Operator_IN: paginationV1.Operator_NIN, paginationV1.Operator_NIN: paginationV1.Operator_IN,
	paginationV1.Operator_IS_NULL: paginationV1.Operator_IS_NOT_NULL, paginationV1.Operator_IS_NOT_NULL: paginationV1.Operator_IS_NULL,
}

// 在上游递归解析前限制长度、括号和连续语法词数量。 / Bound input before the upstream recursive parser runs.
func checkAIPComplexity(value string) error {
	if len(value) > maxRawBytes {
		return invalid("AIP 过滤表达式过长")
	}
	depth, tokens := 0, 0
	var quote rune
	escaped, inWord := false, false
	for _, char := range value {
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if char == '\\' {
				escaped = true
				continue
			}
			if char == quote {
				quote = 0
			}
			continue
		}
		if char == '"' || char == '\'' {
			quote = char
			tokens++
			inWord = false
			continue
		}
		if char == '(' {
			depth++
			tokens++
			inWord = false
		}
		if char == ')' {
			depth--
			tokens++
			inWord = false
		}
		word := char != '(' && char != ')' && char != ' ' && char != '\n' && char != '\t' && char != '\r'
		if word && !inWord {
			tokens++
		}
		inWord = word
		if depth > maxDepth || tokens > maxConditions*4 {
			return invalid("AIP 过滤表达式过于复杂")
		}
	}
	return nil
}

// 字段选择仍由固定白名单校验，不接受任意深层表达式。 / Field selections remain subject to the fixed allowlist; deeper expressions are rejected.
func aipField(expr *exprV1.Expr) (string, error) {
	if identifier := expr.GetIdentExpr(); identifier != nil {
		return identifier.Name, nil
	}
	if selected := expr.GetSelectExpr(); selected != nil && !selected.TestOnly {
		if identifier := selected.Operand.GetIdentExpr(); identifier != nil {
			return identifier.Name + "." + selected.Field, nil
		}
	}
	return "", invalid("AIP 过滤字段无效")
}
