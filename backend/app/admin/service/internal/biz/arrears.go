package biz

import (
	"strings"
	"time"
	"unicode/utf8"

	pb "cdn-go/api/gen/go/cdn/service/v1"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// ReceivableGracePeriod 应收款逾期停服宽限期 / Grace period before overdue receivables affect service (R-FIN-07).
const ReceivableGracePeriod = 2 * time.Hour

// ReceivableOverdue 判断未结清应收款是否已满宽限期 / Report whether an unsettled receivable has reached the end of its grace period.
func ReceivableOverdue(dueAt time.Time, settledAt *time.Time, now time.Time) bool {
	return settledAt == nil && !now.Before(dueAt.Add(ReceivableGracePeriod))
}

// ReceivableDueAt validates the supplied deadline, including past due dates. / U-079：允许录入已经到期的应收款。
func ReceivableDueAt(value *timestamppb.Timestamp) (time.Time, error) {
	if err := value.CheckValid(); err != nil {
		return time.Time{}, pb.ErrorFinanceErrorReasonInvalidRequest("请填写有效的应收到期时间").WithCause(err)
	}
	return value.AsTime().UTC(), nil
}

// ReceivableNote validates a creation remark or the required settlement explanation.
// U-079：登记备注可选，结清说明必填，统一按 Unicode 字符计数。
func ReceivableNote(value string, required bool) (string, error) {
	value = strings.TrimSpace(value)
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 512 || strings.ContainsRune(value, 0) {
		return "", pb.ErrorFinanceErrorReasonInvalidRequest("应收备注或结清说明必须为有效文本，最多 512 个字符")
	}
	if required && value == "" {
		return "", pb.ErrorFinanceErrorReasonReasonRequired("请填写结清说明")
	}
	return value, nil
}
