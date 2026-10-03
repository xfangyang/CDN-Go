package apicontract

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	cdnv1 "cdn-go/api/gen/go/cdn/admin/service/v1"
	identityv1 "cdn-go/api/gen/go/identity/service/v1"
	"github.com/go-kratos/kratos/v2/errors"
	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// M0-04：错误状态、稳定 reason、中文及 metadata 保持统一 / Errors retain status, stable reason, Chinese defaults and metadata.
func TestM004ErrorContract(t *testing.T) {
	srv := kratoshttp.NewServer(kratoshttp.ErrorEncoder(ErrorEncoder))
	srv.Route("/").GET("/conflict", func(kratoshttp.Context) error {
		return Error(cdnv1.CdnAdminErrorReason_CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_CONFLICT).WithMetadata(map[string]string{"field": "key"})
	})
	response := httptest.NewRecorder()
	srv.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/conflict", nil))
	require.Equal(t, 409, response.Code)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
	require.Equal(t, "IDEMPOTENCY_CONFLICT", payload["reason"])
	require.Equal(t, "幂等键已用于其他请求", payload["message"])
	require.Equal(t, map[string]any{"field": "key"}, payload["metadata"])
	for _, failure := range []error{fmt.Errorf("fake internal implementation detail"), errors.BadRequest("BAD_REQUEST", "invalid input")} {
		response = httptest.NewRecorder()
		ErrorEncoder(response, httptest.NewRequest(http.MethodGet, "/", nil), failure)
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
		require.NotContains(t, response.Body.String(), "implementation detail")
		require.NotContains(t, response.Body.String(), "invalid input")
		require.NotEmpty(t, payload["reason"])
		require.Equal(t, map[string]any{}, payload["metadata"])
	}
}

// M0-04：64 位总数输出字符串，既有 32 位身份 ID 保持数字 / 64-bit totals are strings; legacy identity IDs stay numeric.
func TestM004JSONIntegerContract(t *testing.T) {
	for _, value := range []uint64{9007199254740993, math.MaxUint64} {
		raw, err := protojson.Marshal(wrapperspb.UInt64(value))
		require.NoError(t, err)
		require.Equal(t, fmt.Sprintf(`"%d"`, value), string(raw))
		var back wrapperspb.UInt64Value
		require.NoError(t, protojson.Unmarshal(raw, &back))
		require.Equal(t, value, back.Value)
	}
	id := uint32(math.MaxUint32)
	raw, err := protojson.Marshal(&identityv1.User{Id: &id})
	require.NoError(t, err)
	require.JSONEq(t, `{"id":4294967295}`, string(raw))
	raw, err = protojson.Marshal(&identityv1.ListUserResponse{Total: 9007199254740993})
	require.NoError(t, err)
	require.JSONEq(t, `{"total":"9007199254740993"}`, string(raw))
}

// M0-04：接受 RFC3339 偏移并输出 UTC，不使用本机时区 / RFC3339 offsets normalize to UTC independently of host time zone.
func TestM004TimestampContract(t *testing.T) {
	value, err := ParseTime("2026-10-03T20:15:30.123456+08:00")
	require.NoError(t, err)
	require.Equal(t, time.UTC, value.Location())
	ts, err := Timestamp(value)
	require.NoError(t, err)
	raw, err := protojson.Marshal(ts)
	require.NoError(t, err)
	require.Equal(t, `"2026-10-03T12:15:30.123456Z"`, string(raw))
	for _, value := range []string{"2026-10-03 20:15:30", "2026-10-03T12:15:30,123Z", "2026-10-03T12:15:30+24:00", "2026-10-03T12:15:30+08:60", "2026-10-03T12:15:30.1234567891Z"} {
		_, err = ParseTime(value)
		require.Error(t, err, value)
	}
	_, err = Timestamp(time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC))
	require.Error(t, err)
}
