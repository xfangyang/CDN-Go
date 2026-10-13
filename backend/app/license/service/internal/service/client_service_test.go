package service

import (
	"fmt"
	"testing"

	"cdn-go/app/license/service/internal/biz"
	"cdn-go/pkg/licenseproto"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/stretchr/testify/require"
)

// M1-03：稳定错误映射不能泄漏底层错误文本。 / Stable wire errors never expose internal details.
func TestM103ClientErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   int32
		reason string
	}{
		{licenseproto.ErrInvalid, 400, string(licenseproto.ErrInvalid)},
		{licenseproto.ErrSchema, 400, string(licenseproto.ErrSchema)},
		{licenseproto.ErrSignature, 401, string(licenseproto.ErrSignature)},
		{licenseproto.ErrTimestamp, 401, string(licenseproto.ErrTimestamp)},
		{licenseproto.ErrReplay, 401, string(licenseproto.ErrReplay)},
		{licenseproto.ErrNonceStore, 503, string(licenseproto.ErrNonceStore)},
		{licenseproto.ErrKey, 503, "UNAVAILABLE"},
		{biz.ClientError("SUSPENDED"), 403, "SUSPENDED"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			s := NewClientService(nil, nil)
			err := s.Error(fmt.Errorf("test-only-internal-detail: %w", tc.err))
			actual := kerrors.FromError(err)
			require.Equal(t, tc.code, actual.Code)
			require.Equal(t, tc.reason, actual.Reason)
			require.NotContains(t, actual.Error(), "test-only-internal-detail")
		})
	}
}
