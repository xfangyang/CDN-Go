package listquery

import (
	"encoding/json"
	"io"
	"sort"
	"strconv"
	"strings"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"github.com/tx7do/go-crud/pagination/filter"
)

const maxDepth = 32
const maxRawBytes = 64 * 1024

func parseRequest(req *paginationV1.PagingRequest) (*paginationV1.FilterExpr, error) {
	switch input := req.FilteringType.(type) {
	case nil:
		return nil, nil
	case *paginationV1.PagingRequest_FilterExpr:
		if input.FilterExpr == nil {
			return nil, invalid("过滤表达式不能为空")
		}
		return input.FilterExpr, nil
	case *paginationV1.PagingRequest_Filter:
		if strings.TrimSpace(input.Filter) == "" {
			return nil, nil
		}
		return parseAIP(input.Filter)
	case *paginationV1.PagingRequest_Query:
		if strings.TrimSpace(input.Query) == "" {
			return nil, nil
		}
		if len(input.Query) > maxRawBytes {
			return nil, invalid("过滤 JSON 过长")
		}
		decoder := json.NewDecoder(strings.NewReader(input.Query))
		decoder.UseNumber()
		raw, err := readJSON(decoder, 0)
		if err != nil {
			return nil, err
		}
		if _, err = decoder.Token(); err != io.EOF {
			return nil, invalid("过滤 JSON 包含多余内容")
		}
		return queryExpr(raw, 0)
	default:
		return nil, invalid("过滤参数类型无效")
	}
}

// readJSON 保留整数精度并拒绝重复键。 / Preserve integer precision and reject duplicate keys.
func readJSON(decoder *json.Decoder, depth int) (any, error) {
	if depth > maxDepth {
		return nil, invalid("过滤条件嵌套过深")
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, invalid("过滤 JSON 格式无效")
	}
	switch token {
	case json.Delim('{'):
		object := make(map[string]any)
		for decoder.More() {
			keyToken, keyErr := decoder.Token()
			if keyErr != nil {
				return nil, invalid("过滤 JSON 键无效")
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, invalid("过滤 JSON 键无效")
			}
			if _, duplicate := object[key]; duplicate {
				return nil, invalid("过滤 JSON 不允许重复键")
			}
			value, valueErr := readJSON(decoder, depth+1)
			if valueErr != nil {
				return nil, valueErr
			}
			object[key] = value
		}
		if _, err = decoder.Token(); err != nil {
			return nil, invalid("过滤 JSON 对象未闭合")
		}
		return object, nil
	case json.Delim('['):
		array := make([]any, 0)
		for decoder.More() {
			value, valueErr := readJSON(decoder, depth+1)
			if valueErr != nil {
				return nil, valueErr
			}
			array = append(array, value)
		}
		if _, err = decoder.Token(); err != nil {
			return nil, invalid("过滤 JSON 数组未闭合")
		}
		return array, nil
	case json.Delim('}'), json.Delim(']'):
		return nil, invalid("过滤 JSON 格式无效")
	default:
		return token, nil
	}
}

func queryExpr(raw any, depth int) (*paginationV1.FilterExpr, error) {
	if depth > maxDepth {
		return nil, invalid("过滤条件嵌套过深")
	}
	result := &paginationV1.FilterExpr{Type: paginationV1.ExprType_AND}
	switch value := raw.(type) {
	case []any:
		for _, child := range value {
			expr, err := queryExpr(child, depth+1)
			if err != nil {
				return nil, err
			}
			result.Groups = append(result.Groups, expr)
		}
	case map[string]any:
		_, hasAnd := value["$and"]
		_, hasOr := value["$or"]
		if (hasAnd || hasOr) && len(value) != 1 {
			return nil, invalid("逻辑节点不能混合其它条件")
		}
		if hasAnd || hasOr {
			key := "$and"
			if hasOr {
				key, result.Type = "$or", paginationV1.ExprType_OR
			}
			children, ok := value[key].([]any)
			if !ok || len(children) == 0 {
				return nil, invalid("逻辑节点必须包含条件数组")
			}
			for _, child := range children {
				expr, err := queryExpr(child, depth+1)
				if err != nil {
					return nil, err
				}
				result.Groups = append(result.Groups, expr)
			}
			return result, nil
		}
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			parts := strings.Split(key, "__")
			if len(parts) > 2 || parts[0] == "" {
				return nil, invalid("过滤字段或操作符格式无效")
			}
			op := paginationV1.Operator_EQ
			if len(parts) == 2 {
				op = filter.ConverterStringToOperator(parts[1])
			}
			condition := &paginationV1.FilterCondition{Field: parts[0], Op: op}
			if values, ok := value[key].([]any); ok {
				for _, item := range values {
					scalar, err := scalarString(item)
					if err != nil {
						return nil, err
					}
					condition.Values = append(condition.Values, scalar)
				}
				if len(values) == 0 {
					condition.ValueOneof = &paginationV1.FilterCondition_Value{Value: "[]"}
				}
			} else {
				scalar, err := scalarString(value[key])
				if err != nil {
					return nil, err
				}
				condition.ValueOneof = &paginationV1.FilterCondition_Value{Value: scalar}
			}
			result.Conditions = append(result.Conditions, condition)
		}
	default:
		return nil, invalid("过滤 JSON 必须是对象或对象数组")
	}
	return result, nil
}

func scalarString(value any) (string, error) {
	switch scalar := value.(type) {
	case string:
		return scalar, nil
	case json.Number:
		return scalar.String(), nil
	case bool:
		return strconv.FormatBool(scalar), nil
	default:
		return "", invalid("过滤值必须是字符串、数字或布尔值")
	}
}
