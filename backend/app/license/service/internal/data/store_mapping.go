package data

import (
	"cdn-go/pkg/listquery"
	"cdn-go/pkg/money"
	"github.com/jinzhu/copier"
	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
)

func parseAmount(s string) (money.Amount, error) { return money.Parse(s) }
func storeConverters() []copier.TypeConverter {
	return []copier.TypeConverter{{SrcType: money.Amount{}, DstType: "", Fn: func(value any) (any, error) { return value.(money.Amount).String(), nil }}}
}
func prepareOwnedList(req *paging.PagingRequest, policy listquery.Policy, customer uint64) (*paging.PagingRequest, error) {
	checked, err := listquery.Prepare(req, policy, listquery.Scope{Portal: "user", UserID: customer})
	if err != nil {
		return nil, err
	}
	// listquery validates the client fields before injecting the trusted owner; lic_ owns customer_id.
	// 只转换工具注入的归属谓词；客户端筛选在此前已经通过白名单检查。
	var visit func(*paging.FilterExpr)
	visit = func(e *paging.FilterExpr) {
		if e == nil {
			return
		}
		for _, c := range e.Conditions {
			if c.Field == "user_id" {
				c.Field = "customer_id"
			}
		}
		for _, g := range e.Groups {
			visit(g)
		}
	}
	visit(checked.GetFilterExpr())
	return checked, nil
}
