// Package apicontract 定义 HTTP 传输契约 / Package apicontract defines shared HTTP contracts.
package apicontract

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode"

	cdnv1 "cdn-go/api/gen/go/cdn/admin/service/v1"
	"github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/log"
)

// Error 将带前缀的 proto 错误转换为稳定业务 reason / Error maps the proto enum to a stable business reason.
func Error(reason cdnv1.CdnAdminErrorReason) *errors.Error {
	switch reason {
	case cdnv1.CdnAdminErrorReason_CDN_ADMIN_ERROR_REASON_BAD_REQUEST:
		return errors.BadRequest("BAD_REQUEST", "请求参数无效")
	case cdnv1.CdnAdminErrorReason_CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_CONFLICT:
		return errors.Conflict("IDEMPOTENCY_CONFLICT", "幂等键已用于其他请求")
	case cdnv1.CdnAdminErrorReason_CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_IN_PROGRESS:
		return errors.Conflict("IDEMPOTENCY_IN_PROGRESS", "相同请求正在处理中")
	case cdnv1.CdnAdminErrorReason_CDN_ADMIN_ERROR_REASON_CONFLICT_REVISION:
		return errors.Conflict("CONFLICT_REVISION", "数据已被修改，请刷新后重试")
	default:
		return errors.InternalServer("INTERNAL_SERVER_ERROR", "服务内部错误")
	}
}

// InvalidArgument 返回参数错误 / InvalidArgument returns a stable validation error.
func InvalidArgument(message string) *errors.Error {
	err := Error(cdnv1.CdnAdminErrorReason_CDN_ADMIN_ERROR_REASON_BAD_REQUEST)
	if message != "" {
		err.Message = message
	}
	return err
}

// ErrorEncoder 保留 Kratos 格式、返回默认中文信息，不暴露内部错误 / ErrorEncoder preserves the Kratos shape with Chinese defaults.
func ErrorEncoder(w http.ResponseWriter, _ *http.Request, err error) {
	se := errors.FromError(err)
	code := int(se.Code)
	if code < 400 || code > 599 {
		code = 500
	}
	reason := strings.TrimPrefix(se.Reason, "CDN_ADMIN_ERROR_REASON_")
	message := se.Message
	if code >= 500 {
		message = "服务内部错误"
	}
	if reason == "" || reason == "UNSPECIFIED" {
		reason = http.StatusText(code)
		reason = strings.ToUpper(strings.ReplaceAll(reason, " ", "_"))
	}
	if !strings.ContainsFunc(message, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		switch code {
		case 400:
			message = "请求参数无效"
		case 401:
			message = "请先登录或重新登录"
		case 403:
			message = "没有访问权限"
		case 404:
			message = "资源不存在"
		case 405:
			message = "请求方法不受支持"
		case 409:
			message = "请求与当前状态冲突"
		case 413:
			message = "请求内容超过大小限制"
		case 429:
			message = "请求过于频繁，请稍后重试"
		default:
			message = "请求处理失败"
		}
	}
	metadata := se.Metadata
	if metadata == nil {
		metadata = map[string]string{}
	}
	body := struct {
		Code     int               `json:"code"`
		Reason   string            `json:"reason"`
		Message  string            `json:"message"`
		Metadata map[string]string `json:"metadata"`
	}{code, reason, message, metadata}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if encodeErr := json.NewEncoder(w).Encode(body); encodeErr != nil {
		log.Errorf("encode API error: %v", encodeErr)
	}
}
