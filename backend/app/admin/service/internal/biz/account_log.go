package biz

// SafeLogReason only exposes stable codes, never remote errors, request values or credentials.
func SafeLogReason(value string) string {
	if len(value) > 80 {
		return "OPERATION_FAILED"
	}
	for _, c := range value {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' {
			return "OPERATION_FAILED"
		}
	}
	return value
}
