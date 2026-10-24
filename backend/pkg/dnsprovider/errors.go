package dnsprovider

import (
	"fmt"
	"regexp"
	"strings"
)

type ErrorKind string

const (
	Invalid      ErrorKind = "INVALID_ARGUMENT"
	Unauthorized ErrorKind = "UNAUTHORIZED"
	NotFound     ErrorKind = "NOT_FOUND"
	Conflict     ErrorKind = "CONFLICT"
	Unsupported  ErrorKind = "UNSUPPORTED"
	Precondition ErrorKind = "PRECONDITION_FAILED"
	RateLimited  ErrorKind = "RATE_LIMITED"
	Remote       ErrorKind = "PROVIDER_ERROR"
	Transport    ErrorKind = "TRANSPORT_ERROR"
	Protocol     ErrorKind = "INVALID_RESPONSE"
)

// Error deliberately omits raw responses, URLs, credentials and request bodies.
// Uncertain means a mutation may already have taken effect: read back before retry.
// PartialRecordID helps read back multi-call mutations without losing their ID.
type Error struct {
	Provider        string
	Operation       string
	Kind            ErrorKind
	Code            string
	HTTPStatus      int
	Retryable       bool
	Uncertain       bool
	PartialRecordID string
	cause           error
}

// Classify provider errors but do not echo untrusted codes/messages. Some APIs
// include rejected credential or record values in those fields.
func apiError(provider, op, code string) *Error {
	value := strings.ToLower(code)
	kind, safe := Remote, "PROVIDER_REJECTED"
	switch {
	case strings.Contains(value, "auth"), strings.Contains(value, "signature"), strings.Contains(value, "accesskey"), strings.Contains(value, "permission"), strings.Contains(value, "forbidden"):
		kind, safe = Unauthorized, "AUTHORIZATION"
	case strings.Contains(value, "throttl"), strings.Contains(value, "ratelimit"), strings.Contains(value, "requestlimit"):
		kind, safe = RateLimited, "RATE_LIMIT"
	case strings.Contains(value, "notfound"), strings.Contains(value, "notexist"), strings.Contains(value, "noexist"):
		kind, safe = NotFound, "NOT_FOUND"
	case strings.Contains(value, "duplicate"), strings.Contains(value, "alreadyexist"), strings.Contains(value, "conflict"):
		kind, safe = Conflict, "CONFLICT"
	case strings.Contains(value, "disablednsslb"):
		kind, safe = Precondition, "WEIGHT_GROUP_DISABLED"
	case strings.Contains(value, "ttl"):
		kind, safe = Invalid, "TTL"
	case strings.Contains(value, "line"):
		kind, safe = Unsupported, "LINE"
	case strings.Contains(value, "weight"):
		kind, safe = Precondition, "WEIGHT"
	case strings.Contains(value, "invalidparameter"), strings.Contains(value, "invalidrecord"), strings.Contains(value, "invaliddomain"):
		kind, safe = Invalid, "PARAMETER"
	}
	e := failure(provider, op, kind, safe)
	e.Retryable = kind == RateLimited || strings.Contains(value, "internalerror") || strings.Contains(value, "servererror")
	return e
}

func (e *Error) Error() string {
	return fmt.Sprintf("dnsprovider %s %s: %s (%s)", e.Provider, e.Operation, e.Kind, e.Code)
}
func (e *Error) Unwrap() error { return e.cause }

var safeCode = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,96}$`)

func failure(provider, op string, kind ErrorKind, code string) *Error {
	if !safeCode.MatchString(code) {
		code = "REDACTED_PROVIDER_CODE"
	}
	return &Error{Provider: provider, Operation: op, Kind: kind, Code: code}
}
