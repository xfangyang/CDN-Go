package apicontract

import (
	"regexp"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// 使用严格的 RFC3339 纳秒格式；Go 的解析器会接受逗号及越界时区 / Go's parser also accepts commas and overflowing offsets, so validate first.
var rfc3339Nano = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,9})?(?:Z|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])$`)

// Timestamp 使用 UTC 并校验 protobuf 时间范围 / Timestamp normalizes UTC and validates the protobuf range.
func Timestamp(value time.Time) (*timestamppb.Timestamp, error) {
	ts := timestamppb.New(value.UTC())
	if err := ts.CheckValid(); err != nil {
		return nil, InvalidArgument("时间超出有效范围").WithCause(err)
	}
	return ts, nil
}

// ParseTime 仅接受 RFC3339 时间并规范为 UTC / ParseTime accepts RFC3339 and normalizes it to UTC.
func ParseTime(value string) (time.Time, error) {
	if !rfc3339Nano.MatchString(value) {
		return time.Time{}, InvalidArgument("时间必须采用 RFC3339 纳秒格式")
	}
	result, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, InvalidArgument("时间必须采用 RFC3339 格式").WithCause(err)
	}
	if _, err = Timestamp(result); err != nil {
		return time.Time{}, err
	}
	return result.UTC(), nil
}
